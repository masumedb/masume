package format

import (
	"fmt"
	"time"

	"github.com/masumedb/masume/internal/query/syntax"
)

// FormatStagedChanges returns the number of staged changes, in the form used by every
// question and report.
func FormatStagedChanges(count int) string {
	return FormatCountOf(int64(count), "change", "changes") + " staged"
}

// DescribeStagedChanges returns the staged changes in the form used by a question about
// them, with the matching verb.
func DescribeStagedChanges(count int) string {
	verb := "were"
	if count == 1 {
		verb = "was"
	}
	return fmt.Sprintf("%s that %s never applied", FormatStagedChanges(count), verb)
}

// DescribeDroppedChanges returns the staged changes a run discarded, with the matching verb.
// A change refers to a row of the result it was staged on, and a run replaces those rows, so
// the change is discarded with them.
func DescribeDroppedChanges(count int) string {
	written := FormatCountOf(int64(count), "staged change", "staged changes")
	if count == 1 {
		return written + " was dropped with the rows it named"
	}
	return written + " were dropped with the rows they named"
}

// DescribeWriteAnswer returns the label of the key that runs the writes: the command word of
// one statement, or the count of several.
func DescribeWriteAnswer(statements []string, flavour syntax.SyntaxFlavour) string {
	if len(statements) != 1 {
		return "run " + FormatCountOf(int64(len(statements)), "statement", "statements")
	}
	if word := syntax.ReadCommandWord(statements[0], flavour); word != "" {
		return word
	}
	return "run"
}

// DescribeRunEnd returns the title and the body of the notification that a run ended.
func DescribeRunEnd(profileName, label string, elapsed time.Duration, failed bool) (string, string) {
	if failed {
		return "masume · " + profileName, label + " failed after " + FormatDuration(elapsed)
	}
	return "masume · " + profileName, label + " finished in " + FormatDuration(elapsed)
}
