package mongo

import (
	"context"
	"sort"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/masumedb/masume/internal/db"
)

// RunQuery runs the statements of a buffer in order, and returns the result of the last
// one.
func (session *mongoSession) RunQuery(
	ctx context.Context, buffer string, rowLimit int, _ []any,
) (db.QueryResult, error) {
	startedAt := time.Now()
	written := session.Support.Language.SplitStatements(buffer)
	if len(written) == 0 {
		return db.QueryResult{Elapsed: time.Since(startedAt)}, nil
	}

	// Every statement is read before any of them runs, so a statement this client
	// cannot read never reaches a transaction and never aborts one.
	parsed := make([]Statement, 0, len(written))
	for _, one := range written {
		held, err := ReadStatement(one)
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		parsed = append(parsed, held)
	}

	bound, giveBack, holdErr := session.holdSession(ctx)
	if holdErr != nil {
		return db.QueryResult{}, holdErr
	}
	defer giveBack()

	answered := db.QueryResult{}
	for _, one := range parsed {
		held, runErr := session.runStatement(bound, one, rowLimit)
		if runErr != nil {
			return db.QueryResult{}, session.noteServerFailure(runErr)
		}
		answered = held
	}
	answered.Elapsed = time.Since(startedAt)
	return answered, nil
}

// runStatement runs one statement, by the call it makes.
func (session *mongoSession) runStatement(
	ctx context.Context, parsed Statement, rowLimit int,
) (db.QueryResult, error) {
	if parsed.Collection == "" {
		return session.runDatabaseCall(ctx, parsed)
	}
	return session.runCollectionCall(ctx, parsed, rowLimit)
}

// runDatabaseCall runs a call made on the database itself.
func (session *mongoSession) runDatabaseCall(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	database := session.readDatabase(parsed.Database)

	switch call.Name {
	case "runCommand", "adminCommand":
		command, err := ReadDocument(call.ReadArgument(0))
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		if call.Name == "adminCommand" {
			database = session.client.Database("admin")
		}
		return session.readCommandReply(ctx, database, command, call.Name)
	case "getCollectionNames":
		names, err := database.ListCollectionNames(ctx, bson.D{})
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		sort.Strings(names)
		rows := make([][]any, 0, len(names))
		for _, name := range names {
			rows = append(rows, []any{name})
		}
		return db.QueryResult{
			Columns: []db.ResultColumn{{Name: "collection", DataType: TypeString}},
			Rows:    rows, Command: call.Name,
		}, nil
	case "createCollection":
		name, err := ReadText(call.ReadArgument(0))
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		if createErr := database.CreateCollection(ctx, name); createErr != nil {
			return db.QueryResult{}, db.WrapDatabaseError(createErr)
		}
		return BuildValueResult("created", name, 0, call.Name), nil
	case "dropDatabase":
		if err := database.Drop(ctx); err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		return BuildValueResult("dropped", database.Name(), 0, call.Name), nil
	}
	return db.QueryResult{}, db.NewDatabaseError(
		"unsupported database call: %s", call.Name)
}

// readCommandReply runs one command and returns its reply as a result.
func (session *mongoSession) readCommandReply(
	ctx context.Context, database *mongo.Database, command bson.D, name string,
) (db.QueryResult, error) {
	var reply bson.D
	if err := database.RunCommand(ctx, command).Decode(&reply); err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	return BuildDocumentResult([]bson.D{reply}, 0, name), nil
}

// runCollectionCall runs a call made on one collection.
func (session *mongoSession) runCollectionCall(
	ctx context.Context, parsed Statement, rowLimit int,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	collection := session.readCollection(parsed)

	switch call.Name {
	case "find", "findOne":
		return session.readFind(ctx, parsed, rowLimit)
	case "aggregate":
		return session.readAggregate(ctx, parsed, rowLimit)
	case "countDocuments", "count":
		return session.readCount(ctx, parsed)
	case "estimatedDocumentCount":
		counted, err := collection.EstimatedDocumentCount(ctx)
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		return BuildValueResult("count", counted, 0, call.Name), nil
	case "distinct":
		return session.readDistinct(ctx, parsed, rowLimit)
	case "getIndexes":
		return session.readIndexDocuments(ctx, parsed)
	case "insertOne", "insertMany", "insert":
		return session.writeInsert(ctx, parsed)
	case "updateOne", "updateMany", "replaceOne":
		return session.writeUpdate(ctx, parsed)
	case "deleteOne", "deleteMany", "remove":
		return session.writeDelete(ctx, parsed)
	case "findOneAndUpdate", "findOneAndReplace", "findOneAndDelete":
		return session.writeFindAnd(ctx, parsed)
	case "createIndex":
		return session.writeCreateIndex(ctx, parsed)
	case "dropIndex":
		name, err := ReadText(call.ReadArgument(0))
		if err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		if dropErr := collection.Indexes().DropOne(ctx, name); dropErr != nil {
			return db.QueryResult{}, db.WrapDatabaseError(dropErr)
		}
		return BuildValueResult("dropped", name, 0, call.Name), nil
	case "drop":
		if err := collection.Drop(ctx); err != nil {
			return db.QueryResult{}, db.WrapDatabaseError(err)
		}
		return BuildValueResult("dropped", parsed.Collection, 0, call.Name), nil
	}
	return db.QueryResult{}, db.NewDatabaseError(
		"unsupported collection call: %s", call.Name)
}

// findPlan is a find with everything the chained calls added to it.
type findPlan struct {
	filter     bson.D
	projection bson.D
	sort       bson.D
	limit      int64
	hasLimit   bool
	skip       int64
}

// buildFindPlan reads a find and the calls chained onto it.
func buildFindPlan(parsed Statement) (findPlan, error) {
	call := parsed.Calls[0]
	plan := findPlan{}

	filter, err := ReadDocument(call.ReadArgument(0))
	if err != nil {
		return plan, err
	}
	plan.filter = filter

	if written := call.ReadArgument(1); written != "" {
		projection, projectionErr := ReadDocument(written)
		if projectionErr != nil {
			return plan, projectionErr
		}
		plan.projection = projection
	}
	if call.Name == "findOne" {
		plan.limit, plan.hasLimit = 1, true
	}

	for _, chained := range parsed.Calls[1:] {
		if err := plan.take(chained); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// take reads one chained call into the plan.
func (plan *findPlan) take(call MethodCall) error {
	switch call.Name {
	case "sort":
		held, err := ReadDocument(call.ReadArgument(0))
		if err != nil {
			return err
		}
		plan.sort = held
	case "projection":
		held, err := ReadDocument(call.ReadArgument(0))
		if err != nil {
			return err
		}
		plan.projection = held
	case "limit":
		held, err := readNumber(call.ReadArgument(0))
		if err != nil {
			return err
		}
		plan.limit, plan.hasLimit = held, true
	case "skip":
		held, err := readNumber(call.ReadArgument(0))
		if err != nil {
			return err
		}
		plan.skip = held
	case "pretty", "toArray", "batchSize", "hint", "allowDiskUse", "collation":
		// These change how a reply is printed or read, and the grid prints it itself.
	default:
		return newSyntaxError("unsupported find modifier: " + call.Name)
	}
	return nil
}

// readNumber reads an argument that is a whole number.
func readNumber(written string) (int64, error) {
	value, err := ReadValue(written)
	if err != nil {
		return 0, err
	}
	switch held := value.(type) {
	case int32:
		return int64(held), nil
	case int64:
		return held, nil
	case float64:
		return int64(held), nil
	}
	return 0, newSyntaxError("this argument must be a number")
}

// buildFindOptions returns the options the plan asks the server for, capped at the rows
// the caller wants.
func (plan findPlan) buildFindOptions(rowLimit int) *options.FindOptionsBuilder {
	held := options.Find()
	if plan.sort != nil {
		held.SetSort(plan.sort)
	}
	if plan.projection != nil {
		held.SetProjection(plan.projection)
	}
	if plan.skip > 0 {
		held.SetSkip(plan.skip)
	}
	if limit, capped := plan.resolveLimit(rowLimit); capped {
		held.SetLimit(limit)
	}
	return held
}

// resolveLimit returns the number of documents to ask for: the lower of what the
// statement asked for and what the caller has room to draw.
func (plan findPlan) resolveLimit(rowLimit int) (int64, bool) {
	wanted := int64(0)
	if rowLimit > 0 {
		wanted = int64(db.ReadOverscanRowLimit(rowLimit))
	}
	switch {
	case plan.hasLimit && wanted > 0:
		return min(plan.limit, wanted), true
	case plan.hasLimit:
		return plan.limit, true
	case wanted > 0:
		return wanted, true
	}
	return 0, false
}

// readFind runs a find and returns the documents it read.
func (session *mongoSession) readFind(
	ctx context.Context, parsed Statement, rowLimit int,
) (db.QueryResult, error) {
	plan, err := buildFindPlan(parsed)
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	documents, readErr := session.readCursor(ctx, func() (*mongo.Cursor, error) {
		return session.readCollection(parsed).Find(
			ctx, plan.filter, plan.buildFindOptions(rowLimit))
	})
	if readErr != nil {
		return db.QueryResult{}, readErr
	}

	answered := BuildDocumentResult(documents, 0, parsed.ReadMethod())
	return db.BuildCappedResult(db.CappedRead{
		Rows: answered.Rows, RowLimit: rowLimit, Columns: answered.Columns,
		HoldsResultSet: answered.HoldsResultSet,
		Command:        parsed.ReadMethod(),
	}), nil
}

// readAggregate runs a pipeline and returns the documents it read.
func (session *mongoSession) readAggregate(
	ctx context.Context, parsed Statement, rowLimit int,
) (db.QueryResult, error) {
	pipeline, err := ReadArray(parsed.Calls[0].ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	documents, readErr := session.readCursorUpTo(ctx, rowLimit, func() (*mongo.Cursor, error) {
		return session.readCollection(parsed).Aggregate(ctx, pipeline)
	})
	if readErr != nil {
		return db.QueryResult{}, readErr
	}

	answered := BuildDocumentResult(documents, 0, "aggregate")
	return db.BuildCappedResult(db.CappedRead{
		Rows: answered.Rows, RowLimit: rowLimit, Columns: answered.Columns,
		HoldsResultSet: answered.HoldsResultSet,
		Command:        "aggregate",
	}), nil
}

// readCount counts the documents a filter matches.
func (session *mongoSession) readCount(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	filter, err := ReadDocument(parsed.Calls[0].ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	counted, countErr := session.readCollection(parsed).CountDocuments(ctx, filter)
	if countErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(countErr)
	}
	return BuildValueResult("count", counted, 0, parsed.ReadMethod()), nil
}

// readDistinct returns the values one field holds.
func (session *mongoSession) readDistinct(
	ctx context.Context, parsed Statement, rowLimit int,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	field, err := ReadText(call.ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	filter, filterErr := ReadDocument(call.ReadArgument(1))
	if filterErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(filterErr)
	}

	var values bson.A
	if decodeErr := session.readCollection(parsed).
		Distinct(ctx, field, filter).Decode(&values); decodeErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(decodeErr)
	}

	rows := make([][]any, 0, len(values))
	held := ""
	for _, value := range values {
		held = joinTypes(held, ReadValueType(value))
		rows = append(rows, []any{FormatValue(value)})
	}
	return db.BuildCappedResult(db.CappedRead{
		Rows: rows, RowLimit: rowLimit, Command: "distinct",
		Columns: []db.ResultColumn{{Name: field, DataType: held}},
	}), nil
}

// readCursorUpTo reads the documents a cursor returns, and stops one document after the
// row limit. A pipeline answers with as many documents as it wants, and a cursor read to
// its end holds every one of them in memory. A row limit below zero reads them all.
func (session *mongoSession) readCursorUpTo(
	ctx context.Context, rowLimit int, open func() (*mongo.Cursor, error),
) ([]bson.D, error) {
	if rowLimit < 0 {
		return session.readCursor(ctx, open)
	}
	cursor, err := open()
	if err != nil {
		return nil, db.WrapDatabaseError(err)
	}
	defer closeCursorWithTimeout(ctx, cursor)

	wanted := db.ReadOverscanRowLimit(rowLimit)
	documents := []bson.D{}
	for len(documents) < wanted && cursor.Next(ctx) {
		document := bson.D{}
		if decodeErr := cursor.Decode(&document); decodeErr != nil {
			return nil, db.WrapDatabaseError(decodeErr)
		}
		documents = append(documents, document)
	}
	if cursorErr := cursor.Err(); cursorErr != nil {
		return nil, db.WrapDatabaseError(cursorErr)
	}
	return documents, nil
}

// readCursor reads every document a cursor returns.
func (session *mongoSession) readCursor(
	ctx context.Context, open func() (*mongo.Cursor, error),
) ([]bson.D, error) {
	cursor, err := open()
	if err != nil {
		return nil, db.WrapDatabaseError(err)
	}
	defer closeCursorWithTimeout(ctx, cursor)

	documents := []bson.D{}
	if allErr := cursor.All(ctx, &documents); allErr != nil {
		return nil, db.WrapDatabaseError(allErr)
	}
	return documents, nil
}
