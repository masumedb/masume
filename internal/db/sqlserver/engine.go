package sqlserver

import (
	"fmt"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/language"
	"github.com/masumedb/masume/internal/query/syntax"
)

// sqlserverIncomparableTypes is the set of types with no equality operator.
var sqlserverIncomparableTypes = map[string]bool{
	"text": true, "ntext": true, "image": true, "xml": true,
	"geography": true, "geometry": true,
}

// sqlserverBindLimit is the parameter limit of one statement.
const sqlserverBindLimit = 2100

// Dialect writes SQL the way a SQL Server reads it.
var Dialect = &query.Dialect{
	Engine: core.EngineSqlserver, Syntax: syntax.FlavourSqlserver, SchemaWord: "schema",
	StatementLanguage: "T-SQL", FenceTag: "sql", StatementHint: "select … from …",
	QuoteIdentifier: func(name string) string {
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	},
	BuildPlaceholder: func(position int) string { return fmt.Sprintf("@p%d", position) },
	// count(*) returns an int, and count_big(*) a bigint.
	CountExpression: "count_big(*)",
	// A row lock is a table hint after the relation, not a trailing clause.
	RowLockClause: "",
	// An N prefix marks a literal the server reads as Unicode.
	// SQL Server holds no boolean, so a bit column reads 1 and 0.
	RenderBool: func(held bool) string {
		if held {
			return "1"
		}
		return "0"
	},
	// SQL Server reads bytes as a hexadecimal number.
	RenderBytes: func(hex string) string { return "0x" + hex },
	RenderTime: func(held time.Time, dataType string) string {
		if dataType == "datetimeoffset" {
			return core.FormatZonedTime(held)
		}
		return core.FormatTimeLiteral(held, dataType)
	},
	MatchText: func(column, pattern string) string {
		return "cast(" + column + " as nvarchar(max)) like " + pattern
	},
	QuoteTextLiteral: func(text string) string {
		return "N'" + strings.ReplaceAll(text, "'", "''") + "'"
	},
	CanCompareType: func(dataType string) bool {
		return !sqlserverIncomparableTypes[query.ReadBaseType(dataType)]
	},
	ColumnTypes: map[core.ColumnKind]string{
		core.KindText: "nvarchar(max)", core.KindInteger: "bigint",
		core.KindNumber: "decimal(38,10)", core.KindBoolean: "bit",
		core.KindTimestamp: "datetime2",
	},
	IdentityColumn: "id bigint identity(1,1) primary key",
	IdentityClause: "IDENTITY(1,1)",
	// An INSERT writes into an identity column only between these two statements, and the
	// server holds one table open at a time.
	SwitchIdentityInsert: func(_ *query.Dialect, target string, on bool) string {
		state := "off"
		if on {
			state = "on"
		}
		return "set identity_insert " + target + " " + state + ";"
	},
	BindLimit: sqlserverBindLimit,
	Paging: query.Paging{
		BuildWindow: func(limit, offset int) string {
			// The first page needs no window: the client stops reading at its own cap. A
			// window takes a sort, and a sort is refused in a statement that reads the next
			// value of a sequence.
			if offset <= 0 {
				return ""
			}
			return fmt.Sprintf("offset %d rows fetch next %d rows only", offset, limit)
		},
		// OFFSET follows a sort, and this one keeps the rows in the order the server reads them.
		EmptySort: "order by (select null)",
		// A subquery takes a sort only together with a window.
		SortKeeper: "offset 0 rows",
		BuildCappedRead: func(target string, rows int) string {
			return fmt.Sprintf("select top %d *\n  from %s;", rows, target)
		},
	},
	AddColumn: func(dialect *query.Dialect, target query.QualifiedName) string {
		return "alter table " + dialect.BuildQualifiedName(target) +
			"\n  add new_column " + dialect.BuildColumnType(core.KindText) + ";"
	},
	// The server renames a relation through a procedure, which takes the new name alone.
	RenameTable: func(dialect *query.Dialect, target query.QualifiedName, renamed string) string {
		return fmt.Sprintf("exec sp_rename %s, %s;",
			dialect.QuoteTextLiteral(target.Schema+"."+target.Name),
			dialect.QuoteTextLiteral(renamed))
	},
	CopyTable: func(_ *query.Dialect, source, copied string) string {
		return "-- keys, indexes and constraints are not copied\n" +
			"select * into " + copied + " from " + source + ";"
	},
	DropSchema: func(dialect *query.Dialect, schema string) string {
		return "drop schema " + dialect.QuoteIdentifier(schema) + ";"
	},
	DropTrigger: func(dialect *query.Dialect, schema, name, _ string) string {
		return "drop trigger " +
			dialect.BuildQualifiedName(query.QualifiedName{Schema: schema, Name: name}) + ";"
	},
	DropRoutine: func(dialect *query.Dialect, schema, name, identity string) string {
		return fmt.Sprintf("drop %s %s;", ReadRoutineKind(identity),
			dialect.BuildQualifiedName(query.QualifiedName{Schema: schema, Name: name}))
	},
	CreateIfMissing: func(
		dialect *query.Dialect, kind, schema, name string, lines []string,
	) []string {
		if kind != string(db.ObjectSequence) {
			return lines
		}
		target := dialect.QuoteTextLiteral(
			dialect.BuildQualifiedName(query.QualifiedName{Schema: schema, Name: name}))
		return append([]string{"IF OBJECT_ID(" + target + ", 'SO') IS NULL"}, lines...)
	},
}

// Support is everything known about a SQL Server before a connection exists.
var Support = db.EngineSupport{
	EngineInfo: core.ResolveEngineInfo(core.EngineSqlserver),
	Dialect:    Dialect,
	Language:   language.Sqlserver,
	Compose:    db.NewSQLComposer(Dialect),
}

// BuildSupport combines engine metadata with the SQL Server dialect and language.
func BuildSupport(engine core.Engine) db.EngineSupport {
	return db.EngineSupport{
		EngineInfo: core.ResolveEngineInfo(engine),
		Dialect:    Dialect,
		Language:   language.Sqlserver,
		Compose:    db.NewSQLComposer(Dialect),
	}
}
