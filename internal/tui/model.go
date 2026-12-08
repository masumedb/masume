// Package ui draws the client: the keys, the screens and the panes.
package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	builderservice "github.com/masumedb/masume/internal/app/builder"
	chatservice "github.com/masumedb/masume/internal/app/chat"
	"github.com/masumedb/masume/internal/app/compare"
	"github.com/masumedb/masume/internal/app/connections"
	"github.com/masumedb/masume/internal/app/diagram"
	"github.com/masumedb/masume/internal/app/edits"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/app/files"
	"github.com/masumedb/masume/internal/app/history"
	"github.com/masumedb/masume/internal/app/notebook"
	"github.com/masumedb/masume/internal/app/objects"
	paletteservice "github.com/masumedb/masume/internal/app/palette"
	"github.com/masumedb/masume/internal/app/profiles"
	"github.com/masumedb/masume/internal/app/results"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/app/search"
	settingsservice "github.com/masumedb/masume/internal/app/settings"
	"github.com/masumedb/masume/internal/app/tabs"
	"github.com/masumedb/masume/internal/app/transfer"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/clip"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/theme"
)

// ScreenKind is the active screen type.
type ScreenKind string

// The six screens the client draws.
const (
	ScreenPickingProfile    ScreenKind = "picking-profile"
	ScreenPromptingPassword ScreenKind = "prompting-password"
	ScreenConnecting        ScreenKind = "connecting"
	ScreenEditingConnection ScreenKind = "editing-connection"
	ScreenSettings          ScreenKind = "settings"
	ScreenWorking           ScreenKind = "working"
)

// historyLimit is how many statements the history overlay lists.
const historyLimit = 100

// Model is the root of the client: which screen is active, the open connections, and
// everything the frame is drawn from.
type Model struct {
	width  int
	height int

	styles   *Styles
	icons    theme.IconSet
	registry *keymap.Registry
	keymap   *Keymap
	adapters engines.Adapters
	settings cfg.UISettings
	// The ER diagram card of each connection, by connection ID.
	diagramCards map[int]diagramCard
	// jsonTreeMode is true while cell cards open on the JSON tree.
	jsonTreeMode bool
	// The view state of each tab, pane and connection.
	tabViews        map[*app.Tab]*tabView
	paneViews       map[paneKey]*paneView
	connectionViews map[*app.Connection]*connectionView
	// paletteRecent are the ids of the palette rows run last, newest first.
	paletteRecent []string

	// The file picker of the card that is open on each connection. It is kept here
	// because it answers with commands of the draw loop.
	filePickers map[int]*filePicker

	// Configuration and theme problems listed in the palette.
	problems      []string
	themeProblems []string
	// The profile the command line named, which is opened as the client starts instead
	// of drawing the picker.
	startProfile *cfg.Profile
	// The notebook the command line named, which opens with the connection.
	startNotebook string

	screen ScreenKind
	picker pickerState
	// The settings screen.
	settingsForm *SettingsState
	// The key preset and chords of the config file, which are applied again when the AI
	// settings switch the chat off or on.
	keys cfg.KeySettings
	// The connection form, which is a screen of its own.
	form *FormState

	workspace         *app.Workspace
	fileService       *files.Service
	tabService        *tabs.Service
	connectionService *connections.Service
	profileService    *profiles.Service
	historyService    *history.Service
	activityService   *activity.Service
	settingService    *settingsservice.Service
	runService        *run.Service
	editService       *edits.Service
	resultService     *results.Service
	explorerService   *explorer.Service
	objectService     *objects.Service
	compareService    *compare.Service
	searchService     *search.Service
	diagramService    *diagram.Service
	notebookService   *notebook.Service
	builderService    *builderservice.Service
	transferService   *transfer.Service
	chatService       *chatservice.Service
	paletteService    *paletteservice.Service
	// The done or error report of the last run, kept until the next key press or click.
	outcome *tea.ProgramStatus
	// The status last sent through tmux.
	reported *tea.ProgramStatus
	search   dataSearchState

	// A question a screen without a connection asks, which holds its own answer.
	confirm *confirmState
	// The frame of the wheel drawn while something runs.
	spinnerAt int
	quitting  bool

	terminal terminalColorState
	paneState
	// The split view.
	split splitView
	// True while the side of the split view without the focus is drawn.
	drawingAside bool
	pointer      pointerState
	// What this client last put on the clipboard. A paste inside the client reads this
	// when the machine has no clipboard tool.
	clipboard string
	frame     screenFrame
	// The button of the card on show with the keyboard focus.
	buttonFocus buttonFocus
	// True while the terminal reports that its window is not focused.
	terminalBlurred bool
	// The caret cell of the where field: in its row, and in the frame.
	promptCaretCell                   int
	promptCaretRow, promptCaretColumn int
	caches                            tabCaches
	// The conversation as the chat panel draws it, kept because the scroll bounds, a jump
	// between turns and the draw itself each read the rows.
	chatRows chatPanelRows
	// What the last copy took, for the screens without a connection to report it.
	copied string
}

// NewModel builds the root of the client from what the command line and the config file
// gave.
func NewModel(client cli.Client, adapters engines.Adapters) *Model {
	loaded := client.Config
	registryOfThemes := theme.NewRegistry()
	styles := NewStyles(registryOfThemes)

	found := append([]string{}, client.Problems...)
	var themeFound []string
	recordThemeProblems := func(problems ...string) {
		found = append(found, problems...)
		themeFound = append(themeFound, problems...)
	}
	recordThemeProblems(registryOfThemes.ListBuiltInProblems()...)
	recordThemeProblems(registryOfThemes.RegisterDocuments(loaded.Themes)...)
	recordThemeProblems(loaded.Settings.ColorProblems...)
	found = append(found, loaded.Settings.Problems...)
	found = append(found, loaded.Ai.Problems...)
	recordThemeProblems(styles.ApplyColorOverrides(loaded.Settings.Colors)...)
	if loaded.Settings.Theme != "" {
		reported, applied := styles.ApplyThemeByName(loaded.Settings.Theme)
		if !applied {
			recordThemeProblems(format.DescribeUnknownTheme(loaded.Settings.Theme))
		}
		recordThemeProblems(reported...)
	}

	keys := keymap.NewRegistry()
	for _, problem := range keys.ApplyKeySettings(
		keymap.FindPreset(loaded.Keys.Preset), loaded.Keys.Choices, loaded.Ai.Enabled) {
		found = append(found, "keys: "+problem)
	}
	for _, problem := range loaded.Keys.Problems {
		found = append(found, "keys: "+problem)
	}
	applog.RecordConfigProblems(found)
	workspace := app.NewClientWorkspace(client)
	historyService := history.NewService(workspace)
	workspace.SetTimeZone(loaded.Settings.TimeZone.ResolveLocation())
	return &Model{
		width: 80, height: 24,
		styles: styles, registry: keys, keymap: NewKeymap(keys),
		icons:    theme.BuildIconSet(loaded.Settings.IconSet, loaded.Settings.IconGlyphs),
		adapters: adapters, settings: loaded.Settings,
		keys:          loaded.Keys,
		problems:      found,
		themeProblems: themeFound,
		screen:        ScreenPickingProfile, workspace: workspace,
		fileService: files.NewService(workspace), tabService: tabs.NewService(workspace),
		connectionService: connections.NewService(workspace), runService: run.NewService(workspace),
		profileService: profiles.NewService(workspace, adapters), historyService: historyService,
		activityService: activity.NewService(workspace), settingService: settingsservice.NewService(workspace),
		paletteRecent: historyService.ListRecentCommands(),
		editService:   edits.NewService(workspace), resultService: results.NewService(workspace),
		explorerService: explorer.NewService(workspace), objectService: objects.NewService(workspace),
		compareService: compare.NewService(workspace), searchService: search.NewService(workspace),
		diagramService: diagram.NewService(workspace), notebookService: notebook.NewService(workspace),
		builderService: builderservice.NewService(workspace), transferService: transfer.NewService(workspace),
		chatService:    chatservice.NewService(workspace),
		paletteService: paletteservice.NewService(workspace),
		picker: pickerState{
			password: app.NewEditorBuffer("", 0), filter: app.NewEditorBuffer("", 0),
		},
		// A theme that follows the terminal has no colours until the terminal returns, so
		// the first frame waits for it.
		terminal: newTerminalColorState(styles.FollowsTerminal()),
	}
}

// OpenAtStart names the profile the client connects to as it opens.
func (model *Model) OpenAtStart(profile cfg.Profile) {
	model.startProfile = &profile
	model.focusProfile(profile.Name)
}

// OpenNotebookAtStart opens this notebook file once the connection is open.
func (model *Model) OpenNotebookAtStart(path string) {
	model.startNotebook = path
}

// Init asks the terminal for its own colours, so a theme that follows the terminal is drawn
// in them at once.
func (model *Model) Init() tea.Cmd {
	commands := []tea.Cmd{
		// A terminal that reports a change of its own theme is asked to do so, which
		// costs one sequence and returns the moment the user switches light and dark.
		tea.Raw(ansi.SetMode(ansi.ModeLightDark)),
		func() tea.Msg { return tea.RequestBackgroundColor() },
		func() tea.Msg { return tea.RequestForegroundColor() },
		RequestTerminalPalette(),
		waitForTerminalColors(),
		tick(spinnerFrameWait),
	}
	if model.startProfile != nil {
		if _, opening := model.chooseProfile(*model.startProfile); opening != nil {
			commands = append(commands, opening)
		}
	}
	return tea.Batch(commands...)
}

// dashboardRefreshWait is the interval between dashboard reads.
const dashboardRefreshWait = 2 * time.Second

// refreshDashboard reads the server again where the dashboard is open and the last answer
// has gone stale. A read that is already on its way is left to land.
func (model *Model) refreshDashboard(now time.Time) tea.Cmd {
	connection := model.Active()
	if connection == nil || model.screen != ScreenWorking {
		return nil
	}
	overlay := &connection.Overlay
	if overlay.Kind != app.OverlayActivity || overlay.View.Reading {
		return nil
	}
	if now.Sub(overlay.Server.ReadAt) < dashboardRefreshWait {
		return nil
	}
	overlay.View.Reading = true
	return model.readActivity(connection, readRefresh)
}

// resolveTickWait returns how long until the next wake. A wheel that turns needs a frame ten
// times a second; a client with nothing to wait for needs only to take a report off the bar.
func (model *Model) resolveTickWait() time.Duration {
	if model.isWaitingForSomething() {
		return spinnerFrameWait
	}
	return restingWait
}

// isWaitingForSomething is true while any wheel on screen has something to turn for.
func (model *Model) isWaitingForSomething() bool {
	if model.screen == ScreenConnecting {
		return true
	}
	if model.form != nil && model.form.Test == TestRunning {
		return true
	}
	for _, connection := range model.workspace.ListConnections() {
		if connection.Catalog.Loading || connection.Health == app.HealthReconnecting {
			return true
		}
		if connection.Chat != nil && connection.Chat.IsStreaming() {
			return true
		}
		if _, writing := connection.FindWrite(); writing {
			return true
		}
		for _, tab := range connection.Tabs {
			if tab.ViewData.Kind == app.DataLoading || tab.Results.IsRunning() ||
				tab.Results.IsCounting() {
				return true
			}
		}
	}
	return false
}

// Active returns the connection on screen, and nothing before the first one opens.
func (model *Model) Active() *app.Connection { return model.workspace.FindShownConnection() }

// ActiveID returns the id of the connection on screen.
func (model *Model) ActiveID() int { return model.workspace.FindShownConnectionID() }

// tabKey is a tab ID paired with its connection ID.
type tabKey struct {
	connection int
	tab        int
}

// buildTabKey names the tab of that connection, for everything kept per tab.
func (model *Model) buildTabKey(connection *app.Connection, tab *app.Tab) tabKey {
	return tabKey{connection: model.workspace.FindConnectionID(connection), tab: tab.ID}
}

// forgetClosedTabs clears cached data for closed tabs and connections.
func (model *Model) forgetClosedTabs() {
	model.caches.forgetClosed(model.isTabOpen)
	model.forgetClosedViews()
}

// findConnection returns the connection of that id, and its position.
func (model *Model) findConnection(id int) (*app.Connection, int, bool) {
	return model.workspace.FindConnection(id)
}

// Update reads one message and returns the work it asks for. It holds the lock of every
// connection while it runs.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	defer model.lockConnections()()
	switch message.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		model.outcome = nil
	}
	next, command := model.readMessage(message)
	if open := model.openActiveTabSession(); open != nil {
		command = tea.Batch(command, open)
	}
	model.settleSplitView()
	if read := model.readShownSides(); read != nil {
		command = tea.Batch(command, read)
	}
	switch message.(type) {
	case tea.MouseMotionMsg, tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
		if shape := model.followPointerShape(); shape != nil {
			command = tea.Batch(command, shape)
		}
	}
	if report := model.reportProgramStatus(); report != nil {
		if model.quitting {
			command = tea.Sequence(report, command)
		} else {
			command = tea.Batch(command, report)
		}
	}
	return next, command
}

// readMessage reads one message and returns the work it asks for.
func (model *Model) readMessage(message tea.Msg) (tea.Model, tea.Cmd) {
	// Only a move of the pointer that changes nothing holds the frame, and it says so
	// itself, so every other message draws again.
	model.frame.held = false

	switch held := message.(type) {
	case tea.MouseClickMsg:
		return model.readMouse(held)

	case tea.MouseWheelMsg:
		return model.readMouseWheel(held)

	case tea.MouseMotionMsg:
		return model.readMouseMotion(held)

	case tea.MouseReleaseMsg:
		return model.readMouseRelease(held)

	case tea.KeyPressMsg:
		model.frame.pointerIdle = true
		return model.readKey(held.Key())

	case serviceDoneMsg:
		return model, held.finish()

	case externalEditorDoneMsg:
		return model.readExternalEditorDone(held)

	case coreEventMsg:
		return model.readCoreEvent(held.event)

	// The terminal reports a paste of its own as one message, whatever key the user pressed
	// for it, so the whole of the text lands in the buffer in one edit.
	case tea.PasteMsg:
		model.frame.pointerIdle = true
		return model.readPaste(held.Content)
	}

	for _, read := range []func(tea.Msg) (tea.Model, tea.Cmd, bool){
		model.readTerminalMessage, model.readConnectionMessage,
		model.readFormPickerMessage,
		model.readSettingsPickerMessage,
		model.readPickerMessage,
	} {
		if held, command, taken := read(message); taken {
			return held, command
		}
	}
	return model, nil
}

// readTerminalMessage reads a message of the terminal: its size, its colours, its focus and
// the beats of the clock.
func (model *Model) readTerminalMessage(message tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch held := message.(type) {
	case tea.WindowSizeMsg:
		model.width, model.height = held.Width, held.Height
		return model, nil, true

	case terminalColorsWaitedMsg:
		model.terminal.waiting = false
		return model, nil, true

	// The ground and the ink arrive on their own where the terminal reports a change of
	// its theme, and the slots of its palette change with them, so those are asked for
	// again whenever one of these is new.
	case tea.BackgroundColorMsg:
		if !model.terminal.keepGround(held.Color) {
			return model, nil, true
		}
		model.applyTerminalColors()
		return model, model.askTerminalPaletteAgain(), true

	case tea.ForegroundColorMsg:
		if !model.terminal.keepInk(held.Color) {
			return model, nil, true
		}
		model.applyTerminalColors()
		return model, model.askTerminalPaletteAgain(), true

	// A palette slot arrives in an answer no message of the engine covers, so the raw
	// sequence is read here.
	case uv.UnknownOscEvent:
		slot, reported, answered := readPaletteAnswer(held)
		if !answered || !model.terminal.keepSlot(slot, reported) {
			return model, nil, true
		}
		model.applyTerminalColors()
		return model, nil, true

	// A wake carries no work: it is asked for so a mark that has run out is taken off the
	// frame at the moment it runs out, and not at the next turn of the wheel.
	case wakeMsg:
		return model, model.continueAnimation(), true

	case settingsLogTickMsg:
		return model, model.keepLogTick(), true

	case tea.FocusMsg:
		model.terminalBlurred = false
		return model, nil, true

	case tea.BlurMsg:
		model.terminalBlurred = true
		return model, nil, true

	case tickMsg:
		model.spinnerAt++
		noticeDropped := false
		for _, connection := range model.workspace.ListConnections() {
			hadNotice := connection.Notice != nil
			connection.DropStaleNotice(time.Time(held))
			if hadNotice && connection.Notice == nil {
				noticeDropped = true
			}
		}
		refresh := model.refreshDashboard(time.Time(held))
		if !noticeDropped && refresh == nil && !model.needsTickRedraw() {
			model.frame.held = true
		}
		return model, tea.Batch(
			tick(model.resolveTickWait()), model.askTerminalAgain(time.Time(held)),
			refresh), true
	}
	return model, nil, false
}

// needsTickRedraw is true while a resting clock tick can change what is on screen.
func (model *Model) needsTickRedraw() bool {
	if model.isWaitingForSomething() {
		return true
	}
	connection := model.Active()
	if model.screen != ScreenWorking || connection == nil {
		return false
	}
	switch connection.Overlay.Kind {
	case app.OverlayActivity, app.OverlayAiChats, app.OverlayHistory:
		return true
	}
	return model.readConnectionView(connection).sidebarVisible &&
		connection.Tree.Expanded[present.RecentID] && len(connection.Marks.Recent) > 0
}

// readConnectionMessage reads an answer about a connection: its opening, its health, its
// transaction and its sessions.
func (model *Model) readConnectionMessage(message tea.Msg) (tea.Model, tea.Cmd, bool) {
	var next tea.Model
	var command tea.Cmd
	switch held := message.(type) {
	case healthDueMsg:
		next, command = model.readHealthDue(held)
	case checkDueMsg:
		next, command = model.readCheckDue(held)
	default:
		return model, nil, false
	}
	return next, command, true
}

// applyTerminalColors hands the theme what the terminal reported about itself.
func (model *Model) applyTerminalColors() {
	model.styles.ApplyTerminalColors(model.terminal.describe())
	if model.terminal.hasEvery() {
		model.terminal.waiting = false
	}
}

// askTerminalPaletteAgain asks for the sixteen slots again. The terminal reports a change of
// its ground or its ink on its own, and its palette changes with them.
func (model *Model) askTerminalPaletteAgain() tea.Cmd {
	if !model.styles.FollowsTerminal() {
		return nil
	}
	return RequestTerminalPalette()
}

// askTerminalAgain asks the terminal for its colours again while it has not answered for all
// of them, with the wait doubled after each ask. A window the compositor stopped drawing
// returns nothing, and it must not keep the standard palette once it is drawn again.
func (model *Model) askTerminalAgain(now time.Time) tea.Cmd {
	if !model.styles.FollowsTerminal() {
		return nil
	}
	// Every colour has arrived. A terminal reports a switch of its own theme, and reports
	// nothing at all when its palette is edited, so the colours are read again on a slow
	// beat. An answer that names the colour already held repaints nothing.
	if model.terminal.hasEvery() {
		if !model.terminal.takeWatch(now) {
			return nil
		}
		return requestTerminalColors()
	}
	if !model.terminal.takeAsk() {
		return nil
	}
	return requestTerminalColors()
}

func requestTerminalColors() tea.Cmd {
	return tea.Batch(
		func() tea.Msg { return tea.RequestBackgroundColor() },
		func() tea.Msg { return tea.RequestForegroundColor() },
		RequestTerminalPalette(),
	)
}

// View draws the frame: the title bar, the screen, and the status bar under it. It holds the
// lock of every connection while it draws.
//
// The ground of the terminal itself is left alone. Every cell of the frame carries its own
// ground, and a client that painted the terminal would read its own colour back when it asks
// the terminal what ground it has.
func (model *Model) View() tea.View {
	defer model.lockConnections()()
	if model.terminal.waiting {
		// Nothing is drawn until the colours are known, so a theme that follows the terminal
		// is never drawn first in the standard palette and then in the colours of the
		// terminal.
		view := tea.NewView("")
		view.AltScreen = true
		return view
	}
	// Only the pointer moved while the frame is held, so the frame it drew still stands and
	// only the marks laid over it can have changed.
	drawn := model.frame.needsDraw()
	if drawn {
		model.frame.text = model.render()
	}
	// The pointer is read against the frame that is on screen, so the mark stands on what
	// the reader sees rather than on what was there before.
	marks := viewMarks{
		selection: model.pointer.selection,
		pressed:   model.frame.pressed,
		lit:       model.frame.isFlashing(),
		armed:     model.frame.armed,
		held:      model.frame.isHoldingKey(),
	}
	if !model.frame.pointerIdle {
		marks.hover = model.resolveHover(model.frame.pointerX, model.frame.pointerY)
	}
	if drawn || model.frame.needsPaint(marks) {
		model.frame.keepMarks(marks)
		model.frame.shown = model.paintDragGhost(model.paintPressedKey(model.paintHover(
			model.paintLanding(model.paintDragPlaceholder(
				model.paintDropZone(model.paintSelection(model.frame.text)))))))
	}
	view := tea.NewView(model.frame.shown)
	view.AltScreen = true
	// Every move is reported, not only a drag, so the frame marks what the pointer stands
	// on. A move that changes nothing is answered with the frame already on screen.
	view.MouseMode = tea.MouseModeAllMotion
	view.ReportFocus = true
	view.WindowTitle = model.windowTitle()
	if !insideTmux {
		view.ProgramStatus = model.resolveProgramStatus()
	}
	return view
}

// windowTitle names the connection on screen, so a terminal tab says which server it is on.
func (model *Model) windowTitle() string {
	connection := model.Active()
	if connection == nil {
		return "masume"
	}
	return "masume · " + connection.Profile().Name
}

// readTextToCopy returns what `Ctrl+C` would copy: the cells the pointer was dragged over,
// or the text the editor holds selected. It reports whether there is anything to copy.
func (model *Model) readTextToCopy() (string, bool) {
	if written := model.readSelectedText(model.frame.text); written != "" {
		return written, true
	}
	connection := model.Active()
	if model.screen != ScreenWorking || connection == nil {
		return "", false
	}
	if connection.Overlay.IsOpen() {
		if draft := connection.Overlay.Draft; draft != nil && draft.HasSelection() {
			return draft.Selection(), true
		}
		return "", false
	}
	tab := connection.Active()
	if tab == nil || !tab.Editor.HasSelection() {
		return "", false
	}
	return tab.Editor.Selection(), true
}

// holdsSelection is true while text stands selected that is not on the clipboard already, so
// `Ctrl+C` copies it and the press after that quits. The drag over the cells of the frame and
// the caret of the editor are the two places a selection lives, so it is read from them
// rather than kept beside them.
func (model *Model) holdsSelection() bool {
	written, copies := model.readTextToCopy()
	return copies && written != model.clipboard
}

// copySelection puts the text on the clipboard and says what it took. The editor keeps its
// selection, so the keys that work on one still reach it.
func (model *Model) copySelection(written string) tea.Cmd {
	model.pointer.selection = screenSelection{}
	model.copied = describeCopied(written)
	if connection := model.Active(); connection != nil {
		connection.Show(model.copied)
	}
	return model.keepOnClipboard(written)
}

// keepOnClipboard puts the text on the system clipboard, and keeps a copy of it so a paste
// inside the client has something to write when the machine has no clipboard tool.
func (model *Model) keepOnClipboard(written string) tea.Cmd {
	model.clipboard = written
	return tea.Batch(tea.SetClipboard(written), writeSystemClipboard(written))
}

// The clipboard of the machine. A test writes its own.
var (
	hasClipboard   = clip.Available
	readClipboard  = clip.Read
	writeClipboard = clip.Write
)

// writeSystemClipboard puts the text on the system clipboard away from the draw loop.
func writeSystemClipboard(written string) tea.Cmd {
	if !hasClipboard() {
		return nil
	}
	return func() tea.Msg {
		_ = writeClipboard(written)
		return nil
	}
}

// readKey returns what one press does on the screen that is active.
func (model *Model) readKey(key tea.Key) (tea.Model, tea.Cmd) {
	// Ctrl+C copies while something is selected, and quits when there is none.
	if key.Mod.Contains(uv.ModCtrl) && key.Code == 'c' {
		if written, copies := model.readTextToCopy(); copies && written != model.clipboard {
			return model, model.copySelection(written)
		}
		// Quitting here would drop the connections the open question is asking about.
		if model.confirm != nil {
			return model, nil
		}
		return model, model.quitOrAsk()
	}

	if model.confirm != nil {
		return model.readConfirmKey(key)
	}

	switch model.screen {
	case ScreenPickingProfile:
		return model.readPickerKey(key)
	case ScreenPromptingPassword:
		return model.readPasswordKey(key)
	case ScreenConnecting:
		// Escape closes what is open, here the wait for a server, whatever the key that
		// closes a card is bound to.
		if key.Code == tea.KeyEscape ||
			model.keymap.BindsKey(key, cfg.ScopeDialog, keymap.ActionClose) {
			model.profileService.DropConnect()
			model.screen = ScreenPickingProfile
			return model, nil
		}
		return model, nil
	case ScreenEditingConnection:
		return model.readFormKey(key)
	case ScreenSettings:
		return model.readSettingsKey(key)
	case ScreenWorking:
		return model.readWorkspaceKey(key)
	}
	return model, nil
}

// quitOrAsk ends the client, and puts the questions about work that is not written first.
func (model *Model) quitOrAsk() tea.Cmd {
	return runService(model.connectionService.Quit, func(outcome app.Outcome) tea.Cmd {
		return model.readQuitOutcome(app.Question{}, outcome)
	})
}

// readQuitOutcome draws the next question of the quit, shows its problem, or ends the client.
// A problem of the question about the connections opens the picker with the reason.
func (model *Model) readQuitOutcome(answered app.Question, outcome app.Outcome) tea.Cmd {
	if outcome.Problem != "" {
		if answered.Topic == connections.SaveProfilesTopic {
			model.picker.problem = outcome.Problem
			model.screen = ScreenPickingProfile
		} else if connection := model.Active(); connection != nil {
			connection.ShowError(outcome.Problem)
		}
		return nil
	}
	if question := outcome.Question; question != nil {
		return model.askQuitQuestion(*question)
	}
	if !outcome.Done {
		return nil
	}
	model.quitting = true
	return model.shutDown()
}

// askQuitQuestion draws a question of the quit: a confirm question as the card of the client,
// and a question of several answers as a card of the connection on show, on the working
// screen.
func (model *Model) askQuitQuestion(question app.Question) tea.Cmd {
	workspace := model.workspace
	answer := func(choice string) tea.Cmd {
		return runService(func() app.Outcome {
			return workspace.Answer(question.ID, app.Answer{Choice: choice})
		}, func(outcome app.Outcome) tea.Cmd {
			return model.readQuitOutcome(question, outcome)
		})
	}
	if question.Kind == app.ChoiceQuestion {
		connection := model.Active()
		if connection == nil {
			return answer("")
		}
		model.screen = ScreenWorking
		workspace.DropQuestion(workspace.FindConnectionID(connection))
		return model.openQuestion(connection, question, func(chosen app.Answer) tea.Cmd {
			return answer(chosen.Choice)
		})
	}
	yes, _ := question.FindChoice(app.AnswerYes)
	no, _ := question.FindChoice(app.AnswerNo)
	model.confirm = &confirmState{
		Title: " " + question.Title + " ", Body: question.Body,
		Yes: yes.Label, No: no.Label, Destructive: question.Destructive,
		Answer: func(confirmed bool) tea.Cmd {
			if confirmed {
				return answer(app.AnswerYes)
			}
			return answer(app.AnswerNo)
		},
		Cancel: func() tea.Cmd { return answer("") },
	}
	if _, commits := question.FindChoice(app.AnswerCommit); commits {
		model.confirm.Commit = func() tea.Cmd { return answer(app.AnswerCommit) }
	}
	return nil
}

// coreEventMsg is an event of the core.
type coreEventMsg struct {
	event app.Event
}

// readCoreEvent shows the events of a run.
func (model *Model) readCoreEvent(event app.Event) (tea.Model, tea.Cmd) {
	return model, model.readRunEvent(event)
}

// lockConnections takes the lock of every open connection, and returns the function that
// gives the locks back.
func (model *Model) lockConnections() func() {
	held := model.workspace.ListConnections()
	for _, connection := range held {
		connection.Lock()
	}
	return func() {
		for _, connection := range held {
			connection.Unlock()
		}
	}
}

// shutDown closes every connection and the history file, and ends the program. The tabs
// are written first, and in the sequence, so the last change a press made is in the file
// before the program ends.
func (model *Model) shutDown() tea.Cmd {
	commands := make([]tea.Cmd, 0, 2*model.workspace.CountConnections()+1)
	for _, connection := range model.workspace.ListConnections() {
		// A chat still asking the model holds the session the close below ends.
		connection.Chat.Stopped()
		connection.StopRuns()
		commands = append(commands, model.saveWorkspace(connection))
	}
	service := model.connectionService
	commands = append(commands, func() tea.Msg {
		service.CloseAll()
		return nil
	}, tea.Quit)
	return tea.Sequence(commands...)
}

// refreshOpenConnection brings up the connection this profile already holds, and reads its
// object tree again. The picker names a profile, not a connection, so the list must not grow
// a second row for one that is open. It reports whether the profile was open.
func (model *Model) refreshOpenConnection(profile cfg.Profile) (tea.Cmd, bool) {
	for at, connection := range model.workspace.ListConnections() {
		if connection.Profile().Name != profile.Name {
			continue
		}
		model.workspace.ShowConnectionAt(at)
		model.picker.problem = ""
		model.screen = ScreenWorking
		connection.Catalog.Loading = true
		return model.readCatalog(connection, announceCatalogRead), true
	}
	return nil, false
}

// chooseProfile opens the profile, and asks for a password first where only the user can
// give one.
func (model *Model) chooseProfile(profile cfg.Profile) (tea.Model, tea.Cmd) {
	if command, open := model.refreshOpenConnection(profile); open {
		return model, command
	}
	model.picker.problem = ""
	if cfg.NeedsPasswordPrompt(profile) {
		model.picker.askPassword(profile)
		model.screen = ScreenPromptingPassword
		return model, nil
	}
	model.picker.pending = profile
	model.screen = ScreenConnecting
	return model, model.connectProfile(profiles.ConnectRequest{Name: profile.Name})
}

// connectProfile opens a connection with the profiles service.
func (model *Model) connectProfile(request profiles.ConnectRequest) tea.Cmd {
	service := model.profileService
	return runService(func() profiles.ConnectView {
		return service.Connect(request)
	}, func(view profiles.ConnectView) tea.Cmd {
		return model.readConnectView(request, view)
	})
}

// readConnectView shows the connection the profiles service opened, or why it did not open.
// A user who left the screen is not thrown back onto it, and the answer for a profile that
// is no longer the one being waited for is dropped with its connection.
func (model *Model) readConnectView(request profiles.ConnectRequest, view profiles.ConnectView) tea.Cmd {
	if view.Dropped {
		return nil
	}
	if model.screen != ScreenConnecting || !model.picker.waitsFor(request.Name) {
		if view.ConnectionID == 0 {
			return nil
		}
		service := model.profileService
		return func() tea.Msg {
			service.DropConnection(view.ConnectionID)
			return nil
		}
	}
	model.picker.keepInKeyring = false
	switch {
	case view.Problem != "":
		model.picker.problem = view.Problem
		model.screen = ScreenPickingProfile
		return nil
	case view.NeedsPassword:
		model.picker.askPassword(model.picker.pending)
		model.screen = ScreenPromptingPassword
		return nil
	}
	connection, _, found := model.workspace.FindConnection(view.ConnectionID)
	if !found {
		return nil
	}
	model.screen = ScreenWorking
	commands := []tea.Cmd{
		model.readSavedMarks(connection),
		model.readCatalog(connection, quietCatalogRead),
		scheduleHealthCheck(view.ConnectionID, connection.Profile().Keepalive),
	}
	// A restored tab reads what it describes the first time it is shown.
	if _, command := model.readWhenShown(connection); command != nil {
		commands = append(commands, command)
	}
	// The notebook of the command line opens with the connection, and runs no cell.
	if model.startNotebook != "" {
		commands = append(commands, model.openNotebookFile(connection, model.startNotebook, false))
		model.startNotebook = ""
	}
	return tea.Batch(commands...)
}

// readHealthDue asks the server whether it still answers with the connections service, and
// arranges the next check.
func (model *Model) readHealthDue(due healthDueMsg) (tea.Model, tea.Cmd) {
	if _, _, found := model.findConnection(due.ConnectionID); !found {
		return model, nil
	}
	service := model.connectionService
	return model, runService(func() time.Duration {
		return service.CheckHealth(due.ConnectionID)
	}, func(wait time.Duration) tea.Cmd {
		return scheduleHealthCheck(due.ConnectionID, wait)
	})
}

// showHistory reads the statements that ran on the profile of a connection with the history
// service, and opens the history card.
func (model *Model) showHistory(connection *app.Connection) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.historyService
	return runService(func() app.Overlay {
		return app.Overlay{
			Kind: app.OverlayHistory, Entries: service.ListHistory(id, historyLimit),
			Draft: app.NewEditorBuffer("", 0),
		}
	}, func(overlay app.Overlay) tea.Cmd {
		if _, _, open := model.workspace.FindConnection(id); open {
			connection.Open(overlay)
		}
		return nil
	})
}

// showSaved reads the saved statements of the profile of a connection with the history
// service, and opens the saved queries card.
func (model *Model) showSaved(connection *app.Connection) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.historyService
	return runService(func() []app.SavedRow {
		return service.ListSavedRows(id)
	}, func(rows []app.SavedRow) tea.Cmd {
		if _, _, open := model.workspace.FindConnection(id); open {
			connection.Open(app.Overlay{Kind: app.OverlaySaved, Saved: rows, Draft: app.NewEditorBuffer("", 0)})
		}
		return nil
	})
}

// readActivityAnswer draws what the server is doing. A refresh replaces what the read
// answered and keeps what the reader did to the card.
func (model *Model) readActivityAnswer(connectionID int, refresh bool, answered activity.Reading) tea.Cmd {
	connection, _, found := model.findConnection(connectionID)
	if !found {
		return nil
	}
	held := connection.Overlay
	open := held.Kind == app.OverlayActivity
	if answered.Problem != "" {
		if open {
			held.View.Reading = false
			connection.Overlay = held
		}
		if !refresh {
			connection.ShowError(answered.Problem)
		}
		return nil
	}
	// A refresh whose card was closed would otherwise open it again under the reader.
	if refresh && !open {
		return nil
	}

	drawn := app.Overlay{Kind: app.OverlayActivity, Sessions: answered.Sessions, Server: answered.Server}
	if open {
		drawn.List = held.List
		drawn.View = held.View
		drawn.Draft = held.Draft
		// The reading being replaced is what the next rate is measured against, and is
		// kept only where both readings carry the counters.
		if held.Server.HasLoad && drawn.Server.HasLoad {
			drawn.View.Previous = held.Server.Load
			drawn.View.PreviousAt = held.Server.ReadAt
			drawn.View.HasPrevious = true
		}
	}
	drawn.View.Reading = false
	// The sessions come back in a new order on every refresh, so the cursor follows the
	// session it stood on.
	drawn.List.Cursor = followSessionCursor(filterActivitySessions(held),
		held.List.Cursor, filterActivitySessions(drawn))
	connection.Overlay = drawn
	return nil
}
