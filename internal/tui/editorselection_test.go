package tui

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/theme"
)

// buildEditingModel answers a model whose editor holds a statement and the caret, which is
// what every key of the editor is read against.
func buildEditingModel(t *testing.T, text string, caret int) (*Model, *app.Connection, *app.Tab) {
	t.Helper()
	model := buildOfflineModel(t, 120, 34)
	connection := model.Active()
	tab := connection.Active()
	model.readTabView(tab).focus = app.PaneEditor
	tab.Editor = app.NewEditorBuffer(text, caret)
	return model, connection, tab
}

// pressEditorKey sends one press to the workspace, as the terminal reports it.
func pressEditorKey(model *Model, key tea.Key) *Model {
	next, _ := model.readWorkspaceKey(key)
	return next.(*Model)
}

// Shift and an arrow grow the selection. The registry must not take these keys while the
// caret is in the editor, or nothing is ever selected.
func TestShiftAndAnArrowSelectInTheEditor(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id\nfrom orders", 0)

	for range 6 {
		model = pressEditorKey(model, tea.Key{Code: tea.KeyRight, Mod: uv.ModShift})
	}
	if tab.Editor.Selection() != "select" {
		t.Fatalf("six presses of Shift and Right select %q", tab.Editor.Selection())
	}
	model = pressEditorKey(model, tea.Key{Code: tea.KeyDown, Mod: uv.ModShift})
	if tab.Editor.Selection() != "select id\nfrom o" {
		t.Errorf("Shift and Down selects %q", tab.Editor.Selection())
	}
	if !model.holdsSelection() {
		t.Error("the status bar was not told there is a selection")
	}
}

func TestControlAndASelectsTheWholeStatement(t *testing.T) {
	const text = "select id\nfrom orders"
	model, _, tab := buildEditingModel(t, text, 3)

	model = pressEditorKey(model, tea.Key{Code: 'a', Text: "a", Mod: uv.ModCtrl})
	if tab.Editor.Selection() != text {
		t.Errorf("Ctrl+A selects %q", tab.Editor.Selection())
	}
	if !model.holdsSelection() {
		t.Error("the status bar was not told there is a selection")
	}
}

func TestHomeAndEndReachTheEndsOfTheLineAndControlTheEndsOfTheStatement(t *testing.T) {
	const text = "select id\nfrom orders"
	model, _, tab := buildEditingModel(t, text, len("select id\nfrom"))

	model = pressEditorKey(model, tea.Key{Code: tea.KeyHome})
	if tab.Editor.Caret != len("select id\n") {
		t.Errorf("Home answers %d, wanted the start of the line", tab.Editor.Caret)
	}
	model = pressEditorKey(model, tea.Key{Code: tea.KeyEnd})
	if tab.Editor.Caret != len(text) {
		t.Errorf("End answers %d, wanted the end of the line", tab.Editor.Caret)
	}
	model = pressEditorKey(model, tea.Key{Code: tea.KeyHome, Mod: uv.ModCtrl})
	if tab.Editor.Caret != 0 {
		t.Errorf("Ctrl+Home answers %d, wanted the top of the statement", tab.Editor.Caret)
	}
	pressEditorKey(model, tea.Key{Code: tea.KeyEnd, Mod: uv.ModCtrl})
	if tab.Editor.Caret != len(text) {
		t.Errorf("Ctrl+End answers %d, wanted the foot of the statement", tab.Editor.Caret)
	}
}

func TestControlAndAnArrowStepsOverAWord(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id from orders", 0)

	model = pressEditorKey(model, tea.Key{Code: tea.KeyRight, Mod: uv.ModCtrl})
	if tab.Editor.Caret != len("select") {
		t.Errorf("Ctrl+Right answers %d", tab.Editor.Caret)
	}
	model = pressEditorKey(model, tea.Key{
		Code: tea.KeyRight, Mod: uv.ModCtrl | uv.ModShift})
	if tab.Editor.Selection() != " id" {
		t.Errorf("Ctrl+Shift+Right selects %q", tab.Editor.Selection())
	}
	pressEditorKey(model, tea.Key{Code: tea.KeyBackspace, Mod: uv.ModAlt})
	if tab.Editor.Text != "select from orders" {
		t.Errorf("Alt+Backspace answers %q", tab.Editor.Text)
	}
}

func TestTypingTakesThePlaceOfTheSelection(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id from orders", 0)

	model = pressEditorKey(model, tea.Key{Code: 'a', Text: "a", Mod: uv.ModCtrl})
	pressEditorKey(model, tea.Key{Code: 'x', Text: "x"})
	if tab.Editor.Text != "x" {
		t.Errorf("typing over the whole statement answers %q", tab.Editor.Text)
	}
}

// A line opened in the middle of a statement leaves no selection, or the character typed
// after it takes the place of everything below the caret.
func TestOpeningALineKeepsWhatIsUnderIt(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id\nfrom orders", len("select id"))

	model = pressEditorKey(model, tea.Key{Code: tea.KeyEnter})
	if tab.Editor.HasSelection() {
		t.Fatalf("the buffer came back holding %q", tab.Editor.Selection())
	}
	pressEditorKey(model, tea.Key{Code: 'x', Text: "x"})
	if tab.Editor.Text != "select id\nx\nfrom orders" {
		t.Errorf("typing on the new line answers %q", tab.Editor.Text)
	}
}

func TestControlAndZTakesTheLastEditBack(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id", len("select id"))

	for _, letter := range " x" {
		model = pressEditorKey(model, tea.Key{Code: letter, Text: string(letter)})
	}
	if tab.Editor.Text != "select id x" {
		t.Fatalf("typing answers %q", tab.Editor.Text)
	}
	model = pressEditorKey(model, tea.Key{Code: 'z', Text: "z", Mod: uv.ModCtrl})
	if tab.Editor.Text != "select id" {
		t.Errorf("Ctrl+Z answers %q", tab.Editor.Text)
	}
	pressEditorKey(model, tea.Key{Code: 'z', Text: "z", Mod: uv.ModAlt})
	if tab.Editor.Text != "select id x" {
		t.Errorf("Alt+Z answers %q", tab.Editor.Text)
	}
}

// The terminal pastes as one message, whatever key it was asked with, and the lines it
// carries are broken the way the buffer breaks its own.
func TestAPasteFromTheTerminalReachesTheStatement(t *testing.T) {
	model, _, tab := buildEditingModel(t, "", 0)

	next, _ := model.Update(tea.PasteMsg{Content: "select id\r\nfrom orders"})
	model = next.(*Model)
	if tab.Editor.Text != "select id\nfrom orders" {
		t.Errorf("the paste answers %q", tab.Editor.Text)
	}
	if tab.Editor.Caret != len(tab.Editor.Text) {
		t.Errorf("the caret stands at %d, wanted the end of the paste", tab.Editor.Caret)
	}
	// One press takes the whole paste back.
	pressEditorKey(model, tea.Key{Code: 'z', Text: "z", Mod: uv.ModCtrl})
	if tab.Editor.Text != "" {
		t.Errorf("the undo of a paste answers %q", tab.Editor.Text)
	}
}

func TestAPasteOutsideTheEditorLeavesTheStatementAlone(t *testing.T) {
	model, _, tab := buildEditingModel(t, "", 0)
	model.readTabView(tab).focus = app.PaneSidebar

	model.Update(tea.PasteMsg{Content: "select id"})
	if tab.Editor.Text != "" {
		t.Errorf("a paste outside the editor wrote %q", tab.Editor.Text)
	}
}

func TestResolveLineSelection(t *testing.T) {
	for _, held := range []struct {
		name             string
		from, to, length int
		wantFrom, wantTo int
	}{
		{"inside the line", 2, 5, 10, 2, 5},
		{"opening before the line", -4, 5, 10, 0, 5},
		// The break at the end of the line takes a cell of its own.
		{"running past the line", 2, 40, 10, 2, 11},
		{"before the line", -8, -3, 10, 0, 0},
		{"after the line", 12, 20, 10, 0, 0},
	} {
		from, to := resolveLineSelection(held.from, held.to, held.length)
		if from != held.wantFrom || to != held.wantTo {
			t.Errorf("%s answers %d to %d, wanted %d to %d",
				held.name, from, to, held.wantFrom, held.wantTo)
		}
	}
}

// The selection has to be drawn, or Shift and the arrows move a caret nobody can follow.
func TestTheEditorDrawsTheSelectionItHolds(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id\nfrom orders", 0)
	selected := resolveOpening(model.styles.Theme.Text, model.styles.Theme.Selection)
	if selected == "" {
		t.Fatal("the theme names no ground for a selection")
	}

	plain := strings.Join(model.renderEditor(model.Active(), tab, 60, 10), "\n")
	if strings.Contains(plain, selected) {
		t.Error("the ground of a selection is drawn although nothing is selected")
	}

	tab.Editor.SelectAll()
	drawn := strings.Join(model.renderEditor(model.Active(), tab, 60, 10), "\n")
	if !strings.Contains(drawn, selected) {
		t.Error("the statement is selected and the ground of the selection is not drawn")
	}
}

// A press of the pointer puts the caret where it stands, two take the word under it, and a
// drag grows the selection to where it is dragged.
func TestThePointerPlacesTheCaretInTheStatement(t *testing.T) {
	model, connection, tab := buildEditingModel(t, "select id\nfrom orders", 0)
	model.render()

	left := model.layout.editorTextLeft
	top := model.layout.editorTextTop
	model.pressEditor(connection, tab, tea.Mouse{X: left + 3, Y: top, Button: tea.MouseLeft})
	if tab.Editor.Caret != 3 {
		t.Errorf("a press answers a caret at %d, wanted 3", tab.Editor.Caret)
	}

	model.dragEditor(tea.Mouse{X: left + 2, Y: top + 1, Button: tea.MouseLeft})
	if tab.Editor.Selection() != "ect id\nfr" {
		t.Errorf("a drag selects %q", tab.Editor.Selection())
	}
	if !model.holdsSelection() {
		t.Error("the status bar was not told there is a selection")
	}
}

func TestAPressOnTheGutterReachesTheStartOfTheLine(t *testing.T) {
	model, connection, tab := buildEditingModel(t, "select id\nfrom orders", 0)
	model.render()

	model.pressEditor(connection, tab, tea.Mouse{
		X: model.layout.editorTextLeft - 2,
		Y: model.layout.editorTextTop + 1, Button: tea.MouseLeft,
	})
	if tab.Editor.Caret != len("select id\n") {
		t.Errorf("a press on the gutter answers %d", tab.Editor.Caret)
	}
}

// A long line is moved left only as far as it must be, so the words before the caret stay
// in view while the caret walks along it.
func TestTheEditorHoldsALongLineWhereItStands(t *testing.T) {
	line := strings.Repeat("a", 300)
	model, _, tab := buildEditingModel(t, line, 200)
	model.renderEditor(model.Active(), tab, 60, 10)
	moved := model.readPaneView(tab).editorColumnOffset

	if moved == 0 {
		t.Fatal("a caret 200 cells along a line left the pane where it was")
	}
	// A step back along the line leaves the pane where it stands, because the caret is
	// still on it.
	tab.Editor.PlaceCaret(190, false)
	model.renderEditor(model.Active(), tab, 60, 10)
	if model.readPaneView(tab).editorColumnOffset != moved {
		t.Errorf("a step back along the line moved the pane from %d to %d",
			moved, model.readPaneView(tab).editorColumnOffset)
	}
	tab.Editor.PlaceCaret(0, false)
	model.renderEditor(model.Active(), tab, 60, 10)
	if model.readPaneView(tab).editorColumnOffset != 0 {
		t.Errorf("the caret is at the start and the pane stands at %d",
			model.readPaneView(tab).editorColumnOffset)
	}
}

// Two presses take the word under the pointer, and three take the line.
func TestTwoPressesTakeAWordAndThreeTakeTheLine(t *testing.T) {
	model, connection, tab := buildEditingModel(t, "select id\nfrom orders", 0)
	model.render()
	at := tea.Mouse{
		X: model.layout.editorTextLeft + 7, Y: model.layout.editorTextTop,
		Button: tea.MouseLeft,
	}

	model.pressEditor(connection, tab, at)
	model.pressEditor(connection, tab, at)
	if tab.Editor.Selection() != "id" {
		t.Errorf("two presses select %q", tab.Editor.Selection())
	}
	model.pressEditor(connection, tab, at)
	if tab.Editor.Selection() != "select id\n" {
		t.Errorf("three presses select %q", tab.Editor.Selection())
	}
}

// A drag over the statement belongs to the buffer, so the cells of the frame keep no
// selection of their own and the two are never painted over each other.
func TestADragOverTheStatementLeavesTheCellsAlone(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id\nfrom orders", 0)
	model.render()

	next, _ := model.readMouse(tea.MouseClickMsg{
		X: model.layout.editorTextLeft + 2, Y: model.layout.editorTextTop,
		Button: tea.MouseLeft,
	})
	model = next.(*Model)
	if model.pointer.selection.dragging {
		t.Error("a press on the statement began a drag over the cells of the frame")
	}
	if !model.pointer.drag.holds(dragEditorText) {
		t.Fatal("a press on the statement began no drag of the buffer")
	}

	next, _ = model.readMouseMotion(tea.MouseMotionMsg{
		X: model.layout.editorTextLeft + 6, Y: model.layout.editorTextTop,
		Button: tea.MouseLeft,
	})
	model = next.(*Model)
	if tab.Editor.Selection() != "lect" {
		t.Errorf("the drag selects %q", tab.Editor.Selection())
	}

	next, _ = model.readMouseRelease(tea.MouseReleaseMsg{
		X: model.layout.editorTextLeft + 6, Y: model.layout.editorTextTop,
	})
	model = next.(*Model)
	if model.pointer.drag.holds(dragEditorText) {
		t.Error("the drag of the buffer outlived the release")
	}
	if tab.Editor.Selection() != "lect" {
		t.Errorf("the release let the selection go, leaving %q", tab.Editor.Selection())
	}
}

// The wheel over the statement moves its lines, and the caret comes back into view at the
// next press of a key.
func TestTheWheelMovesTheLinesOfTheStatement(t *testing.T) {
	lines := make([]string, 40)
	for at := range lines {
		lines[at] = "select " + strings.Repeat("a", at%5+1)
	}
	model, _, tab := buildEditingModel(t, strings.Join(lines, "\n"), 0)
	model.render()

	next, _ := model.readMouseWheel(tea.MouseWheelMsg{
		X: model.layout.editorTextLeft, Y: model.layout.editorTextTop,
		Button: tea.MouseWheelDown,
	})
	model = next.(*Model)
	if model.readPaneView(tab).editorRowOffset != 1 || !model.readPaneView(tab).editorRolled {
		t.Errorf("one turn answers offset %d, rolled %v", model.readPaneView(tab).editorRowOffset, model.readPaneView(tab).editorRolled)
	}
	model.render()
	if model.readPaneView(tab).editorRowOffset != 1 {
		t.Errorf("the frame pulled the lines back to %d", model.readPaneView(tab).editorRowOffset)
	}

	pressEditorKey(model, tea.Key{Code: tea.KeyRight})
	model.render()
	if model.readPaneView(tab).editorRowOffset != 0 {
		t.Errorf("a key left the lines at %d, wanted the caret back in view",
			model.readPaneView(tab).editorRowOffset)
	}
}

// selectionContrastFloor is the least the ground of a selection may stand out from the
// ground of the pane. Below it the selection cannot be seen at all.
const selectionContrastFloor = 1.35

// Every theme has to give the selection a ground of its own: one that can be seen against
// the pane, and one the text still reads on.
func TestEveryThemeDrawsASelectionThatCanBeRead(t *testing.T) {
	model := buildOfflineModel(t, 120, 34)
	for _, choice := range model.styles.registry.ListThemeChoices() {
		problems, applied := model.styles.ApplyThemeByName(choice.Name)
		if !applied || len(problems) > 0 {
			t.Errorf("current %q reports %v", choice.Name, problems)
			continue
		}
		current := model.styles.Theme
		if current.Selection == nil {
			t.Errorf("current %q names no ground for a selection", choice.Name)
			continue
		}
		if stood := theme.CalculateContrastRatio(
			current.Selection, current.Panel); stood < selectionContrastFloor {
			t.Errorf("the selection of current %q stands at %.2f against the pane",
				choice.Name, stood)
		}
		if read := theme.CalculateContrastRatio(
			current.Text, current.Selection); read < theme.TextContrastFloor {
			t.Errorf("the text of current %q reads at %.2f on its selection",
				choice.Name, read)
		}
	}
}

// An empty line inside a selection still shows one cell, or a blank line reads as a hole in
// what was selected.
func TestAnEmptyLineInsideASelectionShowsACell(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id\n\nfrom orders", 0)
	tab.Editor.SelectAll()
	selected := resolveOpening(model.styles.Theme.Text, model.styles.Theme.Selection)

	rows := model.renderEditor(model.Active(), tab, 60, 10)
	// The border takes the first row, so the second line of the statement is the third.
	if !strings.Contains(rows[2], selected) {
		t.Errorf("the empty line inside the selection is drawn as %q", rows[2])
	}
}

// A byte of the buffer is not a cell of the screen, so a press on a line with wide glyphs in
// it lands on the character under the pointer.
func TestAPressLandsOnTheCharacterUnderThePointer(t *testing.T) {
	model, connection, tab := buildEditingModel(t, "select '漢字' as name", 0)
	model.render()
	// The word stands 14 cells along the line: 8 for "select '", 4 for the glyphs, and
	// two for the quote and the blank after it.
	model.pressEditor(connection, tab, tea.Mouse{
		X: model.layout.editorTextLeft + 14, Y: model.layout.editorTextTop,
		Button: tea.MouseLeft,
	})

	if rest := tab.Editor.Text[tab.Editor.Caret:]; rest != "as name" {
		t.Errorf("the caret stands before %q, wanted \"as name\"", rest)
	}
}

// The list of names is placed from the caret, which stands where the cells of the line put it
// and not where its bytes would.
func TestTheCaretColumnCountsTheCellsOfTheLine(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select '漢字' as name", len("select '漢字' "))
	model.renderEditor(model.Active(), tab, 60, 10)

	// The caret stands after the quote and the blank, 14 cells along the line.
	wanted := model.layout.editorTextLeft + 14
	if model.caretColumn != wanted {
		t.Errorf("the caret stands in cell %d, wanted %d", model.caretColumn, wanted)
	}
}

// The copy keeps the selection, so the keys that work on one still reach it. The press after
// it quits, because what stands selected is on the clipboard already.
func TestACopyKeepsTheSelectionOfTheStatement(t *testing.T) {
	model, _, tab := buildEditingModel(t, "select id from orders", 0)
	tab.Editor.SelectRange(0, len("select id"))

	model.copySelection(tab.Editor.Selection())

	if tab.Editor.Selection() != "select id" {
		t.Errorf("the copy left %q selected", tab.Editor.Selection())
	}
	if model.holdsSelection() {
		t.Error("the bar still offers a copy of what it copied already")
	}
}

// The format writes the statement out again, and the caret keeps the token it stood on so a
// long statement is not read from the top again.
func TestTheFormatKeepsTheCaretOnItsToken(t *testing.T) {
	written := "select id, name from orders where id = 1"
	model, connection, tab := buildEditingModel(t, written, len("select id, name from orders where "))

	model.runEditorAction(connection, tab, keymap.Match{Action: keymap.ActionFormatSQL})

	if rest := tab.Editor.Text[tab.Editor.Caret:]; !strings.HasPrefix(rest, "id = 1") {
		t.Errorf("the caret stands before %q", rest)
	}
	if strings.Count(tab.Editor.Text, "\n") == 0 {
		t.Error("the statement was not written out again")
	}
}

// Only the lines the pane draws are coloured, because a statement of thousands of lines is
// coloured on every press and nothing below the pane is on the screen.
func TestTheEditorColoursTheLinesItDraws(t *testing.T) {
	lines := []string{}
	for at := range 400 {
		lines = append(lines, "select "+strconv.Itoa(at)+";")
	}
	written := strings.Join(lines, "\n")
	model, connection, tab := buildEditingModel(t, written, 0)
	text := tab.Editor.Lines()

	spans := model.buildEditorHighlights(connection, tab, text, nil, 10, 20)

	for line := range spans {
		if line < 10 || line >= 20 {
			t.Errorf("line %d was coloured, and the pane draws lines 10 to 19", line)
		}
	}
	if len(spans) == 0 {
		t.Error("the lines the pane draws were not coloured")
	}
}
