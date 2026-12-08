package schemadiff

import (
	"context"
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/syntax"
)

// Snapshot is the catalog of one schema, sorted by table name.
type Snapshot struct {
	Schema string
	Tables []TableSnapshot
}

// TableSnapshot is one relation with its columns, indexes and constraints.
type TableSnapshot struct {
	Table       db.TableRef
	Columns     []db.ColumnDetail
	Indexes     []db.IndexDetail
	Constraints []db.ConstraintDetail
}

// ReadSnapshot reads every relation of one schema. A view has no indexes or constraints.
func ReadSnapshot(ctx context.Context, catalog db.CatalogReader, schema string) (Snapshot, error) {
	tables, err := catalog.ListTables(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Schema: schema}
	for _, table := range tables {
		if table.Schema != schema {
			continue
		}
		read, readErr := readTable(ctx, catalog, table)
		if readErr != nil {
			return Snapshot{}, readErr
		}
		snapshot.Tables = append(snapshot.Tables, stripSchema(read, schema))
	}
	slices.SortFunc(snapshot.Tables, func(one, other TableSnapshot) int {
		return strings.Compare(one.Table.Name, other.Table.Name)
	})
	return snapshot, nil
}

func readTable(ctx context.Context, catalog db.CatalogReader, table db.TableRef) (TableSnapshot, error) {
	detail, err := catalog.DescribeTable(ctx, table)
	if err != nil {
		return TableSnapshot{}, err
	}
	read := TableSnapshot{Table: table, Columns: detail.Columns}
	if table.Kind != db.RelationTable {
		return read, nil
	}
	if read.Indexes, err = catalog.ListIndexes(ctx, table); err != nil {
		return TableSnapshot{}, err
	}
	if read.Constraints, err = catalog.ListConstraints(ctx, table); err != nil {
		return TableSnapshot{}, err
	}
	return read, nil
}

// stripText removes schema qualifiers outside strings and comments, matching whole
// identifier tokens (quoted in any dialect or unquoted) followed by `.`.
// PostgreSQL regclass string literals (e.g. 'schema.seq'::regclass) also have
// their leading schema qualifier stripped.
func stripText(text, schema string) string {
	if schema == "" || text == "" {
		return text
	}
	tokens := syntax.Tokenize(text, syntax.FlavourSqlserver)
	var out strings.Builder
	cursor := 0
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.Kind == syntax.TokenString && isRegclassCast(text, tokens, i) {
			if stripped, ok := stripRegclassLiteral(text[tok.Start:tok.End], schema); ok {
				out.WriteString(text[cursor:tok.Start])
				out.WriteString(stripped)
				cursor = tok.End
			}
			continue
		}
		if tok.Kind != syntax.TokenIdentifier && tok.Kind != syntax.TokenQuoted &&
			tok.Kind != syntax.TokenKeyword && tok.Kind != syntax.TokenType {
			continue
		}
		if i+1 >= len(tokens) {
			continue
		}
		next := tokens[i+1]
		if next.Kind != syntax.TokenOperator || text[next.Start:next.End] != "." || next.Start != tok.End {
			continue
		}
		// Skip if preceded immediately by `.` (e.g., `other.schema.col`).
		if i > 0 && tokens[i-1].Kind == syntax.TokenOperator && text[tokens[i-1].Start:tokens[i-1].End] == "." {
			continue
		}
		raw := text[tok.Start:tok.End]
		name := raw
		if tok.Kind == syntax.TokenQuoted {
			name = syntax.UnquoteIdentifier(raw)
		}
		if name != schema {
			continue
		}
		out.WriteString(text[cursor:tok.Start])
		cursor = next.End
		i++
	}
	if cursor == 0 {
		return text
	}
	out.WriteString(text[cursor:])
	return out.String()
}

func isRegclassCast(text string, tokens []syntax.Token, stringIdx int) bool {
	j := stringIdx + 1
	if j >= len(tokens) {
		return false
	}
	op := text[tokens[j].Start:tokens[j].End]
	if op == "::" {
		j++
	} else if op == ":" && j+1 < len(tokens) && text[tokens[j+1].Start:tokens[j+1].End] == ":" {
		j += 2
	} else {
		return false
	}
	if j >= len(tokens) {
		return false
	}
	return strings.EqualFold(text[tokens[j].Start:tokens[j].End], "regclass")
}

func stripRegclassLiteral(raw, schema string) (string, bool) {
	if len(raw) < 2 || raw[0] != '\'' || raw[len(raw)-1] != '\'' {
		return raw, false
	}
	inner := raw[1 : len(raw)-1]
	stripped := stripText(inner, schema)
	if stripped == inner {
		return raw, false
	}
	return "'" + stripped + "'", true
}

// stripSchema removes the schema qualifier from defaults and definitions.
func stripSchema(table TableSnapshot, schema string) TableSnapshot {
	if schema == "" {
		return table
	}
	strip := func(text string) string { return stripText(text, schema) }
	columns := make([]db.ColumnDetail, len(table.Columns))
	for at, column := range table.Columns {
		column.DefaultValue = strip(column.DefaultValue)
		columns[at] = column
	}
	indexes := make([]db.IndexDetail, len(table.Indexes))
	for at, index := range table.Indexes {
		index.Definition = strip(index.Definition)
		indexes[at] = index
	}
	constraints := make([]db.ConstraintDetail, len(table.Constraints))
	for at, constraint := range table.Constraints {
		constraint.Definition = strip(constraint.Definition)
		constraints[at] = constraint
	}
	table.Columns, table.Indexes, table.Constraints = columns, indexes, constraints
	return table
}
