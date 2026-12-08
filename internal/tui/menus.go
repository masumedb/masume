package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// menuEntry is an action with a label, detail, and availability flag.
type menuEntry struct {
	action keymap.ActionID
	label  string
	detail string
	icon   cfg.IconKind
	offer  bool
}

// buildActionMenu returns available actions with their key bindings.
func (model *Model) buildActionMenu(
	capabilities core.Capabilities, scope cfg.KeyScope, offered []menuEntry,
) []app.MenuAction {
	actions := make([]app.MenuAction, 0, len(offered))
	for _, entry := range offered {
		if !entry.offer || !keymap.AnswersFor(capabilities, keymap.FindActionCapability(scope, entry.action)) {
			continue
		}
		// A row of a menu spells the chord, as a row of the help and of the palette does.
		chord := model.registry.FormatFirstActionChordName(scope, entry.action)
		if chord == "" {
			chord = model.registry.FormatFirstActionChordName(cfg.ScopeGlobal, entry.action)
		}
		actions = append(actions, app.MenuAction{
			ID: string(entry.action), Label: entry.label, Detail: entry.detail,
			Icon: entry.icon, Chord: chord,
		})
	}
	return actions
}

// openActionMenu draws a menu of actions over the workspace, and does nothing where the menu
// would be empty.
func (model *Model) openActionMenu(
	connection *app.Connection, title string, scope cfg.KeyScope, actions []app.MenuAction,
) (tea.Model, tea.Cmd) {
	if len(actions) == 0 {
		return model, nil
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayActionMenu, Title: title, Scope: scope,
		Draft: app.NewEditorBuffer("", 0), Actions: actions,
	})
	return model, nil
}

// openTabMenu opens the tab context menu.
func (model *Model) openTabMenu(connection *app.Connection) (tea.Model, tea.Cmd) {
	tab := connection.Active()
	return model.openActionMenu(connection, " "+tab.Label()+" ", cfg.ScopeGlobal,
		model.buildActionMenu(connection.Session.Capabilities(), cfg.ScopeGlobal, []menuEntry{
			{keymap.ActionNewQueryTab, "New query tab", "beside this tab", cfg.IconQuery, true},
			{
				keymap.ActionNameTab, "Rename tab…", "",
				cfg.IconNote, tab.Kind == app.TabQuery,
			},
			{
				keymap.ActionSaveQuery, "Save this query…", "",
				cfg.IconFavourites, tab.Kind == app.TabQuery,
			},
			model.buildSplitMenuEntry(),
			{
				keymap.ActionToggleEditor, describeEditorToggle(tab.EditorVisible()), "",
				cfg.IconQuery, tab.TogglesEditor(),
			},
			{
				keymap.ActionMoveTabToOtherSide, "Move to the other side", "",
				cfg.IconColumn, model.split.open,
			},
			{
				keymap.ActionReopenTab, "Reopen the last closed tab", "",
				cfg.IconRecent, connection.HasClosedTab(),
			},
			{
				keymap.ActionCloseTab, "Close tab", "", cfg.IconNote,
				len(connection.Tabs) > 1,
			},
		}))
}

// describeEditorToggle returns the label of the menu row that hides or shows the editor.
func describeEditorToggle(visible bool) string {
	if visible {
		return "Hide the editor"
	}
	return "Show the editor"
}

// openConnectionMenu opens the connection context menu.
func (model *Model) openConnectionMenu(connection *app.Connection) (tea.Model, tea.Cmd) {
	return model.openActionMenu(connection, " "+connection.Profile().Name+" ",
		cfg.ScopeGlobal,
		model.buildActionMenu(connection.Session.Capabilities(), cfg.ScopeGlobal, []menuEntry{
			{keymap.ActionNewQueryTab, "New query tab", "on this connection", cfg.IconQuery, true},
			{keymap.ActionRefreshObjects, "Refresh the explorer", "read the catalog again", cfg.IconRecent, true},
			{keymap.ActionShowActivity, "Server activity", "load, locks, and other sessions", cfg.IconRole, true},
			{
				keymap.ActionSwitchDatabase, "Switch database…",
				format.DescribeDatabase(connection.Profile().Database), cfg.IconSchema,
				connection.ListsDatabases(),
			},
			{
				keymap.ActionToggleAutocommit, "Autocommit", "commit each statement on its own",
				cfg.IconTrigger, true,
			},
			{keymap.ActionOpenPicker, "Connections…", "open another connection", cfg.IconFolder, true},
			{keymap.ActionCloseConnection, "Close connection", "", cfg.IconNote, true},
		}))
}

// openEditorMenu opens the editor context menu.
func (model *Model) openEditorMenu(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	written := tab.Editor.Text != ""
	return model.openActionMenu(connection, " statement ", cfg.ScopeEditor,
		model.buildActionMenu(connection.Session.Capabilities(), cfg.ScopeEditor, []menuEntry{
			{keymap.ActionRunAtCursor, "Run", "the selection, or the statement at the caret", cfg.IconQuery, written},
			{keymap.ActionRunBatch, "Run every statement", "one result per statement", cfg.IconQuery, written},
			{keymap.ActionExplain, "Explain", "estimated query plan", cfg.IconPlan, written},
			{keymap.ActionFormatSQL, "Format", "one clause per line", cfg.IconNote, written},
			{keymap.ActionCommentLines, "Comment lines", "comment or uncomment selected lines", cfg.IconNote, written},
			{keymap.ActionSelectAll, "Select all", "", cfg.IconColumn, written},
			{keymap.ActionPasteText, "Paste", "the text on the system clipboard", cfg.IconQuery, true},
			{keymap.ActionFindInStatement, "Find…", "", cfg.IconRecent, written},
			{keymap.ActionSaveQuery, "Save this query…", "", cfg.IconFavourites, written},
		}))
}

// openColumnMenu opens the column context menu.
func (model *Model) openColumnMenu(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	name := " the column "
	if paneState.gridColumn < len(shape.Columns) {
		name = " " + shape.Columns[paneState.gridColumn].Name + " "
	}
	sorts := connection.Session.Capabilities().SortsRead
	return model.openActionMenu(connection, name, cfg.ScopeGrid,
		model.buildActionMenu(connection.Session.Capabilities(), cfg.ScopeGrid, []menuEntry{
			{keymap.ActionSortColumn, "Sort by column", "", cfg.IconIndex, sorts},
			{keymap.ActionAddSortColumn, "Add column to sort", "", cfg.IconIndex, sorts},
			{keymap.ActionFilterByValues, "Filter by values…", "choose values to keep", cfg.IconColumn, len(shape.Text) > 0},
			{keymap.ActionFreezeColumns, "Freeze column", "freeze or unfreeze this column", cfg.IconPrimaryKey, true},
			{keymap.ActionHideColumn, "Hide column", "", cfg.IconColumn, len(shape.Columns) > 1},
			{keymap.ActionChooseColumns, "Choose columns…", "show or hide columns", cfg.IconColumn, true},
			{keymap.ActionGoToColumn, "Go to column…", "by name", cfg.IconRecent, true},
			{keymap.ActionSearchColumns, "Search rows", "search loaded rows", cfg.IconRecent, true},
			{keymap.ActionToggleMasking, "Show or hide masked values", "", cfg.IconNote, true},
		}))
}
