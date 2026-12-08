package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/connections"
	"github.com/masumedb/masume/internal/format"
)

// askDatabase reads the databases of the server, which open in a menu.
func (model *Model) askDatabase(connection *app.Connection) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.connectionService
	return model, runService(func() connections.DatabaseList {
		return service.ListDatabases(id)
	}, func(list connections.DatabaseList) tea.Cmd {
		return model.readDatabasesListed(id, list)
	})
}

// readDatabasesListed opens the menu of the databases of the server.
func (model *Model) readDatabasesListed(connectionID int, list connections.DatabaseList) tea.Cmd {
	connection, _, found := model.findConnection(connectionID)
	if !found {
		return nil
	}
	if list.Problem != "" {
		connection.ShowError(list.Problem)
		return nil
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayActionMenu, Title: " databases ",
		Draft:       app.NewEditorBuffer("", 0),
		Actions:     list.Rows,
		Placeholder: "filter databases",
	})
	return nil
}

// chooseDatabase switches the connection to the database a row of the database menu names.
func (model *Model) chooseDatabase(connection *app.Connection, chosen string) (tea.Model, tea.Cmd) {
	database, found := app.ReadDatabaseChoice(chosen)
	if !found {
		return model, nil
	}
	id, service := model.workspace.FindConnectionID(connection), model.connectionService
	connection.Show("connecting to " + format.DescribeDatabase(database) + "…")
	return model, runService(func() app.Outcome {
		return service.SwitchDatabase(id, chosen)
	}, func(outcome app.Outcome) tea.Cmd {
		return model.readDatabaseSwitched(id, outcome)
	})
}

// readDatabaseSwitched shows the outcome of a database switch, and reads the catalog of the
// new database.
func (model *Model) readDatabaseSwitched(connectionID int, outcome app.Outcome) tea.Cmd {
	connection, _, found := model.findConnection(connectionID)
	if !found {
		return nil
	}
	shown := model.showOutcome(connection, outcome, nil)
	if !outcome.Done {
		return shown
	}
	return tea.Batch(shown, model.readCatalog(connection, quietCatalogRead), model.readMarks(connection))
}
