package db

import (
	"context"
	"sync"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/language"
)

// Reconnection replaces the session without rebuilding tabs. Statements are never retried; a failed statement can still reach the server.

// ReconnectOutcome is the result of one attempt at reconnecting.
type ReconnectOutcome struct {
	Reconnected bool
	// True if the previous session reported an active or failed transaction.
	TransactionLost bool
	Problem         string
}

// heldSession is a session with an active call count. Retired sessions close after their final call.
type heldSession struct {
	session Session
	calls   int
	retired bool
}

// ReconnectingSession wraps one session and can open another in its place.
type ReconnectingSession struct {
	adapter  Adapter
	password string

	// The mutex protects session replacement and active call counts.
	guard sync.Mutex
	inner *heldSession
	// True while a reconnect runs, so two failures start only one.
	reconnecting bool
	closed       bool
}

// MakeReconnectable wraps sessions with keepalive enabled. Other sessions remain unchanged.
func MakeReconnectable(inner Session, adapter Adapter, password string) Session {
	if inner.Describe().Profile.Keepalive <= 0 {
		return inner
	}
	return &ReconnectingSession{
		adapter: adapter, password: password, inner: &heldSession{session: inner},
	}
}

// FindReconnectable searches the session and its wrappers for a ReconnectingSession.
func FindReconnectable(session Session) (*ReconnectingSession, bool) {
	for session != nil {
		if held, is := session.(*ReconnectingSession); is {
			return held, true
		}
		wrapper, wraps := session.(interface{ unwrapSession() Session })
		if !wraps {
			return nil, false
		}
		session = wrapper.unwrapSession()
	}
	return nil, false
}

// BackendReporter returns the server id of the user connection of a session.
type BackendReporter interface {
	ReadBackendID() (int64, bool)
}

// FindBackendID searches the session and its wrappers for the server id of the user
// connection.
func FindBackendID(session Session) (int64, bool) {
	for session != nil {
		if reporter, reports := session.(BackendReporter); reports {
			return reporter.ReadBackendID()
		}
		wrapper, wraps := session.(interface{ unwrapSession() Session })
		if !wraps {
			return 0, false
		}
		session = wrapper.unwrapSession()
	}
	return 0, false
}

// ReadBackendID returns the server id of the user connection of the current session.
func (session *ReconnectingSession) ReadBackendID() (int64, bool) {
	held, done := session.hold()
	defer done()
	return FindBackendID(held)
}

// SiblingOpener opens one more session to the same server. The new session runs only the
// setup of its own connection, and takes the facts the first session read at connect.
type SiblingOpener interface {
	OpenSibling(ctx context.Context, password string) (Session, error)
}

// FindSiblingOpener searches the session and its wrappers for a SiblingOpener. A reconnecting
// session opens a sibling only where the session it holds does.
func FindSiblingOpener(session Session) (SiblingOpener, bool) {
	for session != nil {
		if reconnecting, is := session.(*ReconnectingSession); is {
			held, done := reconnecting.hold()
			_, opens := FindSiblingOpener(held)
			done()
			if !opens {
				return nil, false
			}
			return reconnecting, true
		}
		if opener, opens := session.(SiblingOpener); opens {
			return opener, true
		}
		wrapper, wraps := session.(interface{ unwrapSession() Session })
		if !wraps {
			return nil, false
		}
		session = wrapper.unwrapSession()
	}
	return nil, false
}

// OpenSibling opens one more session to the server of the current session.
func (session *ReconnectingSession) OpenSibling(ctx context.Context, password string) (Session, error) {
	held, done := session.hold()
	defer done()
	opener, opens := FindSiblingOpener(held)
	if !opens {
		return nil, NewDatabaseError("this session cannot open another session")
	}
	return opener.OpenSibling(ctx, password)
}

// IdleChecker checks the user connection of a session that was idle for the keepalive period.
type IdleChecker interface {
	CheckIdleConnection(ctx context.Context) error
}

// FindIdleChecker searches the session and its wrappers for an IdleChecker. A reconnecting
// session implements IdleChecker only where its current session does.
func FindIdleChecker(session Session) (IdleChecker, bool) {
	for session != nil {
		if reconnecting, reopens := session.(*ReconnectingSession); reopens {
			held, done := reconnecting.hold()
			_, checks := FindIdleChecker(held)
			done()
			if !checks {
				return nil, false
			}
			return reconnecting, true
		}
		if checker, checks := session.(IdleChecker); checks {
			return checker, true
		}
		wrapper, wraps := session.(interface{ unwrapSession() Session })
		if !wraps {
			return nil, false
		}
		session = wrapper.unwrapSession()
	}
	return nil, false
}

// CheckIdleConnection checks the user connection of the current session.
func (session *ReconnectingSession) CheckIdleConnection(ctx context.Context) error {
	held, done := session.hold()
	defer done()
	if checker, checks := FindIdleChecker(held); checks {
		return checker.CheckIdleConnection(ctx)
	}
	return nil
}

// hold returns the current session and a release callback. The active call prevents retirement from closing the session.
func (session *ReconnectingSession) hold() (Session, func()) {
	session.guard.Lock()
	defer session.guard.Unlock()
	held := session.inner
	held.calls++
	return held.session, func() { session.leave(held) }
}

// leave gives back one call, and closes a retired session once its last call is out.
func (session *ReconnectingSession) leave(held *heldSession) {
	session.guard.Lock()
	held.calls--
	closing := held.retired && held.calls == 0
	session.guard.Unlock()

	if closing {
		_ = held.session.Close()
	}
}

// Reconnect opens a replacement connection. After success, the old session closes when its final active call returns.
func (session *ReconnectingSession) Reconnect(ctx context.Context) ReconnectOutcome {
	session.guard.Lock()
	if session.closed {
		session.guard.Unlock()
		return ReconnectOutcome{Problem: "the connection is closed"}
	}
	if session.reconnecting {
		session.guard.Unlock()
		return ReconnectOutcome{Problem: "already reconnecting"}
	}
	session.reconnecting = true
	old := session.inner
	lost := old.session.ReadTransactionState() != TransactionNone
	profile := old.session.Describe().Profile
	session.guard.Unlock()

	password, resolveErr := ResolveFreshPassword(profile, session.password)
	fresh, err := session.adapter.Connect(ctx, profile, password)

	session.guard.Lock()
	session.reconnecting = false
	if err != nil {
		session.guard.Unlock()
		problem := DescribeError(err)
		if resolveErr != nil {
			problem += "; the password source failed: " + DescribeError(resolveErr)
		}
		return ReconnectOutcome{TransactionLost: lost, Problem: problem}
	}
	if session.closed {
		session.guard.Unlock()
		_ = fresh.Close()
		return ReconnectOutcome{TransactionLost: lost, Problem: "the connection is closed"}
	}
	session.inner = &heldSession{session: fresh}
	old.retired = true
	closing := old.calls == 0
	session.guard.Unlock()

	if closing {
		_ = old.session.Close()
	}
	return ReconnectOutcome{Reconnected: true, TransactionLost: lost}
}

// ResolveFreshPassword reads the password again from a source that needs no user, such as a
// command that prints a short-lived token. A password the user typed is reused, and so is
// the held password where the source fails or returns nothing.
func ResolveFreshPassword(profile cfg.Profile, held string) (string, error) {
	if profile.Auth == cfg.AuthPrompt {
		return held, nil
	}
	password, err := cfg.ResolveProfilePassword(profile)
	if err != nil || password == "" {
		return held, err
	}
	return password, nil
}

func (session *ReconnectingSession) Describe() SessionDescriptor {
	held, done := session.hold()
	defer done()
	return held.Describe()
}

func (session *ReconnectingSession) Dialect() *query.Dialect {
	held, done := session.hold()
	defer done()
	return held.Dialect()
}

func (session *ReconnectingSession) Language() language.Language {
	held, done := session.hold()
	defer done()
	return held.Language()
}

func (session *ReconnectingSession) Capabilities() core.Capabilities {
	held, done := session.hold()
	defer done()
	return held.Capabilities()
}

func (session *ReconnectingSession) Composer() Composer {
	held, done := session.hold()
	defer done()
	return held.Composer()
}

func (session *ReconnectingSession) ListSchemas(ctx context.Context) ([]string, error) {
	held, done := session.hold()
	defer done()
	return held.ListSchemas(ctx)
}

func (session *ReconnectingSession) ListTables(ctx context.Context) ([]TableRef, error) {
	held, done := session.hold()
	defer done()
	return held.ListTables(ctx)
}

func (session *ReconnectingSession) ListRoles(ctx context.Context) ([]DbRole, error) {
	held, done := session.hold()
	defer done()
	return held.ListRoles(ctx)
}

func (session *ReconnectingSession) ListSchemaObjects(
	ctx context.Context,
) ([]SchemaObject, error) {
	held, done := session.hold()
	defer done()
	return held.ListSchemaObjects(ctx)
}

func (session *ReconnectingSession) ListSequenceValues(
	ctx context.Context, sequences, tables []query.QualifiedName,
) ([]SequenceValue, error) {
	held, done := session.hold()
	defer done()
	return held.ListSequenceValues(ctx, sequences, tables)
}

func (session *ReconnectingSession) ListRelationships(
	ctx context.Context,
) ([]Relationship, error) {
	held, done := session.hold()
	defer done()
	return held.ListRelationships(ctx)
}

func (session *ReconnectingSession) ListTableTriggers(
	ctx context.Context, table TableRef,
) ([]SchemaObject, error) {
	held, done := session.hold()
	defer done()
	if scoped, ok := held.(TableCascadeReader); ok {
		return scoped.ListTableTriggers(ctx, table)
	}
	return held.ListSchemaObjects(ctx)
}

func (session *ReconnectingSession) ListTableReferrers(
	ctx context.Context, table TableRef,
) ([]Relationship, error) {
	held, done := session.hold()
	defer done()
	if scoped, ok := held.(TableCascadeReader); ok {
		return scoped.ListTableReferrers(ctx, table)
	}
	return held.ListRelationships(ctx)
}

func (session *ReconnectingSession) DescribeTable(
	ctx context.Context, table TableRef,
) (TableDetail, error) {
	held, done := session.hold()
	defer done()
	return held.DescribeTable(ctx, table)
}

func (session *ReconnectingSession) ListIndexes(
	ctx context.Context, table TableRef,
) ([]IndexDetail, error) {
	held, done := session.hold()
	defer done()
	return held.ListIndexes(ctx, table)
}

func (session *ReconnectingSession) ListConstraints(
	ctx context.Context, table TableRef,
) ([]ConstraintDetail, error) {
	held, done := session.hold()
	defer done()
	return held.ListConstraints(ctx, table)
}

func (session *ReconnectingSession) BuildTableDDL(
	ctx context.Context, table TableRef,
) ([]string, error) {
	held, done := session.hold()
	defer done()
	return held.BuildTableDDL(ctx, table)
}

func (session *ReconnectingSession) BuildObjectDDL(
	ctx context.Context, object SchemaObject,
) ([]string, error) {
	held, done := session.hold()
	defer done()
	return held.BuildObjectDDL(ctx, object)
}

func (session *ReconnectingSession) RunQuery(
	ctx context.Context, sql string, rowLimit int, params []any,
) (QueryResult, error) {
	held, done := session.hold()
	defer done()
	return held.RunQuery(ctx, sql, rowLimit, params)
}

func (session *ReconnectingSession) ReadPage(
	ctx context.Context, read ComposedRead, window ReadWindow,
) (QueryResult, error) {
	held, done := session.hold()
	defer done()
	return held.ReadPage(ctx, read, window)
}

func (session *ReconnectingSession) CountRead(
	ctx context.Context, read ComposedRead,
) (int64, bool, error) {
	held, done := session.hold()
	defer done()
	return held.CountRead(ctx, read)
}

func (session *ReconnectingSession) CheckStatement(
	ctx context.Context, sql string,
) (StatementProblem, bool) {
	held, done := session.hold()
	defer done()
	return held.CheckStatement(ctx, sql)
}

func (session *ReconnectingSession) StreamQuery(
	ctx context.Context, sql string, params []any, batchSize int,
	onBatch func(rows [][]any, columns []ResultColumn) error,
) (int64, error) {
	held, done := session.hold()
	defer done()
	return held.StreamQuery(ctx, sql, params, batchSize, onBatch)
}

func (session *ReconnectingSession) ExplainQuery(
	ctx context.Context, sql string, analyze bool,
) (QueryPlan, error) {
	held, done := session.hold()
	defer done()
	return held.ExplainQuery(ctx, sql, analyze)
}

func (session *ReconnectingSession) ReadTransactionState() TransactionState {
	held, done := session.hold()
	defer done()
	return held.ReadTransactionState()
}

func (session *ReconnectingSession) BeginTransaction(ctx context.Context) error {
	held, done := session.hold()
	defer done()
	return held.BeginTransaction(ctx)
}

func (session *ReconnectingSession) CommitTransaction(ctx context.Context) error {
	held, done := session.hold()
	defer done()
	return held.CommitTransaction(ctx)
}

func (session *ReconnectingSession) RollbackTransaction(ctx context.Context) error {
	held, done := session.hold()
	defer done()
	return held.RollbackTransaction(ctx)
}

func (session *ReconnectingSession) ApplyChanges(
	ctx context.Context, changes []Change,
) error {
	held, done := session.hold()
	defer done()
	return held.ApplyChanges(ctx, changes)
}

func (session *ReconnectingSession) ListActivity(ctx context.Context) ([]Activity, error) {
	held, done := session.hold()
	defer done()
	return held.ListActivity(ctx)
}

func (session *ReconnectingSession) CancelBackend(
	ctx context.Context, pid int64, terminate bool,
) (bool, error) {
	held, done := session.hold()
	defer done()
	return held.CancelBackend(ctx, pid, terminate)
}

func (session *ReconnectingSession) CancelRunningQuery(ctx context.Context) (bool, error) {
	held, done := session.hold()
	defer done()
	return held.CancelRunningQuery(ctx)
}

func (session *ReconnectingSession) ListLockWaits(ctx context.Context) ([]LockWait, error) {
	held, done := session.hold()
	defer done()
	return held.ListLockWaits(ctx)
}

func (session *ReconnectingSession) ReadServerLoad(ctx context.Context) (ServerLoad, error) {
	held, done := session.hold()
	defer done()
	return held.ReadServerLoad(ctx)
}

func (session *ReconnectingSession) ListSlowStatements(
	ctx context.Context, limit int,
) ([]StatementStat, error) {
	held, done := session.hold()
	defer done()
	return held.ListSlowStatements(ctx, limit)
}

func (session *ReconnectingSession) Ping(ctx context.Context) error {
	held, done := session.hold()
	defer done()
	return held.Ping(ctx)
}

func (session *ReconnectingSession) Close() error {
	session.guard.Lock()
	if session.closed {
		session.guard.Unlock()
		return nil
	}
	session.closed = true
	old := session.inner
	old.retired = true
	closing := old.calls == 0
	session.guard.Unlock()
	if closing {
		return old.session.Close()
	}
	return nil
}
