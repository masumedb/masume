package task

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/query/statement"
)

// ActivityRead returns what the server is doing: its sessions, the sessions waiting for a
// lock, the load it is under and its slowest statements. The four arrive together.
type ActivityRead struct {
	Sessions []db.Activity
	Locks    []db.LockWait
	Load     db.ServerLoad
	Slow     []db.StatementStat
	// Whether the server answered for the locks, the load and the slowest statements.
	HasLocks bool
	HasLoad  bool
	HasSlow  bool
	// Problem is set only where the session list itself failed.
	Problem string
}

// HistoryWritten reports a write of the history file that did not work. Nothing waits for
// such a write, so this report is the only sign the user gets that it was lost.
type HistoryWritten struct {
	ConnectionID int
	Problem      string
}

// WriteHistory runs one write of the history file away from the loop. A key press must not
// wait for the file, which the agent server can hold at the same moment, and what the write
// stores is on screen already.
func WriteHistory(connectionID int, what string, write func() error) (HistoryWritten, bool) {
	if err := write(); err != nil {
		return HistoryWritten{
			ConnectionID: connectionID, Problem: what + ": " + db.DescribeError(err),
		}, true
	}
	return HistoryWritten{}, false
}

// dashboardReadTimeout is the total timeout for one dashboard refresh.
const dashboardReadTimeout = 6 * time.Second

// ReadActivity reads what the server is doing, with at most slowRows of its slowest
// statements.
func ReadActivity(session db.ServerAdmin, slowRows int) ActivityRead {
	ctx, stop := context.WithTimeout(context.Background(), dashboardReadTimeout)
	defer stop()

	sessions, err := session.ListActivity(ctx)
	if err != nil {
		return ActivityRead{Problem: db.DescribeError(err)}
	}
	answered := ActivityRead{Sessions: sessions}
	if locks, lockErr := session.ListLockWaits(ctx); lockErr == nil {
		answered.Locks, answered.HasLocks = locks, true
	}
	if load, loadErr := session.ReadServerLoad(ctx); loadErr == nil {
		answered.Load, answered.HasLoad = load, true
	}
	if slow, slowErr := session.ListSlowStatements(ctx, slowRows); slowErr == nil {
		answered.Slow, answered.HasSlow = slow, true
	}
	return answered
}

// StatementChecker is a session that checks a statement without running it.
type StatementChecker interface {
	db.SessionInfo
	db.QueryRunner
}

// CheckStatements asks the server about each statement of the buffer in turn, and returns
// the faults it named.
func CheckStatements(session StatementChecker, sql string) []editor.Diagnostic {
	ctx, stop := context.WithTimeout(context.Background(), checkTimeout)
	defer stop()

	var found []editor.Diagnostic
	language := session.Language()
	ranges := language.SplitStatementRanges(sql)
	if len(ranges) > checkedStatements {
		ranges = ranges[:checkedStatements]
	}
	for _, held := range ranges {
		// No server reads a `:name` mark, so a statement with one is checked once
		// the marks have values. A statement that changes the catalog is checked
		// against the state it already changed, so it is left alone.
		if len(statement.FindQueryParameters(held.Text)) > 0 ||
			language.ChangesCatalog(held.Text) {
			continue
		}
		problem, faulty := session.CheckStatement(ctx, held.Text)
		if !faulty {
			continue
		}
		start := held.Start
		if problem.HasOffset {
			start = held.Start + problem.Offset
		}
		if start > held.End {
			start = held.End
		}
		found = append(found, editor.Diagnostic{
			Message: problem.Message, Start: start, End: held.End,
		})
	}
	return found
}

// ResolveHealthBackoff returns how long to wait before the next check. It doubles after
// each failure, up to a limit.
func ResolveHealthBackoff(failures int, interval time.Duration) time.Duration {
	base := interval
	if base <= 0 {
		base = time.Second
	}
	waited := base
	for at := 1; at < failures; at++ {
		waited *= 2
		if waited >= maxHealthBackoff {
			return maxHealthBackoff
		}
	}
	return waited
}

// PingSession asks the server anything, and returns the problem of a server that did not
// answer.
func PingSession(session db.SessionLifecycle) string {
	ctx, stop := context.WithTimeout(context.Background(), PingTimeout)
	defer stop()

	return db.DescribeError(session.Ping(ctx))
}

// The limits of the check of the statements in the editor.
const (
	checkedStatements = 8
	checkTimeout      = 10 * time.Second
)

// The check that the server still responds. A tunnel can stop without warning, so the
// connection is asked on an interval and the wait doubles after each failure.
const (
	PingTimeout      = 10 * time.Second
	maxHealthBackoff = 60 * time.Second
)

// CloseConnection ends a connection and the sessions of its tabs.
func CloseConnection(session io.Closer, preConnect *cfg.PreConnectHandle, tabSessions ...io.Closer) {
	for _, held := range tabSessions {
		_ = held.Close()
	}
	_ = session.Close()
	preConnect.Stop()
}

// CheckIdleConnections checks each user connection that was idle for the keepalive period.
func CheckIdleConnections(checkers []db.IdleChecker) {
	for _, checker := range checkers {
		ctx, stop := context.WithTimeout(context.Background(), ConnectTimeout)
		_ = checker.CheckIdleConnection(ctx)
		stop()
	}
}

// Reconnect opens a connection in place of the one that stopped answering.
func Reconnect(reconnectable *db.ReconnectingSession) db.ReconnectOutcome {
	ctx, stop := context.WithTimeout(context.Background(), ConnectTimeout)
	defer stop()

	return reconnectable.Reconnect(ctx)
}

// KeepCatalog writes the last catalog read of a profile.
func KeepCatalog(
	log *hist.Store, profileName string, schemas []string,
	tables []db.TableRef, objects []db.SchemaObject, roles []db.DbRole,
) error {
	snapshot := hist.CatalogSnapshot{}
	snapshot.Schemas, _ = json.Marshal(schemas)
	snapshot.Tables, _ = json.Marshal(tables)
	snapshot.Objects, _ = json.Marshal(objects)
	snapshot.Roles, _ = json.Marshal(roles)
	return log.SaveCatalog(profileName, snapshot)
}
