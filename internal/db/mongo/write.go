package mongo

import (
	"context"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/masumedb/masume/internal/db"
)

// writeInsert writes one document or a list of them.
func (session *mongoSession) writeInsert(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	value, err := ReadValue(call.ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	collection := session.readCollection(parsed)

	if documents, isList := value.(bson.A); isList {
		answered, insertErr := collection.InsertMany(ctx, documents)
		if insertErr != nil {
			return db.QueryResult{}, db.WrapDatabaseError(insertErr)
		}
		return buildWriteResult(call.Name, int64(len(answered.InsertedIDs))), nil
	}
	if _, insertErr := collection.InsertOne(ctx, value); insertErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(insertErr)
	}
	return buildWriteResult(call.Name, 1), nil
}

// writeUpdate writes the documents a filter matches.
func (session *mongoSession) writeUpdate(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	filter, err := ReadDocument(call.ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	change, changeErr := ReadValue(call.ReadArgument(1))
	if changeErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(changeErr)
	}
	collection := session.readCollection(parsed)

	var answered *mongo.UpdateResult
	var updateErr error
	switch call.Name {
	case "updateMany":
		answered, updateErr = collection.UpdateMany(ctx, filter, change)
	case "replaceOne":
		answered, updateErr = collection.ReplaceOne(ctx, filter, change)
	default:
		answered, updateErr = collection.UpdateOne(ctx, filter, change)
	}
	if updateErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(updateErr)
	}
	return buildWriteResult(call.Name, answered.ModifiedCount+answered.UpsertedCount), nil
}

// writeDelete removes the documents a filter matches.
func (session *mongoSession) writeDelete(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	filter, err := ReadDocument(call.ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	collection := session.readCollection(parsed)

	var answered *mongo.DeleteResult
	var deleteErr error
	if call.Name == "deleteOne" || readsJustOne(call) {
		answered, deleteErr = collection.DeleteOne(ctx, filter)
	} else {
		answered, deleteErr = collection.DeleteMany(ctx, filter)
	}
	if deleteErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(deleteErr)
	}
	return buildWriteResult(call.Name, answered.DeletedCount), nil
}

// readsJustOne is true where a `remove` was asked to remove one document. The second
// argument of the call is the `justOne` of the old shell, which is either the flag itself
// or a document that holds it. A remove that names neither removes every match.
func readsJustOne(call MethodCall) bool {
	if call.Name != "remove" {
		return false
	}
	written := strings.TrimSpace(call.ReadArgument(1))
	if written == "" {
		return false
	}
	value, err := ReadValue(written)
	if err != nil {
		return false
	}
	if flag, isFlag := value.(bool); isFlag {
		return flag
	}
	document, isDocument := value.(bson.D)
	if !isDocument {
		return false
	}
	for _, element := range document {
		if element.Key == "justOne" {
			flag, isFlag := element.Value.(bool)
			return isFlag && flag
		}
	}
	return false
}

// writeFindAnd writes one document and returns the document itself.
func (session *mongoSession) writeFindAnd(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	filter, err := ReadDocument(call.ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	collection := session.readCollection(parsed)

	var answered *mongo.SingleResult
	switch call.Name {
	case "findOneAndDelete":
		answered = collection.FindOneAndDelete(ctx, filter)
	default:
		change, changeErr := ReadValue(call.ReadArgument(1))
		if changeErr != nil {
			return db.QueryResult{}, db.WrapDatabaseError(changeErr)
		}
		if call.Name == "findOneAndReplace" {
			answered = collection.FindOneAndReplace(ctx, filter, change)
		} else {
			answered = collection.FindOneAndUpdate(ctx, filter, change)
		}
	}

	var document bson.D
	if decodeErr := answered.Decode(&document); decodeErr != nil {
		if decodeErr == mongo.ErrNoDocuments {
			return BuildDocumentResult(nil, 0, call.Name), nil
		}
		return db.QueryResult{}, db.WrapDatabaseError(decodeErr)
	}
	return BuildDocumentResult([]bson.D{document}, 0, call.Name), nil
}

// writeCreateIndex builds one index over the keys the call names.
func (session *mongoSession) writeCreateIndex(
	ctx context.Context, parsed Statement,
) (db.QueryResult, error) {
	call := parsed.Calls[0]
	keys, err := ReadDocument(call.ReadArgument(0))
	if err != nil {
		return db.QueryResult{}, db.WrapDatabaseError(err)
	}
	model := mongo.IndexModel{Keys: keys}
	if written := call.ReadArgument(1); written != "" {
		settings, settingsErr := ReadDocument(written)
		if settingsErr != nil {
			return db.QueryResult{}, db.WrapDatabaseError(settingsErr)
		}
		model.Options = buildIndexOptions(settings)
	}

	name, createErr := session.readCollection(parsed).Indexes().CreateOne(ctx, model)
	if createErr != nil {
		return db.QueryResult{}, db.WrapDatabaseError(createErr)
	}
	return BuildValueResult("created", name, 0, call.Name), nil
}

// buildIndexOptions reads the settings of an index that this client passes on.
func buildIndexOptions(settings bson.D) *options.IndexOptionsBuilder {
	held := options.Index()
	for _, field := range settings {
		switch field.Key {
		case "name":
			if name, isText := field.Value.(string); isText {
				held.SetName(name)
			}
		case "unique":
			if unique, isBool := field.Value.(bool); isBool {
				held.SetUnique(unique)
			}
		case "sparse":
			if sparse, isBool := field.Value.(bool); isBool {
				held.SetSparse(sparse)
			}
		}
	}
	return held
}

// buildWriteResult returns what a write changed, which is a count and no rows.
func buildWriteResult(command string, affected int64) db.QueryResult {
	return db.QueryResult{Command: command, Affected: affected, HasAffected: true}
}
