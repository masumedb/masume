package tui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/tabs"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/language"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/query/syntax"
)

// readWorkspaceKey returns what one press does in the workspace. An overlay owns the keyboard
// while it is open, and a prompt owns it while it holds the caret.
func (model *Model) readWorkspaceKey(key tea.Key) (next tea.Model, command tea.Cmd) {
	connection := model.Active()
	if connection == nil {
		model.screen = ScreenPickingProfile
		return model, nil
	}
	// Every press that changes the tabs writes them into the history file, so a
	// connect opens what was left. The write joins whatever the press itself asked for.
	before := connection.DescribeTabs()
	defer func() {
		if connection.DescribeTabs() != before {
			command = tea.Batch(command, model.saveWorkspace(connection))
		}
	}()

	if connection.Overlay.IsOpen() {
		next, command := model.readOverlayKey(connection, key)
		// The list of the where field closes with the field.
		if connection.Overlay.Prompt != app.PromptWhere {
			model.closeCompletion(connection.Active())
		}
		return next, command
	}
	connection.DropInfoNotice()
	if model.readConnectionView(connection).treeFiltering {
		return model.readTreeFilterKey(connection, key)
	}

	tab := connection.Active()
	tabState := model.readTabView(tab)
	// The caret leaves a cell of a notebook on its own key, which is read off the bindings
	// so a sequence half read stays half read.
	if tab.Kind == app.TabNotebook && tab.EditsText() &&
		!tab.Completion.IsListing() &&
		model.keymap.BindsKey(key, cfg.ScopeEditor, keymap.ActionLeaveCell) {
		model.leaveCellSource(tab)
		return model, nil
	}

	// Escape belongs to no action. It closes the list over the statement first, and with
	// nothing open it lets a selection go.
	if key.Code == tea.KeyEscape {
		model.keymap.Reset()
		if tab.Completion.IsListing() {
			model.dismissCompletion(tab)
			return model, nil
		}
		if tab.Kind == app.TabNotebook && tab.EditsText() {
			model.leaveCellSource(tab)
			return model, nil
		}
		tab.Editor.ClearSelection()
		model.readPaneView(tab).clearGridSelection()
		model.pointer.selection = screenSelection{}
		return model, nil
	}

	if tabState.focus == app.PaneEditor && tab.ListsCells() &&
		key.Code == 'o' && key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		tabState.notebookOutline = !tabState.notebookOutline
		return model, nil
	}
	if tabState.focus == app.PaneResult && tab.ActiveView(connection.Session) == app.ViewData {
		if key.Mod.Contains(uv.ModShift) && !key.Mod.Contains(uv.ModAlt) && !key.Mod.Contains(uv.ModCtrl) &&
			(key.Code == tea.KeyUp || key.Code == tea.KeyDown || key.Code == tea.KeyLeft || key.Code == tea.KeyRight) {
			return model.extendGridSelection(connection, tab, key.Code)
		}
	}

	// The editor returns a key without a modifier while it holds the caret, so a letter
	// types rather than running an action.
	typesInEditor := tabState.focus == app.PaneEditor && tab.EditsText()

	// The editor is a scope of its own, so its keys are bound, checked for conflicts and
	// written into the help like the keys of every other pane. The workspace is read first,
	// so a chord the user gives the workspace still wins.
	scopes := []cfg.KeyScope{cfg.ScopeGlobal}
	switch {
	case typesInEditor:
		scopes = append(scopes, cfg.ScopeEditor)
	case tabState.focus == app.PaneEditor && tab.ListsCells():
		scopes = append(scopes, cfg.ScopeNotebook)
	case tabState.focus == app.PaneEditor && tab.BuildsQuery():
		scopes = append(scopes, cfg.ScopeBuilder)
	default:
		switch tabState.focus {
		case app.PaneSidebar:
			scopes = append(scopes, cfg.ScopeTree)
		case app.PaneResult:
			switch tab.ActiveView(connection.Session) {
			case app.ViewData:
				scopes = append(scopes, cfg.ScopeGrid)
			case app.ViewPlan:
				scopes = append(scopes, cfg.ScopeList, cfg.ScopePlan)
			case app.ViewTree:
				scopes = append(scopes, cfg.ScopeDocument, cfg.ScopeList)
			case app.ViewDDL, app.ViewDiff, app.ViewCompare:
				scopes = append(scopes, cfg.ScopeList, cfg.ScopeDefinition)
			default:
				scopes = append(scopes, cfg.ScopeList)
			}
		}
	}

	// A key with no modifier that types a character belongs to the editor while the
	// caret is in it, so a full stop writes a full stop and does not step a statement.
	if typesInEditor && typesCharacter(key) && !model.keymap.Pending() {
		return model.readEditorKey(connection, tab, key)
	}
	// The completion list owns the keys that work it, so Tab takes a candidate rather
	// than stepping to the next pane.
	if typesInEditor && ownsCompletionKey(tab, key) {
		return model.readEditorKey(connection, tab, key)
	}

	match, matched := model.keymap.MatchExcept(key, []keymap.ActionID{keymap.ActionChooseRow}, scopes...)
	if matched {
		switch match.Scope {
		case cfg.ScopeBuilder:
			return model.runBuilderAction(connection, tab, match)
		case cfg.ScopeDocument:
			return model.runDocumentTreeAction(connection, tab, match)
		case cfg.ScopeList:
			model.scrollDetailView(tab, match)
			return model, nil
		}
		next, command := model.runAction(connection, tab, match)
		// A restored tab reads what it describes the first time it is shown.
		if _, read := model.readWhenShown(connection); read != nil {
			return next, tea.Batch(command, read)
		}
		return next, command
	}
	if match.Waiting {
		return model, nil
	}

	// A key the registry does not bind reaches the pane that holds the caret.
	if typesInEditor {
		return model.readEditorKey(connection, tab, key)
	}
	return model, nil
}

// ownsCompletionKey is true for a key the completion list returns while it stands over
// the statement. A key carrying Shift grows the selection of the statement and one carrying
// Control or Alt runs an action, so the list leaves those to the editor.
func ownsCompletionKey(tab *app.Tab, key tea.Key) bool {
	if tab == nil || !tab.Completion.IsListing() || holdsModifier(key) {
		return false
	}
	switch key.Code {
	case tea.KeyEscape, tea.KeyTab, tea.KeyUp, tea.KeyDown,
		tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd:
		return true
	}
	return false
}

// typesCharacter is true for a press that writes one character: no modifier but Shift,
// and a key that is a character rather than a named one.
func typesCharacter(key tea.Key) bool {
	if key.Mod.Contains(uv.ModCtrl) || key.Mod.Contains(uv.ModAlt) ||
		key.Mod.Contains(uv.ModMeta) || key.Mod.Contains(uv.ModSuper) ||
		key.Mod.Contains(uv.ModHyper) {
		return false
	}
	return key.Text != "" && len([]rune(key.Text)) == 1
}

// holdsModifier is true for a press that carries a modifier which changes what the key means.
// A terminal reports the locks it has on as modifiers too, and Caps Lock or Num Lock changes
// nothing about an arrow, so a key is not read as modified for those.
func holdsModifier(key tea.Key) bool {
	return key.Mod.Contains(uv.ModShift) || key.Mod.Contains(uv.ModCtrl) ||
		key.Mod.Contains(uv.ModAlt) || key.Mod.Contains(uv.ModMeta) ||
		key.Mod.Contains(uv.ModSuper) || key.Mod.Contains(uv.ModHyper)
}

// runAction returns what one action does. The action was already matched in a scope, so this
// only carries it out.
func (model *Model) runAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	// The keys this server cannot do stay unbound, instead of reporting a refusal.
	if !keymap.AnswersFor(
		connection.Session.Capabilities(),
		keymap.FindActionCapability(match.Scope, match.Action),
	) {
		return model, nil
	}

	switch match.Scope {
	case cfg.ScopeTree:
		return model.runTreeAction(connection, match)
	case cfg.ScopeGrid:
		return model.runGridAction(connection, tab, match)
	case cfg.ScopePlan:
		return model.runPlanAction(connection, tab, match)
	case cfg.ScopeDefinition:
		return model.runDefinitionAction(connection, tab, match)
	case cfg.ScopeDocument:
		return model.runDocumentTreeAction(connection, tab, match)
	case cfg.ScopeEditor:
		return model.runEditorAction(connection, tab, match)
	case cfg.ScopeNotebook:
		return model.runNotebookAction(connection, tab, match)
	}
	return model.runGlobalAction(connection, tab, match)
}

// runGlobalAction returns the actions the workspace handles wherever the focus is.
func (model *Model) runGlobalAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	// A hidden result is shown again before something writes into it.
	if keymap.AnswersInResult(match.Scope, match.Action) {
		model.readConnectionView(connection).resultVisible = true
	}

	for _, run := range []func(*app.Connection, *app.Tab, keymap.Match) (tea.Model, tea.Cmd, bool){
		model.runCardOpenAction, model.runPaneAction, model.runSplitViewAction,
		model.runTabAction, model.runConnectionAction, model.runStatementAction,
		model.runResultAction, model.runTransactionAction,
	} {
		if next, command, taken := run(connection, tab, match); taken {
			return next, command
		}
	}
	return model, nil
}

// markTaken adds true to the answer of an action that was taken.
func markTaken(next tea.Model, command tea.Cmd) (tea.Model, tea.Cmd, bool) {
	return next, command, true
}

// runCardOpenAction opens a card or a panel over the workspace. It reports whether the
// action was one.
func (model *Model) runCardOpenAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionShowHelp:
		row := model.findHelpSectionRow(
			help.ResolveSection(tab, model.readTabView(tab).focus, tab.ActiveView(connection.Session)))
		connection.Open(app.Overlay{
			Kind: app.OverlayHelp, Draft: app.NewEditorBuffer("", 0),
			List: app.ListState{Cursor: row, Offset: row},
		})
	case keymap.ActionShowPalette:
		connection.Open(app.Overlay{
			Kind: app.OverlayPalette, Palette: model.buildPaletteActions(connection),
			Draft: app.NewEditorBuffer("", 0),
		})
	case keymap.ActionShowHistory:
		return model, model.showHistory(connection), true
	case keymap.ActionShowSaved:
		return model, model.showSaved(connection), true
	case keymap.ActionSaveQuery:
		if !tab.EditorVisible() {
			return model, nil, true
		}
		if tab.Kind == app.TabNotebook {
			return markTaken(model.saveNotebook(connection, tab))
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptSaveName, Title: "save as",
			Draft: app.NewEditorBuffer("", 0),
		})
	case keymap.ActionShowActivity:
		return model, model.readActivity(connection, readAsked), true
	case keymap.ActionShowConnectionInfo:
		connection.Open(app.Overlay{Kind: app.OverlayConnectionInfo})
	case keymap.ActionSwitchDatabase:
		return markTaken(model.askDatabase(connection))
	case keymap.ActionShowThemes:
		connection.Open(app.Overlay{
			// The theme the picker opened on, so a walk that is cancelled goes back
			// to it and the row it is on carries the mark.
			Kind: app.OverlayThemePicker, List: app.ListState{Cursor: model.findThemeCursor()},
			Body: model.styles.Theme.Name, Draft: app.NewEditorBuffer("", 0),
		})
	case keymap.ActionShowAiChat, keymap.ActionSendToAi, keymap.ActionAiFixError:
		return markTaken(model.runAiAction(connection, tab, match))
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runPaneAction moves the focus between the panes, or shows or hides one. It reports whether
// the action was one.
func (model *Model) runPaneAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	connectionState := model.readConnectionView(connection)
	tabState := model.readTabView(tab)
	switch match.Action {
	case keymap.ActionFocusNextPane:
		model.stepPane(connection, tab, 1)
	case keymap.ActionFocusPreviousPane:
		model.stepPane(connection, tab, -1)
	case keymap.ActionFocusSidebar:
		return markTaken(model.focusPane(connection, tab, app.PaneSidebar))
	case keymap.ActionFocusEditor:
		return markTaken(model.focusPane(connection, tab, app.PaneEditor))
	case keymap.ActionFocusResult:
		return markTaken(model.focusPane(connection, tab, app.PaneResult))

	case keymap.ActionToggleSidebar:
		connectionState.sidebarVisible = !connectionState.sidebarVisible
		if !connectionState.sidebarVisible && tabState.focus == app.PaneSidebar {
			// Focus leaves the tree with it.
			tabState.focus = app.PaneEditor
			if !tab.EditorVisible() {
				tabState.focus = app.PaneResult
			}
		}
	case keymap.ActionToggleResult:
		if !tab.EditorVisible() {
			return model, nil, true
		}
		connectionState.resultVisible = !connectionState.resultVisible
		if !connectionState.resultVisible && tabState.focus == app.PaneResult {
			// Focus leaves the result with it. A table tab has no editor to take it, and
			// a hidden sidebar cannot take it either.
			switch {
			case tab.EditorVisible():
				tabState.focus = app.PaneEditor
			case connectionState.sidebarVisible:
				tabState.focus = app.PaneSidebar
			default:
				// Nothing is left to focus, so the result stays on screen.
				connectionState.resultVisible = true
			}
		}
	case keymap.ActionToggleEditor:
		return model, model.toggleEditor(connection, tab), true
	default:
		return model, nil, false
	}
	return model, nil, true
}

// toggleEditor shows or hides the editor of a tab with the tabs service. A shown editor takes
// the focus from the result. A hidden editor gives the focus to the result, and the result is
// shown.
func (model *Model) toggleEditor(connection *app.Connection, tab *app.Tab) tea.Cmd {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.tabService
	return runService(func() tabs.EditorView { return service.ToggleEditor(id, tabID) },
		func(toggled tabs.EditorView) tea.Cmd {
			if !toggled.Done {
				connection.Show(toggled.Notice)
				return nil
			}
			tabState := model.readTabView(tab)
			if toggled.Shown {
				if tabState.focus == app.PaneResult {
					tabState.focus = app.PaneEditor
				}
				return nil
			}
			model.readConnectionView(connection).resultVisible = true
			if tabState.focus == app.PaneEditor {
				tabState.focus = app.PaneResult
			}
			return nil
		})
}

// runSplitViewAction opens, closes or changes the split view. It reports whether the action
// was one.
func (model *Model) runSplitViewAction(
	connection *app.Connection, _ *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionToggleSplitView:
		if model.split.open {
			model.split.open = false
		} else {
			model.openSplitView(connection)
		}
	case keymap.ActionFocusOtherSide:
		if !model.split.open {
			connection.Show("no split view")
			return model, nil, true
		}
		model.focusSide(model.split.resolveAside())
	case keymap.ActionMoveTabToOtherSide:
		model.moveTabToOtherSide(connection)
	case keymap.ActionFlipSplitView:
		if !model.split.open {
			connection.Show("no split view")
			return model, nil, true
		}
		model.split.stacked = !model.split.stacked
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runTabAction opens, closes, moves or names a tab. It reports whether the action was one.
func (model *Model) runTabAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionNewQueryTab:
		// A new query tab opens with the caret in the editor.
		model.readTabView(connection.OpenQueryTab("")).focus = app.PaneEditor
	case keymap.ActionNewNotebookTab:
		return markTaken(model.openNewNotebook(connection))
	case keymap.ActionNewBuilderTab:
		if !keymap.AnswersFor(connection.Session.Capabilities(), keymap.NeedsJoinsTables) {
			connection.ShowError(string(connection.Profile().Engine) +
				" joins no tables in one statement, so it has no query builder")
			return model, nil, true
		}
		return markTaken(model.openNewBuilder(connection))
	case keymap.ActionShowNotebooks:
		return markTaken(model.showNotebooks(connection))
	case keymap.ActionNotebookRunPolicy:
		return markTaken(model.askNotebookPolicy(connection, tab))
	case keymap.ActionWriteNotebookReport:
		return markTaken(model.askNotebookReport(connection, tab))
	case keymap.ActionWriteNotebookHTML:
		return markTaken(model.askNotebookExport(connection, tab, app.NotebookHTML))
	case keymap.ActionWriteNotebookJSON:
		return markTaken(model.askNotebookExport(connection, tab, app.NotebookJSON))
	case keymap.ActionWriteCellCSV:
		return markTaken(model.askNotebookExport(connection, tab, app.NotebookCSV))
	case keymap.ActionOpenSQLFile:
		return markTaken(model.askSQLFile(connection))
	case keymap.ActionSaveSQLFile:
		return markTaken(model.saveSQLFile(connection, tab, false))
	case keymap.ActionSaveSQLFileAs:
		return markTaken(model.saveSQLFile(connection, tab, true))
	case keymap.ActionCloseTab:
		return markTaken(model.requestCloseTab(connection))
	case keymap.ActionReopenTab:
		if !connection.ReopenTab() {
			connection.Show(format.NoClosedTab)
		}
	case keymap.ActionPreviousTab:
		connection.StepTab(-1)
	case keymap.ActionNextTab:
		connection.StepTab(1)
	case keymap.ActionMoveTabLeft:
		connection.MoveTab(connection.ActiveIndex, connection.ActiveIndex-1)
	case keymap.ActionMoveTabRight:
		connection.MoveTab(connection.ActiveIndex, connection.ActiveIndex+1)
	case keymap.ActionActivateTab:
		if match.Digit > 0 {
			connection.ActivateTab(match.Digit - 1)
		}
	case keymap.ActionNameTab:
		return markTaken(model.startNaming(connection, tab))
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runConnectionAction steps between the connections, opens the picker or closes the
// connection. It reports whether the action was one.
func (model *Model) runConnectionAction(
	connection *app.Connection, _ *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionPreviousConnection:
		model.workspace.StepShownConnection(-1)
	case keymap.ActionNextConnection:
		model.workspace.StepShownConnection(1)
	case keymap.ActionGoToConnection:
		if match.Digit > 0 && match.Digit <= model.workspace.CountConnections() {
			model.workspace.ShowConnectionAt(match.Digit - 1)
		}
	case keymap.ActionOpenPicker:
		model.screen = ScreenPickingProfile
		model.picker.problem = ""
		model.picker.clearFilter()
	case keymap.ActionCloseConnection:
		return markTaken(model.requestCloseConnection(connection))
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runStatementAction runs, explains or changes the statement of the tab. It reports whether
// the action was one.
func (model *Model) runStatementAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionRunAtCursor:
		return markTaken(model.runStatementAtCursor(connection, tab))
	case keymap.ActionRunBatch:
		return markTaken(model.runWholeBuffer(connection, tab))
	case keymap.ActionExplain:
		return markTaken(model.explain(connection, tab, explainOnly))
	case keymap.ActionExplainAnalyze:
		return markTaken(model.explain(connection, tab, explainAnalyze))
	case keymap.ActionNextPage:
		return markTaken(model.fetchMore(connection, tab))
	case keymap.ActionRefreshObjects:
		connection.Catalog.Loading = true
		return model, model.readCatalog(connection, announceCatalogRead), true
	case keymap.ActionCancelQuery:
		return markTaken(model.cancelQuery(connection))
	case keymap.ActionApplySuggestion:
		return markTaken(model.applySuggestion(connection, tab))
	}
	return model, nil, false
}

// runResultAction changes the view of the result, or exports it. It reports whether the action
// was one.
func (model *Model) runResultAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionRevealSQL:
		return markTaken(model.revealSQL(connection, tab))
	case keymap.ActionSelectView:
		if match.Digit > 0 {
			return markTaken(model.selectViewAt(connection, tab, match.Digit-1))
		}
		return model, nil, true
	case keymap.ActionPreviousView:
		return markTaken(model.stepView(connection, tab, -1))
	case keymap.ActionNextView:
		return markTaken(model.stepView(connection, tab, 1))
	case keymap.ActionPreviousStatement:
		tab.Results.SelectNextResult(-1)
		return markTaken(model.showSelectedResult(connection, tab))
	case keymap.ActionNextStatement:
		tab.Results.SelectNextResult(1)
		return markTaken(model.showSelectedResult(connection, tab))
	case keymap.ActionExportCSV:
		return markTaken(model.openExport(connection, tab, result.ExportCSV))
	case keymap.ActionExportJSON:
		return markTaken(model.openExport(connection, tab, result.ExportJSON))
	}
	return model, nil, false
}

// runTransactionAction begins, ends or undoes a transaction, or switches autocommit. It
// reports whether the action was one.
func (model *Model) runTransactionAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionBeginTransaction, keymap.ActionCommitTransaction, keymap.ActionRollbackTransaction:
		return markTaken(model.runTransaction(connection, tab, match.Action))
	case keymap.ActionToggleAutocommit:
		return markTaken(model.switchAutocommit(connection))
	case keymap.ActionUndoWrite:
		return markTaken(model.undoLastWrite(connection))
	}
	return model, nil, false
}

// applySuggestion writes the suggested name over the unknown name of the failed statement.
func (model *Model) applySuggestion(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	fault, found := model.findFailureFault(connection, tab)
	if !found || fault.Suggestion == "" {
		connection.Show("no suggested name")
		return model, nil
	}
	text := tab.Editor.Text
	tab.Editor.SetTextWithCaret(text[:fault.Start]+fault.Suggestion+text[fault.End:],
		fault.Start+len(fault.Suggestion))
	return model, model.reportEdit(connection, tab)
}

// stepPane moves the caret to the next pane that is drawn.
func (model *Model) stepPane(connection *app.Connection, tab *app.Tab, step int) {
	connectionState := model.readConnectionView(connection)
	tabState := model.readTabView(tab)
	if model.stepSidePane(connection, tab, step) {
		return
	}
	order := []app.Pane{}
	if connectionState.sidebarVisible && !tab.BuildsQuery() {
		order = append(order, app.PaneSidebar)
	}
	if tab.EditorVisible() {
		order = append(order, app.PaneEditor)
	}
	if tab.ShowsResult(connectionState.resultVisible) {
		order = append(order, app.PaneResult)
	}
	if len(order) == 0 {
		return
	}

	at := 0
	for index, pane := range order {
		if pane == tabState.focus {
			at = index
			break
		}
	}
	tabState.focus = order[wrap(at+step, len(order))]
}

// startNaming opens the prompt that names a query tab. A table tab is named by its relation
// and cannot be renamed.
func (model *Model) startNaming(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if refusal := tab.FindNameRefusal(); refusal != "" {
		connection.Show(refusal)
		return model, nil
	}

	if tab.Kind == app.TabNotebook {
		held := tab.ReadName()
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptTabName, Title: "notebook title",
			Draft: app.NewEditorBuffer(held, len(held)),
		})
		return model, nil
	}

	named := tab.ReadName()
	connection.Open(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: app.PromptTabName, Title: "name",
		Hint:  "written as a comment on the first line of the query",
		Draft: app.NewEditorBuffer(named, len(named)),
	})
	return model, nil
}

// buildLastTabNotice writes what stays and what closes the connection instead, because the
// last tab of a connection is never closed.
func (model *Model) buildLastTabNotice() string {
	closing := model.registry.FormatFirstActionChord(
		cfg.ScopeGlobal, keymap.ActionCloseConnection)
	if closing == "" {
		return "the last tab stays open"
	}
	return "the last tab stays · " + closing + " closes the connection"
}

// detailLinesFloor is a row past the end of any view, so a key that asks for the last row
// lands on it. The draw holds the offset to the rows it has.
const detailLinesFloor = 1 << 20

// scrollDetailView moves the rows a view of the result shows, for a view that is not the
// grid. The draw holds the offset to the rows there are, so a step past the end lands on the
// last of them. It reports whether the action belonged to the view.
func (model *Model) scrollDetailView(tab *app.Tab, match keymap.Match) bool {
	paneState := model.readPaneView(tab)
	switch match.Action {
	case keymap.ActionCursorUp:
		paneState.detailOffset--
	case keymap.ActionCursorDown:
		paneState.detailOffset++
	case keymap.ActionCursorPageUp:
		paneState.detailOffset -= listPage
	case keymap.ActionCursorPageDown:
		paneState.detailOffset += listPage
	case keymap.ActionCursorFirstRow:
		paneState.detailOffset = 0
	case keymap.ActionCursorLastRow:
		paneState.detailOffset = detailLinesFloor
	default:
		return false
	}
	if paneState.detailOffset < 0 {
		paneState.detailOffset = 0
	}
	return true
}

// detailColumnStep is the cells one key press moves the DDL view sideways.
const detailColumnStep = 8

// requestCloseTab closes the active tab after the questions of the tabs service. The last
// tab of a connection stays open.
func (model *Model) requestCloseTab(connection *app.Connection) (tea.Model, tea.Cmd) {
	if len(connection.Tabs) <= 1 {
		connection.Show(model.buildLastTabNotice())
		return model, nil
	}
	tab := connection.Active()
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.tabService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.CloseTab(id, tabID)
	}, func(closed app.Outcome) tea.Cmd {
		if closed.Done {
			return model.saveWorkspace(connection)
		}
		return nil
	})
}

// requestCloseConnection closes the connection on show after the question of the
// connections service, and opens the picker where none is left.
func (model *Model) requestCloseConnection(connection *app.Connection) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.connectionService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.CloseConnection(id)
	}, func(closed app.Outcome) tea.Cmd {
		if !closed.Done {
			return nil
		}
		if model.workspace.CountConnections() == 0 {
			model.screen = ScreenPickingProfile
		}
		return nil
	})
}

// resolveTransactionStep returns the transaction step of a transaction key.
func resolveTransactionStep(action keymap.ActionID) string {
	switch action {
	case keymap.ActionBeginTransaction:
		return "begin"
	case keymap.ActionCommitTransaction:
		return "commit"
	default:
		return "rollback"
	}
}

// revealSQL writes the sort and the filter into the buffer and shows the editor, so a rewrite
// the grid made becomes text that can be copied, run and taken further.
func (model *Model) revealSQL(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	// A tab with no buffer of its own opens its read as a query tab.
	if tab.Kind != app.TabQuery && tab.Kind != app.TabBuilder {
		opened := connection.OpenQueryTab(tab.EffectiveSQL(connection.Session))
		model.readTabView(opened).focus = app.PaneEditor
		connection.Show("the query is open in the editor")
		return model, nil
	}

	rewritten := tab.HasRewrite()
	tab.ShowEditor()
	tab.Editor.SetText(tab.ComposeStatementRead(
		connection.Session, db.BoundText{Text: tab.Editor.Text}).Display)
	tab.Sort, tab.Filter = nil, nil
	model.readTabView(tab).focus = app.PaneEditor
	if rewritten {
		connection.Show("the sort and the filters are now in the query")
		return model, nil
	}
	connection.Show("editing the query of this tab")
	return model, nil
}

// readEditorKey returns a press the registry does not bind while the editor holds the caret:
// the keys of the completion list, and the character to write. The caret comes back into
// view after every press, and the status bar is told what stands selected.
func (model *Model) readEditorKey(
	connection *app.Connection, tab *app.Tab, key tea.Key,
) (tea.Model, tea.Cmd) {
	next, command := model.runEditorKey(connection, tab, key)
	model.readPaneView(tab).editorRolled = false
	return next, command
}

// runEditorKey returns what one press writes into the statement.
func (model *Model) runEditorKey(
	connection *app.Connection, tab *app.Tab, key tea.Key,
) (tea.Model, tea.Cmd) {
	list := &tab.Completion

	// The list takes a key before the editor does, so it never stands over a word the
	// caret left. Enter never takes a candidate: the editor is for writing, and Tab is
	// the only key that takes one.
	if list.IsListing() {
		// The list owns the keyboard while it is open. The key is read off the bindings
		// alone, and a sequence half read stays half read.
		if model.keymap.BindsKey(key, cfg.ScopeDialog, keymap.ActionAcceptCompletion) {
			model.acceptCompletion(connection, tab)
			return model, nil
		}
		switch key.Code {
		case tea.KeyEscape:
			model.dismissCompletion(tab)
			return model, nil
		case tea.KeyUp, tea.KeyDown:
			step := -1
			if key.Code == tea.KeyDown {
				step = 1
			}
			list.Step(step)
			return model, nil
		case tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd:
			model.closeCompletion(tab)
		}
	}
	if key.Mod.Contains(uv.ModCtrl) || key.Mod.Contains(uv.ModAlt) {
		return model, nil
	}
	if key.Text != "" {
		tab.Editor.Insert(key.Text)
		return model, model.reportEdit(connection, tab)
	}
	return model, nil
}

// runEditorAction returns an action of the statement being written. The caret comes back into
// view after every one, and the status bar is told what stands selected.
func (model *Model) runEditorAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	// A tab with no statement of its own has nothing for these to work on. The keys never
	// reach here without one, but the palette offers the format to any tab.
	if !tab.EditorVisible() {
		return model, nil
	}
	next, command := model.stepEditorAction(connection, tab, match)
	model.readPaneView(tab).editorRolled = false
	return next, command
}

// stepEditorAction carries out one action of the editor. A move is bound to a chord and to
// its shifted twin, and the shifted one takes the selection along.
func (model *Model) stepEditorAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	buffer := tab.Editor
	selecting := match.Chord.Shift

	switch match.Action {
	case keymap.ActionCaretLeft:
		buffer.MoveCaret(-1, selecting)
	case keymap.ActionCaretRight:
		buffer.MoveCaret(1, selecting)
	case keymap.ActionCaretUp:
		if !model.moveCaretByRow(tab, -1, selecting) {
			buffer.MoveLine(-1, selecting)
		}
	case keymap.ActionCaretDown:
		if !model.moveCaretByRow(tab, 1, selecting) {
			buffer.MoveLine(1, selecting)
		}
	case keymap.ActionCaretWordLeft:
		buffer.MoveWord(-1, selecting)
	case keymap.ActionCaretWordRight:
		buffer.MoveWord(1, selecting)
	case keymap.ActionCaretLineStart:
		// Home reaches the first word of the line, and the first cell of it on a second
		// press.
		buffer.MoveToLineStart(selecting)
	case keymap.ActionCaretLineEnd:
		buffer.MoveToLineEnd(selecting)
	case keymap.ActionCaretTextStart:
		buffer.MoveToStart(selecting)
	case keymap.ActionCaretTextEnd:
		buffer.MoveToEnd(selecting)
	case keymap.ActionCaretPageUp:
		buffer.MovePage(-1, model.resolveEditorPageRows(), selecting)
	case keymap.ActionCaretPageDown:
		buffer.MovePage(1, model.resolveEditorPageRows(), selecting)
	case keymap.ActionSelectAll:
		buffer.SelectAll()
	case keymap.ActionShowCompletion:
		tab.Completion.Dismissed = false
		model.refreshCompletion(connection, tab)
		if !tab.Completion.IsListing() {
			connection.Show("no name fits the word under the caret")
		}

	case keymap.ActionOpenLine:
		// The new line opens under the one the caret is on, with the same indent, and one
		// step more where the line above left a bracket open.
		if tab.Completion.IsListing() {
			model.closeCompletion(tab)
		}
		if buffer.HasSelection() {
			buffer.Insert("\n")
			return model, model.reportEdit(connection, tab)
		}
		written, caret := OpenLineWithIndent(buffer.Text, buffer.Caret)
		buffer.SetTextWithCaret(written, caret)
		return model, model.reportEdit(connection, tab)
	case keymap.ActionDeleteBack:
		buffer.DeleteBackward()
		return model, model.reportEdit(connection, tab)
	case keymap.ActionDeleteForward:
		buffer.DeleteForward()
		return model, model.reportEdit(connection, tab)
	case keymap.ActionDeleteWordBack:
		buffer.DeleteWordBackward()
		return model, model.reportEdit(connection, tab)
	case keymap.ActionDeleteWordForward:
		buffer.DeleteWordForward()
		return model, model.reportEdit(connection, tab)

	case keymap.ActionUndoEdit:
		return model, model.undoEdit(connection, tab)
	case keymap.ActionRedoEdit:
		return model, model.redoEdit(connection, tab)
	case keymap.ActionPasteText:
		return model, model.pasteIntoEditor(connection, tab)
	case keymap.ActionFormatSQL:
		// One press writes the statement out again, one clause per line. The caret keeps
		// the token it stood on, which the new lines moved.
		language := connection.Session.Language()
		written := language.FormatStatement(buffer.Text)
		buffer.SetTextWithCaret(
			written, resolveFormattedCaret(language, buffer.Text, written, buffer.Caret))
		return model, model.reportEdit(connection, tab)

	case keymap.ActionToggleWrap:
		model.settings.WrapLines = !model.settings.WrapLines
		if model.settings.WrapLines {
			connection.Show("long lines wrap")
		} else {
			connection.Show("long lines scroll")
		}
		return model, nil

	case keymap.ActionCommentLines:
		mark := connection.Session.Language().LineComment()
		if mark == "" {
			connection.Show(format.NoLineComments)
			return model, nil
		}
		if !buffer.CommentLines(mark) {
			return model, nil
		}
		return model, model.reportEdit(connection, tab)
	case keymap.ActionIndentLines:
		if !buffer.IndentLines(app.IndentWidth) {
			return model, nil
		}
		return model, model.reportEdit(connection, tab)
	case keymap.ActionOutdentLines:
		if !buffer.OutdentLines(app.IndentWidth) {
			return model, nil
		}
		return model, model.reportEdit(connection, tab)

	case keymap.ActionFindInStatement:
		return model.startFinding(connection, tab, app.PromptFind)
	case keymap.ActionReplaceInStatement:
		return model.startFinding(connection, tab, app.PromptReplace)
	case keymap.ActionNextMatch:
		return model.stepMatch(connection, tab, 1)
	case keymap.ActionPreviousMatch:
		return model.stepMatch(connection, tab, -1)
	case keymap.ActionReplaceMatch:
		return model.replaceOneMatch(connection, tab)
	case keymap.ActionNextProblem:
		return model.stepProblem(connection, tab)
	}
	return model, nil
}

// startFinding opens the field that searches the statement, or the one that says what to
// write in place of what it found.
func (model *Model) startFinding(
	connection *app.Connection, tab *app.Tab, kind app.PromptKind,
) (tea.Model, tea.Cmd) {
	if kind == app.PromptReplace && tab.Find.Term == "" {
		kind = app.PromptFind
	}

	written, title := tab.BuildFindText(kind == app.PromptReplace), "find"
	if kind == app.PromptReplace {
		// The title names the term, so the field says what it is about to overwrite.
		title = "replace " + tab.Find.Term + " with"
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: kind, Title: title,
		Draft: app.NewEditorBuffer(written, len(written)),
	})
	return model, nil
}

// turnFindIntoReplace takes the term the find field holds and opens the replace field on it.
// The term is kept as though it had been submitted, so the same matches are replaced.
func (model *Model) turnFindIntoReplace(
	connection *app.Connection, tab *app.Tab, overlay app.Overlay,
) (tea.Model, tea.Cmd) {
	term := overlay.Draft.Text
	if term == "" {
		connection.Show(app.NoFindTerm)
		return model, nil
	}
	tab.Find.Term = term
	connection.CloseEveryOverlay()
	return model.startFinding(connection, tab, app.PromptReplace)
}

// stepMatch moves the caret to the match before or after it, and takes that match, so the
// next press steps on from there. The search wraps at the ends of the statement.
func (model *Model) stepMatch(
	connection *app.Connection, tab *app.Tab, step int,
) (tea.Model, tea.Cmd) {
	message, selected := tab.StepFindMatch(step)
	if selected {
		model.readPaneView(tab).editorRolled = false
	}
	connection.Show(message)
	return model, nil
}

// replaceOneMatch writes the replacement over the match the search stands on, and takes the
// next one, so a reader can step through the matches and write over the ones they choose.
func (model *Model) replaceOneMatch(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	message, asksReplacement, edited, selected := tab.ReplaceFindMatch()
	if selected {
		model.readPaneView(tab).editorRolled = false
	}
	// The replacement is written in the field that names it, so the first press of this key
	// opens that field and the ones after it write what it holds.
	if asksReplacement {
		return model.startFinding(connection, tab, app.PromptReplace)
	}
	connection.Show(message)
	if edited {
		return model, model.reportEdit(connection, tab)
	}
	return model, nil
}

// resolveFindTerm returns what the editor marks as found: the text of the field while the
// search is open, so a match shows while it is still being typed, and the text the tab keeps
// once the field is answered.
func resolveFindTerm(connection *app.Connection, tab *app.Tab) string {
	if prompt, asking := findPromptBar(connection, app.PromptFind); asking {
		return prompt.Draft.Text
	}
	return tab.Find.Term
}

// stepProblem moves the caret to the fault after the one it stands on, wrapping at the end.
// The fault row names this key, so it has to reach the fault it names.
func (model *Model) stepProblem(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	faults := model.findDiagnostics(connection, tab)
	if len(faults) > 0 {
		model.readPaneView(tab).editorRolled = false
	}
	connection.Show(tab.StepProblem(faults))
	return model, nil
}

// resolveFormattedCaret returns where the caret stands in the formatted statement: at the
// start of the token it stood on before. The format writes the same tokens with other
// whitespace between them, so the place of a token in the statement is the place to look.
func resolveFormattedCaret(
	language language.Language, before, after string, caret int,
) int {
	at := countTokensBefore(language.Tokenize(before), caret)
	tokens := language.Tokenize(after)
	if at >= len(tokens) {
		return len(after)
	}
	return tokens[at].Start
}

// countTokensBefore returns the place of the token the caret stands on or before.
func countTokensBefore(tokens []syntax.Token, caret int) int {
	for at, token := range tokens {
		if caret <= token.End {
			return at
		}
	}
	return len(tokens)
}

// resolveEditorPageRows returns how many lines one press of Page Up or Page Down moves the
// caret, which is the lines the pane shows.
func (model *Model) resolveEditorPageRows() int {
	if model.layout.editorTextRows > 1 {
		return model.layout.editorTextRows - 1
	}
	return 1
}

// undoEdit takes back the last edit of the buffer.
func (model *Model) undoEdit(connection *app.Connection, tab *app.Tab) tea.Cmd {
	if !tab.Editor.Undo() {
		connection.Show("no more editor changes to undo")
		return nil
	}
	return model.reportEdit(connection, tab)
}

// redoEdit writes the edit that was taken back again.
func (model *Model) redoEdit(connection *app.Connection, tab *app.Tab) tea.Cmd {
	if !tab.Editor.Redo() {
		connection.Show("no more editor changes to redo")
		return nil
	}
	return model.reportEdit(connection, tab)
}

// pasteIntoEditor writes the text of the system clipboard at the caret. Reading the system
// clipboard runs in a background command.
func (model *Model) pasteIntoEditor(connection *app.Connection, tab *app.Tab) tea.Cmd {
	if !hasClipboard() {
		return model.insertClipboardText(connection, tab, model.clipboard)
	}
	fallback := model.clipboard
	return runService(func() string {
		if written, err := readClipboard(); err == nil && written != "" {
			return written
		}
		return fallback
	}, func(written string) tea.Cmd {
		if !slices.Contains(model.workspace.ListConnections(), connection) ||
			!slices.Contains(connection.Tabs, tab) {
			return nil
		}
		return model.insertClipboardText(connection, tab, written)
	})
}

// insertClipboardText inserts clipboard text into the editor of the tab and reports the edit.
func (model *Model) insertClipboardText(
	connection *app.Connection, tab *app.Tab, written string,
) tea.Cmd {
	if written == "" {
		connection.Show("the clipboard is empty")
		return nil
	}
	written = strings.ReplaceAll(strings.ReplaceAll(written, "\r\n", "\n"), "\r", "\n")
	tab.Editor.Insert(written)
	model.readPaneView(tab).editorRolled = false
	return model.reportEdit(connection, tab)
}

// reportEdit returns a change of the buffer: the word under the caret is new, so the
// list is built again for it.
func (model *Model) reportEdit(connection *app.Connection, tab *app.Tab) tea.Cmd {
	tab.Completion.Dismissed = false
	model.refreshCompletion(connection, tab)
	// An answer about another buffer would mark a line the user already corrected.
	if tab.Served.SQL != tab.Editor.Text {
		tab.Served = app.ServedDiagnostics{}
	}
	if !tab.EditsStatements() {
		return nil
	}
	commands := []tea.Cmd{model.readNamedTableDetails(connection, tab)}
	if strings.TrimSpace(tab.Editor.Text) != "" {
		model.readTabView(tab).typing = true
		commands = append(commands, scheduleStatementCheck(
			model.ActiveID(), tab.ID, tab.Editor.Text))
	}
	return tea.Batch(commands...)
}

// readCheckDue ends the typing, and has the run service send the buffer to the server.
func (model *Model) readCheckDue(due checkDueMsg) (tea.Model, tea.Cmd) {
	_, tab, found := model.findConnectionTab(due.ConnectionID, due.TabID)
	if !found || tab.Editor.Text != due.SQL {
		return model, nil
	}
	model.readTabView(tab).typing = false
	service := model.runService
	return model, runService(func() bool {
		return service.CheckStatements(due.ConnectionID, due.TabID, due.SQL)
	}, func(bool) tea.Cmd { return nil })
}

// readNamedTableDetails asks for the columns of every relation the statement names whose
// columns are not known yet. The read starts as soon as a relation is named, so a column
// after a dot can be completed without opening the tree first. A read that failed is not
// asked for again.
func (model *Model) readNamedTableDetails(
	connection *app.Connection, tab *app.Tab,
) tea.Cmd {
	commands := []tea.Cmd{}
	for _, table := range connection.ClaimNamedTables(tab.Editor.Text) {
		commands = append(commands, model.readTableDetail(connection, table))
	}
	if len(commands) == 0 {
		return nil
	}
	return tea.Batch(commands...)
}

// runTreeAction returns the keys of the object tree.
func (model *Model) runTreeAction(
	connection *app.Connection, match keymap.Match,
) (tea.Model, tea.Cmd) {
	connectionState := model.readConnectionView(connection)
	rows := model.listTreeRows(connection)
	count := len(rows)

	// A move of the cursor brings it back into view, whatever the wheel rolled to.
	switch match.Action {
	case keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp, keymap.ActionCursorPageDown,
		keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow:
		connectionState.treeRolled = false
	}

	switch match.Action {
	case keymap.ActionCursorUp:
		connectionState.treeCursor = wrap(connectionState.treeCursor-1, count)
	case keymap.ActionCursorDown:
		connectionState.treeCursor = wrap(connectionState.treeCursor+1, count)
	case keymap.ActionCursorPageUp:
		connectionState.treeCursor = clamp(connectionState.treeCursor-listPage, count)
	case keymap.ActionCursorPageDown:
		connectionState.treeCursor = clamp(connectionState.treeCursor+listPage, count)
	case keymap.ActionCursorFirstRow:
		connectionState.treeCursor = 0
	case keymap.ActionCursorLastRow:
		connectionState.treeCursor = clamp(count-1, count)
	case keymap.ActionToggleSystemSchemas:
		restore := model.holdTreeCursor(connection)
		connection.Tree.HideSystemSchemas = !connection.Tree.HideSystemSchemas
		restore()
	case keymap.ActionFilterTree:
		row, found := model.findTreeRowAt(connection, rows)
		connectionState.treeFiltering = true
		connection.Tree.Filter = ""
		connectionState.treeCursor = 0
		connection.Tree.FilterScope = ""
		if found {
			connection.Tree.FilterScope = resolveFilterScope(row)
		}
		return model, nil
	}

	row, found := model.findTreeRowAt(connection, rows)
	if !found {
		return model, nil
	}

	switch match.Action {
	case keymap.ActionFoldRow:
		if row.Expandable && row.Expanded {
			connection.SetTreeRowOpen(row.ID, false, time.Now())
		}
	case keymap.ActionUnfoldRow:
		if row.Expandable && !row.Expanded {
			return model.toggleFold(connection, row)
		}
	case keymap.ActionOpenNode:
		return model.openTreeNode(connection, row)
	case keymap.ActionOpenInNewTab:
		if row.Node.Kind == present.NodeTable {
			tab := connection.OpenRelation(row.Node.Table, true)
			model.readTabView(tab).focus = app.PaneResult
			return model.runTabRead(connection, tab)
		}
	case keymap.ActionDescribeTable:
		return model.describeTable(connection, row)
	case keymap.ActionToggleFavourite:
		id, service, rowID := model.ActiveID(), model.explorerService, row.ID
		return model, model.runTreeCommand(connection, func() app.Outcome { return service.ToggleFavourite(id, rowID) })
	case keymap.ActionObjectMenu:
		actions := app.BuildObjectActions(row.Node, connection.Session.Capabilities())
		if row.Node.Kind == present.NodeTable {
			actions = append(model.buildOpenActions(), actions...)
		}
		if len(actions) == 0 {
			return model, nil
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayObjectMenu, Title: app.BuildObjectTitle(row.Node),
			Draft:   app.NewEditorBuffer("", 0),
			Actions: actions,
		})
	}
	return model, nil
}

// resolveFilterScope returns what a filter opened on this row searches. On a schema row it
// reads every schema; inside a schema it reads that schema alone.
func resolveFilterScope(row present.TreeRow) string {
	switch row.Node.Kind {
	case present.NodeTable, present.NodeColumn:
		return core.BuildSchemaID(row.Node.Table.Schema)
	case present.NodeCategory:
		return core.BuildSchemaID(row.Node.Schema)
	case present.NodeObject:
		return core.BuildSchemaID(row.Node.Object.Schema)
	}
	return ""
}

// toggleFold opens a fold, and asks for what it needs to draw.
func (model *Model) toggleFold(
	connection *app.Connection, row present.TreeRow,
) (tea.Model, tea.Cmd) {
	if connection.Tree.Expanded[row.ID] {
		connection.SetTreeRowOpen(row.ID, false, time.Now())
		return model, nil
	}
	restore := model.holdTreeCursor(connection)
	opened := connection.SetTreeRowOpen(row.ID, true, time.Now())
	restore()
	switch {
	case opened.ReadsTable:
		return model, model.readTableDetail(connection, opened.Table)
	case opened.Visited != "":
		return model, model.keepSchemaVisit(connection, opened.Visited)
	}
	return model, nil
}

// openTreeNode returns what Enter does on the row under the cursor.
func (model *Model) openTreeNode(
	connection *app.Connection, row present.TreeRow,
) (tea.Model, tea.Cmd) {
	switch row.Node.Kind {
	case present.NodeTable:
		tab := connection.OpenRelation(row.Node.Table, false)
		model.readTabView(tab).focus = app.PaneResult
		return model.runTabRead(connection, tab)
	case present.NodeObject:
		tab := connection.OpenObject(row.Node.Object)
		model.readTabView(tab).focus = app.PaneResult
		return model, model.readTabDetail(connection, tab, app.ViewDDL)
	case present.NodeColumn:
		// A column inserts its name into the editor. A tab that shows a relation has
		// none, so one is opened for it.
		tab := connection.Active()
		if tab.Kind != app.TabQuery && tab.Kind != app.TabNotebook && tab.Kind != app.TabBuilder {
			tab = connection.OpenQueryTab("")
		}
		tab.ShowEditor()
		model.readTabView(tab).focus = app.PaneEditor
		tab.Editor.Insert(row.Node.Table.Name + "." + row.Node.Column.Name)
		return model, nil
	}
	if row.Expandable {
		return model.toggleFold(connection, row)
	}
	if row.Node.Kind == present.NodeSchema {
		// A favourite schema is not the row its tables hang from, so opening it reveals
		// that row and puts the cursor on it.
		id, opened := connection.RevealSchema(row.Node.Schema, time.Now())
		model.focusTreeRow(connection, id)
		if opened.Visited == "" {
			return model, nil
		}
		return model, model.keepSchemaVisit(connection, opened.Visited)
	}
	return model, nil
}

// focusTreeRow puts the cursor of the tree on the row of that id, and brings it into view. A
// row a fold just opened is drawn in the next frame, and the rows are built here, so the
// cursor lands on it at once.
func (model *Model) focusTreeRow(connection *app.Connection, id string) {
	connectionState := model.readConnectionView(connection)
	for at, row := range model.listTreeRows(connection) {
		if row.ID == id {
			connectionState.treeCursor, connectionState.treeRolled = at, false
			return
		}
	}
}

// describeTable opens the relation under the cursor on its columns view.
func (model *Model) describeTable(
	connection *app.Connection, row present.TreeRow,
) (tea.Model, tea.Cmd) {
	table := row.Node.Table
	if row.Node.Kind != present.NodeTable && row.Node.Kind != present.NodeColumn {
		return model, nil
	}
	tab := connection.OpenRelation(table, false)
	tab.View = app.ViewColumns
	model.readTabView(tab).focus = app.PaneResult
	return model, model.readTabDetail(connection, tab, app.ViewColumns)
}

// readTreeFilterKey returns a press while the filter of the tree holds the keyboard.
func (model *Model) readTreeFilterKey(
	connection *app.Connection, key tea.Key,
) (tea.Model, tea.Cmd) {
	connectionState := model.readConnectionView(connection)
	switch key.Code {
	case tea.KeyEscape:
		connection.Tree.Filter = ""
		connection.Tree.FilterScope = ""
		connectionState.treeFiltering = false
		return model, nil
	case tea.KeyTab:
		connectionState.treeFiltering = false
		return model, nil
	case tea.KeyUp:
		rows := model.listTreeRows(connection)
		connectionState.treeCursor = clamp(connectionState.treeCursor-1, len(rows))
		connectionState.treeRolled = false
		return model, nil
	case tea.KeyDown:
		rows := model.listTreeRows(connection)
		connectionState.treeCursor = clamp(connectionState.treeCursor+1, len(rows))
		connectionState.treeRolled = false
		return model, nil
	case tea.KeyEnter:
		connectionState.treeFiltering = false
		if connection.Tree.Filter != "" {
			if row, found := model.findTreeRowAt(connection, model.listTreeRows(connection)); found &&
				(row.Node.Kind == present.NodeTable || row.Node.Kind == present.NodeObject) {
				return model.openTreeNode(connection, row)
			}
		}
		return model, nil
	case tea.KeyBackspace:
		if connection.Tree.Filter != "" {
			runes := []rune(connection.Tree.Filter)
			connection.Tree.Filter = string(runes[:len(runes)-1])
		}
		connectionState.treeCursor = findFirstMatchingTreeRow(
			model.listTreeRows(connection), connection.Tree.Filter != "")
		connectionState.treeRolled = false
		return model, nil
	}
	if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		connection.Tree.Filter += key.Text
		connectionState.treeCursor = findFirstMatchingTreeRow(model.listTreeRows(connection), true)
		connectionState.treeRolled = false
	}
	return model, nil
}

func findFirstMatchingTreeRow(rows []present.TreeRow, filtering bool) int {
	if !filtering {
		return 0
	}
	for at, row := range rows {
		switch row.Node.Kind {
		case present.NodeTable, present.NodeObject, present.NodeColumn, present.NodeRole:
			return at
		}
	}
	return 0
}

func (model *Model) listTreeRows(connection *app.Connection) []present.TreeRow {
	return connection.BuildTree(time.Now()).Rows
}

func (model *Model) findTreeRowAt(
	connection *app.Connection, rows []present.TreeRow,
) (present.TreeRow, bool) {
	at := clamp(model.readConnectionView(connection).treeCursor, len(rows))
	if len(rows) == 0 {
		return present.TreeRow{}, false
	}
	return rows[at], true
}

// readPaste writes what the terminal pasted into the field that holds the caret: the
// statement of the editor, the field of a card on show, or the field of a form.
func (model *Model) readPaste(written string) (tea.Model, tea.Cmd) {
	if written == "" || model.confirm != nil {
		return model, nil
	}
	if model.screen == ScreenPickingProfile {
		return model.pasteIntoPickerFilter(written)
	}
	if model.screen == ScreenEditingConnection {
		return model.pasteIntoForm(written)
	}
	if model.screen == ScreenSettings {
		return model.pasteIntoSettings(written)
	}
	if model.screen == ScreenPromptingPassword {
		return model.pasteIntoPassword(written)
	}
	connection := model.Active()
	if model.screen != ScreenWorking || connection == nil {
		return model, nil
	}
	if overlay := &connection.Overlay; overlay.IsOpen() {
		if overlay.JSONTree != nil {
			if overlay.TreeEdit != nil {
				overlay.TreeEdit.Insert(flattenPaste(written))
			}
			return model, nil
		}
		if overlay.Draft == nil {
			return model, nil
		}
		return model.pasteIntoOverlay(connection, overlay, written)
	}
	if connectionState := model.readConnectionView(connection); connectionState.treeFiltering {
		connection.Tree.Filter += flattenPaste(written)
		connectionState.treeCursor = 0
		return model, nil
	}
	tab := connection.Active()
	if tab == nil || model.readTabView(tab).focus != app.PaneEditor || !tab.EditsText() {
		return model, nil
	}
	// A terminal ends the lines of a paste as its own source did, and the buffer holds one
	// break of its own.
	written = strings.ReplaceAll(strings.ReplaceAll(written, "\r\n", "\n"), "\r", "\n")
	tab.Editor.Insert(written)
	model.readPaneView(tab).editorRolled = false
	return model, model.reportEdit(connection, tab)
}

// pasteIntoPickerFilter writes pasted text into the connection picker filter when it is active.
func (model *Model) pasteIntoPickerFilter(written string) (tea.Model, tea.Cmd) {
	if !model.picker.filtersList() || model.picker.filter == nil {
		return model, nil
	}
	model.picker.filter.Insert(flattenPaste(written))
	model.picker.focusFirstProfile(model.workspace.ListProfiles())
	return model, nil
}
