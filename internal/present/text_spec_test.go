package present_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// Invalid bytes must still draw a character and not leave a gap in the row.
func TestSafeTextAnswersTextForBytesThatAreNotText(t *testing.T) {
	written := format.SafeText(string([]byte{0xff, 0xfe, 0x41}))
	if written == "" {
		t.Error("bytes that are not text became nothing")
	}
	if present.MeasureText(written) <= 0 {
		t.Errorf("%q measures %d cells", written, present.MeasureText(written))
	}
}

// The width of a row is the number of terminal cells, so a wide character counts as two and
// a combining mark counts as zero.
func TestMeasureTextCountsTheCellsATerminalDraws(t *testing.T) {
	for _, held := range []struct {
		name  string
		text  string
		cells int
	}{
		{"nothing", "", 0},
		{"plain letters", "ada", 3},
		{"a wide character", "漢", 2},
		{"wide and narrow together", "漢a", 3},
		{"a combining mark", "é", 1},
	} {
		t.Run(held.name, func(t *testing.T) {
			if answered := present.MeasureText(held.text); answered != held.cells {
				t.Errorf("%q measures %d cells, wanted %d", held.text, answered, held.cells)
			}
		})
	}
}

// A cut must never leave more cells than the column has, or the next row moves.
func TestTruncateTextNeverPassesTheWidth(t *testing.T) {
	for _, text := range []string{
		"", "a", "ada", "a much longer value than the column",
		"漢字漢字漢字", "ééé", strings.Repeat("wide 漢 ", 8),
	} {
		for _, width := range []int{0, 1, 2, 3, 5, 10, 40} {
			written := present.TruncateText(text, width)
			if measured := present.MeasureText(written); measured > width {
				t.Errorf("%q cut to %d measures %d: %q", text, width, measured, written)
			}
		}
	}
}

// A cut cannot leave half of a wide character, so the cut is before it and the row is one
// cell short and not one cell too long.
func TestTruncateTextDoesNotSplitAWideCharacter(t *testing.T) {
	// Three wide characters are six cells. Five cells hold two of them and the ellipsis.
	written := present.TruncateText("漢字漢", 5)
	if measured := present.MeasureText(written); measured > 5 {
		t.Errorf("%q measures %d cells, wanted 5 at most", written, measured)
	}
}

// A cut from the start keeps the end of the text and never passes the width.
func TestTruncateTextStartKeepsTheEnd(t *testing.T) {
	for _, held := range []struct {
		text  string
		width int
		want  string
	}{
		{"orders.csv", 20, "orders.csv"},
		{"orders.csv", 7, "…rs.csv"},
		{"orders.csv", 1, "…"},
		{"orders.csv", 0, ""},
		{"漢字漢", 4, "… 漢"},
	} {
		written := present.TruncateTextStart(held.text, held.width)
		if written != held.want {
			t.Errorf("%q cut to %d is %q, wanted %q", held.text, held.width, written, held.want)
		}
	}
}

// A path is cut from the start at a separator, and the home directory is shown as `~`.
func TestTruncatePathKeepsTheFileName(t *testing.T) {
	t.Setenv("HOME", "/home/ada")
	for _, held := range []struct {
		path  string
		width int
		want  string
	}{
		{"/tmp/app/orders.csv", 40, "/tmp/app/orders.csv"},
		{"/tmp/scratchpad/app/orders.csv", 26, "…/app/orders.csv"},
		{"/tmp/scratchpad/app/orders.csv", 28, "…/scratchpad/app/orders.csv"},
		{"/tmp/app/a-very-long-file-name.csv", 12, "…le-name.csv"},
		{"/home/ada/work/orders.csv", 40, "~/work/orders.csv"},
		{"/home/ada/work/scratchpad/orders.csv", 20, "…/orders.csv"},
		{"/home/adam/orders.csv", 40, "/home/adam/orders.csv"},
	} {
		written := present.TruncatePath(held.path, held.width)
		if written != held.want {
			t.Errorf("%q cut to %d is %q, wanted %q", held.path, held.width, written, held.want)
		}
		if measured := present.MeasureText(written); measured > held.width {
			t.Errorf("%q cut to %d measures %d", held.path, held.width, measured)
		}
	}
}

// A pad fills the column, so every row of a grid has the same width.
func TestPadTextFillsToTheWidth(t *testing.T) {
	for _, held := range []struct {
		text  string
		width int
	}{
		{"", 5}, {"ada", 5}, {"ada", 3}, {"漢", 5}, {"é", 4},
	} {
		written := present.PadText(held.text, held.width)
		if measured := present.MeasureText(written); measured != held.width {
			t.Errorf("%q padded to %d measures %d", held.text, held.width, measured)
		}
	}
}

// A value longer than the column is cut and a shorter value is padded, so the result is
// always exactly the width.
func TestFitTextIsAlwaysTheWidthAsked(t *testing.T) {
	for _, text := range []string{"", "a", "ada", "a much longer value", "漢字漢字"} {
		for _, width := range []int{1, 3, 8, 20} {
			written := present.FitText(text, width)
			if measured := present.MeasureText(written); measured != width {
				t.Errorf("%q fitted to %d measures %d: %q", text, width, measured, written)
			}
		}
	}
}
