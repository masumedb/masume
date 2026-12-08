package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// runStatementAtCursor runs the selection or the statement under the caret, the focused cell
// of a notebook, the statement of a builder, or what a tab with no editor reads.
func (model *Model) runStatementAtCursor(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	return model.runEditor(connection, tab, model.runService.Run)
}

// runWholeBuffer runs every statement in the buffer, or every cell of a notebook.
func (model *Model) runWholeBuffer(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	return model.runEditor(connection, tab, model.runService.RunAll)
}

// runEditor runs a command of the run service on the editor of a tab.
func (model *Model) runEditor(
	connection *app.Connection, tab *app.Tab, command func(connectionID, tabID int) app.Outcome,
) (tea.Model, tea.Cmd) {
	if tab.Kind == app.TabObject || tab.Kind == app.TabCompare {
		return model.runTabRead(connection, tab)
	}
	tab.View = resolveRowView(tab.View)
	id := model.workspace.FindConnectionID(connection)
	return model, model.startRun(connection, tab, func() app.Outcome { return command(id, tab.ID) })
}

// runNotebookCells runs the cells of one scope of a notebook.
func (model *Model) runNotebookCells(
	connection *app.Connection, tab *app.Tab, scope app.RunScope,
) (tea.Model, tea.Cmd) {
	tab.View = resolveRowView(tab.View)
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return model, model.startRun(connection, tab, func() app.Outcome {
		return service.RunNotebook(id, tab.ID, string(scope))
	})
}

// runTabRead reads what a tab describes again: the relation of a table tab, the statements
// of a query tab, the focused cell of a notebook, the tables of a builder, the definition of
// an object, the compare of two schemas.
func (model *Model) runTabRead(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	switch tab.Kind {
	case app.TabBuilder:
		if tab.BuildsQuery() {
			return model, model.readBuilderTables(connection, tab)
		}
	case app.TabObject:
		return model, model.readTabDetail(connection, tab, app.ViewDDL)
	case app.TabCompare:
		return model.readCompare(connection, tab)
	case app.TabTable:
		tab.View = resolveRowView(tab.View)
	}
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return model, model.startRun(connection, tab, func() app.Outcome { return service.ReadTab(id, tab.ID) })
}

// startRun runs a command of the run service, shows its outcome, and finishes a run that
// ended on the loop.
func (model *Model) startRun(connection *app.Connection, tab *app.Tab, command func() app.Outcome) tea.Cmd {
	return model.awaitRun(connection, tab, command, func(outcome app.Outcome) tea.Cmd {
		if !outcome.Done {
			return nil
		}
		return model.finishRun(connection, tab)
	})
}

// awaitRun runs a command of a run of a tab, or the answer to a question of the run, and
// shows its outcome. The start of the run and the measure of a write are drawn from their
// events only while such a command has not returned.
func (model *Model) awaitRun(
	connection *app.Connection, tab *app.Tab, command func() app.Outcome, after func(app.Outcome) tea.Cmd,
) tea.Cmd {
	model.readTabView(tab).runsAwaited++
	return runService(command, func(outcome app.Outcome) tea.Cmd {
		model.readTabView(tab).runsAwaited--
		if outcome.Question == nil {
			model.closeMeasuringCard(connection)
		}
		return model.showOutcomeWith(connection, outcome, after, func(next func() app.Outcome) tea.Cmd {
			return model.awaitRun(connection, tab, next, after)
		})
	})
}

// closeMeasuringCard closes the card of a measured write that no question replaced.
func (model *Model) closeMeasuringCard(connection *app.Connection) {
	connectionState := model.readConnectionView(connection)
	if !connectionState.measuring {
		return
	}
	connectionState.measuring = false
	if isMeasuringCard(connection.Overlay) {
		connection.CloseOverlay()
	}
}

// finishRun shows the result of a run that ended: the run start where its event has not
// shown it, the answer of the result on show, the report of the terminal and the
// notification.
func (model *Model) finishRun(connection *app.Connection, tab *app.Tab) tea.Cmd {
	if _, held := findTab(connection, tab.ID); !held {
		return nil
	}
	tabState := model.readTabView(tab)
	if !tabState.runShown {
		model.showRunStart(connection, tab)
	}
	tabState.runShown = false
	failed := runSucceeded
	if results := tab.Results.Results(); len(results) > 0 && results[len(results)-1].State.Kind == app.QueryFailed {
		failed = runFailed
	}
	answered := model.readStatementAnswer(connection, tab)
	model.keepRunOutcome(connection, tab, failed)
	return tea.Batch(answered, model.notifyRunEnd(connection, tab, failed))
}

// showRunStart moves the keyboard to the pane of the answer the user asked for. The cell list
// and the diagram of a builder keep the keyboard. The read of a table tab moves nothing.
func (model *Model) showRunStart(connection *app.Connection, tab *app.Tab) {
	if tab.Kind == app.TabTable {
		return
	}
	model.readConnectionView(connection).resultVisible = true
	tabState := model.readTabView(tab)
	tabState.focus = app.PaneResult
	if tab.Kind == app.TabNotebook || tab.Kind == app.TabBuilder {
		tabState.focus = app.PaneEditor
	}
	model.closeCompletion(tab)
}

// readStatementAnswer shows what the result on show answered: the undo of a planned write,
// the cursor, the relation the rows are written through, and the next page where the first
// one does not fill the pane.
func (model *Model) readStatementAnswer(connection *app.Connection, tab *app.Tab) tea.Cmd {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		return nil
	}
	if active.Undo.Table.Name != "" {
		connection.Show(model.describeWriteOutcome(active.Undo.IsHeld(), active.Undo.Rows, active.Undo.Reason))
	}
	model.placeResultCursor(connection, tab, active.State.Result.Columns)
	return model.approachDrawnResultEnd(connection, tab)
}

// readRunEvent shows an event of the core: the start of a run, a statement that answered, a
// write that is measured, a notice, a write of the chat, a change of the catalog.
func (model *Model) readRunEvent(event app.Event) tea.Cmd {
	switch held := event.(type) {
	case app.RunStarted:
		connection, tab, found := model.findConnectionTab(held.Connection, held.Tab)
		if !found || model.readTabView(tab).runsAwaited <= 0 {
			return nil
		}
		model.showRunStart(connection, tab)
		model.readTabView(tab).runShown = true
	case app.StatementAnswered:
		connection, tab, found := model.findConnectionTab(held.Connection, held.Tab)
		if !found {
			return nil
		}
		return model.readStatementAnswer(connection, tab)
	case app.WriteMeasuring:
		connection, tab, found := model.findConnectionTab(held.Connection, held.Tab)
		if !found || model.readTabView(tab).runsAwaited <= 0 || connection.Overlay.IsOpen() {
			return nil
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayMessage, Title: measuringPlanTitle,
			Body: format.CheckingWrite + "\n\n" + held.Statement,
		})
		model.readConnectionView(connection).measuring = true
	case app.NoticePosted:
		connection, _, found := model.findConnection(held.Connection)
		if !found {
			return nil
		}
		if held.Tone == app.NoticeError {
			connection.ShowError(held.Text)
		} else {
			connection.Show(held.Text)
		}
	case app.ChatWrote:
		model.readChatWrote(held.Connection)
	case app.CatalogChanged:
		connection, _, found := model.findConnection(held.Connection)
		if !found {
			return nil
		}
		connection.Catalog.Loading = true
		return model.readCatalog(connection, quietCatalogRead)
	}
	return nil
}

// fetchMore reads the rows after the ones already drawn, for a reader who asked for them. A
// reader who asks and gets nothing is told why.
func (model *Model) fetchMore(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.FetchPage(id, tab.ID)
	}, func(outcome app.Outcome) tea.Cmd {
		return model.readPageOutcome(connection, tab, outcome)
	})
}

// readMoreRows returns the command that reads the page after the rows already drawn, and
// nothing where every row is read.
func (model *Model) readMoreRows(connection *app.Connection, tab *app.Tab) tea.Cmd {
	active := tab.Results.Active()
	if active == nil || active.FetchingMore || !tab.Results.CanFetchMore() {
		return nil
	}
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return runService(func() app.Outcome {
		return service.FetchPage(id, tab.ID)
	}, func(outcome app.Outcome) tea.Cmd {
		if outcome.Problem != "" {
			connection.ShowError(outcome.Problem)
		}
		return model.readPageOutcome(connection, tab, outcome)
	})
}

// readPageOutcome reads the page after the one that arrived where the foot of the grid is
// still near the end.
func (model *Model) readPageOutcome(connection *app.Connection, tab *app.Tab, outcome app.Outcome) tea.Cmd {
	if !outcome.Done {
		return nil
	}
	if _, held := findTab(connection, tab.ID); !held {
		return nil
	}
	return model.approachDrawnResultEnd(connection, tab)
}

// countRows counts the whole result, once.
func (model *Model) countRows(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.CountRows(id, tab.ID)
	}, nil)
}

// explain asks the server how it would run the statement, and draws the plan in place of the
// grid.
func (model *Model) explain(connection *app.Connection, tab *app.Tab, analyze bool) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.Explain(id, tab.ID, analyze)
	}, func(outcome app.Outcome) tea.Cmd {
		if !outcome.Done {
			return nil
		}
		model.readConnectionView(connection).resultVisible = true
		if tab.Kind != app.TabNotebook && tab.Kind != app.TabBuilder {
			model.readTabView(tab).focus = app.PaneResult
		}
		model.closeCompletion(tab)
		paneState := model.readPaneView(tab)
		paneState.detailOffset, paneState.detailColumnOffset = 0, 0
		return nil
	})
}

// runTransaction opens, commits or rolls back the transaction of the tab.
func (model *Model) runTransaction(
	connection *app.Connection, tab *app.Tab, action keymap.ActionID,
) (tea.Model, tea.Cmd) {
	id, service, step := model.workspace.FindConnectionID(connection), model.runService, resolveTransactionStep(action)
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.RunTransaction(id, tab.ID, step)
	}, nil)
}

// switchAutocommit turns autocommit of the connection on or off.
func (model *Model) switchAutocommit(connection *app.Connection) (tea.Model, tea.Cmd) {
	id, on, service := model.workspace.FindConnectionID(connection), !connection.Autocommit, model.runService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.SetAutocommit(id, on)
	}, nil)
}

// cancelQuery asks the server to stop the statement of the active tab, and stops an export
// that streams at the same time. A cancel the server refused opens a card.
func (model *Model) cancelQuery(connection *app.Connection) (tea.Model, tea.Cmd) {
	tab := connection.Active()
	if tab == nil {
		return model, nil
	}
	id, service := model.workspace.FindConnectionID(connection), model.runService
	return model, runService(func() app.Outcome {
		return service.Cancel(id, tab.ID)
	}, func(outcome app.Outcome) tea.Cmd {
		if outcome.Problem != "" {
			connection.Open(app.Overlay{Kind: app.OverlayMessage, Title: " cancel failed ", Body: outcome.Problem})
			return nil
		}
		connection.Show(outcome.Notice)
		return nil
	})
}
