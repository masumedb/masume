package writeplan

import (
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/statement"
)

// Plain text write plans for chat and agent confirmations.

// The labels of the plan, which the card and the text both write.
const (
	LabelRows     = "rows"
	LabelColumns  = "columns"
	LabelCascades = "cascades"
	LabelBlocked  = "blocked"
	LabelUndo     = "undo"
	LabelCommit   = "commit"
)

// DescribeRows returns matching and total row counts.
func DescribeRows(plan Plan) string {
	if !plan.HasRows {
		return "not counted · " + plan.RowsReason
	}
	counted := format.FormatCount(plan.Rows)
	if !plan.HasTotal {
		return counted + " in " + plan.Table.Name
	}
	written := counted + " of " + format.FormatCount(plan.Total) + " in " + plan.Table.Name
	if plan.NamesEveryRow() {
		return written + " · every row"
	}
	if share, held := plan.ReadShare(); held {
		return written + " · " + core.FormatShare(share)
	}
	return written
}

// DescribeColumns returns assigned columns for an update.
func DescribeColumns(plan Plan) (string, bool) {
	if plan.Kind != statement.WriteUpdate {
		return "", false
	}
	return strings.Join(plan.Columns, ", "), true
}

// DescribeCascade describes a trigger or foreign key effect.
func DescribeCascade(cascade Cascade) string {
	written := cascade.Reason
	if cascade.Table != "" {
		written = cascade.Table + " · " + cascade.Reason
	}
	if cascade.HasRows {
		return written + " · " + format.FormatCountOf(cascade.Rows, "row", "rows")
	}
	return written
}

// DescribeBlocker describes a table with references that may block the write.
func DescribeBlocker(blocker Cascade) string {
	written := blocker.Table + " · " + blocker.Reason
	if !blocker.HasRows {
		return written + " · referencing rows not counted"
	}
	return written + " · " + format.FormatCountOf(blocker.Rows, "row", "rows") +
		" reference matching rows"
}

// DescribeBlockingRows returns the sentence under the headline of a write that a foreign key
// blocks.
func DescribeBlockingRows(blocker Cascade) string {
	if !blocker.HasRows {
		return "Rows in " + blocker.Table + " may reference these rows (" + blocker.Reason + ")."
	}
	verb := " still reference "
	if blocker.Rows == 1 {
		verb = " still references "
	}
	return format.FormatCountOf(blocker.Rows, "row", "rows") + " in " + blocker.Table + verb +
		"these rows (" + blocker.Reason + ")."
}

// DescribeUndo describes the original rows available for undo.
func DescribeUndo(undo UndoPlan) string {
	if !undo.Kept {
		if undo.Reason == "" {
			return "none"
		}
		return "none · " + undo.Reason
	}
	return format.FormatCountOf(undo.Rows, "row", "rows") + " to capture before the write"
}

// DescribeCommit returns how the write is committed.
func DescribeCommit(plan Plan) string {
	if plan.InTransaction {
		return "uses the open transaction"
	}
	if plan.Undo.Kept {
		return "the write and undo capture use one transaction"
	}
	return "autocommit"
}

// DescribeCascadesReason returns the line of triggers and foreign keys that could not be read.
func DescribeCascadesReason(plan Plan) string {
	return "unknown · " + plan.CascadesReason
}

// Line is one line of a plan: the label in the column of labels, the value, and the part of
// the plan.
type Line struct {
	Label string
	Value string
	Part  LinePart
}

// LinePart is the part of a plan a line writes.
type LinePart string

// The parts of a plan.
const (
	PartRows          LinePart = "rows"
	PartColumns       LinePart = "columns"
	PartCascade       LinePart = "cascade"
	PartCascadeReason LinePart = "cascadeReason"
	PartBlocker       LinePart = "blocker"
	PartUndo          LinePart = "undo"
	PartCommit        LinePart = "commit"
)

// ListLines returns the whole plan as labelled lines. A line that goes on the line above it
// has no label.
func ListLines(plan Plan) []Line {
	lines := []Line{{LabelRows, DescribeRows(plan), PartRows}}
	if columns, named := DescribeColumns(plan); named {
		lines = append(lines, Line{LabelColumns, columns, PartColumns})
	}
	for at, cascade := range plan.Cascades {
		label := LabelCascades
		if at > 0 {
			label = ""
		}
		lines = append(lines, Line{label, DescribeCascade(cascade), PartCascade})
	}
	if plan.CascadesReason != "" {
		label := LabelCascades
		if len(plan.Cascades) > 0 {
			label = ""
		}
		lines = append(lines, Line{label, DescribeCascadesReason(plan), PartCascadeReason})
	}
	for at, blocker := range plan.Blockers {
		label := LabelBlocked
		if at > 0 {
			label = ""
		}
		lines = append(lines, Line{label, DescribeBlocker(blocker), PartBlocker})
	}
	return append(lines,
		Line{LabelUndo, DescribeUndo(plan.Undo), PartUndo}, Line{LabelCommit, DescribeCommit(plan), PartCommit})
}

// DescribeLines returns the whole plan as lines of text.
func DescribeLines(plan Plan) []string {
	listed := ListLines(plan)
	lines := make([]string, 0, len(listed))
	for _, line := range listed {
		lines = append(lines, writeLine(line.Label, line.Value))
	}
	return lines
}

// labelWidth is the column the values of the plan start in.
const labelWidth = 10

func writeLine(label, value string) string {
	return label + strings.Repeat(" ", max(labelWidth-len(label), 1)) + value
}
