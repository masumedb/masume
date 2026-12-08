package tui

import (
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/files"
)

// askSQLFile asks for the path of an SQL file to open.
func (model *Model) askSQLFile(connection *app.Connection) (tea.Model, tea.Cmd) {
	directory, err := os.Getwd()
	if err != nil {
		directory = "."
	}
	held := directory + string(filepath.Separator)
	connection.Open(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: app.PromptOpenSQLFile,
		Title: "open an SQL file",
		Hint:  app.SQLFileHint,
		Draft: app.NewEditorBuffer(held, len(held)),
	})
	return model, nil
}

// answerOpenSQLFile opens the file the prompt took in a query tab bound to it.
func (model *Model) answerOpenSQLFile(
	connection *app.Connection, written string,
) (tea.Model, tea.Cmd) {
	if written == "" {
		return model, nil
	}
	id, service := model.workspace.FindConnectionID(connection), model.fileService
	return model, runService(func() files.FileView {
		return service.OpenFile(id, written)
	}, func(opened files.FileView) tea.Cmd {
		if opened.Problem != "" {
			connection.ShowError(opened.Problem)
			return nil
		}
		if at := connection.IndexOfTab(opened.Tab); at >= 0 {
			model.readTabView(connection.Tabs[at]).focus = app.PaneEditor
		}
		return model.saveWorkspace(connection)
	})
}

// saveSQLFile writes the text of a query tab to its file. A tab without a file, or asking
// set, asks for the path first.
func (model *Model) saveSQLFile(
	connection *app.Connection, tab *app.Tab, asking bool,
) (tea.Model, tea.Cmd) {
	connectionID, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.fileService
	save := service.SaveFile
	if asking {
		save = service.SaveFileAs
	}
	return model, model.runOutcome(connection, func() app.Outcome {
		return save(connectionID, tabID)
	}, func(saved app.Outcome) tea.Cmd {
		if !saved.Done {
			return nil
		}
		return model.saveWorkspace(connection)
	})
}
