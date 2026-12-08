package app

import (
	"strings"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/query/statement"
)

// StatementRelation is one relation a statement reads, with its catalog detail.
type StatementRelation struct {
	Reference statement.TableReference
	Detail    db.TableDetail
}

// qualifier returns the name the columns of the relation take: its alias, or its name.
func (relation StatementRelation) qualifier() string {
	if relation.Reference.HasAlias {
		return relation.Reference.Alias
	}
	return relation.Reference.Name
}

// FindStatementRelations returns the relations that text reads whose detail the catalog holds.
func (connection *Connection) FindStatementRelations(text string) []StatementRelation {
	relations := []StatementRelation{}
	flavour := connection.Session.Dialect().Syntax
	for _, reference := range statement.FindTableReferences(text, flavour) {
		table, found := connection.FindCatalogTable(reference.SelectSource)
		if !found {
			continue
		}
		state, read := connection.Catalog.Details[present.BuildTableID(table)]
		if !read || state.Kind != present.DetailReady {
			continue
		}
		relations = append(relations, StatementRelation{Reference: reference, Detail: state.Detail})
	}
	return relations
}

// buildCompletionColumns returns the columns of the relations, keyed in lower case under the
// name of each relation and under any alias it takes, and the relations in order.
func buildCompletionColumns(
	relations []StatementRelation,
) (map[string][]editor.CompletionColumn, []editor.CompletionReference) {
	byQualifier := map[string][]editor.CompletionColumn{}
	references := []editor.CompletionReference{}
	for _, relation := range relations {
		reference, state := relation.Reference, relation
		columns := make([]editor.CompletionColumn, 0, len(state.Detail.Columns))
		for _, column := range state.Detail.Columns {
			// A key column says so, because the name alone does not.
			detail := column.DataType
			if column.IsPrimaryKey {
				detail += " pk"
			}
			columns = append(columns, editor.CompletionColumn{
				Name: column.Name, Detail: detail,
			})
		}
		byQualifier[strings.ToLower(reference.Name)] = columns
		if reference.HasAlias {
			byQualifier[strings.ToLower(reference.Alias)] = columns
		}
		references = append(references, editor.CompletionReference{
			Qualifier: relation.qualifier(), Columns: columns,
		})
	}
	return byQualifier, references
}

// FindCompletionColumns returns the columns of every relation that text reads, keyed in lower
// case under the name of each relation and under any alias it takes.
func (connection *Connection) FindCompletionColumns(text string) map[string][]editor.CompletionColumn {
	byQualifier, _ := buildCompletionColumns(connection.FindStatementRelations(text))
	return byQualifier
}

// buildJoinConditions returns the conditions the foreign keys between the joined relation and
// the relations before it offer, such as "o.customer_id = c.id".
func buildJoinConditions(relations []StatementRelation, name, alias string) []string {
	joined := -1
	for at, relation := range relations {
		reference := relation.Reference
		if (alias != "" && strings.EqualFold(reference.Alias, alias)) ||
			(alias == "" && !reference.HasAlias && strings.EqualFold(
				readLastNamePart(name), reference.Name)) {
			joined = at
		}
	}
	if joined < 0 {
		return nil
	}
	target := relations[joined]
	conditions := []string{}
	for at, other := range relations {
		if at == joined {
			continue
		}
		conditions = append(conditions, buildForeignKeyConditions(target, other)...)
		conditions = append(conditions, buildForeignKeyConditions(other, target)...)
	}
	return conditions
}

// buildForeignKeyConditions returns one condition per foreign key of from that points at to.
func buildForeignKeyConditions(from, to StatementRelation) []string {
	conditions := []string{}
	for _, key := range from.Detail.ForeignKeys {
		if !strings.EqualFold(key.TargetTable, to.Detail.Table.Name) ||
			(key.TargetSchema != "" && to.Detail.Table.Schema != "" &&
				!strings.EqualFold(key.TargetSchema, to.Detail.Table.Schema)) ||
			len(key.Columns) != len(key.TargetColumns) {
			continue
		}
		pairs := make([]string, 0, len(key.Columns))
		for at, column := range key.Columns {
			pairs = append(pairs, from.qualifier()+"."+column+" = "+
				to.qualifier()+"."+key.TargetColumns[at])
		}
		conditions = append(conditions, strings.Join(pairs, " and "))
	}
	return conditions
}

func readLastNamePart(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	return strings.Trim(name, "\"`[]")
}

// ListResultCompletionColumns returns the columns of the active result of a successful query.
func (tab *Tab) ListResultCompletionColumns() []editor.CompletionColumn {
	columns := []editor.CompletionColumn{}
	if held := tab.Results.Active(); held != nil && held.State.Kind == QuerySucceeded {
		for _, column := range held.State.Result.Columns {
			columns = append(columns, editor.CompletionColumn{
				Name: column.Name, Detail: column.DescribeType(),
			})
		}
	}
	return columns
}

// BuildCompletionSources returns everything the catalog and the result offer the caret.
func (connection *Connection) BuildCompletionSources(
	text string, caret int, resultColumns []editor.CompletionColumn,
) editor.CompletionSources {
	schemas, tables, functions := connection.CompletionSources()

	// The relations of the statement at the caret, not of every statement in the buffer,
	// so a name of another statement is never offered here.
	relations := connection.FindStatementRelations(
		connection.Session.Language().ReadStatementAtOffset(text, caret))
	byQualifier, references := buildCompletionColumns(relations)
	sources := editor.CompletionSources{
		Schemas: schemas, Tables: tables, Functions: functions, Columns: resultColumns,
		ColumnsByQualifier: byQualifier, References: references,
	}
	offset := caret - len(editor.ReadPrefix(text, caret))
	if name, alias, joins := editor.ReadJoinTarget(text, offset); joins {
		sources.JoinConditions = buildJoinConditions(relations, name, alias)
	}
	return sources
}

// BuildCompletions returns the candidates for the caret of a statement.
func (connection *Connection) BuildCompletions(
	text string, caret int, resultColumns []editor.CompletionColumn,
) []editor.Completion {
	prefix := editor.ReadPrefix(text, caret)
	return connection.Session.Language().BuildCompletions(
		prefix, connection.BuildCompletionSources(text, caret, resultColumns),
		editor.CompletionContext{
			AllowQualified: !editor.IsUpdateSetTarget(text, caret),
			// Read from the start of the word, because the text before it decides
			// what may follow.
			NamePosition:  editor.ResolveNamePosition(text, caret-len(prefix)),
			JoinCondition: hasJoinTarget(text, caret-len(prefix)),
		})
}

// BuildWhereCompletions returns the candidates for the word of a where field: the columns of
// the result and the keywords.
func (connection *Connection) BuildWhereCompletions(
	prefix string, resultColumns []editor.CompletionColumn,
) []editor.Completion {
	return connection.Session.Language().BuildCompletions(prefix,
		editor.CompletionSources{Columns: resultColumns},
		editor.CompletionContext{AllowQualified: true, NamePosition: editor.PositionColumn})
}

// hasJoinTarget is true where the text before the offset ends at the ON of a join.
func hasJoinTarget(text string, offset int) bool {
	_, _, joins := editor.ReadJoinTarget(text, offset)
	return joins
}
