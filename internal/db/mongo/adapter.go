// Package mongo opens a MongoDB server: the statements of the shell it reads, the
// documents it returns as rows, and the commands a staged edit becomes.
package mongo

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/editor"
)

// applicationName is the name this client reports to the server, which the activity
// list of another client shows.
const applicationName = "masume"

// defaultDatabase is the database a profile that names none reads, which is the one the
// shell opens.
const defaultDatabase = "test"

// connectTimeout is how long the driver waits for a server to answer.
const connectTimeout = 10 * time.Second

// mongoSession is one session on a MongoDB server.
type mongoSession struct {
	db.PlainCatalog
	db.NoServerLoad
	db.SessionFacts

	client *mongo.Client
	// holdsTransactions is what the deployment answered when the connection opened. A
	// replica set and a sharded cluster hold a transaction; a standalone server has none.
	holdsTransactions bool
	transaction       *transactionHolder
	// Explicit session of the user runs outside a transaction. Its ID finds the operations to stop.
	runs      *mongo.Session
	runsID    bson.RawValue
	hasRunsID bool
}

const cleanupTimeout = 5 * time.Second

func closeCursorWithTimeout(ctx context.Context, cursor *mongo.Cursor) {
	closing, stop := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer stop()
	_ = cursor.Close(closing)
}

func endSessionWithTimeout(ctx context.Context, s *mongo.Session) {
	closing, stop := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer stop()
	s.EndSession(closing)
}

// Capabilities returns what this connection does. Every entry is a fact of the engine
// except the transaction, which is a fact of the deployment the connection reached.
func (session *mongoSession) Capabilities() core.Capabilities {
	held := session.Support.Capabilities
	held.HasTransactions = session.holdsTransactions
	// A standalone server applies a staged set one change at a time, so a failure part
	// way through leaves the changes before it written.
	held.AppliesChangesTogether = session.holdsTransactions
	return held
}

// readDatabase returns the database of a statement, which is the one of the connection
// where the statement names none.
func (session *mongoSession) readDatabase(named string) *mongo.Database {
	if named == "" {
		return session.client.Database(session.Descriptor.DefaultSchema)
	}
	return session.client.Database(named)
}

// readCollection returns the collection a statement names.
func (session *mongoSession) readCollection(parsed Statement) *mongo.Collection {
	return session.readDatabase(parsed.Database).Collection(parsed.Collection)
}

// Ping returns whether the server is still there.
func (session *mongoSession) Ping(ctx context.Context) error {
	if err := session.client.Ping(ctx, readpref.Primary()); err != nil {
		return db.WrapDatabaseError(err)
	}
	return nil
}

// Close ends the connection, and the transaction of the user with it. A transaction that
// was never committed is thrown away by the server.
func (session *mongoSession) Close() error {
	if opened := session.transaction.takeOpened(); opened != nil {
		opened.EndSession(context.Background())
		session.transaction.held.WriteState(db.TransactionNone)
	}
	if session.runs != nil {
		session.runs.EndSession(context.Background())
	}
	return session.client.Disconnect(context.Background())
}

// CheckStatement returns local syntax errors without checking server fields.
func (session *mongoSession) CheckStatement(
	_ context.Context, written string,
) (db.StatementProblem, bool) {
	found := session.Support.Language.FindLocalDiagnostics(written, editor.NothingKnown())
	if len(found) == 0 {
		return db.StatementProblem{}, false
	}
	return db.StatementProblem{
		Message: found[0].Message, Offset: found[0].Start, HasOffset: true,
	}, true
}

// mongoAdapter opens a connection on a MongoDB server.
type mongoAdapter struct{ support db.EngineSupport }

// NewAdapter returns the adapter that opens a MongoDB server.
func NewAdapter(support db.EngineSupport) db.Adapter {
	return &mongoAdapter{support: support}
}

// BuildClientOptions returns the options the driver opens the profile with.
func BuildClientOptions(profile cfg.Profile, password string) (*options.ClientOptions, error) {
	held := options.Client()
	if profile.SRV {
		if profile.OpensTunnel() {
			return nil, db.NewDatabaseError("srv cannot be used with an ssh tunnel")
		}
		if profile.DirectConnection {
			return nil, db.NewDatabaseError("srv cannot be used with direct_connection")
		}
		// The driver reads the hosts from the SRV record, and authSource and replicaSet
		// from the TXT record. It keeps the TXT authSource only for a URI with a user.
		written := url.URL{
			Scheme: srvScheme, Host: profile.Host, Path: "/",
			RawQuery: cfg.WriteOptions(profile.Options),
		}
		if profile.User != "" {
			written.User = url.User(profile.User)
		}
		held.ApplyURI(written.String())
	} else {
		if len(profile.Options) > 0 {
			written := url.URL{
				Scheme: "mongodb", Host: "localhost", Path: "/",
				RawQuery: cfg.WriteOptions(profile.Options),
			}
			if profile.User != "" {
				written.User = url.UserPassword(profile.User, password)
			}
			held.ApplyURI(written.String())
		}
		dialHost, dialPort := profile.DialAddress()
		held.SetHosts(append([]string{net.JoinHostPort(dialHost, strconv.Itoa(dialPort))}, profile.OtherHosts...))
	}
	if _, set := profile.Options["appName"]; !set {
		held.SetAppName(applicationName)
	}
	if _, set := profile.Options["connectTimeoutMS"]; !set {
		held.SetConnectTimeout(connectTimeout)
	}
	if _, set := profile.Options["serverSelectionTimeoutMS"]; !set {
		held.SetServerSelectionTimeout(connectTimeout)
	}

	// The driver dials other replica set members directly, which the tunnel does not
	// reach.
	if profile.OpensTunnel() || profile.DirectConnection {
		held.SetDirect(true)
	}
	if profile.ReplicaSet != "" {
		held.SetReplicaSet(profile.ReplicaSet)
	}

	if profile.User != "" {
		credential := options.Credential{
			Username: profile.User, Password: password, AuthSource: profile.AuthSource,
		}
		if held.Auth != nil {
			if credential.AuthSource == "" {
				credential.AuthSource = held.Auth.AuthSource
			}
			credential.AuthMechanism = held.Auth.AuthMechanism
			credential.AuthMechanismProperties = held.Auth.AuthMechanismProperties
		}
		held.SetAuth(credential)
	} else {
		held.Auth = nil
	}
	config, err := db.BuildPolicyTLS(
		core.ResolveSSLPolicy(profile.SSLMode), profile.Host, profile.BuildSSLFiles())
	if err != nil {
		return nil, err
	}
	if config != nil && profile.SRV {
		// The driver sets the server name of each host when the config has none.
		config.ServerName = ""
	}
	if config != nil || profile.SSLMode == core.SSLDisable {
		held.SetTLSConfig(config)
	}
	return held, nil
}

// srvScheme is the URL scheme of a host that is an SRV record name.
const srvScheme = "mongodb+srv"

// authenticationCodes are the server authentication and authorization error codes.
var authenticationCodes = []int{
	13, // Unauthorized
	18, // AuthenticationFailed
}

// IsAuthenticationError is true for authentication or authorization errors.
func IsAuthenticationError(err error) bool {
	var reported mongo.ServerError
	if !errors.As(err, &reported) {
		return false
	}
	return slices.ContainsFunc(authenticationCodes, reported.HasErrorCode)
}

// BuildAuthenticationMessage reports a missing profile user or the connection error.
func BuildAuthenticationMessage(profile cfg.Profile, err error) string {
	if profile.User == "" {
		return fmt.Sprintf("cannot connect to %s: authentication requires a user; the "+
			"profile user is missing", cfg.DescribeProfileTarget(profile))
	}
	return db.BuildConnectMessage(profile, err)
}

// lastServerError matches a server error within the driver topology report.
var lastServerError = regexp.MustCompile(`Last error: ([^}]+?)\s*}`)

// DescribeConnectFailure returns the connection error without the driver topology report.
func DescribeConnectFailure(profile cfg.Profile, err error) string {
	found := lastServerError.FindStringSubmatch(err.Error())
	if found == nil {
		return db.BuildConnectMessage(profile, err)
	}
	return fmt.Sprintf("cannot connect to %s: %s",
		cfg.DescribeProfileTarget(profile), strings.TrimSpace(found[1]))
}

// ReadServerVersion reads the version out of the reply of buildInfo.
func ReadServerVersion(reply bson.D) string {
	for _, field := range reply {
		if field.Key == "version" {
			if written, isText := field.Value.(string); isText {
				return written
			}
		}
	}
	return "unknown"
}

func (adapter *mongoAdapter) Connect(
	ctx context.Context, profile cfg.Profile, password string,
) (db.Session, error) {
	clientOptions, optionsErr := BuildClientOptions(profile, password)
	if optionsErr != nil {
		return nil, optionsErr
	}
	client, err := mongo.Connect(clientOptions)
	if err != nil {
		return nil, db.WrapDatabaseMessage(DescribeConnectFailure(profile, err), err)
	}
	if pingErr := client.Ping(ctx, readpref.Primary()); pingErr != nil {
		_ = client.Disconnect(context.Background())
		return nil, db.WrapDatabaseMessage(DescribeConnectFailure(profile, pingErr), pingErr)
	}

	// A server with authentication turned on returns a ping without credentials and
	// refuses everything else, so the connection is checked with a command that has to
	// be authenticated. Without this a profile that gives the wrong credentials, or
	// none, opens and then fails on every read of it.
	version := "unknown"
	var reply bson.D
	buildErr := client.Database("admin").
		RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&reply)
	// Any other reason leaves the version unknown. A connection that opened is not
	// refused over a version.
	switch {
	case buildErr == nil:
		version = ReadServerVersion(reply)
	case IsAuthenticationError(buildErr):
		_ = client.Disconnect(context.Background())
		return nil, db.WrapDatabaseMessage(
			BuildAuthenticationMessage(profile, buildErr), buildErr)
	}

	// Whether a transaction can be held is a fact of the deployment, not of the engine,
	// so it is read from the server rather than assumed.
	var hello bson.D
	_ = client.Database("admin").
		RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello)

	runs, sessionErr := client.StartSession()
	if sessionErr != nil {
		_ = client.Disconnect(context.Background())
		return nil, db.WrapDatabaseError(sessionErr)
	}

	runsID, runsIDErr := runs.ID().LookupErr("id")
	database := strings.TrimSpace(profile.Database)
	if database == "" {
		database = defaultDatabase
	}
	return &mongoSession{
		SessionFacts: db.SessionFacts{
			Descriptor: db.SessionDescriptor{
				Profile: profile, ServerVersion: version, DefaultSchema: database,
			},
			Support: adapter.support,
		},
		client:            client,
		holdsTransactions: deploymentHoldsTransactions(hello),
		transaction:       newTransactionHolder(),
		runs:              runs,
		runsID:            runsID,
		hasRunsID:         runsIDErr == nil,
	}, nil
}

// The compiler reports a part of the port this session has not answered for.
var _ db.Session = (*mongoSession)(nil)
