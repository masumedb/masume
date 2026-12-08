package app

import (
	"slices"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/writeplan"
)

// shareOfConcern is the share of a relation at and above which the rows line has the tone
// error.
const shareOfConcern = 0.25

// WritePlanView is the measured write of a write plan question.
type WritePlanView struct {
	SQL string `json:"sql"`
	// RunLabel is the label of the answer that runs the write.
	RunLabel string `json:"runLabel"`
	// Headline is the sentence that the write fails, and empty for a write no foreign key
	// blocks. BlockingRows is one line per table that blocks it.
	Headline     string   `json:"headline"`
	BlockingRows []string `json:"blockingRows"`
	// Blocker is the first table that blocks the write with rows a filter can match.
	Blocker *BlockerView   `json:"blocker"`
	Lines   []PlanLineView `json:"lines"`
}

// BlockerView is a table that blocks a write, and the filter of its referencing rows.
type BlockerView struct {
	Schema      string `json:"schema"`
	Name        string `json:"name"`
	Referencing string `json:"referencing"`
}

// PlanLineView is one labelled line of a write plan. A line that follows another of the
// same label has no label.
type PlanLineView struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone"`
	// Share is the share of the relation the write changes, drawn as a meter where HasShare
	// is set.
	Share    float64 `json:"share"`
	HasShare bool    `json:"hasShare"`
	// Undoable is true on the undo line of a write that can be undone.
	Undoable bool `json:"undoable"`
}

// BuildWritePlanView returns the view of a measured write.
func BuildWritePlanView(plan writeplan.Plan) WritePlanView {
	view := WritePlanView{
		SQL: plan.SQL, RunLabel: describePlanRun(plan), BlockingRows: []string{},
		Lines: buildPlanLines(plan),
	}
	if len(plan.Blockers) > 0 {
		outcome := " may fail"
		if slices.ContainsFunc(plan.Blockers, func(blocker writeplan.Cascade) bool { return blocker.HasRows }) {
			outcome = " will fail"
		}
		view.Headline = "This " + string(plan.Kind) + outcome
	}
	for _, blocker := range plan.Blockers {
		view.BlockingRows = append(view.BlockingRows, writeplan.DescribeBlockingRows(blocker))
		if view.Blocker == nil && blocker.Referencing != "" {
			view.Blocker = &BlockerView{
				Schema: blocker.Relation.Schema, Name: blocker.Relation.Name, Referencing: blocker.Referencing,
			}
		}
	}
	return view
}

// describePlanRun returns the label of the answer that runs the write: the write and the
// rows it changes.
func describePlanRun(plan writeplan.Plan) string {
	verb := string(plan.Kind)
	if verb == "" {
		verb = "run"
	}
	if len(plan.Blockers) > 0 {
		return verb + " anyway"
	}
	if plan.HasRows && (plan.Kind == statement.WriteUpdate || plan.Kind == statement.WriteDelete) {
		return verb + " " + format.FormatCountOf(plan.Rows, "row", "rows")
	}
	return verb
}

// BuildPlanRows returns the lines of a measured write as the plan rows of a question.
func BuildPlanRows(plan writeplan.Plan) []PlanRow {
	rows := []PlanRow{}
	for _, line := range writeplan.ListLines(plan) {
		rows = append(rows, PlanRow{Label: line.Label, Value: line.Value})
	}
	return rows
}

// buildPlanLines returns the lines of a measured write with their tones. The tables that
// block the write are the headline and the blocking rows of the view.
func buildPlanLines(plan writeplan.Plan) []PlanLineView {
	lines := []PlanLineView{}
	for _, line := range writeplan.ListLines(plan) {
		drawn := PlanLineView{Label: line.Label, Value: line.Value, Tone: ToneText}
		switch line.Part {
		case writeplan.PartRows:
			share, held := plan.ReadShare()
			switch {
			case !plan.HasRows:
				drawn.Tone = ToneWarning
			case held:
				drawn.Share, drawn.HasShare = share, true
				if plan.NamesEveryRow() || share >= shareOfConcern {
					drawn.Tone = ToneError
				}
			}
		case writeplan.PartCascade, writeplan.PartCascadeReason:
			drawn.Tone = ToneWarning
		case writeplan.PartBlocker:
			continue
		case writeplan.PartUndo:
			drawn.Undoable = plan.Undo.Kept
			if !plan.Undo.Kept {
				drawn.Tone = ToneMuted
			}
		case writeplan.PartCommit:
			drawn.Tone = ToneMuted
		}
		lines = append(lines, drawn)
	}
	return lines
}
