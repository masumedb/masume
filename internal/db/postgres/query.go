package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/statement"
)

// readTypeName returns the name of a type, so a result column carries it.
func (session *postgresSession) readTypeName(oid uint32) string {
	if name, known := session.typeNames[oid]; known {
		return name
	}
	return fmt.Sprintf("oid:%d", oid)
}

func (session *postgresSession) readResultColumns(
	fields []pgconn.FieldDescription,
) []db.ResultColumn {
	columns := make([]db.ResultColumn, 0, len(fields))
	for _, field := range fields {
		columns = append(columns, db.ResultColumn{
			Name: field.Name, DataType: session.readTypeName(field.DataTypeOID),
			TypeName: session.typeWritten[field.DataTypeOID],
			Zoned:    field.DataTypeOID == pgtype.TimestamptzOID,
		})
	}
	return columns
}

// runOn reads a statement on one connection, capped at rowLimit rows.
func (session *postgresSession) runOn(
	ctx context.Context, connection *pgx.Conn, sql string, rowLimit int, params []any,
) (db.QueryResult, error) {
	startedAt := time.Now()

	// A buffer of several statements goes over the simple protocol, which is the only
	// one the server takes more than one statement on.
	if db.HoldsSeveralCommands(sql, session.Support.Dialect.Syntax) && len(params) == 0 {
		return session.runBatch(ctx, connection, sql, rowLimit, startedAt)
	}

	rows, err := connection.Query(ctx, sql, params...)
	if err != nil {
		return db.QueryResult{}, err
	}
	defer rows.Close()

	columns := session.readResultColumns(rows.FieldDescriptions())
	wanted := db.ReadOverscanRowLimit(rowLimit)
	read := [][]any{}
	stopped := false
	for rows.Next() {
		values, valueErr := rows.Values()
		if valueErr != nil {
			return db.QueryResult{}, valueErr
		}
		read = append(read, values)
		if rowLimit >= 0 && len(read) >= wanted {
			stopped = true
			break
		}
	}
	// pgx reads every remaining row on Close. A cancel request ends the read on the server.
	cancelled := stopped && rows.Next() && session.canCancelRead(ctx, connection, sql) &&
		connection.PgConn().CancelRequest(ctx) == nil
	rows.Close()
	// pgx reports a cancelled or timed-out fetch on rows.Err after the row loop.
	if err := rows.Err(); err != nil && !(cancelled && isQueryCanceled(err)) {
		return db.QueryResult{}, err
	}
	placeInSessionZone(connection, columns, read)

	tag := rows.CommandTag()
	command := readCommandName(tag.String())
	if cancelled && command == "" {
		command = "SELECT"
	}
	result := db.BuildCappedResult(db.CappedRead{
		Rows: read, RowLimit: rowLimit, Columns: columns,
		Elapsed: time.Since(startedAt), Command: command,
	})
	// The driver counts the rows of a read as well, and a read changed none.
	if db.IsWriteCommand(command) {
		result.Affected = tag.RowsAffected()
		result.HasAffected = true
	}
	return result, nil
}

// canCancelRead is true for a read that a cancel request can end without harm: a statement
// that only reads, outside a transaction block or inside the read-only unit of
// db.RunGuardedRead. A cancel inside any other transaction block aborts that transaction.
func (session *postgresSession) canCancelRead(
	ctx context.Context, connection *pgx.Conn, sql string,
) bool {
	flavour := session.Support.Dialect.Syntax
	if !statement.ReturnsRowsToClient(sql, flavour) ||
		statement.ResolveWriteRisk(sql, flavour) != statement.RiskNone {
		return false
	}
	switch connection.PgConn().TxStatus() {
	case 'I':
		return true
	case 'T':
		return connection == session.connection && db.IsInReadOnlyUnit(ctx)
	}
	return false
}

// isQueryCanceled is true for the error of a statement a cancel request ended.
func isQueryCanceled(err error) bool {
	serverErr, is := errors.AsType[*pgconn.PgError](err)
	return is && serverErr.Code == queryCanceledCode
}

// queryCanceledCode is the SQLSTATE of a statement a cancel request ended.
const queryCanceledCode = "57014"

// runBatch executes statements through the simple protocol and returns the final result. Rows beyond the limit are discarded.
func (session *postgresSession) runBatch(
	ctx context.Context, connection *pgx.Conn, sql string, rowLimit int, startedAt time.Time,
) (db.QueryResult, error) {
	reader := connection.PgConn().Exec(ctx, sql)
	wanted := db.ReadOverscanRowLimit(rowLimit)

	answered := false
	var columns []db.ResultColumn
	var read [][]any
	var tag pgconn.CommandTag
	for reader.NextResult() {
		result := reader.ResultReader()
		fields := result.FieldDescriptions()
		rows := [][]any{}
		for result.NextRow() {
			if rowLimit >= 0 && len(rows) >= wanted {
				continue
			}
			rows = append(rows, decodeRawRow(connection, fields, result.Values()))
		}
		commandTag, err := result.Close()
		if err != nil {
			_ = reader.Close()
			return db.QueryResult{}, err
		}
		answered, columns, read, tag = true, session.readResultColumns(fields), rows, commandTag
	}
	if err := reader.Close(); err != nil {
		return db.QueryResult{}, err
	}
	if !answered {
		return db.QueryResult{Elapsed: time.Since(startedAt)}, nil
	}
	placeInSessionZone(connection, columns, read)

	command := readCommandName(tag.String())
	result := db.BuildCappedResult(db.CappedRead{
		Rows: read, RowLimit: rowLimit, Columns: columns,
		Elapsed: time.Since(startedAt), Command: command,
	})
	if db.IsWriteCommand(command) {
		result.Affected = tag.RowsAffected()
		result.HasAffected = true
	}
	return result, nil
}

// decodeRawRow copies and decodes simple-protocol cells. Driver row bytes expire at the next row.
func decodeRawRow(
	connection *pgx.Conn, fields []pgconn.FieldDescription, row [][]byte,
) []any {
	values := make([]any, 0, len(row))
	for at, cell := range row {
		if cell != nil {
			cell = append([]byte(nil), cell...)
		}
		values = append(values, decodeRawValue(connection, fields, at, cell))
	}
	return values
}

// decodeRawValue reads one cell of a simple-protocol result, which arrives as bytes.
func decodeRawValue(
	connection *pgx.Conn, fields []pgconn.FieldDescription, at int, cell []byte,
) any {
	if cell == nil {
		return nil
	}
	if at >= len(fields) {
		return string(cell)
	}
	var value any
	err := connection.TypeMap().Scan(
		fields[at].DataTypeOID, fields[at].Format, cell, &value)
	if err != nil {
		return string(cell)
	}
	return value
}

// readCommandName returns the server command tag word in its original case.
func readCommandName(tag string) string {
	if tag == "" {
		return ""
	}
	return strings.Fields(tag)[0]
}

func (session *postgresSession) RunQuery(
	ctx context.Context, sql string, rowLimit int, params []any,
) (db.QueryResult, error) {
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(waitErr)
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return db.QueryResult{}, err
	}
	defer session.markConnectionUsed()
	result, err := session.runOn(ctx, session.connection, sql, rowLimit, params)
	if err != nil {
		session.markTransactionFailed()
		return db.QueryResult{}, db.WrapDatabaseMessage(describeFailure(err), err)
	}
	session.markTransactionFromServer()
	return result, nil
}

// markTransactionFromServer updates state from the server transaction status, including statements from the editor.
func (session *postgresSession) markTransactionFromServer() {
	switch session.connection.PgConn().TxStatus() {
	case 'I':
		session.transaction.WriteState(db.TransactionNone)
	case 'T':
		session.transaction.WriteState(db.TransactionOpen)
	case 'E':
		session.transaction.WriteState(db.TransactionFailed)
	}
}

func (session *postgresSession) ReadPage(
	ctx context.Context, read db.ComposedRead, window db.ReadWindow,
) (db.QueryResult, error) {
	return db.ReadSQLPage(ctx, session.RunQuery, read, window, session.Support.Dialect)
}

func (session *postgresSession) CountRead(
	ctx context.Context, read db.ComposedRead,
) (int64, bool, error) {
	return db.CountSQLRead(ctx, session.RunQuery, read, session.Support.Dialect)
}

// StreamQuery reads a batch at a time. The batches are not kept, so a read costs one
// batch, not the whole relation.
func (session *postgresSession) StreamQuery(
	ctx context.Context, sql string, params []any, batchSize int,
	onBatch func(rows [][]any, columns []db.ResultColumn) error,
) (int64, error) {
	if err := db.RefuseSeveralCommands(sql, session.Support.Dialect.Syntax); err != nil {
		return 0, err
	}
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return 0, waitErr
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return 0, err
	}
	defer session.markConnectionUsed()
	rows, err := session.connection.Query(ctx, sql, params...)
	if err != nil {
		session.markTransactionFailed()
		return 0, err
	}
	defer rows.Close()

	columns := session.readResultColumns(rows.FieldDescriptions())
	batcher := db.NewRowBatcher(batchSize, onBatch)

	for rows.Next() {
		values, valueErr := rows.Values()
		if valueErr != nil {
			return batcher.CountRows(), valueErr
		}
		if batchErr := batcher.AddRow(values, columns); batchErr != nil {
			return batcher.CountRows(), batchErr
		}
	}
	if rows.Err() != nil {
		session.markTransactionFailed()
		return batcher.CountRows(), rows.Err()
	}
	if batchErr := batcher.FlushRows(columns); batchErr != nil {
		return batcher.CountRows(), batchErr
	}
	return batcher.CountRows(), nil
}

func (session *postgresSession) BeginTransaction(ctx context.Context) error {
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return db.WrapDatabaseError(waitErr)
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return err
	}
	defer session.markConnectionUsed()
	if _, err := session.connection.Exec(ctx, "begin"); err != nil {
		return db.WrapDatabaseMessage(describeFailure(err), err)
	}
	session.transaction.WriteState(db.TransactionOpen)
	return nil
}

func (session *postgresSession) CommitTransaction(ctx context.Context) error {
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return db.WrapDatabaseError(waitErr)
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return err
	}
	defer session.markConnectionUsed()
	if _, err := session.connection.Exec(ctx, "commit"); err != nil {
		session.markTransactionFromServer()
		return db.WrapDatabaseMessage(describeFailure(err), err)
	}
	session.transaction.WriteState(db.TransactionNone)
	return nil
}

func (session *postgresSession) RollbackTransaction(ctx context.Context) error {
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return db.WrapDatabaseError(waitErr)
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return err
	}
	defer session.markConnectionUsed()
	if _, err := session.connection.Exec(ctx, "rollback"); err != nil {
		return db.WrapDatabaseMessage(describeFailure(err), err)
	}
	session.transaction.WriteState(db.TransactionNone)
	return nil
}

func (session *postgresSession) ApplyChanges(ctx context.Context, changes []db.Change) error {
	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return db.WrapDatabaseError(waitErr)
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return err
	}
	defer session.markConnectionUsed()
	if session.transaction.ReadState() == db.TransactionFailed {
		return db.NewDatabaseError("the current transaction failed; roll it back before applying changes")
	}
	return db.ApplyChangesInTransaction(ctx, changes, db.ChangeApplication{
		JoinsUserTransaction: session.transaction.ReadState() == db.TransactionOpen,
		Begin: func(ctx context.Context) error {
			_, err := session.connection.Exec(ctx, "begin")
			return err
		},
		Commit: func(ctx context.Context) error {
			_, err := session.connection.Exec(ctx, "commit")
			return err
		},
		Rollback: func(ctx context.Context) error {
			_, err := session.connection.Exec(ctx, "rollback")
			return err
		},
		Apply: func(ctx context.Context, change db.Change) error {
			statement, err := db.ReadChangeStatement(change)
			if err != nil {
				return err
			}
			_, execErr := session.connection.Exec(ctx, statement.SQL, statement.Params...)
			return execErr
		},
		CountMatches: db.BuildGuardCounter(
			func(ctx context.Context, sql string, params ...any) db.ScanOneRow {
				return session.connection.QueryRow(ctx, sql, params...)
			}),
		ReportFailed: func(error) { session.markTransactionFailed() },
	})
}
