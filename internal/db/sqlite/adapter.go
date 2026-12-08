package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/query/syntax"
)

// mainSchema is the database every SQLite file holds. A bare name is looked up here.
const mainSchema = "main"

// memoryDatabase is the SQLite database that is never written to a file.
const memoryDatabase = ":memory:"

// sqliteBusyTimeout is the file lock wait limit.
const sqliteBusyTimeout = 5 * time.Second

// generatedMarks name a generated column, which SQLite hides from a write.
var generatedMarks = map[int64]bool{2: true, 3: true}

// sqliteSession is one session on a SQLite file.
type sqliteSession struct {
	db.PlainCatalog
	db.NoServerSessions
	db.SessionFacts

	file        *sql.DB
	conn        *sql.Conn
	transaction db.TransactionMark
	// mainQueue reserves the single connection for each operation, including a complete staged transaction.
	mainQueue *db.CallQueue
}

// holdFile reserves the file connection and returns a release callback.
func (session *sqliteSession) holdFile(ctx context.Context) (func(), error) {
	giveBack, err := session.mainQueue.Take(ctx)
	if err != nil {
		return nil, db.WrapDatabaseError(err)
	}
	return giveBack, nil
}

func (session *sqliteSession) ReadTransactionState() db.TransactionState {
	return session.transaction.ReadState()
}

// markTransactionFailed records a transaction the server may already have ended.
func (session *sqliteSession) markTransactionFailed() {
	session.transaction.MarkFailed()
}

// rawRead is the result of one statement, of any kind.
type rawRead struct {
	rows    [][]any
	columns []db.ResultColumn
}

// readSqliteBinaryFlags marks BLOB/BINARY columns so ScanRow preserves []byte instead of converting valid UTF-8 bytes to string.
func readSqliteBinaryFlags(types []*sql.ColumnType) []bool {
	flags := make([]bool, len(types))
	for at, columnType := range types {
		upper := strings.ToUpper(columnType.DatabaseTypeName())
		flags[at] = strings.Contains(upper, "BLOB") || strings.Contains(upper, "BINARY") || strings.Contains(upper, "BYTEA")
	}
	return flags
}

// countPlaceholders returns the number of positional `?` markers outside strings and comments.
func countPlaceholders(sql string, flavour syntax.SyntaxFlavour) int {
	count := 0
	for _, token := range syntax.Tokenize(sql, flavour) {
		if token.Kind == syntax.TokenOperator && sql[token.Start:token.End] == "?" {
			count++
		}
	}
	return count
}

// read runs one statement and reads at most cap rows, or every row when cap is below
// zero.
func (session *sqliteSession) read(
	ctx context.Context, statement string, params []any, cap int,
) (rawRead, error) {
	rows, err := session.conn.QueryContext(ctx, statement, params...)
	if err != nil {
		return rawRead{}, err
	}
	defer func() { _ = rows.Close() }()

	names, nameErr := rows.Columns()
	if nameErr != nil {
		return rawRead{}, nameErr
	}
	// A statement with no result set changed rows instead of returning them.
	if len(names) == 0 {
		return rawRead{}, nil
	}
	types, typeErr := rows.ColumnTypes()
	if typeErr != nil {
		return rawRead{}, typeErr
	}
	binary := readSqliteBinaryFlags(types)

	read := [][]any{}
	for rows.Next() {
		values, scanErr := db.ScanRow(rows, len(names), binary...)
		if scanErr != nil {
			return rawRead{}, scanErr
		}
		read = append(read, values)
		if cap >= 0 && len(read) >= cap {
			break
		}
	}
	if rows.Err() != nil {
		return rawRead{}, rows.Err()
	}

	var first []any
	if len(read) > 0 {
		first = read[0]
	}
	return rawRead{rows: read, columns: readColumns(names, types, first)}, nil
}

// markTransactionFromStatement updates transaction state after statements from the editor.
func (session *sqliteSession) markTransactionFromStatement(sql string) {
	session.transaction.ApplyStatementEffect(
		statement.ResolveTransactionEffect(sql, session.Support.Dialect.Syntax))
}

// countChanges returns how many rows the last write changed. The server keeps it until
// the next write.
func (session *sqliteSession) countChanges(ctx context.Context) int64 {
	read, err := session.read(ctx, "select changes() as changed", nil, 1)
	if err != nil || len(read.rows) == 0 || len(read.rows[0]) == 0 {
		return 0
	}
	return db.ReadNonNegativeCount(read.rows[0][0])
}

// RunQuery splits the buffer and executes statements in order. The driver prepares one statement; the final statement provides the result.
func (session *sqliteSession) RunQuery(
	ctx context.Context, sql string, rowLimit int, params []any,
) (db.QueryResult, error) {
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return db.QueryResult{}, waitErr
	}
	defer giveBack()

	startedAt := time.Now()
	statements := statement.SplitStatements(sql, session.Support.Dialect.Syntax)
	if len(statements) == 0 {
		return db.QueryResult{Elapsed: time.Since(startedAt)}, nil
	}

	read := rawRead{}
	paramOffset := 0
	for at, stmt := range statements {
		cap := -1
		if at == len(statements)-1 {
			cap = db.ReadOverscanRowLimit(rowLimit)
		}
		stmtParams := params
		if len(statements) > 1 {
			needed := countPlaceholders(stmt, session.Support.Dialect.Syntax)
			end := min(paramOffset+needed, len(params))
			stmtParams = params[paramOffset:end]
			paramOffset = end
		}
		one, err := session.read(ctx, stmt, stmtParams, cap)
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		session.markTransactionFromStatement(stmt)
		read = one
	}

	command := syntax.ReadCommandWord(statements[len(statements)-1], session.Support.Dialect.Syntax)
	result := db.BuildCappedResult(db.CappedRead{
		Rows: read.rows, RowLimit: rowLimit, Columns: read.columns,
		Elapsed: time.Since(startedAt), Command: strings.ToUpper(command),
	})
	if db.IsWriteCommand(command) {
		result.Affected = session.countChanges(ctx)
		result.HasAffected = true
	}
	return result, nil
}

func (session *sqliteSession) ReadPage(
	ctx context.Context, read db.ComposedRead, window db.ReadWindow,
) (db.QueryResult, error) {
	return db.ReadSQLPage(ctx, session.RunQuery, read, window, session.Support.Dialect)
}

func (session *sqliteSession) CountRead(
	ctx context.Context, read db.ComposedRead,
) (int64, bool, error) {
	return db.CountSQLRead(ctx, session.RunQuery, read, session.Support.Dialect)
}

// CheckStatement prepares the statement, which makes the server read it and resolve
// every name in it.
func (session *sqliteSession) CheckStatement(
	ctx context.Context, statement string,
) (db.StatementProblem, bool) {
	if strings.TrimSpace(statement) == "" ||
		db.HoldsSeveralCommands(statement, session.Support.Dialect.Syntax) {
		return db.StatementProblem{}, false
	}
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return db.StatementProblem{}, false
	}
	defer giveBack()

	prepared, err := session.conn.PrepareContext(ctx, statement)
	if err == nil {
		_ = prepared.Close()
		return db.StatementProblem{}, false
	}
	return ReadStatementProblem(statement, err)
}

// StreamQuery reads one batch at a time, so a relation larger than memory can be
// exported.
func (session *sqliteSession) StreamQuery(
	ctx context.Context, statement string, params []any, batchSize int,
	onBatch func(rows [][]any, columns []db.ResultColumn) error,
) (int64, error) {
	if err := db.RefuseSeveralCommands(statement, session.Support.Dialect.Syntax); err != nil {
		return 0, err
	}
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return 0, waitErr
	}
	defer giveBack()

	rows, err := session.conn.QueryContext(ctx, statement, params...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()

	names, nameErr := rows.Columns()
	if nameErr != nil {
		return 0, nameErr
	}
	if len(names) == 0 {
		return 0, nil
	}
	types, typeErr := rows.ColumnTypes()
	if typeErr != nil {
		return 0, typeErr
	}
	binary := readSqliteBinaryFlags(types)

	var columns []db.ResultColumn
	batcher := db.NewRowBatcher(batchSize, onBatch)

	for rows.Next() {
		values, scanErr := db.ScanRow(rows, len(names), binary...)
		if scanErr != nil {
			return batcher.CountRows(), scanErr
		}
		if columns == nil {
			columns = readColumns(names, types, values)
		}
		if batchErr := batcher.AddRow(values, columns); batchErr != nil {
			return batcher.CountRows(), batchErr
		}
	}
	if rows.Err() != nil {
		return batcher.CountRows(), rows.Err()
	}
	if columns == nil {
		columns = readColumns(names, types, nil)
	}
	if batchErr := batcher.FlushRows(columns); batchErr != nil {
		return batcher.CountRows(), batchErr
	}
	return batcher.CountRows(), nil
}

// ExplainQuery returns the plan SQLite writes, which it never measures.
func (session *sqliteSession) ExplainQuery(
	ctx context.Context, statement string, analyze bool,
) (db.QueryPlan, error) {
	if analyze && !session.Support.Capabilities.MeasuresPlan {
		return db.QueryPlan{}, db.NewDatabaseError(
			"SQLite does not support measured query plans; request an estimated plan")
	}
	if err := db.RefuseSeveralPlans(statement, session.Support.Dialect.Syntax); err != nil {
		return db.QueryPlan{}, err
	}
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return db.QueryPlan{}, waitErr
	}
	defer giveBack()

	read, err := session.read(ctx, "explain query plan "+statement, nil, -1)
	if err != nil {
		return db.QueryPlan{}, db.WrapDatabaseError(err)
	}
	if len(read.rows) == 0 {
		return db.QueryPlan{}, db.FailUnreadablePlan()
	}
	return buildSqlitePlan(read.rows, session.Support.Capabilities.MeasuresPlan), nil
}

func (session *sqliteSession) BeginTransaction(ctx context.Context) error {
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return waitErr
	}
	defer giveBack()

	if _, err := session.conn.ExecContext(ctx, "begin"); err != nil {
		return db.WrapDatabaseError(err)
	}
	session.transaction.WriteState(db.TransactionOpen)
	return nil
}

func (session *sqliteSession) CommitTransaction(ctx context.Context) error {
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return waitErr
	}
	defer giveBack()

	if _, err := session.conn.ExecContext(ctx, "commit"); err != nil {
		return db.WrapDatabaseError(err)
	}
	session.transaction.WriteState(db.TransactionNone)
	return nil
}

// RollbackTransaction ends the transaction and accepts an earlier automatic rollback.
func (session *sqliteSession) RollbackTransaction(ctx context.Context) error {
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return waitErr
	}
	defer giveBack()

	_, err := session.conn.ExecContext(ctx, "rollback")
	session.transaction.WriteState(db.TransactionNone)
	if err != nil && !strings.Contains(db.DescribeError(err), "no transaction") {
		return db.WrapDatabaseError(err)
	}
	return nil
}

func (session *sqliteSession) ApplyChanges(ctx context.Context, changes []db.Change) error {
	giveBack, waitErr := session.holdFile(ctx)
	if waitErr != nil {
		return waitErr
	}
	defer giveBack()

	if session.transaction.ReadState() == db.TransactionFailed {
		return db.NewDatabaseError("the current transaction failed; roll it back before applying changes")
	}
	return db.ApplyChangesInTransaction(ctx, changes, db.ChangeApplication{
		JoinsUserTransaction: session.transaction.ReadState() == db.TransactionOpen,
		Begin: func(ctx context.Context) error {
			_, err := session.conn.ExecContext(ctx, "begin")
			return err
		},
		Commit: func(ctx context.Context) error {
			_, err := session.conn.ExecContext(ctx, "commit")
			return err
		},
		Rollback: func(ctx context.Context) error {
			_, err := session.conn.ExecContext(ctx, "rollback")
			return err
		},
		Apply: func(ctx context.Context, change db.Change) error {
			statement, err := db.ReadChangeStatement(change)
			if err != nil {
				return err
			}
			_, execErr := session.conn.ExecContext(ctx, statement.SQL, statement.Params...)
			return execErr
		},
		CountMatches: db.BuildGuardCounter(
			func(ctx context.Context, sql string, params ...any) db.ScanOneRow {
				return session.conn.QueryRowContext(ctx, sql, params...)
			}),
		ReportFailed: func(error) { session.markTransactionFailed() },
	})
}

// Ping checks an idle file connection. Busy connections skip the check.
func (session *sqliteSession) Ping(ctx context.Context) error {
	giveBack, free := session.mainQueue.TryTake()
	if !free {
		return nil
	}
	defer giveBack()
	return session.conn.PingContext(ctx)
}

func (session *sqliteSession) Close() error {
	if session.conn != nil {
		_ = session.conn.Close()
	}
	return session.file.Close()
}

// Flavour is the engine-specific configuration for the shared SQLite adapter.
type Flavour struct {
	// DriverName is the driver registered with database/sql.
	DriverName string
	// BuildSource returns the data source of that profile, or the reason it has none.
	BuildSource func(profile cfg.Profile, password string) (string, error)
}

// FlavourFile is a local SQLite file, which the other flavours differ from.
var FlavourFile = Flavour{DriverName: "sqlite", BuildSource: buildFileSource}

// buildFileSource returns the data source of a local file, and refuses a missing one.
func buildFileSource(profile cfg.Profile, _ string) (string, error) {
	path := core.ExpandHomePath(profile.Database)
	inMemory := path == memoryDatabase
	if !inMemory {
		// The driver creates missing files. Existing paths are required here.
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return "", errors.New("the database file is missing at this path")
			}
			return "", err
		}
	}

	settings := []string{
		"_pragma=busy_timeout(" + strconv.FormatInt(sqliteBusyTimeout.Milliseconds(), 10) + ")",
	}
	if profile.AccessMode == cfg.AccessReadOnly && !inMemory {
		settings = append(settings, "mode=ro")
	} else {
		// SQLite requires explicit foreign key enforcement for each connection.
		settings = append(settings, "_pragma=foreign_keys(1)")
	}
	return buildFileURI(path) + "?" + strings.Join(settings, "&"), nil
}

// buildFileURI returns the `file:` URI of a database path. SQLite reads a URI path with
// forward slashes, and a Windows drive letter takes a leading slash: file:///C:/db/shop.db.
func buildFileURI(path string) string {
	name := filepath.ToSlash(path)
	if drive := filepath.VolumeName(path); len(drive) == 2 && drive[1] == ':' {
		name = "/" + name
	}
	escaped := (&url.URL{Path: name}).EscapedPath()
	if strings.HasPrefix(name, "/") {
		return "file://" + escaped
	}
	return "file:" + escaped
}

// sqliteAdapter opens a SQLite database.
type sqliteAdapter struct {
	support db.EngineSupport
	flavour Flavour
}

// NewAdapter returns the adapter that opens a SQLite database.
func NewAdapter(support db.EngineSupport, flavour Flavour) db.Adapter {
	return &sqliteAdapter{support: support, flavour: flavour}
}

func (adapter *sqliteAdapter) Connect(
	ctx context.Context, profile cfg.Profile, password string,
) (db.Session, error) {
	source, sourceErr := adapter.flavour.BuildSource(profile, password)
	if sourceErr != nil {
		return nil, db.WrapDatabaseMessage(
			db.BuildConnectMessage(profile, sourceErr), sourceErr)
	}

	file, err := sql.Open(adapter.flavour.DriverName, source)
	if err != nil {
		return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, err), err)
	}
	// One connection retains the transaction and session pragmas.
	file.SetMaxOpenConns(1)

	conn, connErr := file.Conn(ctx)
	if connErr != nil {
		_ = file.Close()
		return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, connErr), connErr)
	}
	if pingErr := conn.PingContext(ctx); pingErr != nil {
		_ = conn.Close()
		_ = file.Close()
		return nil, db.WrapDatabaseMessage(db.BuildConnectMessage(profile, pingErr), pingErr)
	}

	serverVersion := "unknown"
	row := conn.QueryRowContext(ctx, "select sqlite_version() as version")
	var written string
	if row.Scan(&written) == nil && written != "" {
		serverVersion = written
	}

	support := adapter.support
	// A second connection to ":memory:" opens a different database.
	if core.ExpandHomePath(profile.Database) == memoryDatabase {
		support.Capabilities.OpensTabSessions = false
	}
	return &sqliteSession{
		SessionFacts: db.SessionFacts{
			Descriptor: db.SessionDescriptor{
				Profile: profile, ServerVersion: serverVersion,
				// A bare name is looked up in the file itself.
				DefaultSchema: mainSchema,
			},
			Support: support,
		},
		file: file, conn: conn, mainQueue: db.NewCallQueue(),
	}, nil
}

// Compile-time Session interface check.
var _ db.Session = (*sqliteSession)(nil)
