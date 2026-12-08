package tui

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/keymap"
)

// The cell list has a scope of its own, so a single letter moves between cells while the
// same letter types inside a cell.

// runNotebookAction returns one action of the cell list.
func (model *Model) runNotebookAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	book := tab.Notebook
	if book == nil {
		return model, nil
	}

	answered := connection.RunCellAction(tab, match.Action)
	model.settleCompletionPlacement(tab)
	if answered.Message != "" {
		connection.Show(answered.Message)
	}
	switch answered.Follow {
	case app.CellFollowFocus:
		if answered.ShowsResult {
			return model.showSelectedResult(connection, tab)
		}
	case app.CellFollowEdit:
		return model.editCellSource(connection, tab)
	case app.CellFollowChart:
		return model.openChartForm(connection, tab)
	case app.CellFollowRun:
		return model.runNotebookCells(connection, tab, answered.Scope)
	case app.CellFollowAskNewKind:
		return model.askNewCellKind(connection, tab)
	case app.CellFollowAskKind:
		return model.askCellKind(connection, tab)
	case app.CellFollowAskName:
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptCellName, Title: "name",
			Draft: app.NewEditorBuffer(answered.Name, len(answered.Name)),
		})
	}
	return model, nil
}

// pressCellRow returns a press on one row of the cell list: the first press moves to the
// cell the row belongs to, and the second opens it.
func (model *Model) pressCellRow(
	connection *app.Connection, tab *app.Tab, mouse tea.Mouse, row int,
) (tea.Model, tea.Cmd) {
	model.readTabView(tab).focus = app.PaneEditor
	if row >= len(model.cellsOfRows) {
		return model, nil
	}
	at := model.cellsOfRows[row]
	held := model.pointer.clicks.count("cell-"+strconv.Itoa(at), time.Now())
	// A drag of the cell moves it among the cells.
	if mouse.Button == tea.MouseLeft && held < 2 && len(tab.Notebook.Cells) > 1 {
		model.pointer.selection = screenSelection{}
		model.pointer.drag.takeCell()
	}
	if at != tab.Notebook.Focused {
		return model.focusCell(connection, tab, at)
	}
	if held < 2 {
		return model, nil
	}
	return model.editCellSource(connection, tab)
}

// focusCell moves the list to one cell, and the result pane follows it.
func (model *Model) focusCell(
	connection *app.Connection, tab *app.Tab, index int,
) (tea.Model, tea.Cmd) {
	showsResult := tab.FocusNotebookCell(index)
	model.settleCompletionPlacement(tab)
	if showsResult {
		return model.showSelectedResult(connection, tab)
	}
	return model, nil
}

// editCellSource puts the caret inside the focused cell, or opens the form of a chart cell.
func (model *Model) editCellSource(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if tab.EditFocusedCell() == app.CellFollowChart {
		return model.openChartForm(connection, tab)
	}
	model.readTabView(tab).focus = app.PaneEditor
	return model, nil
}

// leaveCellSource takes the caret out of the cell and back to the list.
func (model *Model) leaveCellSource(tab *app.Tab) {
	if tab.Notebook == nil {
		return
	}
	tab.Notebook.Editing = false
	model.closeCompletion(tab)
	tab.Editor.ClearSelection()
}

// askCellKind opens the menu that changes what the focused cell holds.
func (model *Model) askCellKind(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model.openCellKindMenu(connection, tab, false, " cell kind ")
}

// askNewCellKind opens the menu of a cell that was just added.
func (model *Model) askNewCellKind(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model.openCellKindMenu(connection, tab, true, " new cell ")
}

// openCellKindMenu opens the menu of the kinds a cell can hold.
func (model *Model) openCellKindMenu(
	connection *app.Connection, tab *app.Tab, isNew bool, title string,
) (tea.Model, tea.Cmd) {
	actions := app.BuildCellKindActions(tab.Notebook.GetFocusedCell().Kind, isNew)
	connection.Open(app.Overlay{
		Kind: app.OverlayActionMenu, Title: title, Actions: actions,
		Draft: app.NewEditorBuffer("", 0),
	})
	return model, nil
}

// applyCellKind sets the kind the menu chose. A cell that was just added is opened for
// writing with the kind it took.
func (model *Model) applyCellKind(
	connection *app.Connection, tab *app.Tab, id string,
) (tea.Model, tea.Cmd) {
	chosen := tab.ChooseCellKind(id)
	switch chosen.Follow {
	case app.CellFollowChart:
		return model.openChartForm(connection, tab)
	case app.CellFollowEdit:
		return model.editCellSource(connection, tab)
	}
	if chosen.Message != "" {
		connection.Show(chosen.Message)
	}
	return model, nil
}

// askNotebookPolicy opens the menu that sets the transaction and the error policy.
func (model *Model) askNotebookPolicy(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if tab.Notebook == nil {
		connection.Show("this tab holds no notebook")
		return model, nil
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayActionMenu, Title: " run policy ", Actions: app.BuildPolicyActions(tab.Notebook.Run),
		Draft: app.NewEditorBuffer("", 0),
	})
	return model, nil
}

// applyNotebookPolicy sets the policy the menu chose.
func (model *Model) applyNotebookPolicy(
	connection *app.Connection, tab *app.Tab, id string,
) (tea.Model, tea.Cmd) {
	if tab.Notebook == nil {
		return model, nil
	}
	if written := tab.Notebook.ApplyPolicyChoice(id); written != "" {
		connection.Show(written)
	}
	return model, nil
}
