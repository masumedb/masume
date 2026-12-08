package statement_test

import (
	"testing"

	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/query/syntax"
)

func TestMysqlBlockCommentAndDoubleQuoteBypassesAreBlocked(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"nested block comment", `SELECT 1 /* /* */ ; DELETE FROM users`},
		{"double-quoted backslash escape", `SELECT "\""; DELETE FROM users`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parts := statement.SplitStatements(tc.sql, syntax.FlavourMysql)
			if len(parts) != 2 {
				t.Fatalf("SplitStatements(%q) returned %d parts (%q), want 2", tc.sql, len(parts), parts)
			}
			if risk := statement.ResolveWriteRisk(parts[1], syntax.FlavourMysql); risk != statement.RiskEveryRow {
				t.Errorf("second statement %q classified as %s, want %s", parts[1], risk, statement.RiskEveryRow)
			}
			if risk := statement.ResolveWriteRisk(tc.sql, syntax.FlavourMysql); risk == statement.RiskNone {
				t.Errorf("full buffer %q classified as RiskNone", tc.sql)
			}
		})
	}
}

func TestMultiVariableSetStatementsCheckEveryAssignment(t *testing.T) {
	unsafe := []string{
		`SET time_zone = '+00:00', transaction_read_only = 0`,
		`SET time_zone = '+00:00', GLOBAL read_only = 0`,
		`SET time_zone = '+00:00', SESSION sql_mode = 'STRICT'`,
		`SET TRANSACTION ISOLATION LEVEL SERIALIZABLE, READ WRITE`,
	}
	for _, sql := range unsafe {
		if risk := statement.ResolveWriteRisk(sql, syntax.FlavourMysql); risk == statement.RiskNone {
			t.Errorf("%q classified as RiskNone, want write risk", sql)
		}
	}

	safe := []struct {
		sql     string
		flavour syntax.SyntaxFlavour
	}{
		{`SET search_path = public, app`, syntax.FlavourStandard},
		{`SET time_zone = '+00:00', time_zone = '+01:00'`, syntax.FlavourMysql},
		{`SET TRANSACTION ISOLATION LEVEL SERIALIZABLE, READ ONLY`, syntax.FlavourStandard},
	}
	for _, tc := range safe {
		if risk := statement.ResolveWriteRisk(tc.sql, tc.flavour); risk != statement.RiskNone {
			t.Errorf("%q classified as %s, want RiskNone", tc.sql, risk)
		}
	}
}

func TestWithAndParenthesizedSelectIntoAreWrites(t *testing.T) {
	for _, sql := range []string{
		`WITH cte AS (SELECT 1) SELECT * INTO new_table FROM cte`,
		`(SELECT * INTO new_table FROM users)`,
	} {
		if risk := statement.ResolveWriteRisk(sql, syntax.FlavourStandard); risk != statement.RiskWrite {
			t.Errorf("%q classified as %s, want RiskWrite", sql, risk)
		}
		if !statement.ChangesCatalog(sql, syntax.FlavourStandard) {
			t.Errorf("ChangesCatalog(%q) = false, want true", sql)
		}
	}
}

func TestQuotedSetConfigFunctionIsBlocked(t *testing.T) {
	sql := `SELECT "set_config"('default_transaction_read_only', 'off', false)`
	if risk := statement.ResolveWriteRisk(sql, syntax.FlavourStandard); risk != statement.RiskWrite {
		t.Errorf("%q classified as %s, want RiskWrite", sql, risk)
	}
}
