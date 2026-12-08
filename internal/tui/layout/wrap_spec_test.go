package layout_test

import (
	"testing"

	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

func TestWrapWordsKeepsEveryLineInsideTheWidth(t *testing.T) {
	const text = "the server refused the statement because the relation does not exist"
	for _, width := range []int{10, 20, 40} {
		for _, line := range layout.WrapWords(text, width) {
			if measured := present.MeasureText(line); measured > width {
				t.Errorf("a line of %d cells passed the width of %d: %q", measured, width, line)
			}
		}
	}
}

// A word longer than the width must be broken, or it would exceed the pane.
func TestWrapWordsBreaksAWordTooLongForTheWidth(t *testing.T) {
	lines := layout.WrapWords("supercalifragilistic", 6)
	if len(lines) < 2 {
		t.Fatalf("a long word wrapped into %d lines", len(lines))
	}
	for _, line := range lines {
		if measured := present.MeasureText(line); measured > 6 {
			t.Errorf("a line measures %d cells: %q", measured, line)
		}
	}
}

func TestCountWrappedRowsAgreesWithTheWrap(t *testing.T) {
	// The card size comes from the count and the card is drawn with the wrap. A count
	// that is one row too low moves the last row of the text off the card.
	for _, text := range []string{
		"", "   ", "short", "the server refused the statement because the relation does not exist",
		// These words fill the row to the last cell and more words follow. The wrap
		// starts a new row, because the space after the word also needs a cell.
		"one two three four five six", "aa bb cc dd", "a b c d e f g h i j k l",
		"  an indented line that has to wrap somewhere",
		"averylongwordthatcannotbebroken on a space",
		"wide 日本語 text mixed with narrow",
		"one\ntwo",
	} {
		for _, width := range []int{0, -3, 1, 5, 8, 10, 12, 30} {
			counted := layout.CountWrappedRows(text, width)
			wrapped := len(layout.WrapWords(text, width))
			if counted != wrapped {
				t.Errorf("%q at %d counts %d rows and wraps into %d",
					text, width, counted, wrapped)
			}
		}
	}
}

func TestWrapWordsAlwaysEndsOnACharacterWiderThanTheRow(t *testing.T) {
	// A character that does not fit would cut nothing, and the wrap would repeat with the
	// same text. It takes its own row, so the wrap always advances.
	for _, held := range []struct {
		name  string
		text  string
		width int
	}{
		{"a wide character in a row of one cell", "日本語", 1},
		{"a wide character among narrow ones", "wide 日本語 text", 1},
		{"a row of one cell and plain text", "one two", 1},
		{"a wide character in a row of two cells", "日本語", 2},
	} {
		t.Run(held.name, func(t *testing.T) {
			rows := layout.WrapWords(held.text, held.width)
			if len(rows) == 0 {
				t.Fatal("the wrap answered no rows")
			}
			if len(rows) > len([]rune(held.text))+1 {
				t.Errorf("the wrap answered %d rows for %d characters",
					len(rows), len([]rune(held.text)))
			}
			for _, row := range rows {
				if row == "" && len(rows) > 1 {
					t.Errorf("the wrap answered an empty row: %q", rows)
				}
			}
		})
	}
}
