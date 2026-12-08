// Package palette builds the rows of the command palette: their names, groups, order and the
// state each one is offered in.
package palette

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// Scene is the state the rows of the palette are offered for.
type Scene struct {
	Connection *app.Connection
	Tab        *app.Tab
	// SplitOpen is true while the split view is open, and SplitStacked while its two sides are
	// stacked.
	SplitOpen    bool
	SplitStacked bool
	// True while the object tree and the result are shown.
	SidebarVisible bool
	ResultVisible  bool
}

// aiRows are the palette rows that open an AI feature. They carry an id of their own rather
// than an action, so they are named here as well.
var aiRows = map[string]bool{
	"show-ai-chat":      true,
	"ai-explain-query":  true,
	"ai-optimize-query": true,
	"ai-fix-error":      true,
	"ai-build-notebook": true,
}

// IsAiRow is true for a palette row that opens an AI feature.
func IsAiRow(id string) bool { return aiRows[id] }

// ListAiRows returns the id of every palette row that opens an AI feature, sorted.
func ListAiRows() []string { return slices.Sorted(maps.Keys(aiRows)) }

// The prefix of the id of a palette row that changes the AI provider, and of one that
// changes the key preset.
const (
	AiProviderPrefix = "ai-provider:"
	AiAgentPrefix    = "ai-agent:"
	KeyPresetPrefix  = "key-preset:"
	// ConfigProblemsAction is available when configuration problems exist.
	ConfigProblemsAction = "config-problems"
	// ERDiagramAction opens the ER diagram for the table on show.
	ERDiagramAction = "er-diagram"
	// SettingsAction opens the settings screen.
	SettingsAction = "show-settings"
	// ImportThemeAction reads a VS Code colour theme into the themes directory.
	ImportThemeAction = "import-vscode-theme"
	// ShowLogAction opens the log of the app.
	ShowLogAction = "show-log"
	// EditInEditorAction opens the active SQL buffer in $VISUAL or $EDITOR.
	EditInEditorAction = "edit-in-editor"
)

// entry is one row of the palette. Scope and Action name the action, so the row
// shows the chord bound to it.
type entry struct {
	id string
	// label is the text of a row with no action.
	label  string
	detail string
	scope  cfg.KeyScope
	action keymap.ActionID
	// needs is the capability of a row that runs no action. A row with one takes the
	// capability of that action.
	needs keymap.Capability
	// when returns false where the state leaves this row out. A row the client cannot
	// run now is left out, and not offered and refused.
	when func(Scene) bool
	// group is the heading the row is listed under.
	group string
	// state returns the current value of a row that switches something, such as "on".
	// It replaces the detail.
	state func(Scene) string
}

// The groups of the palette, in the order the palette lists them.
const (
	GroupRecent      = "recent"
	GroupQuery       = "query"
	GroupResult      = "result"
	GroupTransaction = "transaction"
	GroupLayout      = "layout"
	GroupTabs        = "tabs"
	GroupNotebook    = "notebook"
	GroupConnection  = "connection"
	GroupAi          = "AI"
	GroupClient      = "client"
)

var GroupOrder = []string{
	GroupRecent, GroupQuery, GroupResult, GroupTransaction, GroupLayout, GroupTabs,
	GroupNotebook, GroupConnection, GroupAi, GroupClient,
}

// RecentLimit is the most rows the recent group lists.
const RecentLimit = 5

// entries are the rows the palette offers, in order.
var entries = []entry{
	{id: "run-at-cursor", group: GroupQuery, scope: cfg.ScopeGlobal, action: keymap.ActionRunAtCursor, when: holdsStatement},
	{id: "run-batch", group: GroupQuery, detail: "one result per statement",
		scope: cfg.ScopeGlobal, action: keymap.ActionRunBatch, when: holdsStatement},
	{id: "explain", group: GroupQuery, scope: cfg.ScopeGlobal, action: keymap.ActionExplain, when: holdsStatement},
	{id: "explain-analyze", group: GroupQuery,
		scope: cfg.ScopeGlobal, action: keymap.ActionExplainAnalyze, when: holdsStatement},
	{id: "cancel-query", group: GroupQuery, scope: cfg.ScopeGlobal, action: keymap.ActionCancelQuery, when: runsQuery},
	{id: "show-history", group: GroupQuery, scope: cfg.ScopeGlobal, action: keymap.ActionShowHistory},
	{id: "save-query", group: GroupQuery,
		scope: cfg.ScopeGlobal, action: keymap.ActionSaveQuery, when: savesQuery},
	{id: "open-sql-file", group: GroupQuery, detail: "in a new query tab",
		scope: cfg.ScopeGlobal, action: keymap.ActionOpenSQLFile},
	{id: "save-sql-file", group: GroupQuery, scope: cfg.ScopeGlobal,
		action: keymap.ActionSaveSQLFile, when: editsQueryTab, state: describeQueryFile},
	{id: "save-sql-file-as", group: GroupQuery, scope: cfg.ScopeGlobal,
		action: keymap.ActionSaveSQLFileAs, when: editsQueryTab},
	{id: EditInEditorAction, group: GroupQuery, label: "Open in $EDITOR",
		detail: "edit the query in an external editor", when: editsQueryTab},
	{id: "show-saved", group: GroupQuery, scope: cfg.ScopeGlobal, action: keymap.ActionShowSaved},
	{id: "show-activity", group: GroupConnection, detail: "load, locks, and other sessions",
		scope: cfg.ScopeGlobal, action: keymap.ActionShowActivity},
	{id: "undo-write", group: GroupQuery, detail: "run the saved undo statement",
		scope: cfg.ScopeGlobal, action: keymap.ActionUndoWrite, when: undoesWrite},
	{id: "export-csv", group: GroupResult, scope: cfg.ScopeGlobal, action: keymap.ActionExportCSV, when: holdsResult},
	{id: "export-json", group: GroupResult, scope: cfg.ScopeGlobal, action: keymap.ActionExportJSON, when: holdsResult},
	{id: "reopen-tab", group: GroupTabs, scope: cfg.ScopeGlobal, action: keymap.ActionReopenTab, when: holdsClosedTab},
	{id: "undo-change", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionUndoChange, when: undoesChange},
	{id: "redo-change", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionRedoChange, when: redoesChange},
	{id: "review-changes", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionReviewChanges, when: stagesChanges},
	{id: "discard-changes", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionDiscardChanges, when: stagesChanges},
	{id: "begin-transaction", group: GroupTransaction,
		scope: cfg.ScopeGlobal, action: keymap.ActionBeginTransaction, when: opensTransaction},
	{id: "commit-transaction", group: GroupTransaction,
		scope: cfg.ScopeGlobal, action: keymap.ActionCommitTransaction, when: holdsTransaction},
	{id: "rollback-transaction", group: GroupTransaction, scope: cfg.ScopeGlobal, action: keymap.ActionRollbackTransaction,
		when: holdsTransaction},
	{id: "toggle-autocommit", group: GroupTransaction, scope: cfg.ScopeGlobal,
		action: keymap.ActionToggleAutocommit, state: describeAutocommitState},
	{id: "tab-data", group: GroupResult, label: "View: Data", detail: "result rows",
		when: offersResultView(app.ViewData)},
	{id: "tab-fields", group: GroupResult, label: "View: Fields",
		detail: "the columns the server returned",
		when:   offersResultView(app.ViewFields)},
	{id: "tab-statistics", group: GroupResult, label: "View: Statistics",
		detail: "affected rows and execution times",
		when:   offersResultView(app.ViewStatistics)},
	{id: "tab-columns", group: GroupResult, label: "View: Columns", detail: "table columns",
		when: offersResultView(app.ViewColumns)},
	{id: "tab-indexes", group: GroupResult, label: "View: Indexes", detail: "table indexes",
		when: offersResultView(app.ViewIndexes)},
	{id: "tab-constraints", group: GroupResult, label: "View: Constraints", detail: "table constraints",
		when: offersResultView(app.ViewConstraints)},
	{id: "tab-ddl", group: GroupResult, label: "View: DDL", detail: "the statement that defines the table",
		when: offersResultView(app.ViewDDL)},
	{id: "tab-plan", group: GroupResult, label: "View: Plan", detail: "query plan",
		when: offersResultView(app.ViewPlan)},
	{id: ERDiagramAction, group: GroupResult, label: "ER diagram", detail: "related tables",
		needs: keymap.NeedsJoinsTables, when: opensTable},
	{id: "reveal-sql", group: GroupQuery, detail: "a table opens as a query",
		scope: cfg.ScopeGlobal, action: keymap.ActionRevealSQL, when: revealsStatement},
	{id: "toggle-sidebar", group: GroupLayout, scope: cfg.ScopeGlobal, action: keymap.ActionToggleSidebar,
		state: describeSidebarState},
	{id: "toggle-result", group: GroupLayout,
		scope: cfg.ScopeGlobal, action: keymap.ActionToggleResult, state: describeResultState},
	{id: "toggle-editor", group: GroupLayout, scope: cfg.ScopeGlobal,
		action: keymap.ActionToggleEditor, when: togglesEditor, state: describeEditorState},
	{id: "toggle-split-view", group: GroupLayout, scope: cfg.ScopeGlobal,
		action: keymap.ActionToggleSplitView, state: describeSplitState},
	{id: "focus-other-side", group: GroupLayout, scope: cfg.ScopeGlobal,
		action: keymap.ActionFocusOtherSide, when: splitsView},
	{id: "flip-split-view", group: GroupLayout, scope: cfg.ScopeGlobal,
		action: keymap.ActionFlipSplitView, when: splitsView, state: describeSplitArrangement},
	{id: "move-tab-to-other-side", group: GroupLayout, scope: cfg.ScopeGlobal,
		action: keymap.ActionMoveTabToOtherSide, when: splitsView},
	{id: "focus-sidebar", group: GroupLayout, scope: cfg.ScopeGlobal, action: keymap.ActionFocusSidebar},
	{id: "focus-editor", group: GroupLayout, scope: cfg.ScopeGlobal, action: keymap.ActionFocusEditor, when: showsEditor},
	{id: "focus-result", group: GroupLayout, scope: cfg.ScopeGlobal, action: keymap.ActionFocusResult},
	{id: "new-query-tab", group: GroupTabs, scope: cfg.ScopeGlobal, action: keymap.ActionNewQueryTab},
	{id: "new-notebook-tab", group: GroupTabs, detail: "cells that share one connection",
		scope: cfg.ScopeGlobal, action: keymap.ActionNewNotebookTab},
	{id: "new-builder-tab", group: GroupTabs, detail: "pick tables, join them, read the SQL",
		scope: cfg.ScopeGlobal, action: keymap.ActionNewBuilderTab, needs: keymap.NeedsJoinsTables},
	{id: "show-notebooks", group: GroupNotebook, detail: "project and user notebooks",
		scope: cfg.ScopeGlobal, action: keymap.ActionShowNotebooks},
	{id: "write-notebook-report", group: GroupNotebook, detail: "prose, statements and the rows of every cell",
		scope: cfg.ScopeGlobal, action: keymap.ActionWriteNotebookReport,
		when: editsNotebook},
	{id: "write-notebook-html", group: GroupNotebook, detail: "cells, tables and charts in one page",
		scope: cfg.ScopeGlobal, action: keymap.ActionWriteNotebookHTML, when: editsNotebook},
	{id: "write-notebook-json", group: GroupNotebook, detail: "every cell with its source, kind and rows",
		scope: cfg.ScopeGlobal, action: keymap.ActionWriteNotebookJSON, when: editsNotebook},
	{id: "write-cell-csv", group: GroupNotebook, detail: "the rows of the focused cell",
		scope: cfg.ScopeGlobal, action: keymap.ActionWriteCellCSV, when: editsNotebook},
	{id: "notebook-run-policy", group: GroupNotebook, detail: "transaction and error policy",
		scope: cfg.ScopeGlobal, action: keymap.ActionNotebookRunPolicy, when: editsNotebook},
	{id: "run-cell", group: GroupNotebook, scope: cfg.ScopeNotebook, action: keymap.ActionRunCell, when: editsNotebook},
	{id: "run-from-cell", group: GroupNotebook, scope: cfg.ScopeNotebook, action: keymap.ActionRunFromCell, when: editsNotebook},
	{id: "run-marked-cells", group: GroupNotebook, scope: cfg.ScopeNotebook, action: keymap.ActionRunMarkedCells, when: editsNotebook},
	{id: "add-cell-below", group: GroupNotebook, scope: cfg.ScopeNotebook, action: keymap.ActionAddCellBelow, when: editsNotebook},
	{id: "set-cell-kind", group: GroupNotebook, detail: "sql, md, param, or chart",
		scope: cfg.ScopeNotebook, action: keymap.ActionSetCellKind, when: editsNotebook},
	{id: "edit-cell-source", group: GroupNotebook, detail: "a chart cell opens its form",
		scope: cfg.ScopeNotebook, action: keymap.ActionEditCellSource, when: editsNotebook},
	{id: "next-tab", group: GroupTabs, scope: cfg.ScopeGlobal, action: keymap.ActionNextTab, when: showsManyTabs},
	{id: "move-tab-left", group: GroupTabs, scope: cfg.ScopeGlobal, action: keymap.ActionMoveTabLeft, when: showsManyTabs},
	{id: "move-tab-right", group: GroupTabs, scope: cfg.ScopeGlobal, action: keymap.ActionMoveTabRight, when: showsManyTabs},
	{id: "close-tab", group: GroupTabs,
		scope: cfg.ScopeGlobal, action: keymap.ActionCloseTab},
	{id: "name-tab", group: GroupTabs, scope: cfg.ScopeGlobal, action: keymap.ActionNameTab, when: namesTab},
	{id: "refresh-objects", group: GroupConnection,
		scope: cfg.ScopeGlobal, action: keymap.ActionRefreshObjects},
	{id: "copy-csv", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionCopyCSV, when: holdsResult},
	{id: "copy-json", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionCopyJSON, when: holdsResult},
	{id: "copy-markdown", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionCopyMarkdown, when: holdsResult},
	{id: "copy-inserts", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionCopyInserts, when: holdsResult},
	{id: "copy-plan", group: GroupResult, detail: "in the plan view · raw server output",
		scope: cfg.ScopePlan, action: keymap.ActionCopyPlan, when: holdsQueryPlan},
	{id: "open-picker", group: GroupConnection, scope: cfg.ScopeGlobal, action: keymap.ActionOpenPicker},
	{id: "show-connection-info", group: GroupConnection, scope: cfg.ScopeGlobal, action: keymap.ActionShowConnectionInfo},
	{id: "switch-database", group: GroupConnection, scope: cfg.ScopeGlobal,
		action: keymap.ActionSwitchDatabase, when: switchesDatabase, state: describeCurrentDatabase},
	{id: "close-connection", group: GroupConnection, detail: "closes all its tabs",
		scope: cfg.ScopeGlobal, action: keymap.ActionCloseConnection},
	{id: "next-page", group: GroupResult, scope: cfg.ScopeGlobal, action: keymap.ActionNextPage, when: fetchesMoreRows},
	{id: "count-rows", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionCountRows, when: countsRows},
	{id: "pin-result", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionPinResult, when: holdsResult},
	{id: "compare-result", group: GroupResult, scope: cfg.ScopeGrid, action: keymap.ActionCompareResult,
		when: holdsResult},
	{id: "format-sql", group: GroupQuery, detail: "one clause per line",
		scope: cfg.ScopeEditor, action: keymap.ActionFormatSQL, when: editsStatement},
	{id: "toggle-wrap", group: GroupQuery, scope: cfg.ScopeEditor, action: keymap.ActionToggleWrap,
		when: editsStatement},
	{id: "show-themes", group: GroupClient, detail: "preview the selected theme",
		scope: cfg.ScopeGlobal, action: keymap.ActionShowThemes},
	{id: "reload-themes", group: GroupClient, label: "Reload the theme files"},
	{id: ImportThemeAction, group: GroupClient, label: "Import a VS Code theme",
		detail: "colour theme JSON file"},
	{id: ShowLogAction, group: GroupClient, label: "Log", detail: "connections, runs and failed reads"},
	{id: SettingsAction, group: GroupClient, label: "Settings", detail: "written to config.toml"},
	{id: "show-help", group: GroupClient, scope: cfg.ScopeGlobal, action: keymap.ActionShowHelp},
	{id: "show-ai-chat", group: GroupAi, detail: "ask about this database, or for a query",
		scope: cfg.ScopeGlobal, action: keymap.ActionShowAiChat},
	{id: "ai-explain-query", group: GroupAi, label: "Ask AI: explain this query",
		detail: "the query in the editor", when: editsStatement},
	{id: "ai-optimize-query", group: GroupAi, label: "Ask AI: optimize this query",
		detail: "the query in the editor", when: editsStatement},
	{id: "ai-build-notebook", group: GroupAi, label: "Ask AI: build a notebook",
		detail: "prose and one cell per query"},
	{id: "chat-to-notebook", group: GroupAi, detail: "one cell per statement the model wrote",
		scope: cfg.ScopeDialog, action: keymap.ActionChatToNotebook, when: holdsChatText},
	{id: "ai-fix-error", group: GroupAi, detail: "the last failed run in the editor",
		scope: cfg.ScopeGlobal, action: keymap.ActionAiFixError, when: failedLastRun},
}

// offersResultView returns the test that offers a view while the result holds it. The pane
// draws the views of a result, so a client that has run nothing offers none of them.
func offersResultView(view app.ResultView) func(Scene) bool {
	return func(scene Scene) bool {
		if scene.Tab.Results.State().Kind == app.QueryIdle {
			return false
		}
		return slices.Contains(scene.Tab.Views(scene.Connection.Session), view)
	}
}

// holdsQueryPlan is true where the result on show is a plan, which is the one the plan is
// copied from.
func holdsQueryPlan(scene Scene) bool {
	return scene.Tab.ViewData.Kind == app.DataPlan
}

// runsQuery is true while a statement runs, which is the only time one can be cancelled.
func runsQuery(scene Scene) bool {
	_, writing := scene.Connection.FindWrite()
	return writing || scene.Tab.Results.State().Kind == app.QueryRunning
}

// stagesChanges is true where the grid holds a change that is not written yet.
func stagesChanges(scene Scene) bool {
	return core.CountChanges(scene.Tab.Pending) > 0
}

// editsNotebook is true on a notebook tab.
func editsNotebook(scene Scene) bool {
	return scene.Tab.Kind == app.TabNotebook
}

// editsQueryTab is true on a query tab.
func editsQueryTab(scene Scene) bool {
	return scene.Tab.Kind == app.TabQuery
}

// describeQueryFile returns the file name of a query tab bound to a file.
func describeQueryFile(scene Scene) string {
	if scene.Tab.File == "" {
		return ""
	}
	return filepath.Base(scene.Tab.File)
}

// holdsStatement is true where the pane above the result holds something to run.
func holdsStatement(scene Scene) bool {
	tab := scene.Tab
	if tab.Kind == app.TabNotebook {
		return tab.Notebook != nil && len(tab.Notebook.Cells) > 0
	}
	if tab.Kind == app.TabBuilder {
		return tab.BuildsQuery()
	}
	return strings.TrimSpace(tab.Editor.Text) != ""
}

// editsStatement is true where the editor itself holds text, which is what the rows that
// read it need.
func editsStatement(scene Scene) bool {
	return scene.Tab.Kind == app.TabQuery &&
		strings.TrimSpace(scene.Tab.Editor.Text) != ""
}

// holdsResult is true where the statement that ran returned something to read.
func holdsResult(scene Scene) bool {
	active := scene.Tab.Results.Active()
	return active != nil && active.State.Kind == app.QuerySucceeded
}

// countsRows is true where the result is one the server can be asked the row count of.
func countsRows(scene Scene) bool { return scene.Tab.Results.CanCountRows() }

// fetchesMoreRows is true where the result holds rows the client has not read yet.
func fetchesMoreRows(scene Scene) bool {
	return scene.Tab.Results.Active() != nil && scene.Tab.Results.CanFetchMore()
}

// revealsStatement is true where the result came from a statement the editor can hold.
func revealsStatement(scene Scene) bool {
	return scene.Tab.EffectiveSQL(scene.Connection.Session) != ""
}

// holdsClosedTab is true where a tab was closed and can be opened again.
func holdsClosedTab(scene Scene) bool {
	return scene.Connection.HasClosedTab()
}

// undoesWrite is true where the last write left a statement that takes it back.
func undoesWrite(scene Scene) bool {
	held := scene.Connection.Undo
	return held != nil && held.Undo.IsHeld()
}

// undoesChange is true where a staged change can be stepped back, and redoesChange where one
// that was stepped back can be restored.
func undoesChange(scene Scene) bool { return scene.Tab.CanUndoChange() }

func redoesChange(scene Scene) bool { return scene.Tab.CanRedoChange() }

// holdsTransaction is true while a transaction is open on the server, and opensTransaction
// while none is.
func holdsTransaction(scene Scene) bool {
	return scene.Connection.ReadTabTransactionState(scene.Tab) == db.TransactionOpen
}

func opensTransaction(scene Scene) bool { return !holdsTransaction(scene) }

// opensTable is true when the active tab holds a table.
func opensTable(scene Scene) bool {
	return scene.Tab.Kind == app.TabTable && scene.Tab.Table.Name != ""
}

// togglesEditor is true on a tab that can show and hide its editor.
func togglesEditor(scene Scene) bool { return scene.Tab.TogglesEditor() }

// showsEditor is true where the pane above the result is drawn, which is the pane the
// keyboard is given to.
func showsEditor(scene Scene) bool { return scene.Tab.EditorVisible() }

// savesQuery is true where the pane above the result holds something to save under a name.
func savesQuery(scene Scene) bool {
	return scene.Tab.EditorVisible() && holdsStatement(scene)
}

// providerLabels name each provider the way a reader writes it, not the way the config
// file keys it.
var providerLabels = map[cfg.AiProviderID]string{
	cfg.ProviderAnthropic:        "Anthropic",
	cfg.ProviderOpenai:           "OpenAI",
	cfg.ProviderOpenaiCompatible: "Local or OpenAI compatible",
}

// DescribeProvider returns the name of a provider the way a reader writes it.
func DescribeProvider(id cfg.AiProviderID) string {
	return providerLabels[id]
}

// readEntryDetail returns the detail of a row: the current state of a row that switches
// something, or its own detail.
func readEntryDetail(entry entry, scene Scene) string {
	if entry.state != nil {
		return entry.state(scene)
	}
	return entry.detail
}

// describeSidebarState, describeResultState and describeAutocommitState return the state
// a palette row switches.
func describeSidebarState(scene Scene) string {
	return describeShown(scene.SidebarVisible)
}

func describeResultState(scene Scene) string {
	return describeShown(scene.ResultVisible)
}

func describeEditorState(scene Scene) string {
	return describeShown(scene.Tab.EditorVisible())
}

func describeSplitState(scene Scene) string {
	if splitsView(scene) {
		return "on"
	}
	return "off"
}

func describeSplitArrangement(scene Scene) string {
	if scene.SplitStacked {
		return "stacked"
	}
	return "side by side"
}

func describeAutocommitState(scene Scene) string {
	if scene.Connection.Autocommit {
		return "on"
	}
	return "off"
}

// switchesDatabase is true where the connection can switch to another database.
func switchesDatabase(scene Scene) bool { return scene.Connection.ListsDatabases() }

// describeCurrentDatabase returns the database the connection is on.
func describeCurrentDatabase(scene Scene) string {
	return format.DescribeDatabase(scene.Connection.Profile().Database)
}

func describeShown(shown bool) string {
	if shown {
		return "shown"
	}
	return "hidden"
}

// readEntryLabel returns the text of a row: its own, or the label of its action in sentence
// case.
func readEntryLabel(entry entry) string {
	if entry.action == "" {
		return entry.label
	}
	action, _ := keymap.FindAction(entry.scope, entry.action)
	first, size := utf8.DecodeRuneInString(action.Label)
	return string(unicode.ToUpper(first)) + action.Label[size:]
}

// findEntryCapability returns the capability a row needs: its own, or the one of its action.
func findEntryCapability(entry entry) keymap.Capability {
	if entry.needs != "" {
		return entry.needs
	}
	if entry.action == "" {
		return ""
	}
	return keymap.FindActionCapability(entry.scope, entry.action)
}

// Inputs is the state the rows of the palette are built from.
type Inputs struct {
	Scene
	Registry *keymap.Registry
	Ai       cfg.AiConfig
	// Problems is the count of config and theme file problems.
	Problems int
	// Recent is the ids of the rows run last, newest first.
	Recent []string
}

// BuildActions returns every row the command palette offers. A row the engine cannot do is
// left out, and not shown and refused.
func BuildActions(inputs Inputs) []app.PaletteAction {
	scene := inputs.Scene
	capabilities := scene.Connection.Session.Capabilities()
	actions := []app.PaletteAction{}

	for _, entry := range entries {
		if !keymap.AnswersFor(capabilities, findEntryCapability(entry)) {
			continue
		}
		if entry.when != nil && !entry.when(scene) {
			continue
		}
		if !inputs.Ai.Enabled && (aiRows[entry.id] || keymap.IsAiAction(entry.action)) {
			continue
		}
		chord := ""
		if entry.action != "" {
			chord = inputs.Registry.FormatModifiedActionChordName(entry.scope, entry.action)
		}
		actions = append(actions, app.PaletteAction{
			ID: entry.id, Label: readEntryLabel(entry),
			Detail: readEntryDetail(entry, scene), Chord: chord, Group: entry.group,
		})
	}

	// One row per AI provider, with the model the config file set for it, and one row per
	// agent of the config file.
	if inputs.Ai.Enabled {
		for _, id := range cfg.AiProviderIDs {
			detail := inputs.Ai.Providers[id].Model
			if detail == "" {
				detail = "not configured"
			}
			actions = append(actions, app.PaletteAction{
				ID:     AiProviderPrefix + string(id),
				Label:  "AI provider: " + DescribeProvider(id),
				Detail: detail, Group: GroupAi,
			})
		}
		for _, name := range inputs.Ai.ListAgentNames() {
			actions = append(actions, app.PaletteAction{
				ID: AiAgentPrefix + name, Label: "AI agent: " + name,
				Detail: inputs.Ai.Agents[name].DescribeCommand(), Group: GroupAi,
			})
		}
	}
	// One row per key preset, so a new preset is offered without a second list. Nothing
	// is chosen while there is one preset.
	if presets := keymap.ListPresets(); len(presets) > 1 {
		for _, preset := range presets {
			actions = append(actions, app.PaletteAction{
				ID: KeyPresetPrefix + string(preset.ID), Label: "Keys: " + preset.Title,
				Detail: preset.Describe, Group: GroupClient,
			})
		}
	}
	if inputs.Problems > 0 {
		actions = append(actions, app.PaletteAction{
			ID: ConfigProblemsAction, Label: "Config problems",
			Detail: format.FormatCount(int64(inputs.Problems)) +
				" · config and theme file problems",
			Group: GroupClient,
		})
	}
	return orderActions(actions, inputs.Recent)
}

// orderActions lists the rows group by group, with the rows run last at the top.
func orderActions(actions []app.PaletteAction, recentIDs []string) []app.PaletteAction {
	slices.SortStableFunc(actions, func(left, right app.PaletteAction) int {
		return slices.Index(GroupOrder, left.Group) - slices.Index(GroupOrder, right.Group)
	})
	recent := []app.PaletteAction{}
	for _, id := range recentIDs {
		at := slices.IndexFunc(actions, func(action app.PaletteAction) bool {
			return action.ID == id
		})
		if at < 0 {
			continue
		}
		row := actions[at]
		row.Group = GroupRecent
		recent = append(recent, row)
		actions = slices.Delete(actions, at, at+1)
	}
	return append(recent, actions...)
}

// Views name the view each `tab-` row of the palette moves to.
var Views = []app.ResultView{
	app.ViewTree,
	app.ViewData, app.ViewFields, app.ViewStatistics, app.ViewColumns,
	app.ViewIndexes, app.ViewConstraints, app.ViewDDL, app.ViewPlan,
}

func splitsView(scene Scene) bool { return scene.SplitOpen }

func showsManyTabs(scene Scene) bool {
	return scene.Connection != nil && len(scene.Connection.Tabs) > 1
}

func namesTab(scene Scene) bool {
	return scene.Tab != nil &&
		(scene.Tab.Kind == app.TabQuery || scene.Tab.Kind == app.TabNotebook)
}

// holdsChatText is true where the chat has a reply to copy and asks nothing to run.
func holdsChatText(scene Scene) bool {
	chat := scene.Connection.Chat
	if chat == nil || chat.Pending != nil {
		return false
	}
	_, held := chat.FindLastReply()
	return held
}

func failedLastRun(scene Scene) bool {
	return scene.Tab.ReadLastRunError() != ""
}
