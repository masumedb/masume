package results

import (
	"slices"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/build"
)

// The kinds of the steps of a rewrite.
const (
	StepFilter = "filter"
	StepSort   = "sort"
)

// RewriteStepView is one step of the sort or the filter of a tab.
type RewriteStepView struct {
	Column string `json:"column"`
	Op     string `json:"op"`
	Value  string `json:"value"`
}

// RewriteView is the sort and the filter of a tab, the statement they write, and the screen
// filter.
type RewriteView struct {
	Filters []RewriteStepView `json:"filters"`
	Sorts   []RewriteStepView `json:"sorts"`
	SQL     string            `json:"sql"`
	Screen  string            `json:"screen"`
}

// ReadRewrite returns the sort and the filter of a tab.
func (service *Service) ReadRewrite(connectionID, tabID int) RewriteView {
	view := RewriteView{Filters: []RewriteStepView{}, Sorts: []RewriteStepView{}}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return view
	}
	connection.Lock()
	defer connection.Unlock()
	dialect := connection.Session.Dialect()
	if active := tab.Results.Active(); active != nil {
		view.SQL = active.Read.Written
		if active.State.Kind == app.QuerySucceeded {
			view.Screen = describeScreen(tab, active.State.Result.Columns)
		}
	}
	for _, step := range tab.Filter {
		chip := RewriteStepView{Column: step.Column}
		switch {
		case step.Kind == core.FilterRaw:
			chip.Op, chip.Value = "where", step.Text
		case step.Test == core.FilterEquals:
			chip.Op, chip.Value = "=", build.RenderLiteral(step.Value, dialect, "")
		case step.Test == core.FilterDiffers:
			chip.Op, chip.Value = "≠", build.RenderLiteral(step.Value, dialect, "")
		case step.Test == core.FilterIsNull:
			chip.Op = "is null"
		case step.Test == core.FilterIsNotNull:
			chip.Op = "is not null"
		}
		view.Filters = append(view.Filters, chip)
	}
	for _, key := range tab.Sort {
		view.Sorts = append(view.Sorts, RewriteStepView{Column: key.Column, Op: string(key.Direction)})
	}
	return view
}

// rewrite changes the sort or the filter of a tab and reads the tab again, after the question
// about the staged changes the read drops. build returns the change, or the notice that
// refuses it. The caller of build and of the change holds the lock of the connection.
func (service *Service) rewrite(
	connectionID, tabID int, action format.DiscardAction, build func(tab *app.Tab) (func(), string),
) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	if tab.Results.IsRunning() {
		connection.Unlock()
		return app.Outcome{Notice: format.RunningInTab}
	}
	change, refusal := build(tab)
	staged := core.CountChanges(tab.Pending)
	connection.Unlock()
	if refusal != "" {
		return app.Outcome{Notice: refusal}
	}
	if change == nil {
		return app.Outcome{}
	}
	return run.AskDiscard(service.workspace, connectionID, staged, action, func() app.Outcome {
		connection.Lock()
		change()
		connection.Unlock()
		return service.reads.ReadTab(connectionID, tabID)
	})
}

// SortColumn turns the sort of a column of the result on show, starting from the sort the
// header marks, and reads the tab again. Add keeps the other columns of the sort.
func (service *Service) SortColumn(connectionID, tabID int, column string, add bool) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	return service.rewrite(connectionID, tabID, format.DiscardBySorting, func(tab *app.Tab) (func(), string) {
		if tab.Results.Active() == nil {
			return nil, format.RunStatementFirst
		}
		sort := core.ApplySortColumn(tab.ResolveGridSort(connection.Session), column, add)
		return func() { tab.Sort = sort }, ""
	})
}

// FilterByCell keeps the rows equal to a cell of a loaded row, or excludes them, and reads
// the tab again.
func (service *Service) FilterByCell(connectionID, tabID, row, column int, exclude bool) app.Outcome {
	return service.rewrite(connectionID, tabID, format.DiscardByFilter, func(tab *app.Tab) (func(), string) {
		value, resultColumn, found := findCell(tab, row, column)
		if !found {
			return nil, format.NoSuchCell
		}
		step := core.BuildCellFilter(resultColumn.Name, value, exclude)
		return func() { tab.Filter = append(tab.Filter, step) }, ""
	})
}

// FilterWhere replaces the condition typed for a tab, and reads the tab again. An empty text
// removes the condition.
func (service *Service) FilterWhere(connectionID, tabID int, text string) app.Outcome {
	return service.rewrite(connectionID, tabID, format.DiscardByFilter, func(tab *app.Tab) (func(), string) {
		kept := []core.FilterStep{}
		for _, step := range tab.Filter {
			if step.Kind != core.FilterRaw {
				kept = append(kept, step)
			}
		}
		if step, holds := core.BuildRawFilter(text); holds {
			kept = append(kept, step)
		}
		return func() { tab.Filter = kept }, ""
	})
}

// FindWhere returns the condition typed for a tab.
func (service *Service) FindWhere(connectionID, tabID int) string {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return ""
	}
	connection.Lock()
	defer connection.Unlock()
	return tab.FindRawFilter()
}

// PopFilter removes the last step of the filter of a tab, and reads the tab again.
func (service *Service) PopFilter(connectionID, tabID int) app.Outcome {
	return service.rewrite(connectionID, tabID, format.DiscardByUnfilter, func(tab *app.Tab) (func(), string) {
		if len(tab.Filter) == 0 {
			return nil, format.NoFilterToRemove
		}
		return func() {
			if len(tab.Filter) > 0 {
				tab.Filter = tab.Filter[:len(tab.Filter)-1]
			}
		}, ""
	})
}

// RemoveRewrite removes one step of the filter or of the sort of a tab, and reads the tab
// again.
func (service *Service) RemoveRewrite(connectionID, tabID int, kind string, index int) app.Outcome {
	action := format.DiscardByUnfilter
	if kind == StepSort {
		action = format.DiscardBySorting
	}
	return service.rewrite(connectionID, tabID, action, func(tab *app.Tab) (func(), string) {
		switch {
		case kind == StepFilter && index >= 0 && index < len(tab.Filter):
			return func() {
				if index >= 0 && index < len(tab.Filter) {
					tab.Filter = slices.Delete(tab.Filter, index, index+1)
				}
			}, ""
		case kind == StepSort && index >= 0 && index < len(tab.Sort):
			return func() {
				if index >= 0 && index < len(tab.Sort) {
					tab.Sort = slices.Delete(tab.Sort, index, index+1)
				}
			}, ""
		}
		return nil, format.NoSuchStep
	})
}

// ClearRewrites removes the sort, the filter and the screen filter of a tab, and reads the
// tab again.
func (service *Service) ClearRewrites(connectionID, tabID int) app.Outcome {
	return service.rewrite(connectionID, tabID, format.DiscardByClearing, func(tab *app.Tab) (func(), string) {
		if !tab.HasRewrite() && tab.Screen.IsEmpty() {
			return nil, format.NoRewriteToClear
		}
		return func() {
			tab.Sort, tab.Filter = nil, nil
			tab.Screen = present.NoScreenFilter()
		}, ""
	})
}
