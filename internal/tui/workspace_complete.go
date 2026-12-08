package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/editor"
)

// refreshCompletion builds the list for the caret.
func (model *Model) refreshCompletion(connection *app.Connection, tab *app.Tab) {
	list := &tab.Completion
	if !tab.EditsStatements() {
		model.closeCompletion(tab)
		return
	}
	if model.readTabView(tab).focus != app.PaneEditor || connection.Overlay.IsOpen() || list.Dismissed {
		model.closeCompletion(tab)
		return
	}

	found := connection.BuildCompletions(
		tab.Editor.Text, tab.Editor.Caret, tab.ListResultCompletionColumns())
	if len(found) == 0 {
		model.closeCompletion(tab)
		return
	}
	list.Candidates = found
	list.Selected = 0
}

// refreshWhereCompletion builds the list for the caret of the where field: the columns of the
// result and the keywords.
func (model *Model) refreshWhereCompletion(
	connection *app.Connection, tab *app.Tab, buffer *app.EditorBuffer,
) {
	list := &tab.Completion
	prefix := editor.ReadPrefix(buffer.Text, buffer.Caret)
	if prefix == "" || list.Dismissed {
		model.closeCompletion(tab)
		return
	}
	found := connection.BuildWhereCompletions(prefix, tab.ListResultCompletionColumns())
	if len(found) == 0 {
		model.closeCompletion(tab)
		return
	}
	list.Candidates, list.Selected = found, 0
	view := model.readTabView(tab)
	view.completionPlaced, view.completionAbove = true, true
}

// readWhereCompletionKey takes a key while the list of the where field is open. It reports
// whether it took the key.
func (model *Model) readWhereCompletionKey(
	connection *app.Connection, tab *app.Tab, buffer *app.EditorBuffer, key tea.Key,
) bool {
	list := &tab.Completion
	if !list.IsListing() {
		return false
	}
	if model.keymap.BindsKey(key, cfg.ScopeDialog, keymap.ActionAcceptCompletion) {
		model.acceptWhereCompletion(connection, tab, buffer)
		return true
	}
	switch key.Code {
	case tea.KeyEscape:
		model.dismissCompletion(tab)
		return true
	case tea.KeyUp:
		list.Step(-1)
		return true
	case tea.KeyDown:
		list.Step(1)
		return true
	}
	return false
}

// acceptWhereCompletion writes the marked candidate in place of the word under the caret of the
// where field.
func (model *Model) acceptWhereCompletion(
	connection *app.Connection, tab *app.Tab, buffer *app.EditorBuffer,
) {
	if chosen, found := tab.Completion.Chosen(); found {
		written, caret := editor.ApplyCompletion(
			buffer.Text, buffer.Caret, chosen, connection.Session.Dialect())
		buffer.SetTextWithCaret(written, caret)
	}
	model.closeCompletion(tab)
}

// acceptCompletion writes the marked candidate in place of the word under the caret.
func (model *Model) acceptCompletion(connection *app.Connection, tab *app.Tab) {
	chosen, found := tab.Completion.Chosen()
	if !found {
		return
	}
	written, caret := editor.ApplyCompletion(
		tab.Editor.Text, tab.Editor.Caret, chosen, connection.Session.Dialect())
	tab.Editor.SetTextWithCaret(written, caret)
	model.closeCompletion(tab)
}

// closeCompletion closes the completion list of the tab and drops the placement of its popup.
func (model *Model) closeCompletion(tab *app.Tab) {
	tab.Completion.Close()
	model.settleCompletionPlacement(tab)
}

// dismissCompletion closes the completion list of the tab for the word at the caret.
func (model *Model) dismissCompletion(tab *app.Tab) {
	tab.Completion.Dismiss()
	model.settleCompletionPlacement(tab)
}

// settleCompletionPlacement drops the placement of the completion popup while the list is
// closed.
func (model *Model) settleCompletionPlacement(tab *app.Tab) {
	if tab.Completion.IsListing() {
		return
	}
	view := model.readTabView(tab)
	view.completionPlaced, view.completionAbove = false, false
}

// completionRows is how many suggestions the popup shows at once.
const completionRows = 6

// completionChrome is the border and the padding of the popup.
const completionChrome = 2

// renderCompletionPopup draws the suggestions over whatever stands under the editor.
// The pane cannot paint over its neighbour, so the workspace places it on the frame.
func (model *Model) renderCompletionPopup(tab *app.Tab, height int) (string, int, int) {
	list := &tab.Completion
	model.layout.completionRows = rowsHit{}
	if !list.IsListing() {
		return "", 0, 0
	}
	theme := model.styles.Theme

	widest := 0
	for _, candidate := range list.Candidates {
		if measured := measureCompletionRow(candidate); measured > widest {
			widest = measured
		}
	}
	width := min(widest+completionChrome, model.width)
	if width <= completionChrome || height <= completionChrome {
		return "", 0, 0
	}

	shownRows := min(len(list.Candidates), completionRows)
	popupHeight := shownRows + completionChrome

	// Below the caret where there is room, and above it where there is not. A popup
	// past the bottom of the screen would show one row only. The fault row under the
	// statement stays in view. Above the caret, the popup stays inside the editor pane.
	caretRow, caretColumn, paneTop := model.caretRow, model.caretColumn, model.paneTop
	if connection := model.Active(); connection != nil &&
		connection.Overlay.Prompt == app.PromptWhere && drawsPromptBar(connection.Overlay) {
		caretRow, caretColumn, paneTop = model.promptCaretRow, model.promptCaretColumn, 0
	}
	limit := height
	if model.faultRow > 0 {
		limit = model.faultRow
	}
	roomBelow := limit - caretRow - 1
	roomAbove := caretRow - paneTop
	view := model.readTabView(tab)
	if !view.completionPlaced {
		view.completionPlaced = true
		view.completionAbove = popupHeight > roomBelow &&
			(popupHeight <= roomAbove || roomAbove > roomBelow)
	}
	room := roomBelow
	if view.completionAbove && roomAbove > completionChrome {
		room = roomAbove
	} else {
		view.completionAbove = false
	}
	if popupHeight > room {
		if room <= completionChrome {
			return "", 0, 0
		}
		shownRows = room - completionChrome
		popupHeight = room
	}
	top := max(caretRow+1, 0)
	if view.completionAbove {
		top = max(caretRow-popupHeight, 0)
	}

	// The window follows the marked row, because the list is longer than the popup.
	start := 0
	if len(list.Candidates) > shownRows {
		start = core.ClampWithin(list.Selected-shownRows/2, len(list.Candidates)-shownRows)
	}

	lines := make([]string, 0, shownRows)
	for at := start; at < start+shownRows && at < len(list.Candidates); at++ {
		lines = append(lines, model.renderCompletionRow(
			list.Candidates[at], at == list.Selected, width-completionChrome))
	}

	left := core.ClampWithin(caretColumn, model.width-width)

	// The rows of the popup, so a press takes the candidate it lands on. The box is placed
	// on the frame of the workspace and the title bar is put over it afterwards, so a row of
	// the screen is one more than a row of the frame. The border of the box takes its first
	// row and its first column.
	model.layout.completionRows = rowsHit{
		top: top + 1 + titleBarRows, count: shownRows, offset: start,
		from: left + 1, to: left + width - 2,
	}

	count := " " + strconv.Itoa(list.Selected+1) + "/" + strconv.Itoa(len(list.Candidates)) + " "
	return model.styles.RenderBox(BoxOptions{
		Width: width, Height: popupHeight, Lines: lines, Ground: theme.Header,
		BottomNote: model.styles.Muted().Background(theme.Header).Render(count),
	}), left, top
}

// measureCompletionRow returns the width of one row: the name, the kind and the detail.
func measureCompletionRow(candidate editor.Completion) int {
	detail := ""
	if candidate.Detail != "" {
		detail = " · " + candidate.Detail
	}
	return present.MeasureText(candidate.Text) + present.MeasureText(string(candidate.Kind)) +
		present.MeasureText(detail) + rowPaddingLeft + 3
}

// renderCompletionRow draws one suggestion: the name at the left, and what it is at the
// right. The kind tells a column from a table of the same name.
func (model *Model) renderCompletionRow(
	candidate editor.Completion, marked bool, width int,
) string {
	theme := model.styles.Theme
	ground := theme.Header
	if marked {
		ground = theme.Accent
	}

	detail := ""
	if candidate.Detail != "" {
		detail = " · " + candidate.Detail
	}
	kindInk := model.styles.CompletionKindColor(candidate.Kind)
	nameInk, detailInk := theme.Text, theme.Faint
	if marked {
		nameInk, kindInk, detailInk = theme.OnAccent, theme.OnAccent, theme.OnAccent
	}

	right := lipgloss.NewStyle().Foreground(kindInk).Background(ground).
		Render(string(candidate.Kind)) +
		lipgloss.NewStyle().Foreground(detailInk).Background(ground).Render(detail)
	inner := max(width-rowPaddingLeft-1, 0)
	room := max(inner-present.MeasureText(string(candidate.Kind))-
		present.MeasureText(detail)-1, 0)
	name := lipgloss.NewStyle().Foreground(nameInk).Background(ground).
		Render(present.TruncateText(candidate.Text, room))

	gap := max(inner-present.MeasureText(present.TruncateText(candidate.Text, room))-
		present.MeasureText(string(candidate.Kind))-present.MeasureText(detail), 1)
	pad := lipgloss.NewStyle().Background(ground).Render(" ")
	gutter := lipgloss.NewStyle().Foreground(nameInk).Background(ground).
		Render(model.buildRowGutter(marked))
	return gutter + name +
		lipgloss.NewStyle().Background(ground).Render(strings.Repeat(" ", gap)) + right + pad
}
