package task

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/query/result"
)

// ReadNotebookFile returns the text of one notebook file, or why it cannot be read.
func ReadNotebookFile(path string) (string, string) {
	text, err := os.ReadFile(core.ExpandHomePath(path))
	if err != nil {
		return "", "cannot read the notebook: " + db.DescribeError(err)
	}
	return string(text), ""
}

// ReadNotebook reads one notebook file.
func ReadNotebook(path string) (notebook.Notebook, error) {
	text, err := os.ReadFile(core.ExpandHomePath(path))
	if err != nil {
		return notebook.Notebook{}, err
	}
	return notebook.Parse(string(text)), nil
}

// ListNotebooks returns every notebook of the project, of the user, and of the extra
// directories.
func ListNotebooks(projectFile string, extra []string) []notebook.Entry {
	entries := []notebook.Entry{}
	entries = append(entries, listNotebookDirectory(notebook.ResolveProjectDirectory(projectFile), notebook.OriginProject)...)
	entries = append(entries, listNotebookDirectory(notebook.ResolvePersonalDirectory(), notebook.OriginPersonal)...)
	for _, directory := range extra {
		entries = append(entries, listNotebookDirectory(core.ExpandHomePath(directory), notebook.OriginExtra)...)
	}
	slices.SortStableFunc(entries, func(left, right notebook.Entry) int {
		return strings.Compare(left.Name, right.Name)
	})
	return entries
}

// listNotebookDirectory returns the notebooks of one directory.
func listNotebookDirectory(directory string, origin notebook.Origin) []notebook.Entry {
	if directory == "" {
		return nil
	}
	found, err := os.ReadDir(directory)
	if err != nil {
		return nil
	}
	entries := make([]notebook.Entry, 0, len(found))
	for _, file := range found {
		if file.IsDir() || !strings.HasSuffix(file.Name(), notebook.FileSuffix) {
			continue
		}
		path := filepath.Join(directory, file.Name())
		entry := notebook.Entry{Name: notebook.ReadName(path), Path: path, Origin: origin}
		if info, statErr := file.Info(); statErr == nil {
			entry.ChangedAt = info.ModTime()
		}
		if book, readErr := ReadNotebook(path); readErr == nil {
			entry.Title = book.Title
			entry.Cells = len(book.Cells)
			entry.Writes = book.CountWriteCells()
		}
		entries = append(entries, entry)
	}
	return entries
}

// WriteNotebookFile writes one notebook file whole, and makes the directory of the file where
// it is missing. It returns why the file cannot be written.
func WriteNotebookFile(path string, book notebook.Notebook) string {
	full := core.ExpandHomePath(path)
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return "cannot write the notebook: " + db.DescribeError(err)
	}
	if err := core.WriteFileWholly(full, []byte(notebook.Write(book)), 0o600); err != nil {
		return "cannot write the notebook: " + db.DescribeError(err)
	}
	return ""
}

// RemoveNotebookFile deletes one notebook file, and returns why it cannot be deleted.
func RemoveNotebookFile(path string) string {
	if err := os.Remove(core.ExpandHomePath(path)); err != nil {
		return "cannot delete the notebook: " + db.DescribeError(err)
	}
	return ""
}

// RenameNotebookFile renames one notebook file, and returns why it cannot be renamed.
func RenameNotebookFile(from, to, name string) string {
	if _, err := os.Stat(to); err == nil {
		return "a notebook is already named " + name
	}
	if err := os.Rename(from, to); err != nil {
		return "cannot rename the notebook: " + db.DescribeError(err)
	}
	return ""
}

// WriteNotebookExport writes a notebook in one of its export formats, and returns why it
// cannot be written.
func WriteNotebookExport(path, text string) string {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "cannot write the file: " + db.DescribeError(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "cannot write the file: " + db.DescribeError(err)
	}
	return ""
}

// WriteNotebookReport writes the report of a notebook, and returns why it cannot be written.
func WriteNotebookReport(path, title string, blocks []result.ReportBlock) string {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "cannot write the report: " + db.DescribeError(err)
	}
	if err := os.WriteFile(path, []byte(result.BuildReport(title, blocks)), 0o600); err != nil {
		return "cannot write the report: " + db.DescribeError(err)
	}
	return ""
}
