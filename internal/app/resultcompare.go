package app

import (
	"slices"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/resultdiff"
)

// RowChange is the role of a row of the compare of two results.
type RowChange string

// The roles of the rows of a compare.
const (
	RowAdded   RowChange = RowChange(resultdiff.ChangeAdded)
	RowRemoved RowChange = RowChange(resultdiff.ChangeRemoved)
	RowChanged RowChange = RowChange(resultdiff.ChangeAltered)
)

// PinnedResult is the result that other results are compared with: its label and its loaded
// rows.
type PinnedResult struct {
	ID        int
	Label     string
	Side      resultdiff.Side
	Truncated bool
}

// RowDiffLine is one line of the summary of a compare, and its tone.
type RowDiffLine struct {
	Text string `json:"text"`
	Tone string `json:"tone"`
}

// RowDiffRow is one row that differs: the values of the pinned result, the values here and
// the cells that changed.
type RowDiffRow struct {
	Change  RowChange `json:"change"`
	Before  []string  `json:"before"`
	After   []string  `json:"after"`
	Changed []bool    `json:"changed"`
}

// RowDiffView is the result on show of a tab against the pinned result: the label of the
// pinned result, the summary, the compared columns and the rows that differ. Empty is the
// text of a compare with no row that differs, and Reason the reason there is no compare.
type RowDiffView struct {
	Pinned  string        `json:"pinned"`
	Summary []RowDiffLine `json:"summary"`
	Columns []string      `json:"columns"`
	Rows    []RowDiffRow  `json:"rows"`
	Empty   string        `json:"empty"`
	Reason  string        `json:"reason"`
}

// rowDiffCache is the last compare of a tab and the results it was made from.
type rowDiffCache struct {
	resultID, revision, rows, pinnedID int
	diff                               resultdiff.Diff
}

// readResultSide returns the loaded rows of the result on show, with its key where the tab
// reads one table, true where the loaded rows are not every row, and false where the tab
// shows no rows.
func (tab *Tab) readResultSide() (resultdiff.Side, bool, bool) {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return resultdiff.Side{}, false, false
	}
	result := active.State.Result
	side := resultdiff.Side{Rows: result.Rows, Key: tab.Target.KeyColumns}
	for _, column := range result.Columns {
		side.Columns = append(side.Columns, column.Name)
	}
	return side, result.Truncated, true
}

// DescribeResultLabel returns the label of the result on show, such as the table it reads,
// or the label of the tab where the result has none.
func (tab *Tab) DescribeResultLabel() string {
	if active := tab.Results.Active(); active != nil && active.Label != "" {
		return active.Label
	}
	return tab.Label()
}

// PinResult keeps the result on show of a tab to compare other results with, and returns
// the notice of the pin, or nothing where the tab shows no rows. The caller holds the lock
// of the connection of the tab.
func (workspace *Workspace) PinResult(tab *Tab) string {
	side, truncated, found := tab.readResultSide()
	if !found {
		return ""
	}
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	id := 1
	if workspace.pinned != nil {
		id = workspace.pinned.ID + 1
	}
	workspace.pinned = &PinnedResult{ID: id, Label: tab.DescribeResultLabel(), Side: side, Truncated: truncated}
	return format.DescribeResultPinned(len(side.Rows), workspace.pinned.Label)
}

// FindPinnedResult returns the result other results are compared with.
func (workspace *Workspace) FindPinnedResult() (PinnedResult, bool) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if workspace.pinned == nil {
		return PinnedResult{}, false
	}
	return *workspace.pinned, true
}

// CompareWithPinned shows the compare view of a tab with the pinned result, and returns the
// notice of a workspace that pinned no result. The caller holds the lock of the connection
// of the tab.
func (workspace *Workspace) CompareWithPinned(tab *Tab) (string, bool) {
	if _, found := workspace.FindPinnedResult(); !found {
		return format.PinResultFirst, false
	}
	if _, _, found := tab.readResultSide(); !found {
		return "", false
	}
	tab.ComparesPinned = true
	tab.View = ViewCompare
	return "", true
}

// BuildRowDiff compares the result on show of a tab with the pinned result. The caller holds
// the lock of the connection of the tab.
func (workspace *Workspace) BuildRowDiff(tab *Tab) RowDiffView {
	pinned, held := workspace.FindPinnedResult()
	side, truncated, found := tab.readResultSide()
	if !held || !found {
		return RowDiffView{Reason: format.PinResultFirst}
	}
	active := tab.Results.Active()
	cache := &tab.rowDiff
	if cache.resultID != active.ID || cache.revision != active.Revision ||
		cache.rows != len(side.Rows) || cache.pinnedID != pinned.ID {
		*cache = rowDiffCache{
			resultID: active.ID, revision: active.Revision, rows: len(side.Rows),
			pinnedID: pinned.ID, diff: resultdiff.Compare(pinned.Side, side),
		}
	}
	diff := cache.diff
	view := RowDiffView{Pinned: pinned.Label, Columns: diff.Columns, Rows: []RowDiffRow{}}
	if len(diff.Columns) == 0 {
		view.Reason = format.DescribeNoCommonColumn(pinned.Label)
		return view
	}
	view.Summary = append(view.Summary, RowDiffLine{Tone: ToneText, Text: format.DescribeCompareSummary(
		pinned.Label, len(pinned.Side.Rows), tab.DescribeResultLabel(), len(side.Rows), diff.Key)})
	view.Empty = format.NoRowDifferences
	if len(diff.AddedColumns) > 0 || len(diff.RemovedColumns) > 0 {
		view.Summary = append(view.Summary, RowDiffLine{
			Tone: ToneWarning, Text: format.DescribeColumnDifference(diff.RemovedColumns, diff.AddedColumns, diff.Columns),
		})
		view.Empty = format.NoColumnDifferences
	}
	counts := format.DescribeCompareCounts(diff.Count(resultdiff.ChangeAdded), diff.Count(resultdiff.ChangeRemoved),
		diff.Count(resultdiff.ChangeAltered), diff.Same, truncated || pinned.Truncated)
	view.Summary = append(view.Summary, RowDiffLine{Tone: ToneText, Text: counts})
	masked := map[int]bool{}
	if !tab.Unmasked {
		masked = present.FindMaskedColumns(diff.Columns, present.DefaultMasking())
	}
	for _, row := range diff.Rows {
		view.Rows = append(view.Rows, RowDiffRow{
			Change: RowChange(row.Change), Before: maskCells(row.Before, masked), After: maskCells(row.After, masked),
			Changed: row.Changed,
		})
	}
	return view
}

// maskCells returns the cells of a row with the masked columns hidden.
func maskCells(cells []string, masked map[int]bool) []string {
	if len(masked) == 0 || cells == nil {
		return cells
	}
	hidden := slices.Clone(cells)
	for at := range hidden {
		if masked[at] {
			hidden[at] = format.MaskedDisplay
		}
	}
	return hidden
}
