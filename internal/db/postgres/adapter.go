package postgres

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// postgresSession is one session on a PostgreSQL-protocol server, built from its engine
// entry and its flavour.
type postgresSession struct {
	db.SessionFacts

	flavour    Flavour
	connection *pgx.Conn
	// True where the server has the extension that counts statements, read once at connect.
	holdsStatementStats bool
	// True where the process id of the protocol equals pg_backend_pid(). A pooler in between
	// sends its own id.
	trustsProtocolPID bool
	backendPID        atomic.Int64
	password          string
	transaction       db.TransactionMark
	side              *db.SideConnection[*pgx.Conn]

	// Server type names by OID, including custom enums, domains, and composites.
	typeNames map[uint32]string
	// The names format_type writes, by OID.
	typeWritten map[uint32]string

	// Each connection requires serialized driver calls.
	mainQueue *db.CallQueue
	sideQueue *db.CallQueue
	// The end of the last call on the user connection.
	usedAt time.Time
}

// ReadBackendID returns the process id of the user connection.
func (session *postgresSession) ReadBackendID() (int64, bool) {
	held := session.backendPID.Load()
	return held, held > 0
}

// CheckIdleConnection pings a user connection that was idle for the keepalive period. A
// connection the server closed opens again at once where no transaction was open. A busy
// connection is not checked.
func (session *postgresSession) CheckIdleConnection(ctx context.Context) error {
	giveBack, free := session.mainQueue.TryTake()
	if !free {
		return nil
	}
	defer giveBack()

	keepalive := session.Descriptor.Profile.Keepalive
	if keepalive <= 0 || time.Since(session.usedAt) < keepalive ||
		session.transaction.ReadState() == db.TransactionFailed {
		return nil
	}
	if !session.connection.IsClosed() {
		err := session.connection.Ping(ctx)
		if err == nil || ctx.Err() != nil {
			return err
		}
		_ = session.connection.Close(ctx)
	}
	if session.transaction.ReadState() != db.TransactionNone {
		return db.NewDatabaseError("the connection closed and the transaction was lost")
	}
	return session.reopenClosedConnection(ctx)
}

// markConnectionUsed records the end of a call on the user connection.
func (session *postgresSession) markConnectionUsed() {
	session.usedAt = time.Now()
}

// Capabilities returns engine support plus statement statistics availability from the connected server.
func (session *postgresSession) Capabilities() core.Capabilities {
	held := session.Support.Capabilities
	held.ReportsStatementStats = session.holdsStatementStats
	return held
}

func (session *postgresSession) ReadTransactionState() db.TransactionState {
	return session.transaction.ReadState()
}

// markTransactionFailed records that PostgreSQL refuses every later statement of the
// transaction until it rolls back.
func (session *postgresSession) markTransactionFailed() {
	session.transaction.MarkFailed()
}

// reopenClosedConnection opens the user connection again after the server closed it. A
// cancelled statement can close it. A transaction is lost with the connection, so one that
// was open is reported instead.
func (session *postgresSession) reopenClosedConnection(ctx context.Context) error {
	if !session.connection.IsClosed() {
		return nil
	}
	profile := session.Descriptor.Profile
	opened, err := openPostgresConnection(ctx, profile, session.password)
	if err != nil {
		return db.WrapDatabaseMessage(db.BuildConnectMessage(profile, err), err)
	}
	if profile.AccessMode == cfg.AccessReadOnly {
		if _, readOnlyErr := opened.Exec(ctx, session.flavour.ReadOnlyStatement); readOnlyErr != nil {
			_ = opened.Close(ctx)
			return db.WrapDatabaseError(readOnlyErr)
		}
	}
	keepJSONFieldOrder(opened)
	decodeUUIDAsText(opened)

	session.connection = opened
	session.backendPID.Store(session.readNewBackendPID(ctx, opened))
	lost := session.transaction.ReadState() != db.TransactionNone
	session.transaction.WriteState(db.TransactionNone)
	if lost {
		return db.NewDatabaseError("the connection closed and the transaction was lost")
	}
	return nil
}

// readNewBackendPID returns the process id of a connection opened again. It reads the id of
// the protocol where that id is the server process id.
func (session *postgresSession) readNewBackendPID(ctx context.Context, connection *pgx.Conn) int64 {
	if session.trustsProtocolPID {
		return int64(connection.PgConn().PID())
	}
	return readBackendPID(ctx, connection)
}

// readBackendPID returns the process id of the connection, or zero.
func readBackendPID(ctx context.Context, connection *pgx.Conn) int64 {
	rows, err := connection.Query(ctx, "select pg_backend_pid() as pid")
	if err != nil {
		return 0
	}
	defer rows.Close()
	if !rows.Next() {
		return 0
	}
	values, valueErr := rows.Values()
	if valueErr != nil || len(values) == 0 {
		return 0
	}
	return db.ReadNonNegativeCount(values[0])
}

// resolveCatalogConnection uses the user connection during transactions and the side connection otherwise.
func (session *postgresSession) resolveCatalogConnection() (*pgx.Conn, error) {
	if session.transaction.ReadState() != db.TransactionNone {
		return session.connection, nil
	}
	return session.side.Read()
}

// holdCatalog reserves the catalog connection and returns a release callback.
func (session *postgresSession) holdCatalog(
	ctx context.Context,
) (*pgx.Conn, func(), error) {
	if session.transaction.ReadState() != db.TransactionNone {
		giveBack, err := session.mainQueue.Take(ctx)
		if err != nil {
			return nil, nil, err
		}
		if session.transaction.ReadState() == db.TransactionNone {
			giveBack()
			return session.holdSide(ctx)
		}
		return session.connection, giveBack, nil
	}
	return session.holdSide(ctx)
}

// holdSide reserves the side connection and returns a release callback.
func (session *postgresSession) holdSide(ctx context.Context) (*pgx.Conn, func(), error) {
	giveBack, waitErr := session.sideQueue.Take(ctx)
	if waitErr != nil {
		return nil, nil, waitErr
	}
	connection, err := session.side.Read()
	if err != nil {
		giveBack()
		return nil, nil, err
	}
	return connection, giveBack, nil
}

// readServerRows returns a read of the server state, on the side connection outside the user
// transaction.
func (session *postgresSession) readServerRows(
	ctx context.Context, sql string, params ...any,
) ([]map[string]any, error) {
	connection, giveBack, err := session.holdSide(ctx)
	if err != nil {
		return nil, err
	}
	defer giveBack()
	return readNamedRows(ctx, connection, sql, params...)
}

// Ping checks the backend ID for connection replacement during transactions. Busy user connections skip the check.
func (session *postgresSession) Ping(ctx context.Context) error {
	if session.transaction.ReadState() != db.TransactionOpen {
		giveBack, free := session.sideQueue.TryTake()
		if !free {
			return nil
		}
		defer giveBack()

		connection, err := session.resolveCatalogConnection()
		if err != nil {
			return err
		}

		_, execErr := connection.Exec(ctx, "select 1")
		if execErr != nil && connection.IsClosed() {
			reopened, err := session.side.Read()
			if err != nil {
				return err
			}
			_, execErr = reopened.Exec(ctx, "select 1")
		}
		return execErr
	}

	giveBack, free := session.mainQueue.TryTake()
	if !free {
		return nil
	}
	defer giveBack()

	rows, err := session.connection.Query(ctx, "select pg_backend_pid() as pid")
	if err != nil {
		return err
	}
	answered := int64(0)
	if rows.Next() {
		values, valueErr := rows.Values()
		if valueErr == nil && len(values) > 0 {
			answered = db.ReadNonNegativeCount(values[0])
		}
	}
	rows.Close()
	// An unavailable original ID prevents the replacement check.
	if held := session.backendPID.Load(); held <= 0 || answered == held {
		return nil
	}

	session.transaction.WriteState(db.TransactionNone)
	return db.NewDatabaseError(
		"the connection was replaced; the previous transaction is no longer available")
}

// closeWait is the time limit for waiting to close the connection.
const closeWait = 5 * time.Second

// pgx refuses a second caller on a connection that is still answering.
func (session *postgresSession) Close() error {
	ctx, stop := context.WithTimeout(context.Background(), closeWait)
	defer stop()
	if side, opened := session.side.Find(); opened {
		if giveBack, waitErr := session.sideQueue.Take(ctx); waitErr == nil {
			_ = side.Close(ctx)
			giveBack()
		} else {
			_ = side.PgConn().Conn().Close()
		}
	}
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		// pgx.Conn.Close is not safe beside a running call; a socket close is.
		_ = session.connection.PgConn().Conn().Close()
		return waitErr
	}
	defer giveBack()
	return session.connection.Close(ctx)
}

// postgresAdapter opens a connection on a PostgreSQL-protocol server.
type postgresAdapter struct {
	support db.EngineSupport
	flavour Flavour
}

// NewAdapter returns the adapter of one PostgreSQL-protocol engine.
func NewAdapter(support db.EngineSupport, flavour Flavour) db.Adapter {
	return &postgresAdapter{support: support, flavour: flavour}
}

func (adapter *postgresAdapter) Connect(
	ctx context.Context, profile cfg.Profile, password string,
) (db.Session, error) {
	connection, err := openPostgresConnection(ctx, profile, password)
	if err != nil {
		return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, err), err)
	}

	fail := func(reason error) (db.Session, error) {
		_ = connection.Close(ctx)
		return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, reason), reason)
	}

	serverVersion := "unknown"
	rows, versionErr := connection.Query(ctx, "show server_version")
	if versionErr != nil {
		return fail(versionErr)
	}
	if rows.Next() {
		values, valueErr := rows.Values()
		if valueErr == nil && len(values) > 0 {
			serverVersion = db.ReadAnyText(values[0])
		}
	}
	rows.Close()

	if profile.AccessMode == cfg.AccessReadOnly {
		if _, readOnlyErr := connection.Exec(
			ctx, adapter.flavour.ReadOnlyStatement); readOnlyErr != nil {
			return fail(readOnlyErr)
		}
	}

	keepJSONFieldOrder(connection)
	decodeUUIDAsText(connection)

	typeNames, typeWritten, typeErr := readTypeNames(ctx, connection)
	if typeErr != nil {
		return fail(typeErr)
	}

	backendPID := int64(0)
	defaultSchema := "public"
	holdsStatementStats := false
	identity, identityErr := connection.Query(ctx, buildIdentityStatement(adapter.flavour))
	if identityErr != nil {
		return fail(identityErr)
	}
	if identity.Next() {
		values, valueErr := identity.Values()
		if valueErr == nil && len(values) > 1 {
			backendPID = db.ReadNonNegativeCount(values[0])
			if written := db.ReadAnyText(values[1]); written != "" {
				defaultSchema = written
			}
		}
		if valueErr == nil && len(values) > 2 {
			holdsStatementStats = readFlag(values[2])
		}
	}
	identity.Close()

	session := &postgresSession{
		SessionFacts: db.SessionFacts{
			Descriptor: db.SessionDescriptor{
				Profile: profile, ServerVersion: serverVersion, DefaultSchema: defaultSchema,
			},
			Support: adapter.support,
		},
		flavour: adapter.flavour, connection: connection,
		holdsStatementStats: holdsStatementStats,
		password:            password, typeNames: typeNames,
		typeWritten: typeWritten,
		side: db.NewSideConnection(func() (*pgx.Conn, error) {
			return openPostgresConnection(context.Background(), profile, password)
		}, (*pgx.Conn).IsClosed),
		mainQueue: db.NewCallQueue(), sideQueue: db.NewCallQueue(),
		usedAt: time.Now(),
	}
	session.backendPID.Store(backendPID)
	session.trustsProtocolPID = backendPID > 0 && int64(connection.PgConn().PID()) == backendPID
	return session, nil
}

// OpenSibling opens one more session to the same server. The new connection runs the
// read-only statement where the profile asks for it, and reads pg_backend_pid() where the
// protocol id is not the server process id, in one round trip at most. The server version,
// the default schema, the type names and the statement counter check come from this
// session.
func (session *postgresSession) OpenSibling(ctx context.Context, password string) (db.Session, error) {
	profile := session.Descriptor.Profile
	connection, err := openPostgresConnection(ctx, profile, password)
	if err != nil {
		return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, err), err)
	}
	setup := []string{}
	if profile.AccessMode == cfg.AccessReadOnly {
		setup = append(setup, session.flavour.ReadOnlyStatement)
	}
	if !session.trustsProtocolPID {
		setup = append(setup, "select pg_backend_pid()")
	}
	backendPID := int64(connection.PgConn().PID())
	if len(setup) > 0 {
		results, setupErr := connection.PgConn().Exec(ctx, strings.Join(setup, "; ")).ReadAll()
		if setupErr != nil {
			_ = connection.Close(ctx)
			return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, setupErr), setupErr)
		}
		if !session.trustsProtocolPID {
			backendPID = readSetupBackendPID(results)
		}
	}
	keepJSONFieldOrder(connection)
	decodeUUIDAsText(connection)

	sibling := &postgresSession{
		SessionFacts: session.SessionFacts,
		flavour:      session.flavour, connection: connection,
		holdsStatementStats: session.holdsStatementStats,
		trustsProtocolPID:   session.trustsProtocolPID,
		password:            password, typeNames: session.typeNames,
		typeWritten: session.typeWritten,
		side: db.NewSideConnection(func() (*pgx.Conn, error) {
			return openPostgresConnection(context.Background(), profile, password)
		}, (*pgx.Conn).IsClosed),
		mainQueue: db.NewCallQueue(), sideQueue: db.NewCallQueue(),
		usedAt: time.Now(),
	}
	sibling.backendPID.Store(backendPID)
	return sibling, nil
}

// readSetupBackendPID returns the process id the last statement of the setup read, or zero.
func readSetupBackendPID(results []*pgconn.Result) int64 {
	if len(results) == 0 {
		return 0
	}
	rows := results[len(results)-1].Rows
	if len(rows) == 0 || len(rows[0]) == 0 {
		return 0
	}
	held, err := strconv.ParseInt(string(rows[0][0]), 10, 64)
	if err != nil || held < 0 {
		return 0
	}
	return held
}

// Compile-time Session interface check.
var _ db.Session = (*postgresSession)(nil)

// buildIdentityStatement returns the statement that reads the identity of the connection.
func buildIdentityStatement(flavour Flavour) string {
	written := "select pg_backend_pid() as pid, current_schema() as schema"
	if flavour.CountsStatementsExpression != "" {
		written += ", " + flavour.CountsStatementsExpression + " as counts_statements"
	}
	return written
}
