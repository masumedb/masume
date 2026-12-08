package task_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/task"
)

// The notebook file is written whole. A write that stops in the middle would otherwise
// leave the file it replaced truncated.
func TestWriteNotebookFileWritesTheFileWhole(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "book.md")

	if problem := task.WriteNotebookFile(path, notebook.Parse("```sql id=one\nselect 1\n```\n")); problem != "" {
		t.Fatalf("the first save failed: %s", problem)
	}
	if problem := task.WriteNotebookFile(path, notebook.Parse("```sql id=two\nselect 2\n```\n")); problem != "" {
		t.Fatalf("the second save failed: %s", problem)
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := []string{}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("the directory holds %v, wanted the notebook alone", names)
	}
	held, err := task.ReadNotebook(path)
	if err != nil {
		t.Fatalf("the notebook did not read back: %v", err)
	}
	if len(held.Cells) != 1 || held.Cells[0].ID != "two" {
		t.Errorf("the file holds %d cells, wanted the second save", len(held.Cells))
	}
}
