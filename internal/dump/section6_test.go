package dump

import (
	"bufio"
	"bytes"
	"testing"

	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/query/syntax"
)

func TestWriteDefinitionDoesNotAppendSemicolonInsideTrailingComment(t *testing.T) {
	var buf bytes.Buffer
	w := &sqlWriter{out: bufio.NewWriter(&buf)}
	writeDefinition(w, []string{
		"CREATE VIEW v AS",
		"SELECT 1 -- trailing comment",
	})
	writeDefinition(w, []string{
		"CREATE VIEW v2 AS SELECT 2",
	})
	_ = w.out.Flush()

	parts := statement.SplitStatements(buf.String(), syntax.FlavourStandard)
	if len(parts) != 2 {
		t.Fatalf("expected 2 statements after dump, got %d:\n%s", len(parts), buf.String())
	}
}
