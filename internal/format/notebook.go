package format

import (
	"strconv"

	"github.com/masumedb/masume/internal/core"
)

// The sentences of the notebook tabs and the notebooks card.
const (
	NewNotebookOpened   = "new notebook, not saved yet"
	TabHoldsNoNotebook  = "this tab holds no notebook"
	FocusedCellNoChart  = "the focused cell is no chart"
	DeleteNotebookTitle = "delete this notebook"
	DeleteNotebookYes   = "delete notebook"
)

// DescribeNotebookDelete returns the body of the question before a notebook file is deleted.
func DescribeNotebookDelete(path string) string {
	return "The file " + core.ShortenHomePath(path) + " is deleted."
}

// DescribeNotebookWritten returns the notice of a notebook written to a file.
func DescribeNotebookWritten(path string) string {
	return "written to " + core.ShortenHomePath(path)
}

// DescribeNotebookSaveHint returns the hint of the prompt for the name of a notebook.
func DescribeNotebookSaveHint(directory string) string {
	return "a plain name goes to " + core.ShortenHomePath(directory)
}

// DescribeCellMoved returns the notice of a cell moved to a position of the list, counted
// from one.
func DescribeCellMoved(position int) string {
	return "cell moved to " + strconv.Itoa(position)
}

// DescribeNotebookRenamed returns the notice of a renamed notebook file.
func DescribeNotebookRenamed(name string) string {
	return "renamed to " + name
}

// DescribeNotebookDeleted returns the notice of a deleted notebook file.
func DescribeNotebookDeleted(name string) string {
	return name + " deleted"
}
