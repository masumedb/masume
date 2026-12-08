package tui

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// titleBarRows is the row the title bar takes over every screen. A renderer that places
// something on the frame of a screen counts from under it.
const titleBarRows = 1

// render draws the frame, clamps view offsets, and records hit boxes.
func (model *Model) render() string {
	model.forgetClosedTabs()
	// Every key a renderer draws as a word, and every scroll bar it draws, it records here,
	// so the frame is walked once and a press finds what it landed on.
	model.layout.buttons = nil
	model.layout.scrollbars = nil
	model.layout.selectionBlocks = nil

	// The rows the title bar and the status bar take, whatever the screen is.
	body := max(model.height-2, 1)

	var middle []string
	switch model.screen {
	case ScreenWorking:
		middle = model.renderWorkspace(body)
	case ScreenPickingProfile:
		middle = model.centerCard(model.renderPicker(), body)
	case ScreenPromptingPassword:
		middle = model.centerCard(model.renderPassword(), body)
	case ScreenEditingConnection:
		middle = model.centerCard(model.renderForm(), body)
	case ScreenSettings:
		middle = model.renderSettingsOver(body)
	case ScreenConnecting:
		middle = model.styles.CenterRowsOn(model.renderConnecting(), model.width, body)
	}

	// A question a screen without a connection asks is drawn over it.
	if model.confirm != nil {
		model.layout.buttons = nil
		model.layout.scrollbars = nil
		cardWidth := layout.ResolveCardWidth(64, 36, model.width)
		buttons := model.measureButtonRow(model.buildConfirmButtons(model.confirm)) + 4
		cardWidth = max(cardWidth, min(buttons, model.width))
		card := model.drawCard(func() string {
			return model.renderCard(model.confirm.Title, cardWidth,
				model.buildConfirmLines(model.confirm, cardWidth), model.confirm.Destructive)
		})
		left := roundHalfUp(model.width - measureStyledWidth(card))
		top := roundHalfUp(body - len(strings.Split(card, "\n")))
		model.keepCardBlock(card, left, titleBarRows+top)
		for at := range model.layout.buttons {
			model.layout.buttons[at].row += titleBarRows + top
			model.layout.buttons[at].from += left
			model.layout.buttons[at].to += left
			model.layout.buttons[at].keyTo += left
		}
		theme := model.styles.Theme
		middle = placeOver(dimRows(middle, theme.Faint, theme.Background), card, left, top,
			theme.Background)
	}

	rows := make([]string, 0, len(middle)+2)
	rows = append(rows, model.renderTitleBar())
	rows = append(rows, middle...)
	rows = append(rows, model.renderScreenStatusBar())
	return strings.Join(rows, "\n")
}

// renderSettingsOver draws the settings over the workspace, the way every card is drawn, so
// the panes keep standing around it. A client with no connection open has no workspace to
// draw, and the card stands on the ground of the screen.
func (model *Model) renderSettingsOver(body int) []string {
	frame := model.renderWorkspace(body)
	// The settings own the pointer while they are open, so the keys and the bars of the
	// panes behind them are dropped.
	model.layout.buttons = nil
	model.layout.scrollbars = nil
	card := model.drawCard(model.renderSettings)
	if len(frame) == 0 {
		return model.centerCard(card, body)
	}
	rows := strings.Split(card, "\n")
	left := roundHalfUp(model.width - measureStyledWidth(card))
	top := roundHalfUp(body - len(rows))
	model.keepCardBlock(card, left, titleBarRows+top)
	theme := model.styles.Theme
	return placeOver(dimRows(frame, theme.Faint, theme.Background), card, left, top,
		theme.Background)
}

// renderConnecting draws the line that says which server the client is waiting for.
func (model *Model) renderConnecting() string {
	return model.styles.Accent().Render(
		readSpinnerFrame(model.spinnerAt) + " connecting to " + model.picker.pending.Name)
}

// spinnerFrames is the wheel drawn while something runs.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func readSpinnerFrame(at int) string {
	return spinnerFrames[at%len(spinnerFrames)]
}

// showSecondsFrom is the wait below which the seconds are not shown.
const showSecondsFrom = time.Second

// describeElapsed writes how long a wait has run, and nothing for a wait that just began.
func describeElapsed(since time.Time) string {
	if since.IsZero() {
		return ""
	}
	elapsed := time.Since(since)
	if elapsed < showSecondsFrom {
		return ""
	}
	return " " + strconv.Itoa(int(elapsed.Seconds())) + "s"
}

// renderThinkingLine draws a spinner, activity label, and elapsed time.
func (model *Model) renderThinkingLine(label string, since time.Time, ground color.Color) string {
	theme := model.styles.Theme
	text := label
	if !strings.HasSuffix(text, "…") {
		text += "…"
	}
	return paintText(theme.Accent, ground, readSpinnerFrame(model.spinnerAt)+" ") +
		paintText(theme.Muted, ground, text+describeElapsed(since))
}

// buildConfirmLines returns the rows of a question. A card holds one string per row, so a
// body of several lines is split into them and each one is wrapped to the width of the card.
// The last row has the buttons, counted from the card.
func (model *Model) buildConfirmLines(held *confirmState, cardWidth int) []string {
	inner := max(cardWidth-4, 1)
	theme := model.styles.Theme
	lines := []string{}
	for line := range strings.SplitSeq(held.Body, "\n") {
		for _, row := range layout.WrapWords(line, inner) {
			lines = append(lines, paintText(theme.Text, theme.Panel, row))
		}
	}
	lines = model.fitCardLines(append(lines, "", ""), inner)
	buttons := model.buildConfirmButtons(held)
	lines[len(lines)-1] = model.renderButtonRow(buttons, resolveConfirmStart(held, len(buttons)),
		cardBodyRow+len(lines)-1, cardBodyColumn)
	return lines
}

// buildConfirmButtons returns the answers of a question.
func (model *Model) buildConfirmButtons(held *confirmState) []cardButton {
	yes, no := held.Yes, held.No
	if yes == "" {
		yes = "yes"
	}
	if no == "" {
		no = "no"
	}
	yesButton := model.buildCardButton(cfg.ScopeDialog, keymap.ActionAnswerYes, yes)
	noButton := model.buildCardButton(cfg.ScopeDialog, keymap.ActionAnswerNo, no)
	yesButton.destructive = held.Destructive
	if held.Commit != nil {
		commit := model.buildCardButton(cfg.ScopeGlobal, keymap.ActionCommitTransaction, "commit and quit")
		commit.primary = true
		return []cardButton{commit, yesButton, noButton}
	}
	yesButton.primary = true
	return []cardButton{yesButton, noButton}
}

// resolveConfirmStart returns the button of a question with the keyboard focus when it opens:
// the last answer for a destructive question, the first for any other.
func resolveConfirmStart(held *confirmState, count int) int {
	if held.Destructive {
		return count - 1
	}
	return 0
}

// confirmCardChrome is the rows a question takes beside its body: the title bar, the status
// bar, the two borders of the card and the two blank rows inside it.
const confirmCardChrome = 6

// fitCardLines cuts a question to the rows the screen holds and counts the rows it cut. The
// blank row and the key row at the end always stay.
func (model *Model) fitCardLines(lines []string, inner int) []string {
	room := model.height - confirmCardChrome
	if room < 4 || len(lines) <= room {
		return lines
	}
	kept := room - 3
	held := append([]string{}, lines[:kept]...)
	held = append(held, model.styles.Muted().Render(present.TruncateText(
		format.FormatCountOf(int64(len(lines)-2-kept), "more row", "more rows"), inner)))
	return append(held, lines[len(lines)-2:]...)
}

// The title bar shortcuts.
var titleBarShortcuts = []struct {
	id    keymap.ActionID
	label string
	// The glyph the key carries, or nothing for a key that needs none.
	icon cfg.IconKind
}{
	{id: keymap.ActionShowPalette, label: "palette"},
	{id: keymap.ActionShowHelp, label: "help"},
	{id: keymap.ActionShowAiChat, label: "ask AI", icon: cfg.IconAi},
}

// The application logo and spacing.
const (
	logoGlyph = "升目"
	logoGap   = "   "
)

// renderTitleBar draws the top bar: the active connection on the left, the global keys on the
// right.
func (model *Model) renderTitleBar() string {
	theme := model.styles.Theme
	connection := model.Active()

	// A production connection colours the whole bar, and not only the word. The word is
	// read by a user who looks for it, but the bar is seen from across the room.
	onProduction := connection != nil &&
		connection.Profile().Environment == cfg.EnvironmentProd
	ground := theme.Header
	if onProduction {
		ground = theme.EnvProd
	}

	// Every colour of the bar becomes one ink while it is a warning. With its own accents
	// the bar would look like parts on a red ground, not like one warning.
	lead := theme.Accent
	follow := theme.Muted
	if onProduction {
		lead = model.styles.InkOn(theme.EnvProd)
		follow = lead
	}
	logoInk := theme.AccentAlt
	if onProduction {
		logoInk = lead
	}
	name := paintBoldText(logoInk, ground, logoGlyph+" ") +
		paintBoldText(lead, ground, "masume")
	if connection == nil {
		return model.styles.RenderStrip(ground, model.width, name, "")
	}

	profile := connection.Profile()
	// A state mark keeps its own colour, unless the whole bar is one warning already.
	resolveMarkInk := func(held color.Color) color.Color {
		if onProduction {
			return model.styles.InkOn(theme.EnvProd)
		}
		return held
	}

	var text strings.Builder
	text.WriteString(name)
	writeTextOn(&text, follow, ground, logoGap)
	wrote := false
	writeSep := func() {
		if wrote {
			writeTextOn(&text, follow, ground, hintSeparator)
		}
		wrote = true
	}
	if profile.Name != "" {
		writeSep()
		nameInk := theme.Text
		if held := theme.FindProfileColor(profile.Color); held != nil {
			nameInk = held
		}
		if profile.Icon != "" {
			writeTextOn(&text, resolveMarkInk(nameInk), ground,
				model.describeProfileIcon(profile.Icon)+" ")
		}
		writeTextOn(&text, resolveMarkInk(nameInk), ground, format.SafeText(profile.Name))
	}
	if profile.Environment != "" {
		writeSep()
		writeTextOn(&text, resolveMarkInk(model.styles.EnvironmentColor(profile.Environment)),
			ground, string(profile.Environment))
	}
	if profile.AccessMode == cfg.AccessReadOnly {
		writeSep()
		writeTextOn(&text, resolveMarkInk(theme.Warning), ground, "RO")
	}
	engine := string(profile.Engine)
	if version := strings.TrimSpace(format.SafeText(connection.Session.Describe().ServerVersion)); version != "" {
		engine += " " + version
	}
	if engine != "" {
		writeSep()
		writeTextOn(&text, follow, ground, engine)
	}
	if connection.ListsDatabases() {
		writeSep()
		writeTextOn(&text, follow, ground, format.SafeText(format.DescribeDatabase(profile.Database)))
	}
	if !connection.Autocommit {
		writeSep()
		writeTextOn(&text, resolveMarkInk(theme.Warning), ground, "manual")
	}
	switch connection.Health {
	case app.HealthDown:
		writeSep()
		writeTextOn(&text, resolveMarkInk(theme.Danger), ground, "not answering")
	case app.HealthReconnecting:
		writeSep()
		writeTextOn(&text, resolveMarkInk(theme.Warning), ground, "reconnecting")
	}
	switch connection.ReadTabTransactionState(connection.Active()) {
	case db.TransactionOpen:
		writeTextOn(&text, resolveMarkInk(theme.Warning), ground, hintSeparator+"tx open")
	case db.TransactionFailed:
		writeTextOn(&text, resolveMarkInk(theme.Error), ground, hintSeparator+"tx failed")
	}

	// The keys on the right are buttons as well, while no card is open. A card returns the
	// keys of its own, so a key of the bar behind it would look live and do nothing. They
	// are drawn a step back while one is open, in the quiet ink and not the faint one,
	// which a reader cannot make out at all.
	cardOpen := connection.Overlay.IsOpen() || model.confirm != nil
	keyInk, keyFollow := lead, follow
	if cardOpen {
		keyInk, keyFollow = theme.Muted, theme.Muted
	}

	// The keys are held against the right corner, so the cells each one covers are counted
	// back from there. Every part is measured from the text that was written, so the count
	// and the row can never drift apart.
	var keys strings.Builder
	covered := 0
	boxes := []buttonHit{}
	writeKey := func(ink color.Color, text string) {
		writeTextOn(&keys, ink, ground, text)
		covered += present.MeasureText(text)
	}
	for _, shortcut := range titleBarShortcuts {
		if !model.showsKeyHints() {
			break
		}
		chord := model.registry.FormatFirstActionChord(cfg.ScopeGlobal, shortcut.id)
		if chord == "" {
			continue
		}
		if keys.Len() > 0 {
			writeKey(keyFollow, hintSeparator)
		}
		from := covered
		writeKey(keyInk, chord)
		// A key that names a glyph carries it between the chord and what it does, in the
		// colour of what it stands for, unless the bar is drawn a step back already.
		if glyph := model.icons.Icon(shortcut.icon); shortcut.icon != "" && glyph != "" {
			glyphInk := model.styles.IconColor(shortcut.icon)
			if onProduction || cardOpen {
				glyphInk = keyInk
			}
			writeKey(glyphInk, " "+glyph)
		}
		writeKey(keyFollow, " "+shortcut.label)
		boxes = append(boxes, buttonHit{
			row: 0, from: from, to: covered - 1,
			scope: cfg.ScopeGlobal, action: shortcut.id,
		})
	}

	model.layout.titleRow = 0
	// A bar too narrow for both halves cuts the left one, and the right one stands where it
	// was counted from, so the boxes hold only where the whole row was drawn.
	left := model.width - 1 - covered
	if covered > 0 && left > present.MeasureText("masume") && !cardOpen {
		for _, box := range boxes {
			box.from += left
			box.to += left
			box.keyTo = box.to
			model.layout.buttons = append(model.layout.buttons, box)
		}
	}

	return model.styles.RenderStrip(ground, model.width, text.String(), keys.String())
}

// renderScreenStatusBar draws the bar under a screen that has no connection.
func (model *Model) renderScreenStatusBar() string {
	if model.confirm != nil {
		return model.renderStatusBar(model.BuildCardScreenHints(model.holdsSelection()), "",
			app.NoticeInfo)
	}
	if model.screen == ScreenWorking {
		return model.renderWorkspaceStatusBar()
	}

	var hints []Hint
	switch model.screen {
	case ScreenConnecting:
		hints = model.BuildConnectingHints(model.holdsSelection())
	default:
		hints = model.BuildCardScreenHints(model.holdsSelection())
	}

	// A copy the reader just made is reported first, because it returns what they did.
	if model.copied != "" {
		return model.renderStatusBar(hints, model.copied, app.NoticeInfo)
	}
	// The settings screen writes the config file as each row is changed, and the bar is
	// where it reports that.
	if model.screen == ScreenSettings {
		if written, tone := model.describeSettingsNotice(); written != "" {
			return model.renderStatusBar(hints, written, tone)
		}
	}
	// A screen without a connection has no notice of its own, so the count of the faults in
	// the config goes here. The palette names each one.
	return model.renderStatusBar(hints, model.describeConfigProblems(), app.NoticeError)
}

// describeConfigProblems writes the line for the status bar, and nothing where the config
// file and the theme files gave no fault.
func (model *Model) describeConfigProblems() string {
	if len(model.problems) == 0 {
		return ""
	}
	return model.writeProblemSign() +
		format.FormatCountOf(int64(len(model.problems)), "problem", "problems") +
		" in config or themes"
}

// renderStatusBar draws the bottom bar: the keys on the left, the report on the right.
func (model *Model) renderStatusBar(hints []Hint, message string, tone app.NoticeTone) string {
	theme := model.styles.Theme
	if !model.showsEveryKeyHint() {
		hints = keepMainHints(hints)
	}
	if !model.showsKeyHints() {
		hints = nil
	}
	// A report longer than the bar is cut. The strip gives way on its left, so a report
	// that kept its whole length would reach past the end of the row.
	message = present.TruncateText(message, max(model.width-4, 0))
	// The blank column on each side of the message, and the gap before the keys.
	room := model.width - present.MeasureText(message) - 4

	separator := paintText(theme.Faint, theme.Header, hintSeparator)

	// The bar is the last row of the frame, and each key of it is a button: the cells it
	// covers are recorded so a press runs the same action the key does.
	model.layout.hintRow = model.height - 1

	var written strings.Builder
	used := 1
	for _, hint := range FitHints(hints, room) {
		keyInk, labelInk := theme.Accent, theme.Muted
		if hint.Standing {
			keyInk, labelInk = theme.Muted, theme.Faint
		}
		if written.Len() > 0 {
			written.WriteString(separator)
			used += present.MeasureText(hintSeparator)
		}
		from := used
		writeTextOn(&written, keyInk, theme.Header, hint.Key)
		used += present.MeasureText(hint.Key)
		keyTo := used - 1
		if hint.Label != "" {
			writeTextOn(&written, labelInk, theme.Header, " "+hint.Label)
			used += present.MeasureText(hint.Label) + 1
		}
		// A key that quits is never a button: a press meant for the row under it would
		// close the client. Only the workspace returns a press on a key of the bar, so a
		// screen that has no connection records none.
		if hint.Standing || hint.Action == "" || model.screen != ScreenWorking ||
			model.confirm != nil {
			continue
		}
		model.layout.buttons = append(model.layout.buttons, buttonHit{
			row: model.layout.hintRow, from: from, to: used - 1, keyTo: keyTo,
			scope: hint.Scope, action: hint.Action, second: hint.Second,
		})
	}

	messageColor := theme.Muted
	switch tone {
	case app.NoticeError:
		messageColor = theme.Error
	case app.NoticeActive:
		messageColor = theme.Accent
	}
	right := ""
	if message != "" {
		right = paintText(messageColor, theme.Header, message)
	}

	return model.styles.RenderStrip(theme.Header, model.width, written.String(), right)
}

// renderWorkspaceStatusBar draws the bar under the workspace, with the keys of the pane that
// holds the caret.
func (model *Model) renderWorkspaceStatusBar() string {
	connection := model.Active()
	connectionState := model.readConnectionView(connection)
	if connection == nil {
		return model.renderStatusBar(nil, "", app.NoticeInfo)
	}
	tab := connection.Active()
	tabState := model.readTabView(tab)

	// A card draws its own buttons. The bar keeps the copy or quit key.
	if connection.Overlay.IsOpen() {
		message, tone := model.describeStatus(connection, tab)
		if message == "" && connection.Overlay.Kind == app.OverlayAiChat {
			message = connection.Chat.DescribeUsage()
		}
		return model.renderStatusBar(
			addCopyOrQuit(nil, model.holdsSelection()), message, tone)
	}

	rows := model.listTreeRows(connection)
	var treeRow *present.TreeRow
	if tabState.focus == app.PaneSidebar && len(rows) > 0 {
		held := rows[clamp(connectionState.treeCursor, len(rows))]
		treeRow = &held
	}

	active := tab.Results.Active()
	hasResult := active != nil && active.State.Kind == app.QuerySucceeded
	_, writing := connection.FindWrite()
	running := writing || active != nil && active.State.Kind == app.QueryRunning
	failed := active != nil && active.State.Kind == app.QueryFailed

	hints := model.BuildHints(HintContext{
		Pane: tabState.focus, Capabilities: connection.Session.Capabilities(),
		TabKind: tab.Kind, ListsCells: tab.ListsCells(),
		CellKind: readFocusedCellKind(tab),
		View:     tab.ActiveView(connection.Session), Views: tab.Views(connection.Session),
		HasResult: hasResult, Connections: model.workspace.CountConnections(),
		HasSelection: model.holdsSelection(), SidebarVisible: connectionState.sidebarVisible,
		ResultVisible: connectionState.resultVisible, RawPlan: tab.RawPlan,
		TogglesEditor: tab.TogglesEditor(), EditorVisible: tab.EditorVisible(),
		Rewritten: tab.HasRewrite(), FilterSteps: len(tab.Filter),
		CanFetchMore: tab.Results.CanFetchMore(),
		CanCountRows: tab.Results.CanCountRows() &&
			(active == nil || !active.HasTotalRows),
		Running: running, QueryFailed: failed, TreeRow: treeRow,
		SystemSchemasHidden: connection.Tree.HideSystemSchemas,
	})

	// The sort and the filter are in the banner above the grid, and a failed query is
	// reported in the pane that would hold its rows.
	message, tone := model.describeStatus(connection, tab)
	return model.renderStatusBar(hints, message, tone)
}

// describeStatus returns what the bar writes on the right, and how strongly.
func (model *Model) describeStatus(
	connection *app.Connection, tab *app.Tab,
) (string, app.NoticeTone) {
	// A new report is more important than the staged work. The report is the message of the
	// server, made safe to draw.
	// A report that has to be acted on carries its mark, so what the bar says is read by
	// its shape before it is read as words.
	warning := model.icons.Prefix(cfg.IconNote)
	if model.pointer.drag.lifted {
		switch model.pointer.drag.kind {
		case dragTab:
			return model.describeTabDrop(), app.NoticeActive
		case dragCell:
			return "release to drop the cell here", app.NoticeActive
		case dragColumnHeader:
			return "release to drop the column here", app.NoticeActive
		}
	}
	if connection.Notice != nil {
		written := format.SafeText(connection.Notice.Text)
		tone := app.NoticeActive
		if connection.Notice.Tone == app.NoticeError {
			written = model.writeProblemSign() + written
			tone = app.NoticeError
		}
		if badge, badgeTone := model.describeCriticalState(connection, tab); badge != "" {
			written += " · " + badge
			if badgeTone == app.NoticeError {
				tone = app.NoticeError
			}
		}
		return written, tone
	}
	if label, writing := connection.FindWrite(); writing {
		return "running " + label, app.NoticeActive
	}

	staged := core.CountChanges(tab.Pending)
	if staged > 0 {
		return model.icons.Prefix(cfg.IconDot) + strconv.Itoa(staged) + " staged" +
			model.describeReviewKey(tab), app.NoticeActive
	}

	switch connection.ReadTabTransactionState(tab) {
	case db.TransactionOpen:
		return warning + "a transaction is open", app.NoticeInfo
	case db.TransactionFailed:
		return model.writeProblemSign() + "the transaction failed: roll it back",
			app.NoticeError
	}
	if !connection.Autocommit {
		return warning + "autocommit is off", app.NoticeInfo
	}
	return "", app.NoticeInfo
}

// describeCriticalState returns a compact indicator for open/failed transactions or manual
// commit mode, appended alongside transient status notices.
func (model *Model) describeCriticalState(
	connection *app.Connection, tab *app.Tab,
) (string, app.NoticeTone) {
	switch connection.ReadTabTransactionState(tab) {
	case db.TransactionFailed:
		return "tx failed", app.NoticeError
	case db.TransactionOpen:
		return "tx open", app.NoticeInfo
	}
	if !connection.Autocommit {
		return "autocommit off", app.NoticeInfo
	}
	return "", app.NoticeInfo
}

// describeReviewKey returns the key that opens the review card, which the bar writes after
// the count of the staged changes. The key answers in the grid, so a tab with the focus on
// another pane is left with the count alone.
func (model *Model) describeReviewKey(tab *app.Tab) string {
	if model.readTabView(tab).focus != app.PaneResult {
		return ""
	}
	chords := model.registry.FindActionChords(cfg.ScopeGrid, keymap.ActionReviewChanges)
	if len(chords) == 0 {
		return ""
	}
	return " · " + keymap.FormatChord(chords[0]) + " to review"
}

// readFocusedCellKind returns the kind of the focused cell, and nothing for a tab that
// holds no notebook.
func readFocusedCellKind(tab *app.Tab) notebook.CellKind {
	if tab.Kind != app.TabNotebook || tab.Notebook == nil {
		return ""
	}
	return tab.Notebook.GetFocusedCell().Kind
}
