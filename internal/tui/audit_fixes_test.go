package tui

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/editor"
)

func TestPasteIntoJSONTreeEditAndViewModes(t *testing.T) {
	model, connection, _ := buildEditingModel(t, "", 0)
	connection.Open(app.Overlay{
		Kind:  app.OverlayCellEdit,
		Draft: app.NewEditorBuffer(`{"name":"alice"}`, 0),
	})
	model.toggleJSONTree(&connection.Overlay)
	if connection.Overlay.JSONTree == nil {
		t.Fatal("failed to open JSON tree")
	}

	// Viewing the JSON tree ignores paste instead of corrupting the hidden Draft.
	model.Update(tea.PasteMsg{Content: "corrupted"})
	if connection.Overlay.Draft.Text != `{"name":"alice"}` {
		t.Fatalf("JSON tree view paste corrupted hidden Draft: %q", connection.Overlay.Draft.Text)
	}

	// Editing a node in the JSON tree pastes into TreeEdit, not Draft.
	connection.Overlay.TreeEdit = app.NewEditorBuffer("", 0)
	model.Update(tea.PasteMsg{Content: "bob\nbuilder"})
	if connection.Overlay.TreeEdit.Text != "bob builder" {
		t.Errorf("JSON tree edit received %q, wanted %q", connection.Overlay.TreeEdit.Text, "bob builder")
	}
	if connection.Overlay.Draft.Text != `{"name":"alice"}` {
		t.Errorf("JSON tree edit paste modified hidden Draft: %q", connection.Overlay.Draft.Text)
	}
}

func TestPasteIntoPickerFilterAndExplorerTreeFilter(t *testing.T) {
	model := buildOfflineModel(t, 100, 32)
	model.screen = ScreenPickingProfile
	model.picker.startFilter()

	model.Update(tea.PasteMsg{Content: "prod\nprimary"})
	if model.picker.filter.Text != "prod primary" {
		t.Errorf("picker filter received %q, wanted %q", model.picker.filter.Text, "prod primary")
	}

	// Explorer tree filter receives paste when treeFiltering is active.
	workModel, connection, tab := buildEditingModel(t, "select 1", 0)
	workModel.readTabView(tab).focus = app.PaneSidebar
	workModel.readConnectionView(connection).treeFiltering = true

	workModel.Update(tea.PasteMsg{Content: "orders\n"})
	if connection.Tree.Filter != "orders " {
		t.Errorf("tree filter received %q, wanted %q", connection.Tree.Filter, "orders ")
	}
	if tab.Editor.Text != "select 1" {
		t.Errorf("tree filter paste modified editor: %q", tab.Editor.Text)
	}
}

func TestPasteIgnoredInNotebookCellListQueryBuilderAndHiddenEditor(t *testing.T) {
	model, connection, queryTab := buildEditingModel(t, "select 1", 0)

	// Hidden TabQuery editor ignores paste.
	queryTab.ToggleEditor()
	model.readTabView(queryTab).focus = app.PaneEditor
	model.Update(tea.PasteMsg{Content: "extra"})
	if queryTab.Editor.Text != "select 1" {
		t.Errorf("paste modified hidden query editor: %q", queryTab.Editor.Text)
	}

	// Notebook cell-list mode ignores paste.
	nbTab := app.NewNotebookTab(2, notebook.Notebook{
		Title: "notes",
		Cells: []notebook.Cell{{Kind: notebook.CellSQL, Source: "select 2"}},
	}, "", notebook.Origin(""))
	nbTab.Notebook.Editing = false
	nbTab.Editor = app.NewEditorBuffer("select 2", 0)
	connection.Tabs = append(connection.Tabs, nbTab)
	connection.ActiveIndex = len(connection.Tabs) - 1
	model.readTabView(nbTab).focus = app.PaneEditor
	model.Update(tea.PasteMsg{Content: "injected"})
	if nbTab.Editor.Text != "select 2" {
		t.Errorf("paste modified notebook editor in cell-list mode: %q", nbTab.Editor.Text)
	}

	// Query builder tab ignores paste.
	builderTab := app.NewBuilderTab(3)
	builderTab.Editor = app.NewEditorBuffer("", 0)
	connection.Tabs = append(connection.Tabs, builderTab)
	connection.ActiveIndex = len(connection.Tabs) - 1
	model.readTabView(builderTab).focus = app.PaneEditor
	model.Update(tea.PasteMsg{Content: "injected"})
	if builderTab.Editor.Text != "" {
		t.Errorf("paste modified query builder editor: %q", builderTab.Editor.Text)
	}
}

func TestActionAiCheckPlanWorksOnTableTabWithEmptyEditorAndLoadsConversations(t *testing.T) {
	model, connection, _ := buildEditingModel(t, "", 0)
	tableTab := app.NewTableTab(2, db.TableRef{Schema: "public", Name: "orders"}, "")
	tableTab.Editor = app.NewEditorBuffer("", 0)
	tableTab.ViewData = app.PaneContent{
		Kind: app.DataPlan,
		Plan: query.QueryPlan{Raw: "Seq Scan on orders", Analyzed: true},
	}
	connection.Tabs = append(connection.Tabs, tableTab)
	connection.ActiveIndex = len(connection.Tabs) - 1

	_, command := model.askAiToCheckPlan(connection, tableTab)
	if connection.Overlay.Kind != app.OverlayAiChat {
		t.Fatalf("expected OverlayAiChat to open, got %v (notice: %+v)", connection.Overlay.Kind, connection.Notice)
	}
	if command == nil {
		t.Fatal("askAiToCheckPlan returned nil command; expected batched conversation load + chat send")
	}

	// Verify askAi also returns a batch containing openAiChat's command.
	queryTab := connection.Tabs[0]
	queryTab.Editor = app.NewEditorBuffer("select 1", 8)
	_, askCmd := model.askAi(connection, queryTab, "Explain this query")
	if askCmd == nil {
		t.Fatal("askAi returned nil command")
	}
	if _, isBatch := askCmd().(tea.BatchMsg); !isBatch {
		t.Errorf("expected askAi to return tea.BatchMsg containing conversation load and send commands")
	}

	// Verify submitChatQuestion is nil-safe when Overlay.Draft is nil.
	connection.Overlay.Draft = nil
	model.submitChatQuestion(connection, queryTab)
}

func TestReloadThemeFilesPreservesNonThemeProblemsAndTerminalColors(t *testing.T) {
	model, connection, _ := buildEditingModel(t, "", 0)
	model.problems = []string{"config: invalid timeout", "keys: clash on ctrl+k", "theme: old error"}
	model.themeProblems = []string{"theme: old error"}
	model.settings.Theme = "system"
	model.terminal.keepGround(color.RGBA{R: 12, G: 24, B: 36, A: 255})
	model.terminal.keepInk(color.RGBA{R: 230, G: 235, B: 240, A: 255})

	model.reloadThemeFiles(connection)

	if !slices.Contains(model.problems, "config: invalid timeout") {
		t.Errorf("reloadThemeFiles dropped config problem: %v", model.problems)
	}
	if !slices.Contains(model.problems, "keys: clash on ctrl+k") {
		t.Errorf("reloadThemeFiles dropped keys problem: %v", model.problems)
	}
	if slices.Contains(model.problems, "theme: old error") {
		t.Errorf("reloadThemeFiles kept stale theme problem: %v", model.problems)
	}
	if !model.styles.FollowsTerminal() {
		t.Fatalf("expected reloaded theme to follow terminal, got %q", model.styles.Theme.Name)
	}
	gotGround, ok := model.styles.Theme.Background.(color.RGBA)
	if !ok || gotGround != (color.RGBA{R: 12, G: 24, B: 36, A: 255}) {
		t.Errorf("reloadThemeFiles did not reapply terminal colors; background is %#v", model.styles.Theme.Background)
	}
}

func TestSwitchKeyPresetUpdatesModelKeysPreset(t *testing.T) {
	model, connection, _ := buildEditingModel(t, "", 0)
	model.keys.Preset = cfg.PresetID("stale")

	model.switchKeyPreset(connection, string(cfg.PresetDefault))
	if model.keys.Preset != cfg.PresetDefault {
		t.Errorf("model.keys.Preset is %q, wanted %q", model.keys.Preset, cfg.PresetDefault)
	}
}

func TestReboundActionCloseClosesProfilePicker(t *testing.T) {
	model, _, _ := buildEditingModel(t, "", 0)
	bindActionTo(t, model, "dialog:close", "q")
	model.screen = ScreenPickingProfile

	model.readPickerKey(tea.Key{Code: 'q', Text: "q"})
	if model.screen != ScreenWorking {
		t.Errorf("rebound ActionClose left screen %v, wanted %v", model.screen, ScreenWorking)
	}
}

func TestRenderSettingsWithNoConnectionsDoesNotLeakNilConnectionView(t *testing.T) {
	model := buildOfflineModel(t, 100, 32)
	model.showSettings(ScreenPickingProfile)

	_ = model.render()

	if _, leaked := model.connectionViews[nil]; leaked {
		t.Error("renderWorkspace inserted a nil key into model.connectionViews")
	}
}

func TestFilePickerDotfileToggleAndKeymap(t *testing.T) {
	directory := buildPickerDirectory(t)
	if err := os.Mkdir(filepath.Join(directory, ".ssh"), 0o700); err != nil {
		t.Fatalf("failed to create .ssh dir: %v", err)
	}

	// Dotfile toggle with '.' reveals and hides dotfiles and dot-directories.
	picker := newFilePicker(directory, load.ListFileExtensions())
	picker = readPickerListing(t, picker, picker.Init())
	hasRow := func(p filePicker, name string) bool {
		return slices.ContainsFunc(p.rows, func(r fileRow) bool { return r.name == name })
	}
	if hasRow(picker, ".hidden.csv") || hasRow(picker, ".ssh") {
		t.Fatalf("dotfiles should be hidden initially: %+v", picker.rows)
	}

	var cmd tea.Cmd
	picker, cmd, _ = picker.Update(tea.KeyPressMsg{Code: '.', Text: "."})
	picker = readPickerListing(t, picker, cmd)
	if !picker.showHidden || !hasRow(picker, ".hidden.csv") || !hasRow(picker, ".ssh") {
		t.Fatalf("toggling hidden did not reveal dotfiles: showHidden=%v rows=%+v", picker.showHidden, picker.rows)
	}

	picker, cmd, _ = picker.Update(tea.KeyPressMsg{Code: '.', Text: "."})
	picker = readPickerListing(t, picker, cmd)
	if picker.showHidden || hasRow(picker, ".hidden.csv") {
		t.Fatalf("second toggle did not hide dotfiles again: showHidden=%v rows=%+v", picker.showHidden, picker.rows)
	}

	// Respects ScopeList keymap: unbound 'j' is ignored; custom rebound ActionCursorDown moves cursor.
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	bindActionTo(t, model, "list:cursor-down", "ctrl+j")
	mappedPicker := model.buildFilePicker(load.ListFileExtensions())
	mappedPicker.Directory = directory
	mappedPicker = readPickerListing(t, mappedPicker, mappedPicker.Init())

	mappedPicker, _, _ = mappedPicker.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if mappedPicker.cursor != 0 {
		t.Errorf("unbound 'j' moved cursor to %d, wanted 0", mappedPicker.cursor)
	}
	mappedPicker, _, _ = mappedPicker.Update(tea.KeyPressMsg{Code: 'j', Mod: uv.ModCtrl})
	if mappedPicker.cursor != 1 {
		t.Errorf("rebound ScopeList ActionCursorDown did not move cursor: cursor=%d", mappedPicker.cursor)
	}
}

func TestFormTypeKeySupportsLineEditingKeys(t *testing.T) {
	form := &FormState{
		Draft: app.NewEditorBuffer("localhost", 4),
	}
	form.typeKey(tea.Key{Code: tea.KeyHome})
	if form.Draft.Caret != 0 {
		t.Errorf("Home moved caret to %d, wanted 0", form.Draft.Caret)
	}
	form.typeKey(tea.Key{Code: tea.KeyEnd})
	if form.Draft.Caret != len("localhost") {
		t.Errorf("End moved caret to %d, wanted %d", form.Draft.Caret, len("localhost"))
	}
	form.typeKey(tea.Key{Code: 'a', Mod: uv.ModCtrl})
	if form.Draft.Caret != 0 {
		t.Errorf("Ctrl+A moved caret to %d, wanted 0", form.Draft.Caret)
	}
	form.typeKey(tea.Key{Code: 'e', Mod: uv.ModCtrl})
	if form.Draft.Caret != len("localhost") {
		t.Errorf("Ctrl+E moved caret to %d, wanted %d", form.Draft.Caret, len("localhost"))
	}
}

func TestForgetClosedViewsPrunesFilePickersAndDeletedNotebookCells(t *testing.T) {
	model, connection, _ := buildEditingModel(t, "", 0)
	nbTab := app.NewNotebookTab(2, notebook.Notebook{
		Title: "notes",
		Cells: []notebook.Cell{
			{Kind: notebook.CellSQL, Source: "select 1"},
			{Kind: notebook.CellSQL, Source: "select 2"},
		},
	}, "", notebook.Origin(""))
	keptCell := nbTab.Notebook.Cells[0]
	deletedCell := nbTab.Notebook.Cells[1]
	connection.Tabs = append(connection.Tabs, nbTab)

	// Record paneViews for both cells and a filePicker for a closed connection ID.
	model.paneViews = map[paneKey]*paneView{
		{tab: nbTab, cell: keptCell}:    {gridRow: 1},
		{tab: nbTab, cell: deletedCell}: {gridRow: 2},
	}
	model.filePickers = map[int]*filePicker{
		model.ActiveID(): {},
		9999:             {},
	}

	// Delete the second cell and prune.
	nbTab.Notebook.Cells = []*app.NotebookCell{keptCell}
	model.forgetClosedViews()

	if _, exists := model.filePickers[9999]; exists {
		t.Error("forgetClosedViews did not prune closed connection from filePickers")
	}
	if _, exists := model.filePickers[model.ActiveID()]; !exists {
		t.Error("forgetClosedViews pruned active connection from filePickers")
	}
	if _, exists := model.paneViews[paneKey{tab: nbTab, cell: deletedCell}]; exists {
		t.Error("forgetClosedViews did not prune deleted notebook cell from paneViews")
	}
	if _, exists := model.paneViews[paneKey{tab: nbTab, cell: keptCell}]; !exists {
		t.Error("forgetClosedViews pruned live notebook cell from paneViews")
	}
}

func TestCompletionPopupClampsSafelyOnTinyTerminal(t *testing.T) {
	model, _, tab := buildEditingModel(t, "sel", 3)
	model.width, model.height = 2, 2
	tab.Completion.Candidates = []editor.Completion{{Text: "SELECT", Kind: editor.CompleteKeyword}}

	popup, _, top := model.renderCompletionPopup(tab, 2)
	if popup != "" || top < 0 {
		t.Errorf("expected empty popup on tiny terminal, got popup=%q top=%d", popup, top)
	}

	// Render a completion row with very narrow width without panicking.
	row := model.renderCompletionRow(
		editor.Completion{Text: "orders", Kind: editor.CompleteTable, Detail: "public"}, false, 1)
	if !strings.Contains(stripEscapes(row), "table") {
		t.Errorf("narrow completion row did not render: %q", stripEscapes(row))
	}
}

func TestIdleTickHoldsFrameUntilStateChanges(t *testing.T) {
	model, connection, _ := buildEditingModel(t, "select 1", 0)
	connection.Catalog.Loading = false
	model.frame.text = "cached"
	model.frame.held = false

	// Idle tick with no notice or waiting state holds the frame.
	model.Update(tickMsg(time.Now()))
	if !model.frame.held {
		t.Error("expected idle tickMsg to hold the frame")
	}

	// Tick that expires a stale notice invalidates the held frame.
	connection.Notice = &app.Notice{
		Text:    "saved",
		Tone:    app.NoticeInfo,
		ShownAt: time.Now().Add(-time.Minute),
	}
	model.Update(tickMsg(time.Now()))
	if model.frame.held {
		t.Error("expected tickMsg that drops a stale notice to invalidate the frame")
	}
}
