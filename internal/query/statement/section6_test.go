package statement_test

import (
	"testing"

	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/query/syntax"
)

func TestDollarQuoteWithDigitsInTagDoesNotSplit(t *testing.T) {
	sql := `CREATE FUNCTION f() RETURNS void AS $v1$ BEGIN DELETE FROM t; END; $v1$ LANGUAGE plpgsql; SELECT 1;`
	parts := statement.SplitStatements(sql, syntax.FlavourStandard)
	if len(parts) != 2 {
		t.Fatalf("got %d statements (%q), want 2", len(parts), parts)
	}
}

func TestSplitStatementsHandlesUnquotedBeginColumnAndTSqlBeginTry(t *testing.T) {
	pg := `CREATE TABLE events (id int, begin timestamptz); INSERT INTO events VALUES (1, now());`
	if parts := statement.SplitStatements(pg, syntax.FlavourStandard); len(parts) != 2 {
		t.Errorf("CREATE TABLE with begin column split into %d parts (%q), want 2", len(parts), parts)
	}

	sel := `SELECT begin FROM events; SELECT 2;`
	if parts := statement.SplitStatements(sel, syntax.FlavourStandard); len(parts) != 2 {
		t.Errorf("SELECT begin split into %d parts (%q), want 2", len(parts), parts)
	}

	tsql := `BEGIN TRY SELECT 1; END TRY BEGIN CATCH SELECT 2; END CATCH;`
	if parts := statement.SplitStatements(tsql, syntax.FlavourSqlserver); len(parts) != 1 {
		t.Errorf("T-SQL BEGIN TRY/CATCH split into %d parts (%q), want 1", len(parts), parts)
	}
}

func TestReadWriteTargetRejectsRowLimitedUpdatesAndDeletes(t *testing.T) {
	for _, sql := range []string{
		`DELETE FROM users WHERE active = 0 ORDER BY id LIMIT 10`,
		`UPDATE users SET status = 'x' WHERE active = 0 LIMIT 10`,
	} {
		if target, ok := statement.ReadWriteTarget(sql, syntax.FlavourMysql); ok {
			t.Errorf("ReadWriteTarget(%q) succeeded (%+v), want false", sql, target)
		}
	}
}

func TestInlineParametersRendersNilAsSQLNullAndUsesDialectSyntax(t *testing.T) {
	pg := &query.Dialect{Syntax: syntax.FlavourStandard, BuildPlaceholder: func(n int) string { return "$1" }}
	inlined, err := statement.InlineQueryParameters(`UPDATE users SET bio = :bio WHERE id = :id`, map[string]any{"bio": nil, "id": 1}, pg)
	if err != nil {
		t.Fatalf("InlineQueryParameters failed: %v", err)
	}
	if inlined != `UPDATE users SET bio = null WHERE id = 1` {
		t.Errorf("InlineQueryParameters = %q", inlined)
	}

	boundInlined, ok := statement.InlineBoundParameters(`UPDATE users SET bio = $1`, []any{nil}, pg)
	if !ok || boundInlined != `UPDATE users SET bio = null` {
		t.Errorf("InlineBoundParameters = %q, %v", boundInlined, ok)
	}

	mysql := &query.Dialect{Syntax: syntax.FlavourMysql, BuildPlaceholder: func(int) string { return "?" }}
	bound, err := statement.BindQueryParameters(`SELECT 'it\'s :a' WHERE id = :id`, map[string]any{"id": 7}, mysql, 1)
	if err != nil {
		t.Fatalf("MySQL BindQueryParameters failed: %v", err)
	}
	if bound.SQL != `SELECT 'it\'s :a' WHERE id = ?` || len(bound.Params) != 1 {
		t.Errorf("MySQL BindQueryParameters = %q, %v", bound.SQL, bound.Params)
	}

	sqlsrv := &query.Dialect{Syntax: syntax.FlavourSqlserver, BuildPlaceholder: func(int) string { return "@p1" }}
	bound, err = statement.BindQueryParameters(`SELECT [a:b] FROM t WHERE id = :id`, map[string]any{"id": 7}, sqlsrv, 1)
	if err != nil {
		t.Fatalf("SQL Server BindQueryParameters failed: %v", err)
	}
	if bound.SQL != `SELECT [a:b] FROM t WHERE id = @p1` || len(bound.Params) != 1 {
		t.Errorf("SQL Server BindQueryParameters = %q, %v", bound.SQL, bound.Params)
	}
}
