// Package edits stages changes to the rows of a result, reviews and applies them, and undoes
// the last write of a connection.
package edits

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/build"
	"github.com/masumedb/masume/internal/query/statement"
)

// Service stages, reviews and applies the changes of the rows of a result.
type Service struct {
	workspace *app.Workspace
	reads     *run.Service
}

// NewService returns the edits service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, reads: run.NewService(workspace)}
}

// CellInput is a value typed for one cell: text, NULL, an empty text or the column default.
type CellInput struct {
	Kind core.CellValueKind `json:"kind"`
	Text string             `json:"text"`
}

// StagedCell is one staged value of a loaded row of the result.
type StagedCell struct {
	Row     int    `json:"row"`
	Column  int    `json:"column"`
	Text    string `json:"text"`
	Null    bool   `json:"null"`
	Default bool   `json:"default"`
}

// EditsView is the staged changes of a tab, by result row and result column, and what the
// result can be edited as.
type EditsView struct {
	Editable bool         `json:"editable"`
	Reason   string       `json:"reason"`
	Count    int          `json:"count"`
	Edits    []StagedCell `json:"edits"`
	Deleted  []int        `json:"deleted"`
	// Inserts is the cells of each staged new row, nil for a column the row leaves out.
	Inserts [][]any `json:"inserts"`
	CanUndo bool    `json:"canUndo"`
	CanRedo bool    `json:"canRedo"`
	// ForeignKeys is the result columns that point at a row of another table.
	ForeignKeys []string `json:"foreignKeys"`
	// Undo is the rows and the table the undo of the last write of the connection restores.
	Undo string `json:"undo"`
}

// ReadEdits returns the staged changes of a tab.
func (service *Service) ReadEdits(connectionID, tabID int) EditsView {
	view := EditsView{Edits: []StagedCell{}, Deleted: []int{}, Inserts: [][]any{}, ForeignKeys: []string{}}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return view
	}
	connection.Lock()
	defer connection.Unlock()
	pending := tab.Pending
	view.Editable, view.Reason = connection.ResolveEditable(tab)
	view.Count = core.CountChanges(pending)
	view.CanUndo, view.CanRedo = tab.CanUndoChange(), tab.CanRedoChange()
	if held := connection.Undo; held != nil && held.Undo.IsHeld() {
		view.Undo = format.FormatRowCount(int64(held.Undo.Rows)) + " in " + held.Undo.Table.Name
	}
	columns := []db.ResultColumn{}
	if active := tab.Results.Active(); active != nil && active.State.Kind == app.QuerySucceeded {
		columns = active.State.Result.Columns
	}
	for _, column := range columns {
		if _, points := build.FindForeignKeyTarget(tab.Target.ForeignKeys, column.Name); points {
			view.ForeignKeys = append(view.ForeignKeys, column.Name)
		}
	}
	if tab.HoldsChangesOfAnotherResult() {
		return view
	}
	for _, edit := range core.SortedEdits(pending) {
		view.Edits = append(view.Edits, StagedCell{
			Row: edit.RowIndex, Column: edit.ColumnIndex, Text: core.DescribeCellValue(edit.Value),
			Null: edit.Value.Kind == core.CellNull, Default: edit.Value.Kind == core.CellDefault,
		})
	}
	view.Deleted = append(view.Deleted, core.SortedDeletedRows(pending)...)
	for _, values := range pending.Inserts {
		cells := make([]any, len(columns))
		for at, column := range columns {
			if value, held := values[column.Name]; held && value != nil {
				cells[at] = fmt.Sprint(value)
			}
		}
		view.Inserts = append(view.Inserts, cells)
	}
	return view
}

// change is one change to the staged changes, the notice after it, or the reason it is
// refused. A quiet change has no notice.
type change struct {
	apply   func(pending *core.PendingChanges)
	notice  string
	quiet   bool
	problem string
}

// stage changes the staged changes of a tab, where the connection writes and the result can
// be edited.
func (service *Service) stage(
	connectionID, tabID int, build func(connection *app.Connection, tab *app.Tab, rows [][]any) change,
) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	if problem, notice := connection.FindStageRefusal(tab); problem != "" || notice != "" {
		connection.Unlock()
		return app.Outcome{Problem: problem, Notice: notice}
	}
	rows := [][]any{}
	if active := tab.Results.Active(); active != nil && active.State.Kind == app.QuerySucceeded {
		rows = active.State.Result.Rows
	}
	built := build(connection, tab, rows)
	switch {
	case built.problem != "":
		connection.Unlock()
		return app.Outcome{Notice: built.problem}
	case !tab.StageChange(built.apply):
		problem := describeStageRefusal(tab)
		connection.Unlock()
		return app.Outcome{Problem: problem}
	}
	notice := built.notice
	if notice == "" && !built.quiet {
		notice = format.FormatStagedChanges(core.CountChanges(tab.Pending))
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tabID)
	return app.Outcome{Done: true, Notice: notice}
}

// describeStageRefusal returns why a change could not be staged.
func describeStageRefusal(tab *app.Tab) string {
	if tab.Applying {
		return format.ApplyingChanges
	}
	return format.StagedElsewhere
}

// readColumns returns the columns of the result on show of a tab.
func readColumns(tab *app.Tab) []db.ResultColumn {
	if active := tab.Results.Active(); active != nil && active.State.Kind == app.QuerySucceeded {
		return active.State.Result.Columns
	}
	return nil
}

// buildCellValue returns the value staged for a typed cell. A JSON column stores the text
// on one line.
func buildCellValue(input CellInput, column db.ResultColumn) core.CellValue {
	kind := input.Kind
	if kind == "" {
		kind = core.CellText
	}
	text := input.Text
	if kind == core.CellText && format.IsJSONType(column.DataType) {
		if compact, isJSON := format.CompactJSON(text); isJSON {
			text = compact
		}
	}
	return core.CellValue{Kind: kind, Text: text}
}

// StageCell stages a value for one cell of a loaded row of the result.
func (service *Service) StageCell(connectionID, tabID, row, column int, input CellInput) app.Outcome {
	return service.stage(connectionID, tabID, func(_ *app.Connection, tab *app.Tab, rows [][]any) change {
		columns := readColumns(tab)
		if column < 0 || column >= len(columns) {
			return change{problem: format.NoSuchColumn}
		}
		if row < 0 || row >= len(rows) {
			return change{problem: format.NoSuchRow}
		}
		if problem := tab.Target.FindColumnProblem(columns[column].Name); problem != "" {
			return change{problem: problem}
		}
		value := buildCellValue(input, columns[column])
		return change{apply: func(pending *core.PendingChanges) {
			pending.Edits[core.BuildEditKey(row, column)] = core.CellEdit{RowIndex: row, ColumnIndex: column, Value: value}
		}}
	})
}

// StageNewCell stages a value for one cell of a staged new row. The column default takes the
// cell out of the row.
func (service *Service) StageNewCell(connectionID, tabID, insert, column int, input CellInput) app.Outcome {
	return service.stage(connectionID, tabID, func(_ *app.Connection, tab *app.Tab, _ [][]any) change {
		columns := readColumns(tab)
		if column < 0 || column >= len(columns) {
			return change{problem: format.NoSuchColumn}
		}
		if insert < 0 || insert >= len(tab.Pending.Inserts) {
			return change{problem: format.NoSuchRow}
		}
		name := columns[column].Name
		value := buildCellValue(input, columns[column])
		return change{apply: func(pending *core.PendingChanges) {
			switch value.Kind {
			case core.CellDefault:
				delete(pending.Inserts[insert], name)
			case core.CellNull:
				pending.Inserts[insert][name] = nil
			case core.CellEmpty:
				pending.Inserts[insert][name] = ""
			default:
				pending.Inserts[insert][name] = value.Text
			}
		}}
	})
}

// StageNewRow stages an empty new row.
func (service *Service) StageNewRow(connectionID, tabID int) app.Outcome {
	return service.stage(connectionID, tabID, func(*app.Connection, *app.Tab, [][]any) change {
		return change{notice: format.NewRowStaged, apply: func(pending *core.PendingChanges) {
			pending.Inserts = append(pending.Inserts, map[string]any{})
		}}
	})
}

// StageRowForm stages a new row written as a JSON object. Every name of the object is a
// column of the row, an empty text included.
func (service *Service) StageRowForm(connectionID, tabID int, form string) app.Outcome {
	values, err := statement.ReadRowForm(form)
	if err != nil {
		return app.Outcome{Problem: db.DescribeError(err)}
	}
	return service.stage(connectionID, tabID, func(*app.Connection, *app.Tab, [][]any) change {
		return change{notice: format.NewRowStaged, apply: func(pending *core.PendingChanges) {
			pending.Inserts = append(pending.Inserts, values)
		}}
	})
}

// ToggleDelete marks loaded rows of the result for delete, or takes the mark off, and drops
// staged new rows.
func (service *Service) ToggleDelete(connectionID, tabID int, rows, inserts []int) app.Outcome {
	return service.stage(connectionID, tabID, func(_ *app.Connection, _ *app.Tab, loaded [][]any) change {
		return buildToggleDelete(loaded, rows, inserts)
	})
}

// ToggleDeleteShown marks the loaded rows from top to bottom among the shown rows for delete,
// or takes the mark off, and drops staged new rows.
func (service *Service) ToggleDeleteShown(connectionID, tabID, top, bottom int, inserts []int) app.Outcome {
	zone := service.workspace.FindTimeZone()
	return service.stage(connectionID, tabID, func(_ *app.Connection, tab *app.Tab, loaded [][]any) change {
		indexes := tab.ReadGridRows(zone).Indexes
		rows := []int{}
		for at := max(top, 0); at <= bottom && at < len(indexes); at++ {
			rows = append(rows, indexes[at])
		}
		return buildToggleDelete(loaded, rows, inserts)
	})
}

// buildToggleDelete returns the change that marks loaded rows for delete or takes the mark off,
// and drops staged new rows.
func buildToggleDelete(loaded [][]any, rows, inserts []int) change {
	marked := []int{}
	for _, row := range rows {
		if row >= 0 && row < len(loaded) {
			marked = append(marked, row)
		}
	}
	dropped := slices.Clone(inserts)
	sort.Sort(sort.Reverse(sort.IntSlice(dropped)))
	if len(marked) == 0 && len(dropped) == 0 {
		return change{problem: format.NoSuchRow}
	}
	return change{quiet: true, apply: func(pending *core.PendingChanges) {
		for _, row := range marked {
			if pending.DeletedRows[row] {
				delete(pending.DeletedRows, row)
			} else {
				pending.DeletedRows[row] = true
			}
		}
		for _, at := range dropped {
			if at >= 0 && at < len(pending.Inserts) {
				pending.Inserts = slices.Delete(pending.Inserts, at, at+1)
			}
		}
	}}
}

// DuplicateRow stages a new row with the values of a loaded row, without its primary key and
// the columns the server fills itself.
func (service *Service) DuplicateRow(connectionID, tabID, row int) app.Outcome {
	return service.stage(connectionID, tabID, func(_ *app.Connection, tab *app.Tab, rows [][]any) change {
		if row < 0 || row >= len(rows) {
			return change{problem: format.NoSuchRow}
		}
		skipped := map[string]bool{}
		for _, name := range tab.Target.KeyColumns {
			skipped[strings.ToLower(name)] = true
		}
		for _, column := range tab.Target.Columns {
			if column.IsGenerated || column.IsIdentityAlways {
				skipped[strings.ToLower(column.Name)] = true
			}
		}
		values := map[string]any{}
		for at, column := range readColumns(tab) {
			if !skipped[strings.ToLower(column.Name)] && at < len(rows[row]) {
				values[column.Name] = rows[row][at]
			}
		}
		return change{notice: format.RowCopyStaged, apply: func(pending *core.PendingChanges) {
			pending.Inserts = append(pending.Inserts, values)
		}}
	})
}

// ReadCellDraft returns the first text of the cell editor of a cell of a loaded row.
func (service *Service) ReadCellDraft(connectionID, tabID, row, column int) app.CellDraft {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.CellDraft{}
	}
	connection.Lock()
	defer connection.Unlock()
	return tab.BuildCellDraft(row, column)
}

// ReadNewCellDraft returns the first text of the cell editor of a cell of a staged new row.
func (service *Service) ReadNewCellDraft(connectionID, tabID, insert, column int) app.CellDraft {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.CellDraft{}
	}
	connection.Lock()
	defer connection.Unlock()
	return tab.BuildNewCellDraft(insert, column)
}

// UndoChange steps the staged changes of a tab back one change.
func (service *Service) UndoChange(connectionID, tabID int) app.Outcome {
	return service.stepChange(connectionID, tabID, true)
}

// RedoChange restores the last change UndoChange stepped back.
func (service *Service) RedoChange(connectionID, tabID int) app.Outcome {
	return service.stepChange(connectionID, tabID, false)
}

func (service *Service) stepChange(connectionID, tabID int, back bool) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	stepped := false
	if back {
		stepped = tab.UndoChange()
	} else {
		stepped = tab.RedoChange()
	}
	connection.Unlock()
	switch {
	case stepped:
		service.workspace.PublishTabChanged(connectionID, tabID)
		return app.Outcome{Done: true}
	case back:
		return app.Outcome{Notice: format.NoChangeToUndo}
	}
	return app.Outcome{Notice: format.NoChangeToRedo}
}

// DiscardChanges throws the staged changes of a tab away, after a question.
func (service *Service) DiscardChanges(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	staged := core.CountChanges(tab.Pending)
	connection.Unlock()
	if staged == 0 {
		return app.Outcome{Notice: format.NoStagedChanges}
	}
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: format.DiscardTitle, Body: format.DescribeDiscardQuestion(staged),
		Destructive: true,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.DiscardYes}, {ID: app.AnswerNo, Label: format.DiscardNo},
		},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		connection.Lock()
		tab.DiscardChanges()
		connection.Unlock()
		service.workspace.PublishTabChanged(connectionID, tabID)
		return app.Outcome{Done: true, Notice: format.DescribeDiscarded(staged)}
	})
}

// buildChanges turns the staged changes of a tab into statements. The caller holds the lock
// of the connection.
func buildChanges(connection *app.Connection, tab *app.Tab) ([]db.Change, error) {
	active := tab.Results.Active()
	switch {
	case active == nil || active.State.Kind != app.QuerySucceeded:
		return nil, core.NewEditError(format.NoResultToEdit)
	case tab.Applying:
		return nil, core.NewEditError(format.ApplyingChanges)
	case tab.HoldsChangesOfAnotherResult():
		return nil, core.NewEditError(format.StagedElsewhere)
	case !tab.Target.Editable:
		return nil, core.NewEditError(tab.Target.Reason)
	}
	return connection.Session.Composer().BuildChanges(db.ChangeTarget{
		Table: tab.Target.Table, Columns: active.State.Result.Columns,
		Rows: active.State.Result.Rows, KeyColumns: tab.Target.KeyColumns,
	}, tab.Pending)
}

// ReviewChanges returns the staged changes of a tab as the statements that write them.
func (service *Service) ReviewChanges(connectionID, tabID int) app.ReviewView {
	view := app.ReviewView{Changes: []app.ChangeView{}}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return view
	}
	connection.Lock()
	defer connection.Unlock()
	view.Together = connection.Session.Capabilities().AppliesChangesTogether
	if core.CountChanges(tab.Pending) == 0 {
		view.Notice = format.NoStagedChanges
		return view
	}
	changes, err := buildChanges(connection, tab)
	if err != nil {
		view.Problem = db.DescribeError(err)
		return view
	}
	dialect := connection.Session.Dialect()
	for _, held := range changes {
		parameters := make([]string, 0, len(held.Params))
		for _, value := range held.Params {
			parameters = append(parameters, core.WriteJSONValue(value))
		}
		written, inlined := statement.InlineBoundParameters(held.Display, held.Params, dialect)
		if !inlined {
			written = held.Display
		}
		view.Changes = append(view.Changes, app.ChangeView{
			Description: held.Description, Display: held.Display, Parameters: parameters, Statement: written + ";",
		})
	}
	return view
}
