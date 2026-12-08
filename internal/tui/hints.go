package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
)

// Hint is one key and its label in the status bar.
type Hint struct {
	Key   string
	Label string
	// True for a key that is always there. The bar draws it a step back.
	Standing bool
	// True for a primary key. The main mode shows it as well.
	Main bool
	// The action the key runs, so a press on the hint runs it as the key does. A hint of a
	// pair holds both, and the half of the key that was pressed decides which one.
	Scope  cfg.KeyScope
	Action keymap.ActionID
	Second keymap.ActionID
}

// HintContext is what the hint bar reads to decide what to show.
type HintContext struct {
	Pane         app.Pane
	Capabilities core.Capabilities
	TabKind      app.TabKind
	// True while the cell list of a notebook holds the keyboard.
	ListsCells bool
	// The kind of the focused cell of a notebook.
	CellKind notebook.CellKind
	View     app.ResultView
	// The views this tab offers.
	Views     []app.ResultView
	HasResult bool
	// How many connections are open.
	Connections  int
	HasSelection bool
	// False while the tree is hidden.
	SidebarVisible bool
	ResultVisible  bool
	RawPlan        bool
	Rewritten      bool
	FilterSteps    int
	CanFetchMore   bool
	CanCountRows   bool
	Running        bool
	// True while the system schemas are hidden, so the key that shows them says so.
	SystemSchemasHidden bool
	QueryFailed         bool
	TreeRow             *present.TreeRow
	// True on a tab that can show and hide its editor, and while the editor is shown.
	TogglesEditor bool
	EditorVisible bool
}

// resolveKeyHints returns the key hints mode. An unset mode is the full mode.
func (model *Model) resolveKeyHints() cfg.KeyHintsMode {
	if model.settings.KeyHints == "" {
		return cfg.KeyHintsFull
	}
	return model.settings.KeyHints
}

// showsKeyHints is false in the off mode, which hides every key hint.
func (model *Model) showsKeyHints() bool {
	return model.resolveKeyHints() != cfg.KeyHintsOff
}

// showsEveryKeyHint is true in the full mode, which shows every key hint.
func (model *Model) showsEveryKeyHint() bool {
	return model.resolveKeyHints() == cfg.KeyHintsFull
}

// buildHint returns the hint for an action. It returns nothing if the action has no key, or
// the server cannot do it.
func (model *Model) buildHint(
	capabilities core.Capabilities, scope cfg.KeyScope, id keymap.ActionID, label string,
) (Hint, bool) {
	if !keymap.AnswersFor(capabilities, keymap.FindActionCapability(scope, id)) {
		return Hint{}, false
	}
	return model.buildScreenHint(scope, id, label)
}

func (model *Model) buildScreenHint(
	scope cfg.KeyScope, id keymap.ActionID, label string,
) (Hint, bool) {
	chords := model.registry.FindActionChords(scope, id)
	if len(chords) == 0 {
		return Hint{}, false
	}
	return Hint{
		Key: keymap.FormatChord(chords[0]), Label: label, Scope: scope, Action: id,
		Main: keymap.IsMainHint(scope, id),
	}, true
}

// buildPairHint returns one hint for a pair of actions, such as fold and unfold.
func (model *Model) buildPairHint(
	scope cfg.KeyScope, previous, next keymap.ActionID, label, separator string,
) (Hint, bool) {
	key := model.registry.FormatChordPair(scope, previous, next, separator)
	if key == "" {
		return Hint{}, false
	}
	return Hint{
		Key: key, Label: label, Scope: scope, Action: previous, Second: next,
		Main: keymap.IsMainHint(scope, previous),
	}, true
}

// hintList gathers the keys of one bar. A key the server, the row or the state does not offer
// is left out, so the bar never shows a gap where a hint would be.
type hintList struct {
	hints []Hint
}

// add keeps one hint where the builder found one.
func (list *hintList) add(hint Hint, found bool) {
	if found && !isArrowKeyText(hint.Key) {
		list.hints = append(list.hints, hint)
	}
}

// addAll keeps every hint another bar built.
func (list *hintList) addAll(hints []Hint) {
	for _, hint := range hints {
		list.add(hint, true)
	}
}

// build returns the hints kept, in the order they were added.
func (list *hintList) build() []Hint {
	if list.hints == nil {
		return []Hint{}
	}
	return list.hints
}

// copySelection and quit are the two keys the bar closes with. The renderer quits on this
// key itself, so no action is bound to it.
var (
	copySelection = Hint{Key: "^C", Label: "copy selection", Standing: true}
	quitHint      = Hint{Key: "^C", Label: "quit", Standing: true}
)

// addCopyOrQuit puts a copy at the head of the bar, and a quit at its end.
func addCopyOrQuit(keys []Hint, hasSelection bool) []Hint {
	if hasSelection {
		return append([]Hint{copySelection}, keys...)
	}
	return append(keys, quitHint)
}

// BuildConnectingHints returns the keys while the client waits for a server. Escape is
// written out because the root model reads it off the event, not the registry.
func (model *Model) BuildConnectingHints(hasSelection bool) []Hint {
	keys := hintList{}
	keys.add(model.buildScreenHint(cfg.ScopeDialog, keymap.ActionClose, "cancel"))
	return addCopyOrQuit(keys.build(), hasSelection)
}

// BuildCardScreenHints returns the keys of the bar under a card, which draws its own buttons:
// the copy or quit key.
func (model *Model) BuildCardScreenHints(hasSelection bool) []Hint {
	return addCopyOrQuit(nil, hasSelection)
}

func standWith(hint Hint, found bool) (Hint, bool) {
	if !found {
		return Hint{}, false
	}
	hint.Standing = true
	return hint, true
}

// buildAnswerHint returns the primary key of a field or a list: the key it is answered or
// left with. The registry has no such key, and no press runs it.
func buildAnswerHint(chord, label string) Hint {
	return Hint{Key: chord, Label: label, Main: true}
}

// buildAsideHint returns a secondary key of a field or a list, such as a move or a scroll.
// Only the full mode shows it.
func buildAsideHint(chord, label string) Hint {
	return Hint{Key: chord, Label: label}
}

// keepKeylessHints returns the hints with no key. The off mode shows these alone.
func keepKeylessHints(hints []Hint) []Hint {
	kept := make([]Hint, 0, len(hints))
	for _, hint := range hints {
		if hint.Key == "" {
			kept = append(kept, hint)
		}
	}
	return kept
}

// keepMainHints returns the hints of the main mode: the standing keys and the primary keys.
func keepMainHints(hints []Hint) []Hint {
	kept := make([]Hint, 0, len(hints))
	for _, hint := range hints {
		if hint.Standing || hint.Main {
			kept = append(kept, hint)
		}
	}
	return kept
}

// buildOpenHint returns what Enter does on the row under the cursor.
func (model *Model) buildOpenHint(
	capabilities core.Capabilities, row present.TreeRow,
) (Hint, bool) {
	open := func(label string) (Hint, bool) {
		return model.buildHint(capabilities, cfg.ScopeTree, keymap.ActionOpenNode, label)
	}
	switch row.Node.Kind {
	case present.NodeTable, present.NodeObject:
		return open("open")
	case present.NodeColumn:
		return open("insert the column name")
	case present.NodeSchema:
		// A favourite schema is not the row its tables hang from, so opening it reveals
		// that row.
		if !row.Expandable {
			return open("reveal")
		}
		if row.Expanded {
			return open("fold")
		}
		return open("unfold")
	}
	if !row.Expandable {
		return Hint{}, false
	}
	if row.Expanded {
		return open("fold")
	}
	return open("unfold")
}

func describeFold(node present.TreeNode) string {
	switch node.Kind {
	case present.NodeTable:
		return "fold the columns"
	case present.NodeSchema:
		return "fold the tables"
	}
	return "fold the contents"
}

// buildTreeHints returns the keys the row under the cursor returns. Each kind of row returns
// a different set.
func (model *Model) buildTreeHints(
	capabilities core.Capabilities, row *present.TreeRow, systemSchemasHidden bool,
) []Hint {
	keys := hintList{}

	if row != nil {
		keys.add(model.buildOpenHint(capabilities, *row))
		if row.Node.Kind == present.NodeTable {
			keys.add(model.buildHint(
				capabilities, cfg.ScopeTree, keymap.ActionOpenInNewTab, "open in a new tab"))
		}
		if row.Node.Kind == present.NodeTable || row.Node.Kind == present.NodeColumn {
			keys.add(model.buildHint(
				capabilities, cfg.ScopeTree, keymap.ActionDescribeTable, "describe"))
		}
		if row.Expandable {
			keys.add(model.buildPairHint(cfg.ScopeTree, keymap.ActionFoldRow, keymap.ActionUnfoldRow,
				describeFold(row.Node), ""))
		}
		if _, marks := present.FindFavouriteOf(row.Node); marks {
			label := "favourite"
			if row.Marked {
				label = "unfavourite"
			}
			keys.add(model.buildHint(capabilities, cfg.ScopeTree, keymap.ActionToggleFavourite, label))
		}
		if len(app.BuildObjectActions(row.Node, capabilities)) > 0 {
			keys.add(model.buildHint(
				capabilities, cfg.ScopeTree, keymap.ActionObjectMenu, "menu"))
		}
	}

	keys.add(model.buildHint(capabilities, cfg.ScopeTree, keymap.ActionFilterTree, "filter"))
	systemSchemas := "hide system schemas"
	if systemSchemasHidden {
		systemSchemas = "show system schemas"
	}
	keys.add(model.buildHint(
		capabilities, cfg.ScopeTree, keymap.ActionToggleSystemSchemas, systemSchemas))
	keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionRefreshObjects, "refresh"))
	keys.add(model.buildHint(
		capabilities, cfg.ScopeGlobal, keymap.ActionToggleSidebar, "hide the explorer"))
	return keys.build()
}

func (model *Model) buildEditorHints(
	capabilities core.Capabilities, resultVisible, togglesEditor bool,
) []Hint {
	keys := hintList{}
	keys.add(model.buildHint(
		capabilities, cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run the statement"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionRunBatch, "run all"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionExplain, "explain"))
	// One key opens the field that finds, and the field itself offers to replace, so the
	// bar names both.
	keys.add(model.buildHint(
		capabilities, cfg.ScopeEditor, keymap.ActionFindInStatement, "find or replace"))
	// The key that reaches the model stands on the border of the editor, where the one key
	// the editor offers the model always stands, so the bar does not name it a second time.
	keys.add(model.buildHint(
		capabilities, cfg.ScopeGlobal, keymap.ActionToggleResult, describeResultToggle(resultVisible)))
	if togglesEditor {
		keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionToggleEditor, "hide the editor"))
	}
	// The editor returns these keys itself, so the registry cannot move them.
	keys.add(model.buildScreenHint(cfg.ScopeDialog, keymap.ActionAcceptCompletion, "complete"))
	// A caret key with Shift takes the selection along. The registry binds the two as one
	// action, and the hint marks the pair the caret moves with.
	if pair := model.registry.FormatChordPair(
		cfg.ScopeEditor, keymap.ActionCaretLeft, keymap.ActionCaretRight, ""); pair != "" {
		keys.addAll([]Hint{buildAsideHint("⇧ "+pair, "select")})
	}
	keys.add(model.buildScreenHint(cfg.ScopeEditor, keymap.ActionSelectAll, "select all"))
	return keys.build()
}

// findViewToLeaveFor returns the view a digit key goes to: the data view if there is one,
// else the first other view.
func findViewToLeaveFor(view app.ResultView, views []app.ResultView) (app.ResultView, bool) {
	if view != app.ViewData {
		if slices.Contains(views, app.ViewData) {
			return app.ViewData, true
		}
	}
	for _, offered := range views {
		if offered != view {
			return offered, true
		}
	}
	return "", false
}

func (model *Model) buildViewHints(
	view app.ResultView, views []app.ResultView, capabilities core.Capabilities, rawPlan bool,
) []Hint {
	scroll, _ := model.buildPairHint(
		cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "scroll", "")
	switch view {
	case app.ViewTree:
		keys := hintList{}
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDocument, keymap.ActionOpenNode, "fold or unfold"))
		keys.add(model.buildPairHint(
			cfg.ScopeDocument, keymap.ActionFoldRow, keymap.ActionUnfoldRow, "fold / unfold", ""))
		keys.add(model.buildPairHint(
			cfg.ScopeDocument, keymap.ActionCursorUp, keymap.ActionCursorDown, "move", ""))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDocument, keymap.ActionCopyValue, "copy value"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDocument, keymap.ActionCopyPath, "copy field"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDocument, keymap.ActionSearchColumns, "search"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDocument, keymap.ActionCountRows, "count"))
		return keys.build()
	}
	if view == app.ViewPlan {
		keys := hintList{}
		keys.add(model.buildHint(
			capabilities, cfg.ScopePlan, keymap.ActionToggleRawPlan,
			describePlanToggle(rawPlan)))
		keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionExplain, "explain"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionExplainAnalyze, "analyze"))
		keys.add(model.buildHint(capabilities, cfg.ScopePlan, keymap.ActionCopyPlan, "copy"))
		keys.add(model.buildHint(capabilities, cfg.ScopePlan, keymap.ActionAiCheckPlan, "ask AI"))
		keys.addAll([]Hint{scroll})
		return keys.build()
	}

	hints := []Hint{scroll}
	if view == app.ViewDiff {
		keys := hintList{}
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDefinition, keymap.ActionCopyDefinition, "copy ALTER script"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDefinition, keymap.ActionEditDefinition, "open ALTER script"))
		hints = append(hints, keys.build()...)
	}
	if view == app.ViewDDL {
		if sideways, found := model.buildPairHint(
			cfg.ScopeDefinition, keymap.ActionScrollLeft, keymap.ActionScrollRight, "scroll sideways", ""); found {
			hints = append(hints, sideways)
		}
		keys := hintList{}
		keys.add(model.buildHint(capabilities, cfg.ScopeDefinition, keymap.ActionCopyDefinition, "copy"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeDefinition, keymap.ActionEditDefinition, "open in the editor"))
		hints = append(hints, keys.build()...)
	}
	target, found := findViewToLeaveFor(view, views)
	if !found {
		return hints
	}
	position := 0
	for at, offered := range views {
		if offered == target {
			position = at
			break
		}
	}
	label := "the " + string(target)
	if target == app.ViewData {
		label = "back to the rows"
	}
	return append([]Hint{buildAnswerHint(strconv.Itoa(position+1), label)}, hints...)
}

// BuildHints returns the keys the bar names, which depend on the cursor position and what
// the result can do.
func (model *Model) BuildHints(context HintContext) []Hint {
	// With nothing selected the key quits instead of copying.
	selection := []Hint{}
	if context.HasSelection {
		selection = []Hint{copySelection}
	}
	capabilities := context.Capabilities

	connection := hintList{}
	if context.Connections > 1 {
		connection.add(standWith(model.buildPairHint(cfg.ScopeGlobal,
			keymap.ActionPreviousConnection, keymap.ActionNextConnection, "connection", " ")))
	}

	// A hidden tree can be reached by no other key, so the bar names it first.
	missingSidebar := hintList{}
	if !context.SidebarVisible {
		missingSidebar.add(standWith(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionToggleSidebar, "explorer")))
	}

	missingEditor := hintList{}
	if context.TogglesEditor && !context.EditorVisible && context.Pane == app.PaneResult {
		missingEditor.add(standWith(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionToggleEditor, "editor")))
	}

	// Every bar reads the same way: the copy first, the connection keys last.
	closeBar := func(hints []Hint) []Hint {
		written := hintList{}
		written.addAll(selection)
		written.addAll(missingSidebar.build())
		written.addAll(missingEditor.build())
		written.addAll(hints)
		written.addAll(connection.build())
		return written.build()
	}

	// A running query owns the connection, so cancelling is the only useful key.
	if context.Running {
		keys := hintList{}
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionCancelQuery, "stop"))
		return closeBar(keys.build())
	}

	if context.Pane == app.PaneSidebar {
		return closeBar(model.buildTreeHints(
			capabilities, context.TreeRow, context.SystemSchemasHidden))
	}
	if context.Pane == app.PaneEditor {
		if context.TabKind == app.TabBuilder {
			return closeBar(model.buildBuilderHints(capabilities))
		}
		if context.ListsCells {
			return closeBar(model.buildNotebookHints(context))
		}
		if context.TabKind == app.TabNotebook {
			return closeBar(model.buildCellEditorHints(context))
		}
		return closeBar(model.buildEditorHints(capabilities, context.ResultVisible, context.TogglesEditor))
	}

	// After a failure: run again once it is fixed. The key that asks the model why it
	// failed stands on the border of the editor, so the bar leaves it to the editor.
	if context.QueryFailed {
		keys := hintList{}
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run"))
		return closeBar(keys.build())
	}

	// Sorting and filtering act on rows, so a view without rows offers other keys.
	if context.View != app.ViewData {
		return closeBar(model.buildViewHints(context.View, context.Views, capabilities, context.RawPlan))
	}

	if !context.HasResult {
		keys := hintList{}
		keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run"))
		return closeBar(keys.build())
	}

	// The menu holds the row and cell keys, so the bar keeps only the rest.
	keys := hintList{}
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionOpenMenu, "menu"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionSearchColumns, "search"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionFilterWhere, "where"))

	if context.FilterSteps > 1 {
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGrid, keymap.ActionPopFilter, "remove the last filter"))
	}
	if context.Rewritten {
		keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionClearRewrites, "clear"))
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionRevealSQL, "edit as a query"))
	} else if context.TabKind == app.TabTable {
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionRevealSQL, "edit as a query"))
	}
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionGoToColumn, "go to column"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionFreezeColumns, "freeze"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionHideColumn, "hide"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGrid, keymap.ActionChooseColumns, "columns"))
	if context.CanFetchMore {
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGlobal, keymap.ActionNextPage, "more rows"))
	}
	if context.CanCountRows {
		keys.add(model.buildHint(
			capabilities, cfg.ScopeGrid, keymap.ActionCountRows, "count rows"))
	}
	return closeBar(keys.build())
}

// hintSeparator stands between two hints of the bar.
const hintSeparator = " · "

// MeasureHints returns how many cells the hints take.
func MeasureHints(hints []Hint) int {
	if len(hints) == 0 {
		return 0
	}
	written := make([]string, 0, len(hints))
	for _, hint := range hints {
		written = append(written, hint.Key+" "+hint.Label)
	}
	return present.MeasureText(strings.Join(written, hintSeparator))
}

// cutMark shows that the bar dropped keys that did not fit.
var cutMark = Hint{Key: "…"}

// FitHints drops hints from the end until they fit beside the status message.
func FitHints(hints []Hint, available int) []Hint {
	if available <= 0 {
		return nil
	}
	if MeasureHints(hints) <= available {
		return hints
	}

	room := available - MeasureHints([]Hint{cutMark}) - present.MeasureText(hintSeparator)
	for count := len(hints) - 1; count > 0; count-- {
		if MeasureHints(hints[:count]) <= room {
			return append(append([]Hint{}, hints[:count]...), cutMark)
		}
	}
	return nil
}
