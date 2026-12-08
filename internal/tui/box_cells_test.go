package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/theme"
	"github.com/masumedb/masume/internal/tui/layout"
)

func TestMapCellsKeepsEveryColumn(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	line := red.Render("ab") + "cd" + red.Render("é")
	cells := mapCells(line)
	if len(cells) != 5 {
		t.Fatalf("the line has %d cells, wanted 5", len(cells))
	}
	if cells[0].text != "a" || cells[1].text != "b" || cells[4].text != "é" {
		t.Errorf("the cells read %q", cells)
	}
	if cells[0].sgr == "" || cells[2].sgr != "" {
		t.Errorf("the escapes did not follow the cells: %q", cells)
	}
}

func TestWriteCellsRoundTrips(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	blue := lipgloss.NewStyle().Background(lipgloss.Color("#0000ff"))
	line := red.Render("ab") + blue.Render("cd") + "ef"

	written := writeCells(mapCells(line))
	if lipgloss.Width(written) != lipgloss.Width(line) {
		t.Errorf("the width changed from %d to %d",
			lipgloss.Width(line), lipgloss.Width(written))
	}
	if stripEscapes(written) != stripEscapes(line) {
		t.Errorf("the text changed from %q to %q",
			stripEscapes(line), stripEscapes(written))
	}
	if !strings.Contains(written, "255;0;0") || !strings.Contains(written, "0;0;255") {
		t.Errorf("a colour was lost: %q", written)
	}
}

func TestMapCellsCountsAWideCellTwice(t *testing.T) {
	cells := mapCells("漢a")
	if len(cells) != 3 {
		t.Fatalf("a wide cell gave %d cells, wanted 3", len(cells))
	}
	if cells[1].text != "" || cells[2].text != "a" {
		t.Errorf("the column beside a wide cell holds %q", cells[1].text)
	}
}

func TestMapCellsKeepsAGraphemeClusterInOneCell(t *testing.T) {
	cells := mapCells("a👍🏽1️⃣b")
	texts := make([]string, 0, len(cells))
	for _, cell := range cells {
		texts = append(texts, cell.text)
	}
	wanted := []string{"a", "👍🏽", "", "1️⃣", "", "b"}
	if strings.Join(texts, "|") != strings.Join(wanted, "|") {
		t.Errorf("the cells read %q, wanted %q", texts, wanted)
	}
}

func TestCutRowKeepsEveryGraphemeClusterWhole(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	for _, text := range []string{
		"ab👍🏽cd", "ab👨‍👩‍👧cd", "ab❤️cd", "ab1️⃣cd", "a1️⃣",
		"1️⃣b", "ab漢字cd", "abécd",
	} {
		row := red.Render(text)
		for cells := 1; cells < lipgloss.Width(text); cells++ {
			head, tail, covered := cutRow(row, cells)
			if covered != cells || lipgloss.Width(head) != cells {
				t.Errorf("%q cut at %d covers %d and draws %d cells", text, cells, covered,
					lipgloss.Width(head))
			}
			joined := strings.TrimRight(stripEscapes(head), " ") + stripEscapes(tail)
			if joined != text {
				t.Errorf("%q cut at %d splits a cluster: %q and %q", text, cells,
					stripEscapes(head), stripEscapes(tail))
			}
		}
	}
}

func TestFollowColumnCursorMovesTheWindow(t *testing.T) {
	shape := GridShape{Widths: []int{10, 10, 10, 10, 10}}
	shape.Columns = make([]query.ResultColumn, len(shape.Widths))
	model := &Model{styles: NewStyles(theme.NewRegistry())}
	tab := &app.Tab{Frozen: map[int]bool{}}

	// Two columns fit, so the window follows the cursor to the last one.
	model.readPaneView(tab).gridColumn = 4
	plan := model.followColumnCursor(tab, shape, 22)
	if model.readPaneView(tab).gridColumnOffset != 4-plan.VisibleCount+1 {
		t.Errorf("the window opens at %d, showing %d of them",
			model.readPaneView(tab).gridColumnOffset, plan.VisibleCount)
	}
	if model.readPaneView(tab).gridColumn < plan.WindowStart ||
		model.readPaneView(tab).gridColumn >= plan.WindowStart+plan.VisibleCount {
		t.Errorf("the cursor sits outside the window it was moved to")
	}

	// Stepping back to the first column moves the window with it.
	model.readPaneView(tab).gridColumn = 0
	plan = model.followColumnCursor(tab, shape, 22)
	if model.readPaneView(tab).gridColumnOffset != 0 || plan.WindowStart != 0 {
		t.Errorf("the window opens at %d, wanted the first column", model.readPaneView(tab).gridColumnOffset)
	}

	// A frozen column is always drawn, so the window stays where it was.
	model.readPaneView(tab).gridColumnOffset = 3
	tab.Frozen[1] = true
	model.readPaneView(tab).gridColumn = 1
	model.followColumnCursor(tab, shape, 22)
	if model.readPaneView(tab).gridColumnOffset != 3 {
		t.Errorf("a frozen column moved the window to %d", model.readPaneView(tab).gridColumnOffset)
	}
}

// A window the wheel rolled sideways keeps where it stands, and follows the cursor again at
// the next move of it.
func TestFollowColumnCursorKeepsWhereTheWheelRolledTo(t *testing.T) {
	shape := GridShape{Widths: []int{10, 10, 10, 10, 10}}
	shape.Columns = make([]query.ResultColumn, len(shape.Widths))
	model := &Model{styles: NewStyles(theme.NewRegistry())}
	tab := &app.Tab{Frozen: map[int]bool{}}

	model.readPaneView(tab).gridColumnOffset, model.readPaneView(tab).gridColumnRolled = 3, true
	plan := model.followColumnCursor(tab, shape, 22)
	if model.readPaneView(tab).gridColumnOffset != 3 || plan.WindowStart != 3 {
		t.Errorf("the frame pulled the window back to %d", model.readPaneView(tab).gridColumnOffset)
	}

	// The wheel never runs past the last column.
	model.readPaneView(tab).gridColumnOffset = 40
	model.followColumnCursor(tab, shape, 22)
	if model.readPaneView(tab).gridColumnOffset != 4 {
		t.Errorf("the window ran to column %d", model.readPaneView(tab).gridColumnOffset)
	}

	model.readPaneView(tab).gridColumnRolled = false
	model.followColumnCursor(tab, shape, 22)
	if model.readPaneView(tab).gridColumnOffset != 0 {
		t.Errorf("the window did not follow the cursor back, it stands at %d",
			model.readPaneView(tab).gridColumnOffset)
	}
}

func TestHiddenColumnCounts(t *testing.T) {
	tab := &app.Tab{Frozen: map[int]bool{0: true}}
	plan := layout.ColumnPlan{WindowStart: 2, VisibleCount: 2}
	hidden := countHiddenColumns(tab, plan, 8)
	// The window counts places among the seven columns it scrolls through. The frozen
	// column is drawn, so it is in neither count.
	if hidden.left != 2 || hidden.right != 3 {
		t.Errorf("the counts are %d left and %d right, wanted 2 and 3",
			hidden.left, hidden.right)
	}
}

func TestRenderBoxPaintsBorderNotesOnBoxGround(t *testing.T) {
	styles := NewStyles(theme.NewRegistry())
	styledNoBg := styles.Muted().Render(" uptime 3h ")
	rows := styles.RenderBoxRows(BoxOptions{
		Width: 50, Height: 4,
		Title:      " metadata · text ",
		Note:       " 62 chars · 1 line ",
		BottomNote: styledNoBg,
		Ground:     styles.Theme.Panel,
	})
	for _, rowIndex := range []int{0, len(rows) - 1} {
		for col, cell := range mapCells(rows[rowIndex]) {
			if !strings.Contains(cell.sgr, "48;") {
				t.Errorf("row %d col %d (%q) has no background SGR: %q",
					rowIndex, col, cell.text, cell.sgr)
				break
			}
		}
	}
}
