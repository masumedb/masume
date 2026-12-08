package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// runActivityCardAction runs an action of the server activity card. It reports whether the
// action belonged to the card.
func (model *Model) runActivityCardAction(
	connection *app.Connection, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionFoldRow, keymap.ActionUnfoldRow:
		// Every panel folds together, because the cursor stands in the session list
		// and not on a panel, so there is no one panel the key could mean.
		for _, panel := range app.DashboardPanels {
			overlay.View.FoldPanel(panel, match.Action == keymap.ActionFoldRow)
		}
		return true, model, nil
	}
	switch match.Action {
	case keymap.ActionSortSessions:
		changeSessionView(overlay, func(view *app.DashboardView) { view.StepSessionSort() })
		return true, model, nil
	case keymap.ActionReverseSort:
		changeSessionView(overlay, func(view *app.DashboardView) {
			if view.SortBy != app.ActivityByServer {
				view.Descending = !view.Descending
			}
		})
		return true, model, nil
	case keymap.ActionToggleIdle:
		changeSessionView(overlay, func(view *app.DashboardView) {
			view.HidesIdle = !view.HidesIdle
		})
		return true, model, nil
	}
	sessions := filterActivitySessions(*overlay)
	if overlay.List.Cursor >= len(sessions) {
		return false, model, nil
	}
	session := sessions[overlay.List.Cursor]
	switch match.Action {
	case keymap.ActionStopSession:
		held, command := model.askStopBackend(connection, session, stopStatement)
		return true, held, command
	case keymap.ActionListSecondary:
		held, command := model.askStopBackend(connection, session, endSession)
		return true, held, command
	}
	return false, model, nil
}

// changeSessionView changes how the server activity card lists its sessions, and keeps the
// cursor on the session it stood on where that session is still listed.
func changeSessionView(overlay *app.Overlay, change func(*app.DashboardView)) {
	before := filterActivitySessions(*overlay)
	change(&overlay.View)
	overlay.List.Cursor = followSessionCursor(before, overlay.List.Cursor,
		filterActivitySessions(*overlay))
	overlay.List.Rolled = false
}

// followSessionCursor returns the place in the sessions after a change of the session the
// cursor stood on before it, or the same place where that session is gone.
func followSessionCursor(before []db.Activity, cursor int, after []db.Activity) int {
	if cursor >= 0 && cursor < len(before) {
		pid := before[cursor].PID
		for at, session := range after {
			if session.PID == pid {
				return at
			}
		}
	}
	return clamp(cursor, len(after))
}

// The two ways the server stops a session. Cancelling ends the statement and leaves the
// connection open; ending the session closes the connection with it.
const (
	stopStatement = false
	endSession    = true
)

// askStopBackend stops another session of the server after the question of the activity
// service.
func (model *Model) askStopBackend(
	connection *app.Connection, session db.Activity, ends bool,
) (tea.Model, tea.Cmd) {
	if connection.Profile().AccessMode == cfg.AccessReadOnly {
		return model, model.showOutcome(connection, app.Outcome{Problem: format.ReadOnlyRefusal}, nil)
	}
	asked := model.activityService.StopSession(model.ActiveID(), session.PID, ends)
	return model, model.showOutcome(connection, asked, nil)
}
