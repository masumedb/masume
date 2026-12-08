package tui

import (
	"encoding/json"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestReadChordPreservesShiftWithCtrlAndAlt(t *testing.T) {
	chord := ReadChord(tea.Key{Code: 'z', Mod: uv.ModCtrl | uv.ModShift})
	if !chord.Ctrl || !chord.Shift || chord.Key != "z" {
		t.Errorf("Ctrl+Shift+Z parsed as %+v", chord)
	}
	altChord := ReadChord(tea.Key{Code: 'w', Mod: uv.ModAlt | uv.ModShift})
	if !altChord.Meta || !altChord.Shift || altChord.Key != "w" {
		t.Errorf("Alt+Shift+W parsed as %+v", altChord)
	}
}

func TestFormatParameterJSONProducesValidJSONForNonJSONNumbers(t *testing.T) {
	out := formatParameterJSON(
		[]string{"zip", "phone", "nan", "us", "dot", "ok"},
		[]string{"02139", "+15551234567", "NaN", "1_000", ".5", "42"},
	)
	if !json.Valid([]byte(out)) {
		t.Fatalf("formatParameterJSON produced invalid JSON:\n%s", out)
	}
}

func TestResolveVisualColumnRangeSkipsHiddenColumns(t *testing.T) {
	// Schema columns 0, 1 (hidden), 2, 3 -> drawn = [0, 2, 3]
	got := resolveVisualColumnRange([]int{0, 2, 3}, 0, 2)
	if !slices.Equal(got, []int{0, 2}) {
		t.Errorf("resolveVisualColumnRange = %v, want [0 2]", got)
	}
}

func TestPaintCaretOverStartDoesNotDuplicateWideGrapheme(t *testing.T) {
	// '漢' is 2 display cells wide; painting the caret over it must not render '漢' twice.
	out := paintCaretOverStart("漢A", nil, nil)
	stripped := stripEscapes(out)
	if stripped != "漢A" {
		t.Errorf("paintCaretOverStart(\"漢A\") = %q, want \"漢A\"", stripped)
	}
	if ansi.StringWidth(stripped) != 3 {
		t.Errorf("width = %d, want 3", ansi.StringWidth(stripped))
	}
}
