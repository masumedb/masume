package datasearch

import (
	"strconv"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/format"
)

// RowLimit is the most rows a search reads of one table.
const RowLimit = 100

// SearchTimeout is the time limit of a whole search.
const SearchTimeout = 5 * time.Minute

// Describe returns the line that sums up a search for the text: the tables that hold it, of
// the tables searched, and the tables that could not be searched.
func (report Report) Describe(text string) string {
	verb := " hold "
	if len(report.Matches) == 1 {
		verb = " holds "
	}
	summary := format.FormatCountOf(int64(len(report.Matches)), "table", "tables") + " of " +
		strconv.Itoa(report.Searched) + verb + text
	if len(report.Failed) > 0 {
		summary += " · not searched: " + strings.Join(report.Failed, ", ")
	}
	return summary
}

// Describe returns the rows of one match and the columns that held the text.
func (match Match) Describe() string {
	rows := format.FormatCountOf(int64(match.Rows), "row", "rows")
	if match.Capped {
		rows = strconv.Itoa(match.Rows) + "+ rows"
	}
	if len(match.Columns) > 0 {
		rows += " · " + strings.Join(match.Columns, ", ")
	}
	return rows
}
