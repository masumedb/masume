package format_test

import (
	"testing"

	"github.com/masumedb/masume/internal/format"
)

func TestFormatResultSizeNeverClaimsMoreThanTheClientKnows(t *testing.T) {
	// A partial read is marked, so a count is never read as the whole table before the
	// user requests the total.
	for _, held := range []struct {
		name      string
		shown     int
		truncated bool
		total     int64
		hasTotal  bool
		want      string
	}{
		{"a whole result", 3, false, 0, false, "3 rows"},
		{"one row", 1, false, 0, false, "1 row"},
		{"no rows", 0, false, 0, false, "0 rows"},
		{"a read that stopped early", 500, true, 0, false, "500+ rows"},
		{"a page of a counted result", 500, true, 12345, true, "500 of 12,345 rows"},
		{"a counted result the page holds whole", 3, false, 3, true, "3 rows"},
		{"a count below what was shown", 5, false, 3, true, "5 rows"},
	} {
		t.Run(held.name, func(t *testing.T) {
			got := format.FormatResultSize(held.shown, held.truncated, held.total, held.hasTotal)
			if got != held.want {
				t.Errorf("got %q, want %q", got, held.want)
			}
		})
	}
}
