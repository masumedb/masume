package mongo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/statement"
)

// ReadPage returns one page of a read. The page is a skip and a limit over the find the
// read composed.
func (session *mongoSession) ReadPage(
	ctx context.Context, read db.ComposedRead, window db.ReadWindow,
) (db.QueryResult, error) {
	if !read.Pageable {
		return session.RunQuery(ctx, read.Text, window.Limit, read.Params)
	}
	startedAt := time.Now()
	parsed, err := ReadStatement(read.Text)
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	plan, planErr := buildFindPlan(parsed)
	if planErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(planErr)
	}
	plan.skip += int64(window.Offset)

	bound, giveBack, holdErr := session.holdSession(ctx)
	if holdErr != nil {
		return db.QueryResult{}, holdErr
	}
	defer giveBack()

	documents, readErr := session.readCursor(bound, func() (*mongo.Cursor, error) {
		return session.readCollection(parsed).Find(
			bound, plan.filter, plan.buildFindOptions(window.Limit))
	})
	if readErr != nil {
		return db.QueryResult{}, session.noteServerFailure(readErr)
	}

	answered := BuildDocumentResult(documents, time.Since(startedAt), "find")
	return db.BuildCappedResult(db.CappedRead{
		Rows: answered.Rows, RowLimit: window.Limit, Columns: answered.Columns,
		HoldsResultSet: answered.HoldsResultSet,
		Elapsed:        time.Since(startedAt), Command: "find",
	}), nil
}

// CountRead counts the documents the read matches.
func (session *mongoSession) CountRead(
	ctx context.Context, read db.ComposedRead,
) (int64, bool, error) {
	if !read.Pageable {
		return 0, false, nil
	}
	parsed, err := ReadStatement(read.Text)
	if err != nil {
		return 0, false, db.WrapDatabaseError(err)
	}
	plan, planErr := buildFindPlan(parsed)
	if planErr != nil {
		return 0, false, db.WrapDatabaseError(planErr)
	}

	bound, giveBack, holdErr := session.holdSession(ctx)
	if holdErr != nil {
		return 0, false, holdErr
	}
	defer giveBack()

	counted, countErr := session.readCollection(parsed).CountDocuments(bound, plan.filter)
	if countErr != nil {
		return 0, false, session.noteServerFailure(db.WrapDatabaseError(countErr))
	}
	return counted, true, nil
}

// everyRow is the row limit that caps nothing, for a read that is written to a file
// rather than drawn.
const everyRow = -1

// StreamQuery exports a read result. Find and aggregation calls stream batches; other reads return one result.
func (session *mongoSession) StreamQuery(
	ctx context.Context, buffer string, _ []any, batchSize int,
	onBatch func(rows [][]any, columns []db.ResultColumn) error,
) (int64, error) {
	parsed, err := ReadStatement(buffer)
	if err != nil {
		return 0, db.WrapDatabaseError(err)
	}
	// An export runs the statement a second time, so only one that reads may be
	// repeated. A command is counted as a write, because a command can be anything.
	if resolveStatementRisk(buffer) != statement.RiskNone {
		return 0, db.NewDatabaseError(
			"only read statements can be exported")
	}
	if batchSize < 1 {
		batchSize = 1
	}

	bound, giveBack, holdErr := session.holdSession(ctx)
	if holdErr != nil {
		return 0, holdErr
	}
	defer giveBack()

	switch parsed.ReadMethod() {
	case "find", "findOne":
		plan, planErr := buildFindPlan(parsed)
		if planErr != nil {
			return 0, db.WrapDatabaseError(planErr)
		}
		return session.streamCursor(bound, batchSize, onBatch, func() (*mongo.Cursor, error) {
			return session.readCollection(parsed).Find(
				bound, plan.filter, plan.buildFindOptions(everyRow))
		})
	case "aggregate":
		pipeline, pipelineErr := ReadArray(parsed.Calls[0].ReadArgument(0))
		if pipelineErr != nil {
			return 0, db.WrapDatabaseError(pipelineErr)
		}
		return session.streamCursor(bound, batchSize, onBatch, func() (*mongo.Cursor, error) {
			return session.readCollection(parsed).Aggregate(bound, pipeline)
		})
	}

	answered, runErr := session.runStatement(bound, parsed, everyRow)
	if runErr != nil {
		return 0, session.noteServerFailure(runErr)
	}
	if len(answered.Rows) == 0 {
		return 0, nil
	}
	if batchErr := onBatch(answered.Rows, answered.Columns); batchErr != nil {
		return 0, batchErr
	}
	return int64(len(answered.Rows)), nil
}

// namedFieldLimit is how many left-out fields a message names before it counts the rest.
const namedFieldLimit = 5

// streamCursor exports document batches with the first batch columns. The final error lists fields absent from those columns.
func (session *mongoSession) streamCursor(
	ctx context.Context, batchSize int,
	onBatch func(rows [][]any, columns []db.ResultColumn) error,
	open func() (*mongo.Cursor, error),
) (int64, error) {
	cursor, err := open()
	if err != nil {
		return 0, db.WrapDatabaseError(err)
	}
	defer closeCursorWithTimeout(ctx, cursor)

	var columns []db.ResultColumn
	written := map[string]bool{}
	leftOut := []string{}
	batch := make([]bson.D, 0, batchSize)
	total := int64(0)

	write := func() error {
		if len(batch) == 0 {
			return nil
		}
		if columns == nil {
			columns = BuildDocumentColumns(batch)
			for _, column := range columns {
				written[column.Name] = true
			}
		}
		leftOut = append(leftOut, findLeftOutFields(batch, written)...)
		if batchErr := onBatch(BuildDocumentRows(batch, columns), columns); batchErr != nil {
			return batchErr
		}
		batch = batch[:0]
		return nil
	}

	for cursor.Next(ctx) {
		var document bson.D
		if decodeErr := cursor.Decode(&document); decodeErr != nil {
			return total, db.WrapDatabaseError(decodeErr)
		}
		batch = append(batch, document)
		total++
		if len(batch) < batchSize {
			continue
		}
		if writeErr := write(); writeErr != nil {
			return total, writeErr
		}
	}
	if cursorErr := cursor.Err(); cursorErr != nil {
		return total, db.WrapDatabaseError(cursorErr)
	}
	if writeErr := write(); writeErr != nil {
		return total, writeErr
	}
	if len(leftOut) > 0 {
		return total, buildLeftOutError(leftOut)
	}
	return total, nil
}

// findLeftOutFields returns the fields of these documents the header does not carry, each
// one once. It records them as it goes, so a later batch does not name them again.
func findLeftOutFields(documents []bson.D, written map[string]bool) []string {
	found := []string{}
	for _, document := range documents {
		for _, field := range document {
			if written[field.Key] {
				continue
			}
			written[field.Key] = true
			found = append(found, field.Key)
		}
	}
	return found
}

// buildLeftOutError reports omitted fields after the export callbacks complete.
func buildLeftOutError(leftOut []string) error {
	named := leftOut
	rest := 0
	if len(named) > namedFieldLimit {
		rest = len(named) - namedFieldLimit
		named = named[:namedFieldLimit]
	}
	written := strings.Join(named, ", ")
	if rest > 0 {
		written += fmt.Sprintf(", and %d more", rest)
	}
	return db.NewDatabaseError(
		"exported rows contain only the first batch columns; "+
			"later fields were omitted: %s", written)
}
