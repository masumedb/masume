package task

import (
	"context"
	"os"
	"path/filepath"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/result"
)

// ExportWritten returns an export.
type ExportWritten struct {
	ConnectionID int
	Path         string
	Rows         int64
	Problem      string
}

// Export is what one export writes.
type Export struct {
	ConnectionID int
	Path         string
	Session      db.Session
	Read         db.ComposedRead
	// Loaded is the rows read so far, which are written where WholeRead is false.
	Loaded     db.QueryResult
	WholeRead  bool
	Autocommit bool
	Format     result.ExportFormat
	Options    result.CSVOptions
	// Inserts is the table and the dialect of an export of INSERT statements.
	Inserts result.ExportWriter
}

// WriteExport writes the export to a file, one batch at a time, so a large relation is never
// held whole.
func WriteExport(ctx context.Context, export Export) ExportWritten {
	id, path, session, read, loaded := export.ConnectionID, export.Path, export.Session,
		export.Read, export.Loaded
	wholeRead, autocommit := export.WholeRead, export.Autocommit
	format, options := export.Format, export.Options
	fail := func(reason string) ExportWritten {
		return ExportWritten{ConnectionID: id, Path: path, Problem: reason}
	}
	if wholeRead {
		if err := BeginManualTransaction(ctx, session, autocommit, read.Text); err != nil {
			return fail(db.DescribeError(err))
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fail(err.Error())
	}
	// Written beside the file and moved over it at the end, so a read or a write that
	// fails part way leaves the file that was there whole.
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return fail(err.Error())
	}
	temporaryPath := file.Name()
	// The file holds the rows of the database, so it stays readable by its owner
	// alone, the way the history file and the logs do. A reader who wants to hand it
	// on can widen it themselves.
	if modeErr := file.Chmod(0o600); modeErr != nil {
		_ = file.Close()
		_ = os.Remove(temporaryPath)
		return fail(modeErr.Error())
	}
	dropTemporary := func() {
		_ = file.Close()
		_ = os.Remove(temporaryPath)
	}

	writer := result.CreateRowWriter(format, options, file)
	if format == result.ExportInserts && export.Inserts != nil {
		writer = result.CreateTextRowWriter(export.Inserts, file)
	}
	writeBatch := func(rows [][]any, columns []db.ResultColumn) error {
		return writer.WriteRows(rows, columns)
	}

	written := int64(len(loaded.Rows))
	if wholeRead {
		// Every row means the whole read, which only the server holds, so the
		// statement is read again a batch at a time.
		streamed, streamErr := session.StreamQuery(ctx,
			read.Text, read.Params, result.ExportProgressRows, writeBatch)
		if streamErr != nil {
			dropTemporary()
			return fail(db.DescribeError(streamErr))
		}
		written = streamed
	} else if len(loaded.Rows) > 0 {
		// The rows loaded so far are already in hand, so the server is not asked
		// again. A statement that writes is read once and never twice.
		if batchErr := writeBatch(loaded.Rows, loaded.Columns); batchErr != nil {
			dropTemporary()
			return fail(batchErr.Error())
		}
	}
	// A read of no rows still writes a file that reads back: an empty JSON array,
	// and a CSV of its header alone.
	if closeErr := writer.Close(loaded.Columns); closeErr != nil {
		dropTemporary()
		return fail(closeErr.Error())
	}
	// The close is reported. A write can fail here and nowhere earlier, when the disk
	// fills or a mount returns late, and the user would otherwise read that the export
	// is whole while the file is short.
	if closeErr := file.Close(); closeErr != nil {
		_ = os.Remove(temporaryPath)
		return fail(closeErr.Error())
	}
	if renameErr := os.Rename(temporaryPath, path); renameErr != nil {
		_ = os.Remove(temporaryPath)
		return fail(renameErr.Error())
	}
	return ExportWritten{ConnectionID: id, Path: path, Rows: written}
}
