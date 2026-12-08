package app

import (
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/syntax"
)

// ChangeView is one staged change as the review shows it: its description, its statement
// with the marks of its values, the values, and the statement with the values written in.
type ChangeView struct {
	Description string   `json:"description"`
	Display     string   `json:"display"`
	Parameters  []string `json:"parameters"`
	Statement   string   `json:"statement"`
}

// ReviewView is the staged changes of a tab as the statements that write them. Together is
// true where the server applies them in one transaction.
type ReviewView struct {
	Changes  []ChangeView `json:"changes"`
	Together bool         `json:"together"`
	Notice   string       `json:"notice"`
	Problem  string       `json:"problem"`
}

// DescribeQuestion returns the question before the undo of a write: the verb and the rows of
// the write, its age, its statement and the first statement of the undo.
func (held HeldUndo) DescribeQuestion(flavour syntax.SyntaxFlavour) string {
	verb := syntax.ReadOpeningWord(syntax.ReadCodeTokens(held.SQL, flavour))
	switch verb {
	case "update", "delete", "insert", "truncate":
	default:
		verb = "write"
	}
	var written strings.Builder
	written.WriteString("Undo the " + verb + " of " + format.FormatCountOf(int64(held.Undo.Rows), "row", "rows") +
		" in " + held.Undo.Table.Name + " from " + core.FormatLargestUnit(time.Since(held.RanAt)) + " ago?\n\n" +
		held.SQL)
	if len(held.Undo.Display) > 0 {
		written.WriteString("\n\n" + held.Undo.Display[0])
	}
	if len(held.Undo.Display) > 1 {
		written.WriteString("\n… and " + format.FormatCountOf(
			int64(len(held.Undo.Display)-1), "more statement", "more statements"))
	}
	return written.String()
}
