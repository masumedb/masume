package tunnel

import (
	"context"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestDialSSHContextCancelsDuringHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	// Accept TCP connections but never speak SSH, simulating a stalled bastion.
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err = dialSSHContext(ctx, listener.Addr().String(), &ssh.ClientConfig{
		User:            "test",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         15 * time.Second,
	})
	if err == nil {
		t.Fatal("dialSSHContext succeeded against non-SSH listener")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("dialSSHContext blocked for %s despite 50ms ctx timeout", elapsed)
	}
}
