package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/result"
)

// CheckStatement asks the server to describe the statement without executing the statement.
func (session *postgresSession) CheckStatement(
	ctx context.Context, sql string,
) (db.StatementProblem, bool) {
	// PostgreSQL parse errors abort an open transaction. Background checks skip open transactions.
	if session.transaction.ReadState() != db.TransactionNone {
		return db.StatementProblem{}, false
	}
	if strings.TrimSpace(sql) == "" || db.HoldsSeveralCommands(sql, session.Support.Dialect.Syntax) {
		return db.StatementProblem{}, false
	}

	giveBack, waitErr := session.sideQueue.Take(ctx)
	if waitErr != nil {
		return db.StatementProblem{}, false
	}
	defer giveBack()

	connection, err := session.side.Read()
	if err != nil {
		return db.StatementProblem{}, false
	}

	if _, prepareErr := connection.PgConn().Prepare(ctx, "", sql, nil); prepareErr != nil {
		if reported, ok := errors.AsType[*pgconn.PgError](prepareErr); ok {
			return ReadStatementProblem(reported.Code, reported.Message, int(reported.Position))
		}
		return db.StatementProblem{}, false
	}
	return db.StatementProblem{}, false
}

// readRows returns a catalog read as rows keyed by column name.
func (session *postgresSession) readRows(
	ctx context.Context, sql string, params ...any,
) ([]map[string]any, error) {
	connection, giveBack, err := session.holdCatalog(ctx)
	if err != nil {
		return nil, err
	}
	defer giveBack()

	endGuard, guardErr := session.guardUserTransaction(ctx, connection)
	if guardErr != nil {
		return nil, guardErr
	}
	read, readErr := readNamedRows(ctx, connection, sql, params...)
	endGuard(readErr != nil)
	return read, readErr
}

// guardUserTransaction sets a savepoint before a catalog read that runs inside the user
// transaction, and returns the function that ends it. A failed read rolls back to the
// savepoint, and the user transaction stays usable.
func (session *postgresSession) guardUserTransaction(
	ctx context.Context, connection *pgx.Conn,
) (func(failed bool), error) {
	if connection != session.connection || session.flavour.RefusesSavepoints {
		return func(bool) {}, nil
	}
	if _, err := connection.Exec(ctx, "savepoint masume_catalog"); err != nil {
		return nil, err
	}
	return func(failed bool) {
		ending := context.WithoutCancel(ctx)
		if failed {
			_, _ = connection.Exec(ending, "rollback to savepoint masume_catalog")
		}
		_, _ = connection.Exec(ending, "release savepoint masume_catalog")
	}, nil
}

// readNamedRows reads a result as rows keyed by column name.
func readNamedRows(
	ctx context.Context, connection *pgx.Conn, sql string, params ...any,
) ([]map[string]any, error) {
	rows, queryErr := connection.Query(ctx, sql, params...)
	if queryErr != nil {
		return nil, queryErr
	}
	defer rows.Close()

	names := make([]string, 0, len(rows.FieldDescriptions()))
	for _, field := range rows.FieldDescriptions() {
		names = append(names, field.Name)
	}

	read := []map[string]any{}
	for rows.Next() {
		values, valueErr := rows.Values()
		if valueErr != nil {
			return nil, valueErr
		}
		row := map[string]any{}
		for at, name := range names {
			if at < len(values) {
				row[name] = values[at]
			}
		}
		read = append(read, row)
	}
	return read, rows.Err()
}

// ListSchemas returns the schemas of the connected database, including one that holds
// nothing. A PostgreSQL connection reads one database, so the list is of that database.
func (session *postgresSession) ListSchemas(ctx context.Context) ([]string, error) {
	rows, err := session.readRows(ctx, listSchemasSQL)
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

// ListDatabases returns the databases of the server.
func (session *postgresSession) ListDatabases(ctx context.Context) ([]string, error) {
	rows, err := session.readRows(ctx, listDatabasesSQL)
	if err != nil {
		return nil, err
	}
	return db.ReadNameColumn(rows), nil
}

func (session *postgresSession) ListTables(ctx context.Context) ([]db.TableRef, error) {
	rows, err := session.readRows(ctx, listTablesSQL)
	if err != nil {
		return nil, err
	}
	tables := make([]db.TableRef, 0, len(rows))
	for _, row := range rows {
		tables = append(tables, db.TableRef{
			Schema: db.ReadAnyText(row["schema"]), Name: db.ReadAnyText(row["name"]),
			Kind: MapRelationKind(row["kind"]), EstimatedRows: db.ReadNonNegativeCount(row["estimated_rows"]),
		})
	}
	return tables, nil
}

func (session *postgresSession) ListRoles(ctx context.Context) ([]db.DbRole, error) {
	rows, err := session.readRows(ctx, listRolesSQL)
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

func (session *postgresSession) ListSchemaObjects(ctx context.Context) ([]db.SchemaObject, error) {
	rows, err := session.readRows(ctx, listSchemaObjectsSQL)
	if err != nil {
		return nil, err
	}
	objects := make([]db.SchemaObject, 0, len(rows))
	for _, row := range rows {
		kind := db.ReadAnyText(row["kind"])
		if !db.IsSchemaObjectKind(kind) {
			continue
		}
		objects = append(objects, db.SchemaObject{
			Schema: db.ReadAnyText(row["schema"]), Name: db.ReadAnyText(row["name"]),
			Kind: db.SchemaObjectKind(kind), Detail: db.ReadAnyText(row["detail"]),
			Events: db.ReadAnyText(row["events"]), Identity: db.ReadAnyText(row["identity"]),
			IsDependent: row["is_dependent"] == true,
		})
	}
	return objects, nil
}

func (session *postgresSession) ListSequenceValues(
	ctx context.Context, sequences, tables []query.QualifiedName,
) ([]db.SequenceValue, error) {
	if session.flavour.ListSequenceValuesStatement == "" {
		return nil, nil
	}
	sequenceSchemas, sequenceNames := splitQualifiedNames(sequences)
	tableSchemas, tableNames := splitQualifiedNames(tables)
	rows, err := session.readRows(ctx, session.flavour.ListSequenceValuesStatement,
		sequenceSchemas, sequenceNames, tableSchemas, tableNames)
	if err != nil {
		return nil, err
	}
	values := make([]db.SequenceValue, 0, len(rows))
	for _, row := range rows {
		values = append(values, db.SequenceValue{
			Schema: db.ReadAnyText(row["schema"]), Name: db.ReadAnyText(row["name"]),
			Table: query.QualifiedName{
				Schema: db.ReadAnyText(row["table_schema"]),
				Name:   db.ReadAnyText(row["table_name"]),
			},
			Statement: db.ReadAnyText(row["statement"]),
		})
	}
	return values, nil
}

// splitQualifiedNames returns the schemas and the names as two lists of the same length.
func splitQualifiedNames(qualified []query.QualifiedName) ([]string, []string) {
	schemas := make([]string, 0, len(qualified))
	names := make([]string, 0, len(qualified))
	for _, name := range qualified {
		schemas = append(schemas, name.Schema)
		names = append(names, name.Name)
	}
	return schemas, names
}

// BuildObjectDDL asks Postgres for the definition of the object, which it prints itself.
func (session *postgresSession) BuildObjectDDL(
	ctx context.Context, object db.SchemaObject,
) ([]string, error) {
	statement, known := postgresObjectDDL[object.Kind]
	if !known {
		return db.BuildMissingDefinition(string(object.Kind) + " " + object.Name), nil
	}
	rows, err := session.readRows(ctx, statement, object.Identity)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0]["ddl"] == nil {
		return db.BuildMissingDefinition(string(object.Kind) + " " + object.Name), nil
	}
	return strings.Split(db.ReadAnyText(rows[0]["ddl"]), "\n"), nil
}

func (session *postgresSession) DescribeTable(
	ctx context.Context, table db.TableRef,
) (db.TableDetail, error) {
	qualified := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	columnRows, err := session.readRows(ctx, describeColumnsSQL, qualified)
	if err != nil {
		return db.TableDetail{}, err
	}
	foreignKeyRows, keyErr := session.readRows(ctx, describeForeignKeysSQL, qualified)
	if keyErr != nil {
		return db.TableDetail{}, keyErr
	}

	return db.TableDetail{
		Table:       table,
		Columns:     readColumnDetails(columnRows),
		ForeignKeys: readForeignKeys(foreignKeyRows),
	}, nil
}

func readColumnDetails(rows []map[string]any) []db.ColumnDetail {
	columns := make([]db.ColumnDetail, 0, len(rows))
	for _, row := range rows {
		column := db.ColumnDetail{
			Name: db.ReadAnyText(row["name"]), DataType: db.ReadAnyText(row["data_type"]),
			Nullable: readFlag(row["nullable"]), IsPrimaryKey: readFlag(row["is_primary_key"]),
			IsGenerated:         readFlag(row["is_generated"]),
			IsIdentityAlways:    readFlag(row["is_identity_always"]),
			IsIdentityByDefault: readFlag(row["is_identity_by_default"]),
			Choices:             ReadTextArray(row["choices"]),
		}
		if row["default_value"] != nil {
			column.DefaultValue = db.ReadAnyText(row["default_value"])
			column.HasDefault = true
		}
		columns = append(columns, column)
	}
	return columns
}

func readForeignKeys(rows []map[string]any) []db.ForeignKey {
	keys := make([]db.ForeignKey, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, db.ForeignKey{
			Name: db.ReadAnyText(row["name"]), Columns: ReadTextArray(row["columns"]),
			TargetSchema:  db.ReadAnyText(row["target_schema"]),
			TargetTable:   db.ReadAnyText(row["target_table"]),
			TargetColumns: ReadTextArray(row["target_columns"]),
			DeleteRule:    query.ParseDeleteRule(db.ReadAnyText(row["delete_rule"])),
		})
	}
	return keys
}

func (session *postgresSession) ListRelationships(ctx context.Context) ([]db.Relationship, error) {
	rows, err := session.readRows(ctx, listRelationshipsSQL)
	if err != nil {
		return nil, err
	}
	return readRelationships(rows), nil
}

func (session *postgresSession) ListTableTriggers(
	ctx context.Context, table db.TableRef,
) ([]db.SchemaObject, error) {
	qualified := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, err := session.readRows(ctx, listTableTriggersSQL, qualified)
	if err != nil {
		return nil, err
	}
	triggers := make([]db.SchemaObject, 0, len(rows))
	for _, row := range rows {
		triggers = append(triggers, db.SchemaObject{
			Schema:   db.ReadAnyText(row["schema"]),
			Name:     db.ReadAnyText(row["name"]),
			Kind:     db.ObjectTrigger,
			Detail:   db.ReadAnyText(row["detail"]),
			Identity: db.ReadAnyText(row["identity"]),
			Events:   db.ReadAnyText(row["events"]),
		})
	}
	return triggers, nil
}

func (session *postgresSession) ListTableReferrers(
	ctx context.Context, table db.TableRef,
) ([]db.Relationship, error) {
	qualified := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, err := session.readRows(ctx, listTableReferrersSQL, qualified)
	if err != nil {
		return nil, err
	}
	return readRelationships(rows), nil
}

func readRelationships(rows []map[string]any) []db.Relationship {
	relationships := make([]db.Relationship, 0, len(rows))
	for _, row := range rows {
		relationships = append(relationships, db.Relationship{
			Name: db.ReadAnyText(row["name"]), Columns: ReadTextArray(row["columns"]),
			TargetSchema:  db.ReadAnyText(row["target_schema"]),
			TargetTable:   db.ReadAnyText(row["target_table"]),
			TargetColumns: ReadTextArray(row["target_columns"]),
			DeleteRule:    query.ParseDeleteRule(db.ReadAnyText(row["delete_rule"])),
			Schema:        db.ReadAnyText(row["schema"]), Table: db.ReadAnyText(row["table"]),
		})
	}
	return relationships
}

func (session *postgresSession) ListIndexes(
	ctx context.Context, table db.TableRef,
) ([]db.IndexDetail, error) {
	qualified := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, err := session.readRows(ctx, listIndexesSQL, qualified)
	if err != nil {
		return nil, err
	}
	indexes := make([]db.IndexDetail, 0, len(rows))
	for _, row := range rows {
		indexes = append(indexes, db.IndexDetail{
			Name: db.ReadAnyText(row["name"]), IsUnique: readFlag(row["is_unique"]),
			IsPrimary: readFlag(row["is_primary"]), Definition: db.ReadAnyText(row["definition"]),
		})
	}
	return indexes, nil
}

func (session *postgresSession) ListConstraints(
	ctx context.Context, table db.TableRef,
) ([]db.ConstraintDetail, error) {
	qualified := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, err := session.readRows(ctx, listConstraintsSQL, qualified)
	if err != nil {
		return nil, err
	}
	constraints := make([]db.ConstraintDetail, 0, len(rows))
	for _, row := range rows {
		constraints = append(constraints, db.ConstraintDetail{
			Name: db.ReadAnyText(row["name"]), Kind: MapConstraintKind(row["type"]),
			Definition: db.ReadAnyText(row["definition"]),
		})
	}
	return constraints, nil
}

// buildViewDDL reads the select of a view from the server.
func (session *postgresSession) buildViewDDL(
	ctx context.Context, table db.TableRef,
) ([]string, error) {
	qualified := session.Support.Dialect.BuildQualifiedName(table.Qualified())
	rows, err := session.readRows(ctx, readViewDefinitionSQL, qualified)
	if err != nil {
		return nil, db.WrapDatabaseOperation("reading the view definition", err)
	}
	definition := ""
	if len(rows) > 0 {
		definition = strings.TrimSpace(db.ReadAnyText(rows[0]["definition"]))
	}
	if definition == "" {
		return db.BuildMissingDefinition(table.Name), nil
	}

	word := "VIEW"
	if table.Kind == db.RelationMaterializedView {
		word = "MATERIALIZED VIEW"
	}
	lines := []string{"CREATE " + word + " " +
		session.Support.Dialect.BuildQualifiedNameIfNeeded(table.Qualified()) + " AS"}
	return append(lines, strings.Split(definition, "\n")...), nil
}

func (session *postgresSession) BuildTableDDL(
	ctx context.Context, table db.TableRef,
) ([]string, error) {
	if table.Kind == db.RelationView || table.Kind == db.RelationMaterializedView {
		return session.buildViewDDL(ctx, table)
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
	return db.RenderTableDDL(detail, indexes, constraints, session.Support.Dialect, false), nil
}

// ExplainQuery asks the server for the plan in the form this server takes.
func (session *postgresSession) ExplainQuery(
	ctx context.Context, sql string, analyze bool,
) (db.QueryPlan, error) {
	if !session.Support.Capabilities.PlansStatement {
		return db.QueryPlan{}, db.NewUnsupportedError("plan a statement")
	}
	if analyze && !session.Support.Capabilities.MeasuresPlan {
		return db.QueryPlan{}, db.NewDatabaseError(
			"measured query plans are unsupported; request an estimated plan")
	}
	if err := db.RefuseSeveralPlans(sql, session.Support.Dialect.Syntax); err != nil {
		return db.QueryPlan{}, err
	}

	giveBack, waitErr := session.mainQueue.Take(ctx)
	if waitErr != nil {
		return db.QueryPlan{}, db.WrapDatabaseError(waitErr)
	}
	defer giveBack()

	if err := session.reopenClosedConnection(ctx); err != nil {
		return db.QueryPlan{}, err
	}
	defer session.markConnectionUsed()
	prefix := session.flavour.BuildExplainPrefix(analyze)
	rows, err := session.connection.Query(ctx, prefix+" "+sql)
	if err != nil {
		session.markTransactionFailed()
		return db.QueryPlan{}, db.WrapDatabaseMessage(describeFailure(err), err)
	}
	defer rows.Close()

	// The server returns one line per row, which is the plan split into lines.
	lines := []string{}
	for rows.Next() {
		values, valueErr := rows.Values()
		if valueErr != nil {
			return db.QueryPlan{}, valueErr
		}
		if len(values) > 0 {
			lines = append(lines, core.FormatCell(values[0], ""))
		}
	}
	if rows.Err() != nil {
		session.markTransactionFailed()
		return db.QueryPlan{}, db.WrapDatabaseMessage(describeFailure(rows.Err()), rows.Err())
	}

	plan, read := result.ParseTextPlan(
		strings.Join(lines, "\n"), analyze, session.Support.Capabilities.MeasuresPlan)
	if !read {
		return db.QueryPlan{}, db.FailUnreadablePlan()
	}
	return plan, nil
}
