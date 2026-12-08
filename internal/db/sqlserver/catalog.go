package sqlserver

import (
	"context"
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query"
)

// ListSchemas returns the schemas of the connected database, including one that holds
// nothing. The catalog views of the server are of one database, so the list is of that
// database.
func (session *sqlserverSession) ListSchemas(ctx context.Context) ([]string, error) {
	rows, _, err := session.ReadNamedRows(ctx, listSchemasSQL)
	if err != nil {
		return nil, err
	}
	schemas := make([]string, 0, len(rows))
	for _, row := range rows {
		if name := db.ReadAnyText(row["name"]); name != "" {
			schemas = append(schemas, name)
		}
	}
	return schemas, nil
}

// ListDatabases returns the online databases of the server the login can open.
func (session *sqlserverSession) ListDatabases(ctx context.Context) ([]string, error) {
	rows, _, err := session.ReadNamedRows(ctx, listDatabasesSQL)
	if err != nil {
		return nil, err
	}
	return db.ReadNameColumn(rows), nil
}

func (session *sqlserverSession) ListTables(ctx context.Context) ([]db.TableRef, error) {
	rows, _, err := session.ReadNamedRows(ctx, listTablesSQL)
	if err != nil {
		return nil, err
	}
	tables := make([]db.TableRef, 0, len(rows))
	for _, row := range rows {
		tables = append(tables, db.TableRef{
			Schema: db.ReadAnyText(row["schema"]), Name: db.ReadAnyText(row["name"]),
			Kind:          MapRelationKind(row["kind"]),
			EstimatedRows: db.ReadNonNegativeCount(row["estimated_rows"]),
		})
	}
	return tables, nil
}

func (session *sqlserverSession) ListRoles(ctx context.Context) ([]db.DbRole, error) {
	rows, _, err := session.ReadNamedRows(ctx, listRolesSQL)
	if err != nil {
		return nil, err
	}
	roles := make([]db.DbRole, 0, len(rows))
	for _, row := range rows {
		roles = append(roles, db.DbRole{
			Name: db.ReadAnyText(row["name"]), Detail: db.ReadAnyText(row["detail"]),
		})
	}
	return roles, nil
}

func (session *sqlserverSession) ListSchemaObjects(
	ctx context.Context,
) ([]db.SchemaObject, error) {
	routineRows, _, err := session.ReadNamedRows(ctx, listRoutinesSQL)
	if err != nil {
		return nil, db.WrapDatabaseOperation("reading the routines", err)
	}
	sequenceRows, _, sequenceErr := session.ReadNamedRows(ctx, listSequencesSQL)
	if sequenceErr != nil {
		return nil, db.WrapDatabaseOperation("reading the sequences", sequenceErr)
	}
	typeRows, _, typeErr := session.ReadNamedRows(ctx, listTypesSQL)
	if typeErr != nil {
		return nil, db.WrapDatabaseOperation("reading the types", typeErr)
	}
	triggerRows, _, triggerErr := session.ReadNamedRows(ctx, listTriggersSQL)
	if triggerErr != nil {
		return nil, db.WrapDatabaseOperation("reading the triggers", triggerErr)
	}

	objects := make([]db.SchemaObject, 0,
		len(routineRows)+len(sequenceRows)+len(typeRows)+len(triggerRows))
	for _, row := range routineRows {
		schema := db.ReadAnyText(row["schema"])
		name := db.ReadAnyText(row["name"])
		kind := RoutineFunction
		detail := db.ReadAnyText(row["detail"])
		if db.ReadAnyText(row["routine_kind"]) == string(RoutineProcedure) {
			kind = RoutineProcedure
			detail = string(RoutineProcedure)
		}
		objects = append(objects, db.SchemaObject{
			Schema: schema, Name: name, Kind: db.ObjectFunction, Detail: detail,
			Identity: BuildRoutineIdentity(kind, schema, name),
		})
	}
	objects = append(objects,
		readPlainObjects(sequenceRows, db.ObjectSequence)...)
	objects = append(objects, readPlainObjects(typeRows, db.ObjectType)...)
	for _, row := range triggerRows {
		schema := db.ReadAnyText(row["schema"])
		name := db.ReadAnyText(row["name"])
		objects = append(objects, db.SchemaObject{
			Schema: schema, Name: name, Kind: db.ObjectTrigger,
			Detail: db.ReadAnyText(row["detail"]), Events: db.ReadAnyText(row["events"]),
			Identity: schema + "." + name,
		})
	}
	return objects, nil
}

// readPlainObjects reads the objects of one kind that carry a schema, a name and a detail.
func readPlainObjects(
	rows []map[string]any, kind db.SchemaObjectKind,
) []db.SchemaObject {
	objects := make([]db.SchemaObject, 0, len(rows))
	for _, row := range rows {
		schema := db.ReadAnyText(row["schema"])
		name := db.ReadAnyText(row["name"])
		objects = append(objects, db.SchemaObject{
			Schema: schema, Name: name, Kind: kind,
			Detail: db.ReadAnyText(row["detail"]), Identity: schema + "." + name,
		})
	}
	return objects
}

func (session *sqlserverSession) DescribeTable(
	ctx context.Context, table db.TableRef,
) (db.TableDetail, error) {
	target := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	columnRows, _, err := session.ReadNamedRows(ctx, describeColumnsSQL, target)
	if err != nil {
		return db.TableDetail{}, err
	}
	keyRows, _, keyErr := session.ReadNamedRows(ctx, describeForeignKeysSQL, target)
	if keyErr != nil {
		return db.TableDetail{}, keyErr
	}

	columns := make([]db.ColumnDetail, 0, len(columnRows))
	for _, row := range columnRows {
		column := db.ColumnDetail{
			Name: db.ReadAnyText(row["name"]), DataType: db.ReadAnyText(row["data_type"]),
			Nullable:     readFlag(row["nullable"]),
			IsPrimaryKey: readFlag(row["is_primary_key"]),
			// A computed column and an identity column both refuse a value of the client.
			IsGenerated:      readFlag(row["is_generated"]),
			IsIdentityAlways: readFlag(row["is_identity_always"]),
		}
		if row["default_value"] != nil {
			column.DefaultValue = db.ReadAnyText(row["default_value"])
			column.HasDefault = true
		}
		columns = append(columns, column)
	}

	keys := make([]db.ForeignKey, 0, len(keyRows))
	for _, row := range keyRows {
		keys = append(keys, ReadForeignKey(row))
	}
	return db.TableDetail{Table: table, Columns: columns, ForeignKeys: keys}, nil
}

func (session *sqlserverSession) ListRelationships(
	ctx context.Context,
) ([]db.Relationship, error) {
	rows, _, err := session.ReadNamedRows(ctx, listRelationshipsSQL)
	if err != nil {
		return nil, err
	}
	return readRelationships(rows), nil
}

func (session *sqlserverSession) ListTableTriggers(
	ctx context.Context, table db.TableRef,
) ([]db.SchemaObject, error) {
	target := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, _, err := session.ReadNamedRows(ctx, listTableTriggersSQL, target)
	if err != nil {
		return nil, db.WrapDatabaseOperation("reading the triggers", err)
	}
	triggers := make([]db.SchemaObject, 0, len(rows))
	for _, row := range rows {
		schema := db.ReadAnyText(row["schema"])
		name := db.ReadAnyText(row["name"])
		triggers = append(triggers, db.SchemaObject{
			Schema: schema, Name: name, Kind: db.ObjectTrigger,
			Detail: db.ReadAnyText(row["detail"]), Events: db.ReadAnyText(row["events"]),
			Identity: schema + "." + name,
		})
	}
	return triggers, nil
}

func (session *sqlserverSession) ListTableReferrers(
	ctx context.Context, table db.TableRef,
) ([]db.Relationship, error) {
	target := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, _, err := session.ReadNamedRows(ctx, listTableReferrersSQL, target)
	if err != nil {
		return nil, err
	}
	return readRelationships(rows), nil
}

func readRelationships(rows []map[string]any) []db.Relationship {
	relationships := make([]db.Relationship, 0, len(rows))
	for _, row := range rows {
		relationships = append(relationships, db.Relationship{
			ForeignKey: ReadForeignKey(row),
			Schema:     db.ReadAnyText(row["schema"]), Table: db.ReadAnyText(row["table"]),
		})
	}
	return relationships
}

func (session *sqlserverSession) ListIndexes(
	ctx context.Context, table db.TableRef,
) ([]db.IndexDetail, error) {
	target := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, _, err := session.ReadNamedRows(ctx, listIndexesSQL, target)
	if err != nil {
		return nil, err
	}
	indexes := make([]db.IndexDetail, 0, len(rows))
	for _, row := range rows {
		name := db.ReadAnyText(row["name"])
		isPrimary := readFlag(row["is_primary"])
		isUnique := readFlag(row["is_unique"])
		indexes = append(indexes, db.IndexDetail{
			Name: name, IsUnique: isUnique, IsPrimary: isPrimary,
			Definition: db.RenderIndexDefinition(
				table, name, isPrimary, isUnique, row["columns"], session.Support.Dialect),
		})
	}
	return indexes, nil
}

func (session *sqlserverSession) ListConstraints(
	ctx context.Context, table db.TableRef,
) ([]db.ConstraintDetail, error) {
	target := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, _, err := session.ReadNamedRows(ctx, listConstraintsSQL, target)
	if err != nil {
		return nil, err
	}
	constraints := make([]db.ConstraintDetail, 0, len(rows))
	for _, row := range rows {
		kind := MapConstraintKind(row["type"])
		constraints = append(constraints, db.ConstraintDetail{
			Name: db.ReadAnyText(row["name"]), Kind: kind,
			Definition: db.RenderConstraintDefinition(kind, row),
		})
	}
	return constraints, nil
}

// BuildTableDDL returns the statement of a view as the server stored it, and builds the
// statement of a table from the catalog.
func (session *sqlserverSession) BuildTableDDL(
	ctx context.Context, table db.TableRef,
) ([]string, error) {
	if table.Kind == db.RelationView || table.Kind == db.RelationMaterializedView {
		return session.readObjectDefinition(ctx, table.Name,
			session.Support.Dialect.BuildQualifiedName(table.Qualified()))
	}
	detail, err := session.DescribeTable(ctx, table)
	if err != nil {
		return nil, db.WrapDatabaseOperation("reading the columns", err)
	}
	indexes, indexErr := session.ListIndexes(ctx, table)
	if indexErr != nil {
		return nil, db.WrapDatabaseOperation("reading the indexes", indexErr)
	}
	constraints, constraintErr := session.ListConstraints(ctx, table)
	if constraintErr != nil {
		return nil, db.WrapDatabaseOperation("reading the constraints", constraintErr)
	}
	return db.RenderTableDDL(detail, indexes, constraints, session.Support.Dialect, true), nil
}

// BuildObjectDDL returns the statement that made the object, which the server keeps for a
// routine, a trigger and a view. The statement of a sequence is built from the catalog.
func (session *sqlserverSession) BuildObjectDDL(
	ctx context.Context, object db.SchemaObject,
) ([]string, error) {
	target := session.Support.Dialect.BuildQualifiedName(
		query.QualifiedName{Schema: object.Schema, Name: object.Name})
	if object.Kind == db.ObjectSequence {
		return session.buildSequenceDDL(ctx, object.Name, target)
	}
	return session.readObjectDefinition(ctx, string(object.Kind)+" "+object.Name, target)
}

// buildSequenceDDL builds the CREATE SEQUENCE of one sequence from the catalog.
func (session *sqlserverSession) buildSequenceDDL(
	ctx context.Context, name, target string,
) ([]string, error) {
	rows, _, err := session.ReadNamedRows(ctx, readSequenceSQL, target)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return db.BuildMissingDefinition(string(db.ObjectSequence) + " " + name), nil
	}
	row := rows[0]
	dataType := db.ReadAnyText(row["type_name"])
	if row["precision"] != nil {
		dataType += "(" + db.ReadAnyText(row["precision"]) + ", 0)"
	}
	cycle := "NO CYCLE"
	if readFlag(row["is_cycling"]) {
		cycle = "CYCLE"
	}
	cache := "NO CACHE"
	if readFlag(row["is_cached"]) {
		cache = "CACHE"
		if row["cache_size"] != nil {
			cache += " " + db.ReadAnyText(row["cache_size"])
		}
	}
	return []string{
		"CREATE SEQUENCE " + target,
		"  AS " + dataType,
		"  START WITH " + db.ReadAnyText(row["start_value"]),
		"  INCREMENT BY " + db.ReadAnyText(row["increment"]),
		"  MINVALUE " + db.ReadAnyText(row["minimum_value"]),
		"  MAXVALUE " + db.ReadAnyText(row["maximum_value"]),
		"  " + cycle,
		"  " + cache,
	}, nil
}

// ListSequenceValues returns a RESTART for each sequence named. A table owns no sequence on
// SQL Server.
func (session *sqlserverSession) ListSequenceValues(
	ctx context.Context, sequences, _ []query.QualifiedName,
) ([]db.SequenceValue, error) {
	if len(sequences) == 0 {
		return nil, nil
	}
	probe, _, err := session.ReadNamedRows(ctx, hasLastUsedValueSQL)
	if err != nil {
		return nil, err
	}
	hasLastUsedValue := len(probe) > 0 && probe[0]["length"] != nil
	rows, _, err := session.ReadNamedRows(ctx, buildListSequenceValuesSQL(hasLastUsedValue))
	if err != nil {
		return nil, err
	}
	values := []db.SequenceValue{}
	for _, row := range rows {
		named := query.QualifiedName{
			Schema: db.ReadAnyText(row["schema"]), Name: db.ReadAnyText(row["name"]),
		}
		if !slices.Contains(sequences, named) {
			continue
		}
		target := session.Support.Dialect.BuildQualifiedName(named)
		statement := "ALTER SEQUENCE " + target + " RESTART WITH " +
			db.ReadAnyText(row["restart_value"]) + ";"
		if readFlag(row["is_exhausted"]) {
			statement += "\nSELECT NEXT VALUE FOR " + target + ";"
		}
		values = append(values, db.SequenceValue{
			Schema: named.Schema, Name: named.Name, Statement: statement,
		})
	}
	return values, nil
}

// readObjectDefinition reads the stored statement of one object back.
func (session *sqlserverSession) readObjectDefinition(
	ctx context.Context, named, target string,
) ([]string, error) {
	rows, _, err := session.ReadNamedRows(ctx, readObjectDefinitionSQL, target)
	if err != nil {
		return nil, err
	}
	definition := ""
	if len(rows) > 0 {
		definition = strings.TrimSpace(db.ReadAnyText(rows[0]["definition"]))
	}
	if definition == "" {
		return db.BuildMissingDefinition(named), nil
	}
	return strings.Split(definition, "\n"), nil
}
