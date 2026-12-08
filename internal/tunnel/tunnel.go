// Package tunnel opens an SSH local forward to a database server.
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/masumedb/masume/internal/core"
)

// dialTimeout is the SSH dial timeout.
const dialTimeout = 15 * time.Second

// keepaliveInterval is the time between two keepalive requests on the SSH session.
const keepaliveInterval = 15 * time.Second

// keepaliveWait is the time limit for the answer to one keepalive request.
const keepaliveWait = 15 * time.Second

// DefaultPort is the default SSH port.
const DefaultPort = 22

// Settings is the SSH endpoint and its credentials.
type Settings struct {
	Host string
	Port int
	User string
	// Private key path. Empty uses the SSH agent.
	KeyPath       string
	KeyPassphrase string
	Password      string
	// Known hosts path. Empty reads `~/.ssh/known_hosts`.
	KnownHosts string
}

// Handle is an open tunnel: the SSH client and the local listener.
type Handle struct {
	listener net.Listener
	// Forward target on the SSH server.
	target string
	server string
	config *ssh.ClientConfig

	// redialMu serializes SSH reconnects while guard remains free for Stop and forwards.
	redialMu sync.Mutex
	// closeAgent closes the last SSH agent socket opened during authentication.
	closeAgent func()
	ctx        context.Context
	cancel     context.CancelFunc

	// The mutex guards the client, which a dropped SSH session replaces, and the open
	// forwards.
	guard  sync.Mutex
	client *ssh.Client
	// ended closes when the connection of the client ends.
	ended   chan struct{}
	stopped bool
	// The local connections of the open forwards.
	forwards   map[net.Conn]struct{}
	forwarding sync.WaitGroup
}

// Address returns the local host and port of the tunnel.
func (handle *Handle) Address() (string, int) {
	if handle == nil || handle.listener == nil {
		return "", 0
	}
	host, port, err := net.SplitHostPort(handle.listener.Addr().String())
	if err != nil {
		return "", 0
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		return "", 0
	}
	return host, number
}

// Stop closes the listener, the open forwards and the SSH client, and waits for the
// forwards to end.
func (handle *Handle) Stop() {
	if handle == nil {
		return
	}
	handle.guard.Lock()
	if handle.stopped {
		handle.guard.Unlock()
		return
	}
	handle.stopped = true
	client := handle.client
	for local := range handle.forwards {
		_ = local.Close()
	}
	handle.guard.Unlock()

	if handle.cancel != nil {
		handle.cancel()
	}
	if handle.listener != nil {
		_ = handle.listener.Close()
	}
	if client != nil {
		_ = client.Close()
	}
	if handle.closeAgent != nil {
		handle.closeAgent()
	}
	handle.forwarding.Wait()
	if handle.closeAgent != nil {
		handle.closeAgent()
	}
}

// Open dials the SSH server and starts a local forward to host:port. The SSH server
// resolves that address.
func Open(settings Settings, host string, port int) (*Handle, error) {
	config, closeAgent, err := buildClientConfig(settings)
	if err != nil {
		return nil, err
	}

	serverPort := settings.Port
	if serverPort == 0 {
		serverPort = DefaultPort
	}
	server := net.JoinHostPort(settings.Host, strconv.Itoa(serverPort))
	client, err := ssh.Dial("tcp", server, config)
	if err != nil {
		if closeAgent != nil {
			closeAgent()
		}
		return nil, fmt.Errorf("the ssh tunnel to %s failed: %w", server, err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		if closeAgent != nil {
			closeAgent()
		}
		return nil, fmt.Errorf("the ssh tunnel found no local port: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	handle := &Handle{
		client: client, listener: listener, server: server, config: config,
		closeAgent: closeAgent, ctx: ctx, cancel: cancel,
		target:   net.JoinHostPort(host, strconv.Itoa(port)),
		forwards: map[net.Conn]struct{}{}, ended: make(chan struct{}),
	}
	go handle.watchClient(client, handle.ended)
	go handle.acceptConnections()
	return handle, nil
}

// readClient returns the current SSH client, and the channel that closes when its
// connection ends.
func (handle *Handle) readClient() (*ssh.Client, <-chan struct{}) {
	handle.guard.Lock()
	defer handle.guard.Unlock()
	return handle.client, handle.ended
}

// dialSSHContext dials an SSH server while honoring ctx cancellation for both TCP dial
// and the SSH handshake.
func dialSSHContext(ctx context.Context, addr string, config *ssh.ClientConfig) (*ssh.Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = dialTimeout
	}
	dialer := &net.Dialer{Timeout: timeout}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stopClose := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stopClose()
	_ = raw.SetDeadline(time.Now().Add(timeout))
	conn, chans, reqs, err := ssh.NewClientConn(raw, addr, config)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{})
	return ssh.NewClient(conn, chans, reqs), nil
}

// redial replaces the failed SSH client with a new one, and returns it with the channel
// that closes when its connection ends. A client that another forward replaced already is
// returned as it is.
func (handle *Handle) redial(failed *ssh.Client) (*ssh.Client, <-chan struct{}, error) {
	handle.redialMu.Lock()
	defer handle.redialMu.Unlock()

	handle.guard.Lock()
	if handle.stopped {
		handle.guard.Unlock()
		return nil, nil, errors.New("the ssh tunnel is closed")
	}
	if handle.client != failed {
		client, ended := handle.client, handle.ended
		handle.guard.Unlock()
		return client, ended, nil
	}
	handle.guard.Unlock()

	_ = failed.Close()
	client, err := dialSSHContext(handle.ctx, handle.server, handle.config)
	if err != nil {
		return nil, nil, fmt.Errorf("the ssh tunnel to %s failed: %w", handle.server, err)
	}

	handle.guard.Lock()
	if handle.stopped {
		handle.guard.Unlock()
		_ = client.Close()
		return nil, nil, errors.New("the ssh tunnel is closed")
	}
	ended := make(chan struct{})
	handle.client, handle.ended = client, ended
	handle.guard.Unlock()
	go handle.watchClient(client, ended)
	return client, ended, nil
}

// watchClient sends keepalive requests until the client closes, and closes a client whose
// server stops answering.
func (handle *Handle) watchClient(client *ssh.Client, closed chan struct{}) {
	go func() {
		_ = client.Wait()
		close(closed)
	}()
	ticker := time.NewTicker(keepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-closed:
			return
		case <-ticker.C:
			if !sendKeepalive(client) {
				_ = client.Close()
				return
			}
		}
	}
}

// sendKeepalive is true when the server answers one keepalive request in time.
func sendKeepalive(client *ssh.Client) bool {
	answered := make(chan error, 1)
	go func() {
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		answered <- err
	}()
	timer := time.NewTimer(keepaliveWait)
	defer timer.Stop()
	select {
	case err := <-answered:
		return err == nil
	case <-timer.C:
		return false
	}
}

// acceptConnections forwards each accepted connection.
func (handle *Handle) acceptConnections() {
	for {
		local, err := handle.listener.Accept()
		if err != nil {
			return
		}
		if !handle.trackForward(local) {
			_ = local.Close()
			return
		}
		go handle.forwardConnection(local)
	}
}

// trackForward adds the local connection to the open forwards, and returns false once the
// tunnel is stopped.
func (handle *Handle) trackForward(local net.Conn) bool {
	handle.guard.Lock()
	defer handle.guard.Unlock()
	if handle.stopped {
		return false
	}
	handle.forwards[local] = struct{}{}
	handle.forwarding.Add(1)
	return true
}

// untrackForward closes the local connection and takes it off the open forwards.
func (handle *Handle) untrackForward(local net.Conn) {
	_ = local.Close()
	handle.guard.Lock()
	delete(handle.forwards, local)
	handle.guard.Unlock()
	handle.forwarding.Done()
}

// forwardConnection proxies one connection over the SSH client. The end of the local side
// closes the remote side for writes. Both sides close when the remote side ends.
func (handle *Handle) forwardConnection(local net.Conn) {
	defer handle.untrackForward(local)

	client, ended := handle.readClient()
	remote, err := dialThrough(client.Dial, ended, handle.target)
	var refused *ssh.OpenChannelError
	if err != nil && !errors.As(err, &refused) {
		reopened, reopenedEnded, redialErr := handle.redial(client)
		if redialErr != nil {
			return
		}
		remote, err = dialThrough(reopened.Dial, reopenedEnded, handle.target)
	}
	if err != nil {
		return
	}
	defer func() { _ = remote.Close() }()

	sent := make(chan struct{})
	go func() {
		_, _ = io.Copy(remote, local)
		if halfClosing, is := remote.(interface{ CloseWrite() error }); is {
			_ = halfClosing.CloseWrite()
		} else {
			_ = remote.Close()
		}
		close(sent)
	}()
	_, _ = io.Copy(local, remote)
	_ = local.Close()
	<-sent
}

// errSessionEnded is the error of a dial over a client whose connection ended.
var errSessionEnded = errors.New("the ssh session ended")

// dialThrough opens a connection to the target with the dial of an SSH client. It returns
// errSessionEnded once the connection of the client ends: golang.org/x/crypto/ssh never
// answers a channel opened just after its connection ends.
func dialThrough(
	dial func(network, address string) (net.Conn, error), ended <-chan struct{}, target string,
) (net.Conn, error) {
	type dialed struct {
		remote net.Conn
		err    error
	}
	answered := make(chan dialed, 1)
	go func() {
		remote, err := dial("tcp", target)
		answered <- dialed{remote, err}
	}()
	select {
	case held := <-answered:
		return held.remote, held.err
	case <-ended:
		go func() {
			if held := <-answered; held.remote != nil {
				_ = held.remote.Close()
			}
		}()
		return nil, errSessionEnded
	}
}

// buildClientConfig returns the SSH client config: auth methods and host key check, along
// with an optional closer for any SSH agent socket opened during authentication.
func buildClientConfig(settings Settings) (*ssh.ClientConfig, func(), error) {
	user := settings.User
	if user == "" {
		return nil, nil, errors.New("the ssh tunnel needs ssh_user")
	}
	methods, closeAgent, err := buildAuthMethods(settings)
	if err != nil {
		return nil, nil, err
	}
	if len(methods) == 0 {
		if closeAgent != nil {
			closeAgent()
		}
		return nil, nil, errors.New(
			"the ssh tunnel found no login: set ssh_key or ssh_password_env, " +
				"or start an ssh agent")
	}
	check, err := buildHostKeyCheck(settings.KnownHosts)
	if err != nil {
		if closeAgent != nil {
			closeAgent()
		}
		return nil, nil, err
	}
	return &ssh.ClientConfig{
		User: user, Auth: methods, HostKeyCallback: check, Timeout: dialTimeout,
	}, closeAgent, nil
}

// buildAuthMethods returns the auth methods in order: key, password, agent.
func buildAuthMethods(settings Settings) ([]ssh.AuthMethod, func(), error) {
	methods := []ssh.AuthMethod{}
	if settings.KeyPath != "" {
		signer, err := readPrivateKey(settings.KeyPath, settings.KeyPassphrase)
		if err != nil {
			return nil, nil, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if settings.Password != "" {
		methods = append(methods, ssh.Password(settings.Password))
	}
	var closeAgent func()
	if signers, closer, found := readAgentSigners(); found {
		methods = append(methods, ssh.PublicKeysCallback(signers))
		closeAgent = closer
	}
	return methods, closeAgent, nil
}

// readPrivateKey returns the signer of the private key path.
func readPrivateKey(path, passphrase string) (ssh.Signer, error) {
	written, err := os.ReadFile(core.ExpandHomePath(path))
	if err != nil {
		return nil, fmt.Errorf("the ssh key %s is unreadable: %w", path, err)
	}
	if passphrase != "" {
		signer, keyErr := ssh.ParsePrivateKeyWithPassphrase(written, []byte(passphrase))
		if keyErr != nil {
			return nil, fmt.Errorf("the ssh key %s is unusable: %w", path, keyErr)
		}
		return signer, nil
	}

	signer, err := ssh.ParsePrivateKey(written)
	if err == nil {
		return signer, nil
	}
	passphraseErr := &ssh.PassphraseMissingError{}
	if errors.As(err, &passphraseErr) {
		return nil, fmt.Errorf(
			"the ssh key %s has a passphrase: set ssh_key_passphrase_env "+
				"or add the key to an ssh agent", path)
	}
	return nil, fmt.Errorf("the ssh key %s is unusable: %w", path, err)
}

// readAgentSigners returns the signers of the ssh agent and a closer for the last agent
// socket opened. Each authentication attempt replaces and closes any prior socket.
func readAgentSigners() (func() ([]ssh.Signer, error), func(), bool) {
	address, found := resolveAgentAddress()
	if !found {
		return nil, nil, false
	}
	var guard sync.Mutex
	var open io.Closer
	var closed bool
	closeOpen := func() {
		guard.Lock()
		closed = true
		held := open
		open = nil
		guard.Unlock()
		if held != nil {
			_ = held.Close()
		}
	}
	return func() ([]ssh.Signer, error) {
		connection, err := dialAgent(address)
		if err != nil {
			return nil, err
		}
		signers, err := agent.NewClient(connection).Signers()
		if err != nil {
			_ = connection.Close()
			return nil, err
		}
		guard.Lock()
		if closed {
			guard.Unlock()
			_ = connection.Close()
			return nil, errors.New("the ssh tunnel is closed")
		}
		previous := open
		open = connection
		guard.Unlock()
		if previous != nil {
			_ = previous.Close()
		}
		return signers, nil
	}, closeOpen, true
}

// buildHostKeyCheck returns the known hosts callback.
func buildHostKeyCheck(path string) (ssh.HostKeyCallback, error) {
	if path == "" {
		path = filepath.Join(core.HomeDirectory(), ".ssh", "known_hosts")
	}
	path = core.ExpandHomePath(path)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf(
			"the known hosts file %s is unreadable: add the server with ssh-keyscan, "+
				"or set ssh_known_hosts", path)
	}
	check, err := knownhosts.New(path)
	if err != nil {
		return nil, fmt.Errorf("the known hosts file %s is unusable: %w", path, err)
	}
	return check, nil
}
