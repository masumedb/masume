package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// measuringPlanTitle is the title of the card while a write is measured.
const measuringPlanTitle = " write plan "

// isMeasuringCard is true for the card of a write that is measured.
func isMeasuringCard(overlay app.Overlay) bool {
	return overlay.Kind == app.OverlayMessage && overlay.Title == measuringPlanTitle
}

// describeWriteOutcome is what the bar says once a planned write has run.
func (model *Model) describeWriteOutcome(held bool, rows int, reason string) string {
	if !held {
		return "undo is not available: " + reason
	}
	return model.registry.FormatActionChords(cfg.ScopeGlobal, keymap.ActionUndoWrite) +
		" undoes this write, " + format.FormatCountOf(int64(rows), "row", "rows")
}

// undoLastWrite runs the undo of the last write of a connection, after the question of the
// edits service. The active table tab of the undone table shows the new rows.
func (model *Model) undoLastWrite(connection *app.Connection) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.editService
	var undone db.TableRef
	if connection.Undo != nil {
		undone = connection.Undo.Undo.Table
	}
	return model, model.runOutcome(connection, func() app.Outcome { return service.UndoWrite(id) },
		func(outcome app.Outcome) tea.Cmd {
			tab := connection.Active()
			if !outcome.Done || tab == nil || tab.Kind != app.TabTable || tab.Table != undone {
				return nil
			}
			return model.finishRun(connection, tab)
		})
}
