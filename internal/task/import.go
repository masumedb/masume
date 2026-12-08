package task

import (
	"context"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/query"
)

// Import reads the file, checks the rows, then writes the rows outside the render loop.

// ImportRead carries what a read of the file found, and the columns of the table the
// rows go into, or why either could not be read.
type ImportRead struct {
	ConnectionID int
	Sample       load.Sample
	Target       []load.TargetColumn
	Problem      string
}

// ImportChecked carries what the dry run found, and the SQL the review shows.
type ImportChecked struct {
	ConnectionID int
	Report       load.CheckReport
	Statements   []string
	Problem      string
}

// ImportRan carries how many rows the import wrote, or why it stopped.
type ImportRan struct {
	ConnectionID int
	Written      int
	Problem      string
}

// Describe returns the line that reports what the import wrote.
func (ran ImportRan) Describe(documents bool) string {
	if documents {
		return "imported " + format.FormatCountOf(int64(ran.Written), "document", "documents")
	}
	return "imported " + format.FormatCountOf(int64(ran.Written), "row", "rows")
}

// ImportTransactionProblem is the error of an import while a transaction is open.
const ImportTransactionProblem = "commit or roll back the open transaction before importing"

// BuildImportTarget returns the columns of the table the rows go into, as the import reads
// them.
func BuildImportTarget(detail db.TableDetail) []load.TargetColumn {
	target := make([]load.TargetColumn, 0, len(detail.Columns))
	for _, column := range detail.Columns {
		target = append(target, load.TargetColumn{
			Name: column.Name, DataType: column.DataType,
			// A column with a default is left out of a row and still refuses an
			// empty value written into it.
			Optional:  column.Nullable || column.HasDefault || column.IsGenerated,
			TakesNull: column.Nullable,
			Generated: column.IsGenerated,
		})
	}
	return target
}

// ReadImportFile reads the head of the file and the columns of the table. The table is read
// from the server, because the tree reads one only once it is unfolded.
func ReadImportFile(
	connectionID int, session db.Session, plan load.Plan,
) ImportRead {
	sample, err := load.ReadSample(plan.Path, plan.Options)
	if err != nil {
		return ImportRead{ConnectionID: connectionID, Problem: err.Error()}
	}
	answered := ImportRead{ConnectionID: connectionID, Sample: sample}
	if plan.CreatesTable {
		return answered
	}

	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()
	detail, err := session.DescribeTable(ctx, db.TableRef{
		Schema: plan.Table.Schema, Name: plan.Table.Name,
	})
	if err != nil {
		return ImportRead{
			ConnectionID: connectionID, Problem: db.DescribeError(err),
		}
	}
	answered.Target = BuildImportTarget(detail)
	return answered
}

// CheckImportFile reads the whole file and reports the rows the import cannot write.
func CheckImportFile(connectionID int, plan load.Plan, dialect *query.Dialect) ImportChecked {
	report, err := plan.CheckFile()
	if err != nil {
		return ImportChecked{ConnectionID: connectionID, Problem: err.Error()}
	}
	statements, err := load.DescribeStatements(plan, dialect)
	if err != nil {
		return ImportChecked{ConnectionID: connectionID, Problem: err.Error()}
	}
	return ImportChecked{
		ConnectionID: connectionID, Report: report, Statements: statements,
	}
}

// writeImportRows makes the table where the import makes one, and then writes every row the
// file holds that the check did not refuse.
func writeImportRows(
	ctx context.Context, session db.Session, plan load.Plan, dialect *query.Dialect,
	onWritten func(rows int),
) (int, error) {
	if plan.CreatesTable {
		if _, err := session.RunQuery(
			ctx, load.BuildCreateTable(plan, dialect), 1, nil); err != nil {
			return 0, err
		}
	}

	written := 0
	batchRows := load.ResolveBatchRows(len(plan.ListMappedColumns()), dialect)
	batch := make([]load.Row, 0, batchRows)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		values, err := load.BuildRows(plan, batch)
		if err != nil {
			return err
		}
		statement, err := load.BuildInsert(plan, values, dialect)
		if err != nil {
			return err
		}
		if _, err := session.RunQuery(ctx, statement.SQL, 1, statement.Params); err != nil {
			return err
		}
		written += len(batch)
		batch = batch[:0]
		if onWritten != nil {
			onWritten(written)
		}
		return nil
	}

	// A file of documents can name a column after the sample was read.
	named := len(plan.Sample.Columns)
	err := load.WalkFile(plan.Path, plan.Options,
		func(read []string) error {
			named = max(named, len(read))
			return nil
		},
		func(row load.Row) error {
			if !plan.HoldsWritableRow(row, named) {
				return nil
			}
			batch = append(batch, row)
			if len(batch) < batchRows {
				return nil
			}
			return flush()
		})
	if err != nil {
		return written, err
	}
	return written, flush()
}

// RunImport writes the rows of the file, in batches, inside one transaction where the server
// has transactions, and leaves out the rows the check refused. onWritten gets the count of
// the rows written so far.
func RunImport(
	ctx context.Context, connectionID int, session db.Session, plan load.Plan,
	dialect *query.Dialect, onWritten func(rows int),
) ImportRan {
	fail := func(problem string) ImportRan {
		return ImportRan{ConnectionID: connectionID, Problem: problem}
	}

	if session.ReadTransactionState() != db.TransactionNone {
		return fail(ImportTransactionProblem)
	}
	transactional := session.Capabilities().HasTransactions
	createdFirst := plan.CreatesTable && (dialect.CommitsDDL || !transactional)
	dropCreated := func(problem string) string {
		if !createdFirst {
			return problem
		}
		if _, err := session.RunQuery(context.WithoutCancel(ctx),
			"drop table "+dialect.BuildQualifiedName(plan.Table), 1, nil); err != nil {
			return problem + ", and the drop of the new table failed: " + db.DescribeError(err)
		}
		return problem
	}
	if createdFirst {
		if _, err := session.RunQuery(
			ctx, load.BuildCreateTable(plan, dialect), 1, nil); err != nil {
			return fail(db.DescribeError(err))
		}
		plan.CreatesTable = false
	}
	if !transactional {
		written, err := writeImportRows(ctx, session, plan, dialect, onWritten)
		if err != nil {
			return fail(dropCreated(db.DescribeError(err)))
		}
		return ImportRan{ConnectionID: connectionID, Written: written}
	}
	if err := session.BeginTransaction(ctx); err != nil {
		return fail(dropCreated(db.DescribeError(err)))
	}
	written, err := writeImportRows(ctx, session, plan, dialect, onWritten)
	if err != nil {
		// The rollback runs whatever stopped the import, so it takes its own context.
		if rollbackErr := session.RollbackTransaction(
			context.WithoutCancel(ctx)); rollbackErr != nil {
			return fail(dropCreated(db.DescribeError(err) + ", and the rollback failed: " +
				db.DescribeError(rollbackErr)))
		}
		return fail(dropCreated(db.DescribeError(err)))
	}
	if err := session.CommitTransaction(ctx); err != nil {
		return fail(dropCreated(db.DescribeError(err)))
	}
	return ImportRan{ConnectionID: connectionID, Written: written}
}
