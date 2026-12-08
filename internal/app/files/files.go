// Package files opens and saves the SQL files of query tabs.
package files

import (
	"os"
	"path/filepath"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// PathField is the field ID of the path of a save question.
const PathField = "path"

// FileView is the SQL file of a query tab.
type FileView struct {
	Tab     int    `json:"tab"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	Unsaved bool   `json:"unsaved"`
	Problem string `json:"problem"`
}

// Service opens and saves the SQL files of query tabs.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the files service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// OpenFile reads an SQL file into a query tab bound to it and puts the tab on show. A file
// already open in a tab comes forward. An empty path opens nothing.
func (service *Service) OpenFile(connectionID int, path string) FileView {
	if path == "" {
		return FileView{}
	}
	path = app.ResolveSQLFilePath(path)
	text, problem := task.ReadSQLFile(path)
	if problem != "" {
		return FileView{Problem: problem}
	}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return FileView{}
	}
	connection.Lock()
	defer connection.Unlock()
	tab := connection.OpenFileTab(path, text)
	return buildFileView(tab)
}

// ReadFile returns the SQL file of a tab.
func (service *Service) ReadFile(connectionID, tabID int) FileView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return FileView{}
	}
	connection.Lock()
	defer connection.Unlock()
	return buildFileView(tab)
}

// SaveFile writes the editor text of a query tab to its file. A tab without a file asks
// for the path first.
func (service *Service) SaveFile(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	kind, path := tab.Kind, tab.File
	connection.Unlock()
	if kind != app.TabQuery {
		return app.Outcome{Notice: app.NoQueryTab}
	}
	if path == "" {
		return service.askPath(connectionID, connection, tab)
	}
	return WriteTabFile(connection, tab, path)
}

// SaveFileAs asks for the path of a file, then writes the editor text of a query tab to it.
func (service *Service) SaveFileAs(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	kind := tab.Kind
	connection.Unlock()
	if kind != app.TabQuery {
		return app.Outcome{Notice: app.NoQueryTab}
	}
	return service.askPath(connectionID, connection, tab)
}

// askPath asks for the path of a save. The field holds the bound file, or query.sql in the
// working directory. A yes with a path writes the file, after a question where another file
// is at that path.
func (service *Service) askPath(connectionID int, connection *app.Connection, tab *app.Tab) app.Outcome {
	connection.Lock()
	suggested, bound := tab.ResolveFilePath(), tab.File
	connection.Unlock()
	question := app.Question{
		Kind: app.FormQuestion, Title: format.SaveFileTitle, Body: app.SQLFileHint,
		Choices: []app.QuestionChoice{{ID: app.AnswerYes, Label: format.SaveFileYes}},
		Fields:  []app.QuestionField{{ID: PathField, Label: format.SaveFilePathLabel, Value: suggested}},
	}
	return service.workspace.Ask(connectionID, question, func(answer app.Answer) app.Outcome {
		written := answer.Values[PathField]
		if answer.Choice != app.AnswerYes || written == "" {
			return app.Outcome{}
		}
		path := app.ResolveSQLFilePath(written)
		if _, err := os.Stat(core.ExpandHomePath(path)); err != nil || path == bound {
			return WriteTabFile(connection, tab, path)
		}
		return service.workspace.Ask(connectionID, app.BuildOverwriteQuestion(path), func(confirmed app.Answer) app.Outcome {
			if confirmed.Choice != app.AnswerYes {
				return app.Outcome{}
			}
			return WriteTabFile(connection, tab, path)
		})
	})
}

// WriteTabFile writes the editor text of a query tab to a file and binds the tab to it.
func WriteTabFile(connection *app.Connection, tab *app.Tab, path string) app.Outcome {
	connection.Lock()
	text := tab.Editor.Text
	connection.Unlock()
	if problem := task.WriteSQLFile(path, text); problem != "" {
		return app.Outcome{Problem: problem}
	}
	connection.Lock()
	tab.BindFile(path, text)
	connection.Unlock()
	return app.Outcome{Notice: app.DescribeFileWritten(path), Done: true}
}

func (service *Service) findTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	return service.workspace.FindTab(connectionID, tabID)
}

func buildFileView(tab *app.Tab) FileView {
	view := FileView{Tab: tab.ID, Path: tab.File, Text: tab.Editor.Text, Unsaved: tab.HasUnsavedFile()}
	if tab.File != "" {
		view.Name = filepath.Base(tab.File)
	}
	return view
}
