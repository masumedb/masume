package present_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/present"
)

// A document can hold kilobytes in one field, and its column is drawn at the maximum width in
// every case. A measurement that stops at the maximum gives the same width for every shorter
// text, so the grid layout does not change.
func TestMeasureTextUpToAnswersTheExactWidthBelowTheLimit(t *testing.T) {
	for _, held := range []struct {
		name string
		text string
	}{
		{"nothing", ""},
		{"plain letters", "ada"},
		{"a wide character", "漢"},
		{"wide and narrow together", "漢a漢a"},
		{"a combining mark", "é"},
		{"a control character", "back\rhere"},
		{"an escape", "red\x1b[31mtext"},
		{"bytes that are no text", string([]byte{0xff, 0xfe, 0x41})},
		{"the replacement character itself", "a�b"},
	} {
		t.Run(held.name, func(t *testing.T) {
			wanted := present.MeasureText(held.text)
			if answered := present.MeasureTextUpTo(held.text, wanted+1); answered != wanted {
				t.Errorf("%q measures %d cells up to the limit, wanted %d",
					held.text, answered, wanted)
			}
		})
	}
}

// A text above the limit is not measured further and is never reported as narrower than the
// limit, so a column at its maximum width stays there.
func TestMeasureTextUpToStopsAtTheLimit(t *testing.T) {
	for _, held := range []struct {
		name string
		text string
	}{
		{"a long line", strings.Repeat("a", 4000)},
		{"a long line of wide characters", strings.Repeat("漢", 4000)},
		{"a document written as one line", strings.Repeat(`{"note":"a note"},`, 500)},
	} {
		t.Run(held.name, func(t *testing.T) {
			if answered := present.MeasureTextUpTo(held.text, 28); answered < 28 {
				t.Errorf("%d cells were counted, wanted the limit of 28 or more", answered)
			}
		})
	}
}

// A limit of zero measures nothing, because a column of zero width draws no cell.
func TestMeasureTextUpToAnswersNothingForNoLimit(t *testing.T) {
	if answered := present.MeasureTextUpTo("ada", 0); answered != 0 {
		t.Errorf("a limit of nothing measured %d cells", answered)
	}
}

// The editor counts bytes and the screen counts cells, so the two are read against each other
// where the caret is drawn and where a press of the pointer lands.
func TestFindCellOfByteCountsTheCellsBeforeTheOffset(t *testing.T) {
	for _, held := range []struct {
		name   string
		text   string
		offset int
		want   int
	}{
		{"the start", "select", 0, 0},
		{"plain letters", "select", 3, 3},
		{"past the end", "select", 40, 6},
		{"after a two-byte character", "'ä' = x", 4, 3},
		{"after a wide character", "'漢' = x", 4, 3},
	} {
		t.Run(held.name, func(t *testing.T) {
			if answered := present.FindCellOfByte(held.text, held.offset); answered != held.want {
				t.Errorf("answered %d, wanted %d", answered, held.want)
			}
		})
	}
}

func TestFindByteOfCellAnswersTheByteTheCellStartsAt(t *testing.T) {
	for _, held := range []struct {
		name string
		text string
		cell int
		want int
	}{
		{"the start", "select", 0, 0},
		{"plain letters", "select", 3, 3},
		{"past the end", "select", 40, 6},
		{"after a two-byte character", "'ä' = x", 3, 4},
		{"after a wide character", "'漢' = x", 4, 5},
		// A press on the right half of a wide glyph puts the caret after it.
		{"the second cell of a wide character", "'漢' = x", 2, 4},
	} {
		t.Run(held.name, func(t *testing.T) {
			if answered := present.FindByteOfCell(held.text, held.cell); answered != held.want {
				t.Errorf("answered %d, wanted %d", answered, held.want)
			}
		})
	}
}
