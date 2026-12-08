package results

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
)

// ColumnsOutcome is the outcome of a command on the columns of the grid, and the result
// column the cursor moves to.
type ColumnsOutcome struct {
	app.Outcome
	Column int `json:"column"`
}

// columns changes the columns of the grid of a tab. change returns the column the cursor moves
// to and the notice that refuses the change. The caller of change holds the lock of the
// connection.
func (service *Service) columns(
	connectionID, tabID, column int, change func(tab *app.Tab, count int) (int, string),
) ColumnsOutcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return ColumnsOutcome{Column: column}
	}
	connection.Lock()
	tab.KeepColumnKey()
	count := 0
	if active := tab.Results.Active(); active != nil && active.State.Kind == app.QuerySucceeded {
		count = len(active.State.Result.Columns)
	}
	moved, refusal := change(tab, count)
	connection.Unlock()
	if refusal != "" {
		return ColumnsOutcome{Outcome: app.Outcome{Notice: refusal}, Column: moved}
	}
	service.workspace.PublishTabChanged(connectionID, tabID)
	return ColumnsOutcome{Outcome: app.Outcome{Done: true}, Column: moved}
}

// MoveColumn moves a result column one place left or right among the columns the grid draws.
func (service *Service) MoveColumn(connectionID, tabID, column, step int) ColumnsOutcome {
	return service.columns(connectionID, tabID, column, func(tab *app.Tab, count int) (int, string) {
		tab.StepColumn(count, column, step)
		return column, ""
	})
}

// HideColumn hides a result column. The cursor moves to the next column drawn, and the last
// column drawn stays.
func (service *Service) HideColumn(connectionID, tabID, column int) ColumnsOutcome {
	return service.columns(connectionID, tabID, column, func(tab *app.Tab, count int) (int, string) {
		return tab.HideColumn(count, column)
	})
}

// ShowColumns hides every result column that shown leaves out, and shows the others. The
// cursor moves to the first shown column where its column is hidden. One column at least
// stays.
func (service *Service) ShowColumns(connectionID, tabID, column int, shown []int) ColumnsOutcome {
	return service.columns(connectionID, tabID, column, func(tab *app.Tab, count int) (int, string) {
		return tab.ShowColumns(count, column, shown)
	})
}

// FreezeColumn keeps a result column on screen at the left of the grid, or takes the freeze
// off.
func (service *Service) FreezeColumn(connectionID, tabID, column int) ColumnsOutcome {
	return service.columns(connectionID, tabID, column, func(tab *app.Tab, _ int) (int, string) {
		tab.ToggleFrozen(column)
		return column, ""
	})
}

// ToggleMasking shows the values of the masked columns of a tab, or hides them again.
func (service *Service) ToggleMasking(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	tab.Unmasked = !tab.Unmasked
	notice := format.MaskedHidden
	if tab.Unmasked {
		notice = format.MaskedShown
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tabID)
	return app.Outcome{Done: true, Notice: notice}
}
