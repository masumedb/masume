package task

import (
	"context"
	"errors"
	"time"

	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/query/syntax"
	"github.com/masumedb/masume/internal/writeplan"
)

// QueryRan returns one statement of a run.
type QueryRan struct {
	Read    db.ComposedRead
	Result  db.QueryResult
	Problem string
	// The undo of a planned write, read inside the transaction of that write.
	Undo writeplan.Undo
	// The error of the history write, or empty.
	HistoryProblem string
}

// PageRead returns the next page of rows.
type PageRead struct {
	Result  db.QueryResult
	Problem string
}

// Counted returns the count of the whole result.
type Counted struct {
	Total    int64
	HasTotal bool
	Problem  string
}

// PlanRead returns the plan of a statement.
type PlanRead struct {
	Plan    db.QueryPlan
	Problem string
}

// ChangesApplied returns an attempt at applying the staged work.
type ChangesApplied struct {
	ConnectionID int
	TabID        int
	Applied      int
	Problem      string
	// The undo of a planned apply, and the statements it undoes with their values written in.
	Undo writeplan.Undo
	SQL  string
}

func BeginManualTransaction(ctx context.Context, session db.Session, autocommit bool, sql string) error {
	if autocommit || !session.Capabilities().HasTransactions {
		return nil
	}
	tokens := syntax.ReadCodeTokens(sql, session.Dialect().Syntax)
	switch syntax.ReadOpeningWord(tokens) {
	case "begin", "start", "commit", "rollback", "end", "abort", "savepoint", "release":
		return nil
	case "set", "prepare":
		for _, token := range tokens {
			if token.Text == "transaction" && syntax.IsWordKind(token.Kind) {
				return nil
			}
		}
	}
	switch session.ReadTransactionState() {
	case db.TransactionNone:
		return session.BeginTransaction(ctx)
	case db.TransactionFailed:
		return errors.New("the transaction failed; roll it back before running another statement")
	}
	return nil
}

// unpagedRowLimit is the row limit of a statement that cannot be paged.
const unpagedRowLimit = 10000

// ResolveFirstReadLimit returns the row limit of the first read of a statement: one page, or
// unpagedRowLimit where no later page can be read.
func ResolveFirstReadLimit(read db.ComposedRead, pageSize int) int {
	if read.Pageable {
		return pageSize
	}
	return max(pageSize, unpagedRowLimit)
}

// DescribeRunError returns the error text of a statement the user ran.
func DescribeRunError(ctx context.Context, err error) string {
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return "statement cancelled"
	}
	return db.DescribeError(err)
}

// describeHistoryError returns the error text of a history write, or empty.
func describeHistoryError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ReadNextPage asks the server for the rows after the ones already drawn.
func ReadNextPage(
	ctx context.Context, session db.Session, read db.ComposedRead, window db.ReadWindow, autocommit bool,
) PageRead {
	if err := BeginManualTransaction(ctx, session, autocommit, read.Text); err != nil {
		return PageRead{Problem: DescribeRunError(ctx, err)}
	}
	result, err := session.ReadPage(ctx, read, window)
	if err != nil {
		applog.Warn("page read failed: %s", DescribeRunError(ctx, err))
		return PageRead{Problem: DescribeRunError(ctx, err)}
	}
	return PageRead{Result: result}
}

// CountRows counts the whole result, once.
func CountRows(ctx context.Context, session db.Session, read db.ComposedRead, autocommit bool) Counted {
	if err := BeginManualTransaction(ctx, session, autocommit, read.Text); err != nil {
		return Counted{Problem: DescribeRunError(ctx, err)}
	}
	total, counted, err := session.CountRead(ctx, read)
	if err != nil {
		applog.Warn("row count failed: %s", DescribeRunError(ctx, err))
		return Counted{Problem: DescribeRunError(ctx, err)}
	}
	return Counted{Total: total, HasTotal: counted}
}

// ReadPlan asks the server how it would run the statement.
func ReadPlan(
	ctx context.Context, session db.Session, statement string, analyze, autocommit bool,
) PlanRead {
	if err := BeginManualTransaction(ctx, session, autocommit, statement); err != nil {
		return PlanRead{Problem: DescribeRunError(ctx, err)}
	}
	plan, err := session.ExplainQuery(ctx, statement, analyze)
	if err != nil {
		return PlanRead{Problem: DescribeRunError(ctx, err)}
	}
	return PlanRead{Plan: plan}
}

// Statement is what one statement of a run needs.
type Statement struct {
	Ctx         context.Context
	Session     db.Session
	Read        db.ComposedRead
	RowLimit    int
	Undo        writeplan.UndoPlan
	Log         *hist.Store
	ProfileName string
	Autocommit  bool
}

// RunStatement runs one statement of a run, and records it in the history.
func RunStatement(deps Statement) QueryRan {
	session, read, rowLimit := deps.Session, deps.Read, deps.RowLimit
	log, profileName := deps.Log, deps.ProfileName
	ctx := deps.Ctx
	startedAt := time.Now()
	answered := QueryRan{Read: read}

	var result db.QueryResult
	var undo writeplan.Undo
	err := BeginManualTransaction(ctx, session, deps.Autocommit, read.Text)
	if err == nil {
		result, undo, err = writeplan.RunWithUndo(ctx, session, deps.Undo,
			func(running context.Context) (db.QueryResult, error) {
				return session.ReadPage(running, read, db.ReadWindow{
					Limit: ResolveFirstReadLimit(read, rowLimit),
				})
			})
	}
	answered.Undo = undo
	shown := read.Written
	if shown == "" {
		shown = read.Display
	}
	entry := hist.HistoryEntry{
		ProfileName: profileName, SQL: shown, RanAt: startedAt,
		Elapsed: time.Since(startedAt),
	}
	if err != nil {
		answered.Problem = DescribeRunError(ctx, err)
		entry.ErrorMessage = answered.Problem
		applog.RecordRun(profileName, entry.Elapsed, 0, false, answered.Problem)
		answered.HistoryProblem = describeHistoryError(log.Record(entry))
		return answered
	}
	answered.Result = result
	entry.Elapsed = result.Elapsed
	entry.RowCount, entry.HasRowCount = result.CountReportedRows(), true
	applog.RecordRun(profileName, entry.Elapsed, entry.RowCount, true, "")
	answered.HistoryProblem = describeHistoryError(log.Record(entry))
	return answered
}

// ApplyChanges sends the staged changes to the session of the tab.
func ApplyChanges(
	ctx context.Context, connectionID, tabID int, session db.Session, autocommit bool,
	changes []db.Change, undo []writeplan.UndoPlan, shown string,
) ChangesApplied {
	var kept writeplan.Undo
	err := BeginManualTransaction(ctx, session, autocommit, "")
	if err == nil {
		kept, err = writeplan.ApplyWithUndo(ctx, session, undo,
			func(running context.Context) error {
				return session.ApplyChanges(running, changes)
			})
	}
	if err != nil {
		return ChangesApplied{
			ConnectionID: connectionID, TabID: tabID, Problem: DescribeRunError(ctx, err),
		}
	}
	return ChangesApplied{
		ConnectionID: connectionID, TabID: tabID, Applied: len(changes),
		Undo: kept, SQL: shown,
	}
}

// TransactionStep is one step of a transaction. Its value is also the label of the step
// while it runs.
type TransactionStep string

// The three transaction steps.
const (
	TransactionBegin    TransactionStep = "begin"
	TransactionCommit   TransactionStep = "commit"
	TransactionRollback TransactionStep = "rollback"
)

// ParseTransactionStep returns the transaction step of a written step, and whether it is
// one.
func ParseTransactionStep(written string) (TransactionStep, bool) {
	step := TransactionStep(written)
	switch step {
	case TransactionBegin, TransactionCommit, TransactionRollback:
		return step, true
	}
	return "", false
}

// RunTransaction opens, commits or rolls back the transaction of a session, and returns the
// error text, or empty.
func RunTransaction(ctx context.Context, session db.Session, step TransactionStep) string {
	var err error
	switch step {
	case TransactionBegin:
		err = session.BeginTransaction(ctx)
	case TransactionCommit:
		err = session.CommitTransaction(ctx)
	default:
		err = session.RollbackTransaction(ctx)
	}
	return DescribeRunError(ctx, err)
}

// QuitCommitted reports the commits that run before the client ends.
type QuitCommitted struct {
	// The connections whose commit was marked as running.
	ConnectionIDs []int
	Problem       string
}

// QuitCommitTimeout is the time limit for one commit before the client ends.
const QuitCommitTimeout = 30 * time.Second

// CommitBeforeQuit commits every open transaction, and stops at the first that fails. Each
// commit runs on its own context, within QuitCommitTimeout.
func CommitBeforeQuit(ids []int, contexts []context.Context, sessions []db.Session) QuitCommitted {
	answered := QuitCommitted{ConnectionIDs: ids}
	for at, session := range sessions {
		ctx, stop := context.WithTimeout(contexts[at], QuitCommitTimeout)
		err := session.CommitTransaction(ctx)
		stop()
		if err != nil {
			answered.Problem = "commit failed: " + DescribeRunError(ctx, err)
			return answered
		}
	}
	return answered
}
