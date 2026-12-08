package tui

import (
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query"
)

// resolveRowView preserves a row view or returns the data view.
func resolveRowView(held app.ResultView) app.ResultView {
	if DrawsResultRows(held) {
		return held
	}
	return app.ViewData
}

// findTab returns the tab of that id on a connection.
func findTab(connection *app.Connection, tabID int) (*app.Tab, bool) {
	for _, tab := range connection.Tabs {
		if tab.ID == tabID {
			return tab, true
		}
	}
	return nil, false
}

// findConnectionTab returns the connection and the tab a message names. A message can land
// after either of them was closed, so both are looked for.
func (model *Model) findConnectionTab(
	connectionID, tabID int,
) (*app.Connection, *app.Tab, bool) {
	connection, _, found := model.findConnection(connectionID)
	if !found {
		return nil, nil, false
	}
	tab, held := findTab(connection, tabID)
	if !held {
		return nil, nil, false
	}
	return connection, tab, true
}

// placeResultCursor puts the cursor of every view of the result where the result that landed
// asks for. A result whose columns are named as the ones before it is the same result read
// again, such as one the user sorted, so it keeps the cursor and only holds it inside the
// rows. A result of other columns starts at the first cell.
//
// The tree names an opened document by its place in the result, so a result read again puts
// the reader back on a different document. Its opened documents are dropped with the cursor.
func (model *Model) placeResultCursor(
	connection *app.Connection, tab *app.Tab, columns []query.ResultColumn,
) {
	paneState := model.readPaneView(tab)
	tabState := model.readTabView(tab)
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		names = append(names, column.Name)
	}
	key := strings.Join(names, "|")
	kept := tabState.cursorRowKey
	tabState.cursorRowKey = nil
	if key == paneState.gridColumnKey {
		shape := model.buildGridShape(connection, tab)
		paneState.gridRow = clamp(paneState.gridRow, len(shape.Text))
		if at, found := findRowByKey(shape, kept); found {
			paneState.gridRow, paneState.gridRolled = at, false
		}
		paneState.treeRow = clamp(paneState.treeRow, model.buildDocumentTree(connection, tab).CountRows())
		return
	}
	paneState.gridColumnKey = key
	paneState.gridRow, paneState.gridColumn = 0, 0
	paneState.gridRowOffset, paneState.gridColumnOffset = 0, 0
	paneState.gridColumnRolled = false
	paneState.treeRow, paneState.treeRowOffset, paneState.treeRolled = 0, 0, false
	tab.Opened = map[string]bool{}
}

// readCursorRowKey returns the primary key values of the row under the grid cursor, or nil
// where the row has none.
func (model *Model) readCursorRowKey(
	connection *app.Connection, tab *app.Tab,
) map[string]any {
	shape := model.buildGridShape(connection, tab)
	if len(shape.Text) == 0 || len(tab.Target.KeyColumns) == 0 {
		return nil
	}
	rowIndex := shape.RowIndexes[clamp(model.readPaneView(tab).gridRow, len(shape.Text))]
	if rowIndex >= len(shape.Rows) {
		return nil
	}
	values := map[string]any{}
	for _, name := range tab.Target.KeyColumns {
		at := slices.IndexFunc(shape.Columns, func(column db.ResultColumn) bool {
			return strings.EqualFold(column.Name, name)
		})
		if at < 0 || at >= len(shape.Rows[rowIndex]) {
			return nil
		}
		values[shape.Columns[at].Name] = shape.Rows[rowIndex][at]
	}
	return values
}

// findRowByKey returns the grid row whose values match every key value.
func findRowByKey(shape GridShape, key map[string]any) (int, bool) {
	if len(key) == 0 {
		return 0, false
	}
	for at, rowIndex := range shape.RowIndexes {
		if rowIndex >= len(shape.Rows) {
			continue
		}
		matches := true
		for column, value := range key {
			index := slices.IndexFunc(shape.Columns, func(held db.ResultColumn) bool {
				return held.Name == column
			})
			if index < 0 || index >= len(shape.Rows[rowIndex]) ||
				!reflect.DeepEqual(shape.Rows[rowIndex][index], value) {
				matches = false
				break
			}
		}
		if matches {
			return at, true
		}
	}
	return 0, false
}

// The two plans a server draws: one it works out, and one it works out by running the
// statement and measuring it.
const (
	explainOnly    = false
	explainAnalyze = true
)

// showKeptPlan draws the plan the statement already has, and reports whether it had one. A
// view that describes a result writes into the one slot the pane draws from, so the plan is
// put back into it every time the plan is shown again.
func (model *Model) showKeptPlan(tab *app.Tab) bool {
	active := tab.Results.Active()
	if active == nil {
		return false
	}
	switch active.Plan.Kind {
	case app.PlanReady:
		tab.ViewData = app.PaneContent{Kind: app.DataPlan, Plan: active.Plan.Plan}
	case app.PlanFailed:
		tab.ViewData = app.PaneContent{
			Kind: app.DataFailed, Message: active.Plan.Message,
		}
	case app.PlanLoading:
		tab.ViewData = app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
	default:
		return false
	}
	return true
}

// showSelectedResult draws the result now chosen, and sets the edit target of the result.
func (model *Model) showSelectedResult(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	tab.Target = connection.ResolveEditTarget(tab)
	_, shown := model.loadShownView(connection, tab)
	return model, tea.Batch(shown, runService(func() bool {
		run.KeepEditTarget(connection, tab)
		return true
	}, func(bool) tea.Cmd { return nil }))
}

// selectViewAt moves the pane to the view at that position of the strip.
func (model *Model) selectViewAt(
	connection *app.Connection, tab *app.Tab, index int,
) (tea.Model, tea.Cmd) {
	views := tab.Views(connection.Session)
	if index < 0 || index >= len(views) {
		return model, nil
	}
	tab.View = views[index]
	return model.loadShownView(connection, tab)
}

// stepView moves to the view before or after the one drawn.
func (model *Model) stepView(
	connection *app.Connection, tab *app.Tab, step int,
) (tea.Model, tea.Cmd) {
	views := tab.Views(connection.Session)
	if len(views) == 0 {
		return model, nil
	}
	at := 0
	drawn := tab.ActiveView(connection.Session)
	for index, view := range views {
		if view == drawn {
			at = index
			break
		}
	}
	tab.View = views[wrap(at+step, len(views))]
	return model.loadShownView(connection, tab)
}

// loadShownView asks for what the view now drawn needs.
func (model *Model) loadShownView(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	paneState.detailOffset = 0
	paneState.detailColumnOffset = 0

	switch tab.ActiveView(connection.Session) {
	case app.ViewData:
		if tab.Kind == app.TabTable && tab.Results.State().Kind == app.QueryIdle {
			return model.runTabRead(connection, tab)
		}
		return model, nil

	case app.ViewPlan:
		// A plan already read is shown again, however many other views were looked at
		// in between, and an analyzed plan is not asked for again as an estimate.
		if model.showKeptPlan(tab) {
			return model, nil
		}
		return model.explain(connection, tab, explainOnly)

	// The fields of a result and the statistics of a statement are read from the result
	// itself, so the frame that draws them builds them.
	case app.ViewFields, app.ViewStatistics:
		return model, nil

	case app.ViewDiff:
		return model.readCompare(connection, tab)

	case app.ViewDDL:
		if tab.Kind == app.TabObject {
			tab.ViewData = app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
			return model, model.readTabDetail(connection, tab, app.ViewDDL)
		}
	}

	if tab.Kind != app.TabTable {
		tab.ViewData = app.PaneContent{Kind: app.DataIdle, Reason: format.TabShowsStatement}
		return model, nil
	}
	tab.ViewData = app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
	return model, model.readTabDetail(connection, tab, tab.ActiveView(connection.Session))
}

// openActiveTabSession connects the session of the active tab in the background, so the
// first run of the tab does not wait for the login. A table tab connects with its first read
// instead, and an object tab never runs a statement.
func (model *Model) openActiveTabSession() tea.Cmd {
	if model.screen != ScreenWorking || model.quitting {
		return nil
	}
	connection := model.Active()
	if connection == nil {
		return nil
	}
	tab := connection.Active()
	if tab == nil || (tab.Kind != app.TabQuery && tab.Kind != app.TabNotebook &&
		tab.Kind != app.TabBuilder) {
		return nil
	}
	return startTabSessionOpen(connection, tab)
}

// startTabSessionOpen returns the command that connects the session of the tab in the
// background, and nothing where the tab is connected, opening, or runs on the connection
// session.
func startTabSessionOpen(connection *app.Connection, tab *app.Tab) tea.Cmd {
	held, own := connection.ResolveOwnTabSession(tab)
	if !own || !held.ClaimOpen() {
		return nil
	}
	return openTabSessionAhead(held)
}

// readWhenShown reads what a restored tab describes, the first time it is shown. A
// connect draws every tab and reads only the one on screen.
func (model *Model) readWhenShown(connection *app.Connection) (tea.Model, tea.Cmd) {
	tab := connection.Active()
	if !connection.TakeUnread(tab) {
		return model, nil
	}
	return model.runTabRead(connection, tab)
}

// saveWorkspace writes the tabs of the connection into the history file with the history
// service.
func (model *Model) saveWorkspace(connection *app.Connection) tea.Cmd {
	if connection == nil {
		return nil
	}
	id, service := model.workspace.FindConnectionID(connection), model.historyService
	return model.runOutcome(connection, func() app.Outcome { return service.StoreTabs(id) }, nil)
}
