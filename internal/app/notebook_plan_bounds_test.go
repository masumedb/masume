package app

import "testing"

func TestApplyRunPlanIgnoresOutOfBoundsCellIndices(t *testing.T) {
	book := &Notebook{Cells: []*NotebookCell{{ID: "c1"}}}
	// Simulate a plan whose cell indices became stale after a cell deletion.
	book.ApplyRunPlan(RunPlan{
		Cells:  []int{0, 5},
		CellOf: []int{0, 5, -1},
	})
	if book.Cells[0].ResultCount != 1 {
		t.Errorf("cell 0 ResultCount = %d, want 1", book.Cells[0].ResultCount)
	}
}
