package tui

import (
	"slices"

	"github.com/masumedb/masume/internal/app"
)

// tabView is the view state of one tab that every cell of a notebook shares.
type tabView struct {
	focus app.Pane
	// The cell in its row the caret keeps while Up and Down move it through wrapped rows. It
	// holds while the caret stands at wrapGoalCaret.
	wrapGoal      int
	wrapGoalCaret int
	// The primary key values of the row the grid cursor moves to after the next read.
	cursorRowKey map[string]any
	// True from an edit of the buffer until the typing stops.
	typing bool
	// completionPlaced is true once the completion popup is drawn. completionAbove is true
	// while the popup is drawn above the caret.
	completionPlaced bool
	completionAbove  bool
	// runShown is true once the start of the run of the tab moved the keyboard.
	runShown bool
	// runsAwaited counts the commands of the runs of the tab, and the answers to their
	// questions, that have not returned.
	runsAwaited int
	// How far the cell list of a notebook or the pane of a builder has scrolled, down its
	// rows and along them. listRolled is true after the wheel moved it away from the cursor.
	listOffset       int
	listColumnOffset int
	listRolled       bool
	// The cursor the list followed last. A move of the cursor makes the list follow it again.
	listCursor      listCursor
	notebookOutline bool
}

// listCursor is the cursor of the cell list of a notebook or of the pane of a builder.
type listCursor struct {
	section             app.BuilderSection
	cell, table, column int
	row                 int
}

// followListCursor makes the cell list or the builder pane of a tab follow its cursor again
// after the cursor moved, and returns the view state of the tab.
func (model *Model) followListCursor(tab *app.Tab) *tabView {
	held := model.readTabView(tab)
	cursor := listCursor{}
	if tab.Notebook != nil {
		cursor.cell = tab.Notebook.Focused
	}
	if tab.Builder != nil {
		cursor.section, cursor.table = tab.Builder.Section, tab.Builder.Table
		cursor.column, cursor.row = tab.Builder.Column, tab.Builder.Row
	}
	if cursor != held.listCursor {
		held.listCursor, held.listRolled = cursor, false
	}
	return held
}

// rollList moves the cell list or the builder pane of a tab the way the wheel turned, down
// its rows or along them.
func (model *Model) rollList(tab *app.Tab, rows, columns int) {
	held := model.followListCursor(tab)
	held.listOffset = max(held.listOffset+rows, 0)
	held.listColumnOffset = max(held.listColumnOffset+columns, 0)
	held.listRolled = true
}

// paneView is the cursors and the scroll positions of the panes of one tab, or of one cell
// of a notebook.
type paneView struct {
	gridRow          int
	gridColumn       int
	gridRowOffset    int
	gridColumnOffset int
	gridSelecting    bool
	gridAnchorRow    int
	gridAnchorColumn int
	// True after scrolling independently of the grid cursor.
	gridRolled bool
	// True after scrolling the columns independently of the grid cursor.
	gridColumnRolled bool
	// The column key for retaining the cursor across compatible results.
	gridColumnKey string
	// User-defined column widths. Missing entries use automatic widths.
	columnWidths map[int]int
	// The scroll position of the plan tree and of the detail views.
	detailOffset int
	// The first cell drawn of each line of the DDL view.
	detailColumnOffset int
	// The cursor of the document tree and its scroll position.
	treeRow       int
	treeRowOffset int
	// True after scrolling independently of the tree cursor.
	treeRolled bool
	// How far the editor has scrolled, down its lines and along them.
	editorRowOffset    int
	editorColumnOffset int
	// True after scrolling independently of the editor caret.
	editorRolled bool
}

func (pane *paneView) readGridSelectionRange() (r0, r1, c0, c1 int, ok bool) {
	if !pane.gridSelecting {
		return 0, 0, 0, 0, false
	}
	r0, r1 = min(pane.gridAnchorRow, pane.gridRow), max(pane.gridAnchorRow, pane.gridRow)
	c0, c1 = min(pane.gridAnchorColumn, pane.gridColumn), max(pane.gridAnchorColumn, pane.gridColumn)
	return r0, r1, c0, c1, true
}

func (pane *paneView) clearGridSelection() {
	pane.gridSelecting = false
}

// connectionView is the view state of one connection.
type connectionView struct {
	// The first visible tab index.
	tabOffset int
	// True while the object tree is drawn. `Alt+S` gives its columns to the grid.
	sidebarVisible bool
	// The columns the object tree asks for, which a drag of its border sets. Zero asks for
	// the width the client opens with.
	sidebarWidth int
	// False while the result is hidden and the editor has the whole pane.
	resultVisible bool
	// The cursor of the object tree and its scroll position.
	treeCursor int
	treeOffset int
	// True after scrolling independently of the tree cursor.
	treeRolled bool
	// True while the filter field of the tree has the focus.
	treeFiltering bool
	// measuring is true while the card of a measured write is open.
	measuring bool
	// The first column row the import form draws while the rows do not fit.
	importColumnOffset int
	// The scroll state of the conversation of the chat.
	chat chatView
}

// chatView is the scroll state of a conversation: the turn a jump landed on, the first row
// drawn, and whether the newest row stays in view.
type chatView struct {
	turnAt  int
	hasTurn bool
	offset  int
	follow  bool
}

// paneKey is one tab, or one cell of a notebook tab.
type paneKey struct {
	tab  *app.Tab
	cell *app.NotebookCell
}

// readTabView returns the view state of the tab. A tab opens with the focus on the tree, and
// a builder tab on its diagram.
func (model *Model) readTabView(tab *app.Tab) *tabView {
	if held, found := model.tabViews[tab]; found {
		return held
	}
	if model.tabViews == nil {
		model.tabViews = map[*app.Tab]*tabView{}
	}
	created := &tabView{focus: app.PaneSidebar}
	if tab.Kind == app.TabBuilder {
		created.focus = app.PaneEditor
	}
	model.tabViews[tab] = created
	return created
}

// readPaneView returns the cursors and the scroll positions of the tab, or of the cell a
// notebook tab stands on.
func (model *Model) readPaneView(tab *app.Tab) *paneView {
	key := paneKey{tab: tab}
	if tab.Notebook != nil && len(tab.Notebook.Cells) > 0 {
		at := min(max(tab.Notebook.Focused, 0), len(tab.Notebook.Cells)-1)
		key.cell = tab.Notebook.Cells[at]
	}
	if held, found := model.paneViews[key]; found {
		return held
	}
	if model.paneViews == nil {
		model.paneViews = map[paneKey]*paneView{}
	}
	created := &paneView{columnWidths: map[int]int{}}
	model.paneViews[key] = created
	return created
}

// readConnectionView returns the view state of the connection. A connection opens with the
// tree and the result shown.
func (model *Model) readConnectionView(connection *app.Connection) *connectionView {
	if held, found := model.connectionViews[connection]; found {
		return held
	}
	if model.connectionViews == nil {
		model.connectionViews = map[*app.Connection]*connectionView{}
	}
	created := &connectionView{sidebarVisible: true, resultVisible: true, chat: chatView{follow: true}}
	model.connectionViews[connection] = created
	return created
}

// forgetClosedViews drops the view state and the ER diagram of the connections that closed,
// and the view state of the tabs that no connection holds or can open again.
func (model *Model) forgetClosedViews() {
	connections := model.workspace.ListConnections()
	for connection := range model.connectionViews {
		if !slices.Contains(connections, connection) {
			delete(model.connectionViews, connection)
		}
	}
	for connectionID := range model.diagramCards {
		if _, _, open := model.workspace.FindConnection(connectionID); !open {
			delete(model.diagramCards, connectionID)
		}
	}
	for connectionID := range model.filePickers {
		if _, _, open := model.workspace.FindConnection(connectionID); !open {
			delete(model.filePickers, connectionID)
		}
	}
	held := func(tab *app.Tab) bool {
		return slices.ContainsFunc(connections, func(connection *app.Connection) bool {
			return slices.Contains(connection.Tabs, tab) || connection.CanReopen(tab)
		})
	}
	for tab := range model.tabViews {
		if !held(tab) {
			delete(model.tabViews, tab)
		}
	}
	for key := range model.paneViews {
		if !held(key.tab) || (key.cell != nil &&
			(key.tab.Notebook == nil || !slices.Contains(key.tab.Notebook.Cells, key.cell))) {
			delete(model.paneViews, key)
		}
	}
}
