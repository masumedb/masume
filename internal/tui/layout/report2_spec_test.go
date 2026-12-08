package layout_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/tui/layout"
)

func TestAlignCardHeightLeavesAnEvenNumberOfRowsAboveAndBelow(t *testing.T) {
	// A card is centred, so an odd gap cannot be split. The extra half row would move
	// the last row of the card off the screen, so the card takes that row.
	for _, held := range []struct {
		name      string
		height    int
		available int
		want      int
	}{
		{"a gap that shares already", 10, 30, 10},
		{"an odd gap on a card that fits", 11, 30, 12},
		{"an odd gap on a card taller than the pane", 31, 30, 30},
		{"a card exactly as tall", 30, 30, 30},
		{"a card of nothing", 0, 30, 0},
	} {
		t.Run(held.name, func(t *testing.T) {
			got := layout.AlignCardHeight(held.height, held.available)
			if got != held.want {
				t.Errorf("AlignCardHeight(%d, %d) = %d, want %d",
					held.height, held.available, got, held.want)
			}
			if (held.available-got)%2 != 0 {
				t.Errorf("a height of %d leaves an odd gap in %d", got, held.available)
			}
		})
	}
}

func TestPlanDetailColumnsFitsTheColumnsToThePane(t *testing.T) {
	headers := []string{"name", "type", "definition"}
	rows := [][]string{
		{"id", "integer", "generated always as identity"},
		{"customer", "text", "not null"},
	}
	for _, available := range []int{20, 40, 80, 200} {
		widths := layout.PlanDetailColumns(headers, rows, available, 1)
		if len(widths) != len(headers) {
			t.Fatalf("got %d widths, want %d", len(widths), len(headers))
		}
		spent := 0
		for _, width := range widths {
			if width < 1 {
				t.Errorf("width %v holds a column of nothing at %d", widths, available)
			}
			spent += width + 1
		}
		if spent-1 > available && available >= 40 {
			t.Errorf("at %d the columns spend %d: %v", available, spent-1, widths)
		}
	}
}

func TestPlanDetailColumnsTakesTheExtraWidthFromTheWidestColumn(t *testing.T) {
	// A name column keeps its names and a definition column shrinks.
	headers := []string{"name", "definition"}
	rows := [][]string{{"id", strings.Repeat("x", 200)}}
	widths := layout.PlanDetailColumns(headers, rows, 40, 1)
	if widths[0] >= widths[1] {
		t.Errorf("the name column is %d and the definition %d, want the definition wider",
			widths[0], widths[1])
	}
}

func TestPlanDetailColumnsAnswersNothingForNoColumns(t *testing.T) {
	if widths := layout.PlanDetailColumns(nil, nil, 40, 1); len(widths) != 0 {
		t.Errorf("got %v, want nothing", widths)
	}
}
