package query

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/query/syntax"
)

// QualifiedName is a relation named by schema and name.
type QualifiedName struct {
	Schema string
	Name   string
}

// Paging is how one dialect takes one page of a read.
type Paging struct {
	// BuildWindow writes the clause that follows the sort. A dialect that leaves it unset
	// writes `limit … offset …`. An empty clause leaves the read as it is, and the rows
	// are capped as they are read.
	BuildWindow func(limit, offset int) string
	// EmptySort is the sort a page window needs where the read has none.
	EmptySort string
	// SortKeeper is the clause that keeps a sort legal inside a subquery.
	SortKeeper string
	// BuildCappedRead writes the read of one relation with a row cap. A dialect that
	// leaves it unset writes a trailing `limit`.
	BuildCappedRead func(target string, rows int) string
}

// Dialect is the SQL generation configuration for an engine family.
type Dialect struct {
	// Servers that share a dialect share the name: CockroachDB and Redshift use `postgres`.
	Engine core.Engine
	// The lexer syntax variant.
	Syntax syntax.SyntaxFlavour
	// The display term for schema or database.
	SchemaWord string
	// StatementLanguage is the server language for display and chat prompts.
	StatementLanguage string
	// FenceTag is how a fenced block of that language is opened in a reply of a model.
	FenceTag string
	// StatementExample is a sample statement for non-SQL languages.
	StatementExample string
	// StatementHint is the empty editor example.
	StatementHint string

	// QuoteIdentifier writes the name so the server reads it back exactly.
	QuoteIdentifier func(name string) string
	// BuildPlaceholder writes a bind placeholder, counted from one.
	BuildPlaceholder func(position int) string
	// CountExpression is the row count expression.
	CountExpression string
	// RowLockClause is the capture query locking clause, or empty for dialects without a row lock clause.
	RowLockClause string
	// Paging is how this dialect takes one page of a read.
	Paging Paging
	// QuoteTextLiteral writes a value as the server would read it, for a person to see.
	QuoteTextLiteral func(text string) string
	// CanCompareType is true if the server can compare this type with `=`.
	CanCompareType func(dataType string) bool
	// IdentityColumn is the column a new table numbers its rows with.
	IdentityColumn string
	// TableSuffix writes the clause a new table needs after its columns, ordered by that
	// column. A dialect that leaves it unset needs none.
	TableSuffix func(keyColumn string) string
	// ColumnTypes is the server type for each imported value kind.
	ColumnTypes map[core.ColumnKind]string
	// BindLimit is the maximum placeholders per statement. Zero uses the default 16-bit protocol limit.
	BindLimit int
	// BindsCollection is true if the driver binds a map or a list to a column of that type.
	// A dialect that leaves it unset binds a JSON object or array as JSON text.
	BindsCollection func(dataType string) bool
	// InsertRowLimit is the maximum rows per INSERT. Zero has no limit beyond BindLimit.
	InsertRowLimit int
	// UpdateRow writes the statement that assigns columns of one row. A dialect that
	// leaves it unset writes `update … set … where …`.
	UpdateRow func(dialect *Dialect, target, assignments, predicate string) string
	// AddColumn and RenameTable are dialect-specific ALTER builders. A dialect that leaves
	// one unset writes the standard form.
	AddColumn   func(dialect *Dialect, table QualifiedName) string
	RenameTable func(dialect *Dialect, table QualifiedName, renamed string) string
	// CopyTable writes the statements that create a table with the columns and the rows of
	// another. A dialect that leaves it unset copies no table.
	CopyTable func(dialect *Dialect, source, copied string) string
	// RenderBool writes a boolean as a literal this server reads back. A dialect that
	// leaves it unset writes `true` and `false`.
	RenderBool func(held bool) string
	// RenderBytes writes raw bytes as a literal this server reads back. A dialect that
	// leaves it unset writes the bytes as text.
	RenderBytes func(hex string) string
	// RenderTime writes a moment as the text of a literal of the column type. A dialect
	// that leaves it unset writes the moment in UTC without an offset.
	RenderTime func(held time.Time, dataType string) string
	// RenderList writes a list value as a literal this server reads back. A dialect that
	// leaves it unset holds no list type, and the list is written as JSON text.
	RenderList func(dialect *Dialect, elements []ListElement) string
	// ListText writes a list value as the text of a bound value of an array column. A
	// dialect that leaves it unset binds a list as JSON text.
	ListText func(elements []ListElement) string
	// SelectSchema writes the statement that makes a schema the default for the
	// statements after it. A dialect that leaves it unset needs none, because its
	// definitions name their schema themselves.
	SelectSchema func(dialect *Dialect, schema string) string
	// DropSchema, DropTrigger, and DropRoutine are dialect-specific DROP builders.
	DropSchema  func(dialect *Dialect, schema string) string
	DropTrigger func(dialect *Dialect, schema, name, table string) string
	DropRoutine func(dialect *Dialect, schema, name, identity string) string
	// CreateIfMissing wraps the definition of an object of that kind so it runs only where
	// the object is missing. A dialect that leaves it unset writes the definition as it is.
	CreateIfMissing func(dialect *Dialect, kind, schema, name string, lines []string) []string
	// CommitsDDL is true if a DDL statement commits the open transaction.
	CommitsDDL bool
	// ReadOnlyUnit is how this server opens and closes a unit of work that refuses a
	// write. A dialect that leaves it unset has none.
	ReadOnlyUnit ReadOnlyUnit
	// IdentityClause is what a CREATE TABLE writes after the type of a column the server
	// numbers itself. A dialect that leaves it unset writes none.
	IdentityClause string
	// IdentityByDefaultClause is what a CREATE TABLE writes after the type of a column the
	// server numbers where an INSERT leaves it out. A dialect that leaves it unset writes none.
	IdentityByDefaultClause string
	// RenderGeneratedColumn writes what a CREATE TABLE puts after the type of a column the
	// server computes from that expression. A dialect that leaves it unset writes none.
	RenderGeneratedColumn func(expression string) string
	// InsertOverride is the clause an INSERT carries to write a value into a column the
	// server fills itself. A dialect that leaves it unset needs none.
	InsertOverride string
	// SwitchIdentityInsert writes the statement that lets an INSERT write into the identity
	// column of a table, and the statement that ends it. A dialect that leaves it unset
	// needs neither.
	SwitchIdentityInsert func(dialect *Dialect, target string, on bool) string
	// NamesWithoutQuotes is an optional additional check for identifiers that need no quotes.
	NamesWithoutQuotes func(name string) bool
	// MatchText writes a case-insensitive LIKE of the column as text against the pattern
	// literal. A dialect that leaves it unset has no data search.
	MatchText func(column, pattern string) string
}

// ReadOnlyUnit is the pair of statements that open and close a unit of work the server
// refuses a write in.
type ReadOnlyUnit struct{ Open, Close string }

// plainIdentifier matches a name a server accepts without quotes.
var plainIdentifier = regexp.MustCompile(`^[a-z_][a-z0-9_$]*$`)

// QuoteIdentifierIfNeeded quotes only a name the server would not read back as written.
func (dialect *Dialect) QuoteIdentifierIfNeeded(name string) string {
	if dialect.NamesWithoutQuotes != nil && dialect.NamesWithoutQuotes(name) {
		return name
	}
	if plainIdentifier.MatchString(name) && !syntax.IsKeyword(name) {
		return name
	}
	return dialect.QuoteIdentifier(name)
}

// defaultBindLimit is the default placeholder limit, matching the PostgreSQL and MySQL 16-bit protocol fields.
const defaultBindLimit = 65535

// ResolveBindLimit returns how many placeholders one statement of this server may hold.
func (dialect *Dialect) ResolveBindLimit() int {
	if dialect.BindLimit > 0 {
		return dialect.BindLimit
	}
	return defaultBindLimit
}

// BuildPageWindow writes the clause that takes one page of a read.
func (dialect *Dialect) BuildPageWindow(limit, offset int) string {
	if dialect.Paging.BuildWindow != nil {
		return dialect.Paging.BuildWindow(limit, offset)
	}
	if offset > 0 {
		return fmt.Sprintf("limit %d offset %d", limit, offset)
	}
	return fmt.Sprintf("limit %d", limit)
}

// BuildCappedRead writes the read of one relation with a row cap.
func (dialect *Dialect) BuildCappedRead(target string, rows int) string {
	if dialect.Paging.BuildCappedRead != nil {
		return dialect.Paging.BuildCappedRead(target, rows)
	}
	return fmt.Sprintf("select *\n  from %s\n limit %d;", target, rows)
}

// BuildColumnType returns the type this server writes for that kind of value.
func (dialect *Dialect) BuildColumnType(kind core.ColumnKind) string {
	if written, known := dialect.ColumnTypes[kind]; known {
		return written
	}
	return dialect.ColumnTypes[core.KindText]
}

// BuildQualifiedName writes a relation with its schema.
func (dialect *Dialect) BuildQualifiedName(target QualifiedName) string {
	return dialect.QuoteIdentifier(target.Schema) + "." + dialect.QuoteIdentifier(target.Name)
}

// BuildQualifiedNameIfNeeded writes a schema and a name, each quoted only where the server
// would not read it back as written.
func (dialect *Dialect) BuildQualifiedNameIfNeeded(target QualifiedName) string {
	return dialect.QuoteIdentifierIfNeeded(target.Schema) + "." +
		dialect.QuoteIdentifierIfNeeded(target.Name)
}

// BuildTableSuffix writes the clause a new table needs after its columns. The key column is
// the one the rows are ordered by, and is empty where the table has none.
func (dialect *Dialect) BuildTableSuffix(keyColumn string) string {
	if dialect.TableSuffix == nil {
		return ""
	}
	return dialect.TableSuffix(keyColumn)
}

// BuildUpdateRow writes the statement that assigns columns of one row.
func (dialect *Dialect) BuildUpdateRow(target, assignments, predicate string) string {
	if dialect.UpdateRow != nil {
		return dialect.UpdateRow(dialect, target, assignments, predicate)
	}
	return fmt.Sprintf("update %s set %s where %s", target, assignments, predicate)
}

// BuildAddColumn writes the statement that adds a column to a relation.
func (dialect *Dialect) BuildAddColumn(target QualifiedName) string {
	if dialect.AddColumn != nil {
		return dialect.AddColumn(dialect, target)
	}
	return "alter table " + dialect.BuildQualifiedName(target) +
		"\n  add column new_column " + dialect.BuildColumnType(core.KindText) + ";"
}

// BuildRenameTable writes the statement that renames a relation.
func (dialect *Dialect) BuildRenameTable(target QualifiedName, renamed string) string {
	if dialect.RenameTable != nil {
		return dialect.RenameTable(dialect, target, renamed)
	}
	return "alter table " + dialect.BuildQualifiedName(target) + "\n  rename to " + renamed + ";"
}

// BuildCopyTable writes the statements that create the copied table with the columns and the
// rows of the source, and an empty string where the dialect copies no table.
func (dialect *Dialect) BuildCopyTable(source, copied QualifiedName) string {
	if dialect.CopyTable == nil {
		return ""
	}
	return dialect.CopyTable(dialect, dialect.BuildQualifiedName(source), dialect.BuildQualifiedName(copied))
}

// BuildRenderedBool writes a boolean as a literal this server reads back.
func (dialect *Dialect) BuildRenderedBool(held bool) string {
	if dialect.RenderBool == nil {
		return strconv.FormatBool(held)
	}
	return dialect.RenderBool(held)
}

// BuildRenderedBytes writes raw bytes as a literal, and reports whether this server reads
// one back.
func (dialect *Dialect) BuildRenderedBytes(hex string) (string, bool) {
	if dialect.RenderBytes == nil {
		return "", false
	}
	return dialect.RenderBytes(hex), true
}

// ListElement is one element of a list value as text. IsNull is true for an element
// without a value.
type ListElement struct {
	Text   string
	IsNull bool
}

// BuildRenderedList writes a list value as a literal, and reports whether this server holds
// a list type at all.
func (dialect *Dialect) BuildRenderedList(elements []ListElement) (string, bool) {
	if dialect.RenderList == nil {
		return "", false
	}
	return dialect.RenderList(dialect, elements), true
}

// BuildSelectSchema writes the statement that makes a schema the default. It is empty for a
// server that needs none.
func (dialect *Dialect) BuildSelectSchema(schema string) string {
	if dialect.SelectSchema == nil {
		return ""
	}
	return dialect.SelectSchema(dialect, schema)
}

// BuildDropSchema writes the statement that removes a schema.
func (dialect *Dialect) BuildDropSchema(schema string) string {
	return dialect.DropSchema(dialect, schema)
}

// BuildDropTrigger writes the statement that removes a trigger.
func (dialect *Dialect) BuildDropTrigger(schema, name, table string) string {
	return dialect.DropTrigger(dialect, schema, name, table)
}

// BuildDropRoutine writes the statement that removes a function or a procedure.
func (dialect *Dialect) BuildDropRoutine(schema, name, identity string) string {
	return dialect.DropRoutine(dialect, schema, name, identity)
}

// ReadBaseType returns the type name without its modifier or array suffix.
func ReadBaseType(dataType string) string {
	base := strings.ToLower(strings.TrimSpace(stripModifier(dataType)))
	if before, ok := strings.CutSuffix(base, "[]"); ok {
		return strings.TrimSpace(before)
	}
	return base
}

// typeKinds maps base types to value kinds. Unlisted types use text.
var typeKinds = map[string]core.ColumnKind{
	"smallint": core.KindInteger, "integer": core.KindInteger, "int": core.KindInteger,
	"bigint": core.KindInteger, "int2": core.KindInteger, "int4": core.KindInteger,
	"int8": core.KindInteger, "tinyint": core.KindInteger, "mediumint": core.KindInteger,
	"serial": core.KindInteger, "bigserial": core.KindInteger, "smallserial": core.KindInteger,

	"numeric": core.KindNumber, "decimal": core.KindNumber, "real": core.KindNumber,
	"double": core.KindNumber, "double precision": core.KindNumber,
	"float": core.KindNumber, "float4": core.KindNumber, "float8": core.KindNumber,
	"money": core.KindNumber,

	"boolean": core.KindBoolean, "bool": core.KindBoolean,

	"timestamp": core.KindTimestamp, "timestamptz": core.KindTimestamp,
	"timestamp with time zone":    core.KindTimestamp,
	"timestamp without time zone": core.KindTimestamp,
	"date":                        core.KindTimestamp, "datetime": core.KindTimestamp,
}

// ReadTypeKind returns the value kind for an imported column type.
func ReadTypeKind(dataType string) core.ColumnKind {
	if kind, known := typeKinds[ReadBaseType(dataType)]; known {
		return kind
	}
	return core.KindText
}

var modifierGroup = regexp.MustCompile(`\(.*\)`)

func stripModifier(dataType string) string {
	return modifierGroup.ReplaceAllString(dataType, "")
}

// BoundValues collects parameters and numbers placeholders.
type BoundValues struct {
	dialect *Dialect
	first   int
	Params  []any
}

// NewBoundValues starts a set of bind values, numbered from firstParamIndex.
func NewBoundValues(dialect *Dialect, firstParamIndex int) *BoundValues {
	return &BoundValues{dialect: dialect, first: firstParamIndex}
}

// Bind adds a value and returns the placeholder the statement writes for it.
func (bound *BoundValues) Bind(value any) string {
	bound.Params = append(bound.Params, value)
	return bound.dialect.BuildPlaceholder(bound.first + len(bound.Params) - 1)
}
