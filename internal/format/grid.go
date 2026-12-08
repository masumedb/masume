package format

import (
	"strconv"
	"strings"
)

// The sentences of the grid and of its staged changes.
const (
	LastColumnStays      = "the last column stays on screen"
	KeepOneColumn        = "keep one column at least"
	MaskedShown          = "masked values are visible"
	MaskedHidden         = "masked values are hidden"
	NoResultToEdit       = "no successful query result to edit"
	NoSourceTable        = "cannot identify one source table for these rows"
	TableNotInCatalog    = "table not found in the catalog: "
	ReadOnlyStaging      = "this connection is read-only; grid writes need a writable profile"
	ReadOnlyApply        = "this connection is read-only; no changes were sent"
	StagedElsewhere      = "changes are staged for another result in this batch; select that result to apply the changes, or discard the changes"
	ApplyingChanges      = "the staged changes are being written; wait for the server"
	StagedChangesChanged = "the staged changes changed; apply them again"
	NoStagedChanges      = "no staged changes"
	NoChangeToUndo       = "no staged change to undo"
	NoChangeToRedo       = "no staged change to redo"
	NewRowStaged         = "a new row is staged"
	RowCopyStaged        = "a copy of the row is staged"
	NewRowNeedsObject    = "a new row needs a JSON object, not a single value"
	ApplyOneAtATimeTitle = "apply one at a time"
	ApplyOneAtATimeYes   = "apply"
	DiscardYes           = "discard"
	UndoWriteTitle       = "undo the write"
	RunStatementFirst    = "run a statement first"
	NothingToCopy        = "there is nothing to copy"
	NoInsertTarget       = "cannot create INSERT statements without an editable source table"
	MayWriteExport       = "this statement may write; only loaded rows can be exported"
	OverwriteTitle       = "overwrite the file"
	OverwriteYes         = "overwrite"
	NoSuchCell           = "no such cell"
	NoSuchRow            = "no such row"
	NoSuchColumn         = "no such column"
	NoSuchStep           = "no such step"
	NoRewriteToClear     = "no sort or filter to clear"
	NoFilterToRemove     = "no filter to remove"
	SelectCellsFirst     = "select cells first"
	RunningMessage       = "running…"
	StatementRan         = "statement ran"
)

// DescribeApplyOneAtATime returns the question before changes that a server cannot apply in
// one transaction.
func DescribeApplyOneAtATime(count int) string {
	return "This server cannot apply these " + FormatCount(int64(count)) +
		" changes in one transaction. Changes run one at a time. If a change fails, " +
		"earlier changes remain applied. Apply the changes?"
}

// DescribeDiscardQuestion returns the question before staged changes are thrown away.
func DescribeDiscardQuestion(count int) string {
	return "Discard " + DescribeStagedChanges(count) + "?"
}

// DescribeDiscarded returns the notice after staged changes were thrown away.
func DescribeDiscarded(count int) string {
	return "discarded " + FormatStagedChanges(count)
}

// DescribeAppliedChanges returns the notice after staged changes were written, followed by
// the undo text of the write where it has one.
func DescribeAppliedChanges(count int, undo string) string {
	written := FormatCountOf(int64(count), "change", "changes") + " applied"
	if undo != "" {
		written += " · " + undo
	}
	return written
}

// DescribeUndo returns what the undo of a planned write restores: the rows it holds, or why
// it holds none.
func DescribeUndo(held bool, rows int, reason string) string {
	switch {
	case held:
		return FormatRowCount(int64(rows)) + " can be restored"
	case reason != "":
		return "undo is not available: " + reason
	}
	return "no undo for this write"
}

// DescribeUndone returns the notice after the undo of a write ran.
func DescribeUndone(rows int) string {
	return "the write was undone, " + FormatCountOf(int64(rows), "row", "rows")
}

// DescribeUndoAnswer returns the label of the answer that runs an undo.
func DescribeUndoAnswer(rows int) string {
	return "undo " + FormatCountOf(int64(rows), "row", "rows")
}

// DescribeOverwrite returns the question before an export writes over a file.
func DescribeOverwrite(path string) string {
	return path + " already exists. Overwrite the file?"
}

// DescribeExported returns the notice after an export was written.
func DescribeExported(rows int64, path string) string {
	return "exported " + FormatRowCount(rows) + " to " + path
}

// DescribeNoForeignKey returns the notice for a column that points at no row.
func DescribeNoForeignKey(column string) string {
	return column + " has no foreign key"
}

// DescribeNoColumnMatch returns the notice for a column name no column matches.
func DescribeNoColumnMatch(name string) string {
	return "no column matches " + name
}

// DescribeMissingUndo returns why a connection holds no undo of a write: the profile keeps no
// undo data, the server plans no write, or no write was planned yet.
func DescribeMissingUndo(keepsUndo, plansWrites bool) string {
	switch {
	case !keepsUndo:
		return `this connection does not save undo data. Set write_plan = "undo" in the ` +
			"profile to save row values before a write"
	case !plansWrites:
		return "write plans and undo are not available for this server"
	}
	return "no undo data is available on this connection"
}

// DescribeUndoUnavailable returns why the last write has no undo.
func DescribeUndoUnavailable(reason string) string {
	return "undo is not available for the last write: " + reason
}

// DescribeNotEditableKind returns why the rows of a relation that is not a table cannot be
// edited.
func DescribeNotEditableKind(kind string) string {
	return "editing is not available for a " + kind
}

// DescribeColumnsReadFailed returns why the rows of a table cannot be edited after its columns
// could not be read.
func DescribeColumnsReadFailed(table, problem string) string {
	return "cannot read the columns of " + table + ": " + problem
}

// DescribeReadingColumns returns why the rows of a table cannot be edited while its columns
// are read.
func DescribeReadingColumns(table string) string {
	return "reading the columns of " + table + "…"
}

// DescribeNoPrimaryKey returns why the rows of a table with no primary key cannot be edited.
func DescribeNoPrimaryKey(table string) string {
	return table + " has no primary key; row editing requires a primary key"
}

// DescribeFailedStatement returns the message of a statement that failed.
func DescribeFailedStatement(message string) string {
	return "error: " + message
}

// DescribeAffected returns the rows a statement changed.
func DescribeAffected(rows int64) string {
	return FormatCountOf(rows, "row", "rows") + " affected"
}

// The sentences of the document tree.
const (
	NoTreeRow       = "no tree row under the cursor"
	FieldNameCopied = "field name copied"
	ValueCopied     = "value copied"
)

// The sentences of the compare of two results.
const (
	PinResultFirst      = "pin a result first"
	ComparedWholeRows   = "matched by whole rows"
	ComparedLoadedRows  = " · loaded rows only"
	NoRowDifferences    = "no differences"
	NoColumnDifferences = "no differences in the compared columns"
)

// DescribeResultPinned returns the notice of a pinned result.
func DescribeResultPinned(rows int, label string) string {
	return "result pinned: " + FormatCountOf(int64(rows), "row", "rows") + " of " + label
}

// DescribeNoCommonColumn returns the reason two results have no compare.
func DescribeNoCommonColumn(label string) string {
	return "the pinned result " + label + " and this result have no column in common"
}

// DescribeCompareSummary returns the first line of a compare: the pinned result and the
// result here with their row counts, and how the rows are matched. An empty key matches whole
// rows.
func DescribeCompareSummary(pinned string, pinnedRows int, here string, hereRows int, key []string) string {
	match := ComparedWholeRows
	if len(key) > 0 {
		match = "matched by " + strings.Join(key, ", ")
	}
	return "pinned: " + pinned + ", " + FormatCountOf(int64(pinnedRows), "row", "rows") + " · here: " + here +
		", " + FormatCountOf(int64(hereRows), "row", "rows") + " · " + match
}

// DescribeColumnDifference returns the line of a compare of two results with other columns:
// the columns of one side only and the compared columns.
func DescribeColumnDifference(onlyPinned, onlyHere, compared []string) string {
	parts := []string{"different columns"}
	if len(onlyPinned) > 0 {
		parts = append(parts, "only pinned: "+strings.Join(onlyPinned, ", "))
	}
	if len(onlyHere) > 0 {
		parts = append(parts, "only here: "+strings.Join(onlyHere, ", "))
	}
	parts = append(parts, "compared: "+strings.Join(compared, ", "))
	return strings.Join(parts, " · ")
}

// DescribeCompareCounts returns the counts of a compare, and the note on loaded rows where a
// side holds only its loaded rows.
func DescribeCompareCounts(added, removed, changed, same int, loadedOnly bool) string {
	counts := "+" + strconv.Itoa(added) + " added · -" + strconv.Itoa(removed) + " removed · ~" +
		strconv.Itoa(changed) + " changed · " + strconv.Itoa(same) + " same"
	if loadedOnly {
		counts += ComparedLoadedRows
	}
	return counts
}
