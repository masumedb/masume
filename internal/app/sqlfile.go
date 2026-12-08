package app

import (
	"os"
	"path/filepath"

	"github.com/masumedb/masume/internal/core"
)

// SQLFileExtensions are the file endings the open dialog lists.
var SQLFileExtensions = []string{".sql", ".psql", ".pgsql", ".txt"}

// SQLFileHint is the line under the prompt of an SQL file path.
const SQLFileHint = "a .sql file, or any text file"

// NoQueryTab is the message of a file action on a tab that holds no query.
const NoQueryTab = "this tab holds no query"

// BindFile binds a query tab to an SQL file that holds this text.
func (tab *Tab) BindFile(path, text string) {
	tab.File, tab.FileText = path, text
}

// HasUnsavedFile is true for a query tab whose editor text differs from its file,
// or a notebook tab with unsaved edits.
func (tab *Tab) HasUnsavedFile() bool {
	if tab.Kind == TabNotebook && tab.Notebook != nil {
		return tab.Notebook.Dirty
	}
	return tab.Kind == TabQuery && tab.File != "" && tab.Editor.Text != tab.FileText
}

// ResolveFilePath returns the bound file, or query.sql in the working directory.
func (tab *Tab) ResolveFilePath() string {
	if tab.File != "" {
		return tab.File
	}
	directory, err := os.Getwd()
	if err != nil {
		directory = "."
	}
	return filepath.Join(directory, "query.sql")
}

// OpenFileTab opens a query tab bound to an SQL file. A file already open in a tab comes
// forward.
func (connection *Connection) OpenFileTab(path, text string) *Tab {
	for at, tab := range connection.Tabs {
		if tab.Kind == TabQuery && tab.File == path {
			connection.ActiveIndex = at
			return tab
		}
	}
	connection.nextTabID++
	tab := connection.numberQueryTab(NewQueryTab(connection.nextTabID, text))
	tab.BindFile(path, text)
	return connection.showTab(tab)
}

// ResolveSQLFilePath returns a typed path with the home directory expanded, made absolute.
func ResolveSQLFilePath(written string) string {
	path := core.ExpandHomePath(written)
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return path
}

// DescribeFileWritten returns the message after an SQL file is written.
func DescribeFileWritten(path string) string {
	return "written to " + core.ShortenHomePath(path)
}
