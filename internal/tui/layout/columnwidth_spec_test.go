package layout_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/tui/layout"
)

// The rows of a result arrive one page at a time. A page added to the measured widths must
// give the same widths as one measurement of every row, or a column would change its width
// with the order of the pages.
func TestWidenColumnsFoldsAPageIntoTheWidthsItHas(t *testing.T) {
	headers := []string{"_id", "customer", "note"}
	first := [][]string{
		{"64b7f0", "ada", "short"},
		{"64b7f1", "grace", "a longer note than the first"},
	}
	second := [][]string{
		{"64b7f2", "alan turing and others", "x"},
		{"64b7f3", "bob", strings.Repeat("a very long document ", 200)},
	}

	folded := layout.WidenColumns(layout.CalculateColumnWidths(headers, first), second)
	atOnce := layout.CalculateColumnWidths(headers, append(append([][]string{}, first...), second...))

	if len(folded) != len(atOnce) {
		t.Fatalf("folding gave %d widths, measuring at once gave %d", len(folded), len(atOnce))
	}
	for index, width := range atOnce {
		if folded[index] != width {
			t.Errorf("column %d is %d cells wide after folding, wanted %d",
				index, folded[index], width)
		}
	}
}

// A cell without a header column is skipped, in the same way as in one measurement of every
// row: the widths are the widths of the columns of the result.
func TestWidenColumnsLeavesOutACellNoColumnHolds(t *testing.T) {
	widths := layout.WidenColumns(
		layout.CalculateColumnWidths([]string{"_id"}, nil),
		[][]string{{"64b7f0", strings.Repeat("wide", 100)}})
	if len(widths) != 1 {
		t.Fatalf("%d widths were answered for one column", len(widths))
	}
}
