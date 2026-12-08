package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/objects"
	"github.com/masumedb/masume/internal/db"
)

// The two ways a catalog read is asked for. A read the user asked for reports when it lands,
// and one the client started itself says nothing.
const (
	announceCatalogRead = true
	quietCatalogRead    = false
)

// holdTreeCursor returns the function that puts the cursor of the tree back on the row it is
// on now, after a command changed the rows. A cursor the user moved in between stays.
func (model *Model) holdTreeCursor(connection *app.Connection) func() {
	connectionState := model.readConnectionView(connection)
	held, found := model.findTreeRowAt(connection, model.listTreeRows(connection))
	at := connectionState.treeCursor
	return func() {
		if !found || connectionState.treeCursor != at {
			return
		}
		for index, row := range model.listTreeRows(connection) {
			if row.ID == held.ID {
				connectionState.treeCursor = index
				return
			}
		}
	}
}

// runTreeCommand runs a command of the explorer service that changes the rows of the tree,
// shows its outcome, and keeps the cursor of the tree on its row.
func (model *Model) runTreeCommand(connection *app.Connection, command func() app.Outcome) tea.Cmd {
	restore := model.holdTreeCursor(connection)
	return model.runOutcome(connection, command, func(app.Outcome) tea.Cmd {
		restore()
		model.refreshEditorCompletion(connection)
		return nil
	})
}

// refreshEditorCompletion builds the completion list again where the editor has the focus.
func (model *Model) refreshEditorCompletion(connection *app.Connection) {
	if tab := connection.Active(); tab != nil && model.readTabView(tab).focus == app.PaneEditor {
		model.refreshCompletion(connection, tab)
	}
}

// readCatalog reads the catalog of a connection.
func (model *Model) readCatalog(connection *app.Connection, announce bool) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.explorerService
	return model.runTreeCommand(connection, func() app.Outcome { return service.ReadCatalog(id, announce) })
}

// readSavedMarks draws the catalog saved by the last read of the profile while the first read
// of the server runs, with the favourites and the visited schemas of the profile.
func (model *Model) readSavedMarks(connection *app.Connection) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.explorerService
	return model.runTreeCommand(connection, func() app.Outcome {
		service.ReadCachedCatalog(id)
		service.ReadMarks(id)
		return app.Outcome{}
	})
}

// readMarks reads the favourites and the visited schemas of the profile.
func (model *Model) readMarks(connection *app.Connection) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.explorerService
	return model.runTreeCommand(connection, func() app.Outcome {
		service.ReadMarks(id)
		return app.Outcome{}
	})
}

// readTableDetail reads the columns and the keys of one relation.
func (model *Model) readTableDetail(connection *app.Connection, table db.TableRef) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.explorerService
	return model.runTreeCommand(connection, func() app.Outcome {
		service.ReadTableDetail(id, table)
		return app.Outcome{}
	})
}

// keepSchemaVisit records that the user opened a schema.
func (model *Model) keepSchemaVisit(connection *app.Connection, schema string) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.explorerService
	return model.runOutcome(connection, func() app.Outcome { return service.KeepSchemaVisit(id, schema) }, nil)
}

// readTabDetail reads what the view on show of a table tab or an object tab draws.
func (model *Model) readTabDetail(connection *app.Connection, tab *app.Tab, view app.ResultView) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.objectService
	return runService(func() objects.DetailView {
		return service.ReadView(id, tab.ID, view)
	}, func(objects.DetailView) tea.Cmd {
		if tab.View == view {
			paneState := model.readPaneView(tab)
			paneState.detailOffset, paneState.detailColumnOffset = 0, 0
		}
		return nil
	})
}
