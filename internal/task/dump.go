package task

import (
	"context"
	"os"
	"path/filepath"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/dump"
	"github.com/masumedb/masume/internal/format"
)

// DumpWritten carries what the dump wrote, or why it stopped.
type DumpWritten struct {
	ConnectionID int
	Path         string
	Report       dump.Report
	Problem      string
}

// RestoreRan carries what the restore ran, or why it stopped.
type RestoreRan struct {
	ConnectionID int
	Report       dump.RunReport
	Problem      string
}

// Describe returns the line that reports a written dump.
func (written DumpWritten) Describe() string {
	return "dumped " + written.Report.Describe() + " to " + written.Path
}

// Describe returns the line that reports a restore: the statements it ran, and the
// problem that stopped it.
func (ran RestoreRan) Describe() string {
	count := format.FormatCountOf(int64(ran.Report.Statements), "statement", "statements")
	if ran.Problem != "" {
		return ran.Problem + ", after " + count
	}
	return "ran " + count
}

// WriteDump writes the dump of a connection to a file.
func WriteDump(
	ctx context.Context, id int, session db.Session, autocommit bool, path string,
	options dump.Options,
) DumpWritten {
	fail := func(reason string) DumpWritten {
		return DumpWritten{ConnectionID: id, Path: path, Problem: reason}
	}
	// The reads of a dump are statements of this connection, so an autocommit that is
	// off opens a transaction for them, as it does for a read of the editor.
	if err := BeginManualTransaction(ctx, session, autocommit, "select"); err != nil {
		return fail(db.DescribeError(err))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fail(err.Error())
	}
	// Written beside the file and moved over it at the end, so a read that fails part
	// way leaves the file that was there whole.
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return fail(err.Error())
	}
	temporaryPath := file.Name()
	dropTemporary := func() {
		_ = file.Close()
		_ = os.Remove(temporaryPath)
	}
	// The file holds the rows of the database, so it stays readable by its owner
	// alone, the way an export does.
	if modeErr := file.Chmod(0o600); modeErr != nil {
		dropTemporary()
		return fail(modeErr.Error())
	}

	report, writeErr := dump.Write(ctx, session, options, file)
	if writeErr != nil {
		dropTemporary()
		return fail(db.DescribeError(writeErr))
	}
	if closeErr := file.Close(); closeErr != nil {
		_ = os.Remove(temporaryPath)
		return fail(closeErr.Error())
	}
	if renameErr := os.Rename(temporaryPath, path); renameErr != nil {
		_ = os.Remove(temporaryPath)
		return fail(renameErr.Error())
	}
	return DumpWritten{ConnectionID: id, Path: path, Report: report}
}

// RunRestore runs the statements of a file, and calls onStatement after each one.
func RunRestore(
	ctx context.Context, id int, session db.Session, autocommit bool, path string,
	onStatement func(count int),
) RestoreRan {
	runner := &restoreRunner{session: session, autocommit: autocommit, onStatement: onStatement}
	report, err := dump.RunFile(ctx, runner, path, session.Dialect().Syntax)
	if err != nil {
		return RestoreRan{
			ConnectionID: id, Report: report,
			Problem: "statement " + format.FormatCount(int64(report.Statements+1)) +
				" failed: " + db.DescribeError(err),
		}
	}
	return RestoreRan{ConnectionID: id, Report: report}
}

// restoreRunner runs one statement of a file the way the editor runs one: an autocommit that
// is off opens a transaction first, and the user commits it.
type restoreRunner struct {
	session    db.Session
	autocommit bool
	// onStatement counts the statements that ran, for the card to draw.
	onStatement func(count int)
	ran         int
}

func (runner *restoreRunner) RunQuery(
	ctx context.Context, sql string, rowLimit int, params []any,
) (db.QueryResult, error) {
	if err := BeginManualTransaction(ctx, runner.session, runner.autocommit, sql); err != nil {
		return db.QueryResult{}, err
	}
	answered, err := runner.session.RunQuery(ctx, sql, rowLimit, params)
	if err != nil {
		return answered, err
	}
	runner.ran++
	if runner.onStatement != nil {
		runner.onStatement(runner.ran)
	}
	return answered, nil
}
