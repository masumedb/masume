package tui

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/profiles"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The widths of one row of the picker. Each part is measured and cut to fit, so a row that
// is too wide does not clip: its parts share the width.
const (
	widestPickerCard    = 96
	narrowestPickerCard = 48
	// widestPickerContent is the width the card grows to where its rows need more room.
	widestPickerContent = 140
	// The password card holds one field, so it is narrower than the list.
	widestPasswordCard    = 60
	narrowestPasswordCard = 32
	pickerNameWidth       = 24
	narrowestPickerName   = 8
	pickerEnvWidth        = 7
	// The mark of a connection that is already open, and the blank after it.
	pickerOpenWidth = 2
	// `ro`, or two spaces for a connection that can be written to.
	pickerModeWidth = 2
	// `project`, and the blank after it. The column stands empty where no connection
	// comes from a project file.
	pickerSourceWidth = 8
	// The border, the padding of the card, and the gutter of a row.
	pickerChrome         = 7
	pickerGap            = 1
	pickerDescriptionGap = 2
	// The narrowest target column. A card that cannot hold this beside the engine name
	// drops the engine column.
	pickerTargetWidth = 12
	// pickerCardChrome is the border, the blank row inside it, the blank row over the
	// keys, and the row of keys.
	pickerCardChrome = 6
)

// The picker reads these list scope actions while the filter field has the focus.
var pickerListActions = keymap.CollectScopeActions(cfg.ScopeList)

// pickerActions are the actions the profile picker handles. The dialog scope binds `n` to
// `answer-no` as well as to `new-connection`, so the screen names the ones it takes.
var pickerActions = append(slices.Clone(pickerListActions),
	keymap.ActionClose, keymap.ActionNewConnection, keymap.ActionEditConnection, keymap.ActionDeleteConnection,
	keymap.ActionDuplicateConnection, keymap.ActionFilterConnections, keymap.ActionFoldRow, keymap.ActionUnfoldRow)

// readPickerKey returns what one press does in the profile picker.
func (model *Model) readPickerKey(key tea.Key) (tea.Model, tea.Cmd) {
	if taken, next, command := model.readButtonKey(key, cardFields{typesText: true}); taken {
		return next, command
	}
	if model.picker.filtersList() {
		return model.readPickerFilterKey(key)
	}
	// Escape belongs to no action. It closes the picker and goes back to the connection
	// that is open.
	if key.Code == tea.KeyEscape {
		if model.workspace.CountConnections() > 0 {
			model.screen = ScreenWorking
		}
		return model, nil
	}

	match, matched := model.keymap.MatchOnly(key, pickerActions, cfg.ScopeDialog, cfg.ScopeList)
	if !matched {
		return model, nil
	}
	return model.runPickerAction(match)
}

// readPickerFilterKey handles one key press while the filter field has the focus. List keys
// move the cursor, and every other press goes into the field.
func (model *Model) readPickerFilterKey(key tea.Key) (tea.Model, tea.Cmd) {
	if key.Code == tea.KeyEscape {
		model.picker.stopFilter()
		return model, nil
	}
	if match, matched := model.keymap.MatchOnly(
		key, pickerListActions, cfg.ScopeList); matched {
		return model.runPickerAction(match)
	}
	if model.picker.editFilter(key) {
		model.picker.focusFirstProfile(model.workspace.ListProfiles())
	}
	return model, nil
}

// runPickerAction runs one action of the connection picker, whether a key or a press asked
// for it.
func (model *Model) runPickerAction(match keymap.Match) (tea.Model, tea.Cmd) {
	count := len(model.listShownPickerRows())
	switch match.Action {
	case keymap.ActionClose:
		if model.workspace.CountConnections() > 0 {
			model.screen = ScreenWorking
		}
	case keymap.ActionCursorUp:
		model.picker.step(-1, count)
	case keymap.ActionCursorDown:
		model.picker.step(1, count)
	case keymap.ActionCursorPageUp:
		model.picker.page(-listPage, count)
	case keymap.ActionCursorPageDown:
		model.picker.page(listPage, count)
	case keymap.ActionCursorFirstRow:
		model.picker.focus(0, count)
	case keymap.ActionCursorLastRow:
		model.picker.focus(count-1, count)
	case keymap.ActionChooseRow:
		if row, found := model.pickedRow(); found && row.IsGroup() {
			model.picker.foldPickedGroup(model.workspace.ListProfiles(), !model.picker.folded[row.Group])
		} else if profile, found := model.pickedProfile(); found {
			return model.chooseProfile(profile)
		}
	case keymap.ActionFoldRow:
		model.picker.foldPickedRow(model.workspace.ListProfiles())
	case keymap.ActionUnfoldRow:
		model.picker.foldPickedGroup(model.workspace.ListProfiles(), false)
	case keymap.ActionFilterConnections:
		model.picker.startFilter()
	case keymap.ActionNewConnection:
		model.openForm(model.profileService.NewProfileForm())
	case keymap.ActionEditConnection:
		if profile, found := model.pickedProfile(); found {
			model.openForm(model.profileService.EditProfileForm(profile.Name))
		}
	case keymap.ActionDeleteConnection:
		if profile, found := model.pickedProfile(); found {
			return model.askDeleteProfile(profile)
		}
	case keymap.ActionDuplicateConnection:
		if profile, found := model.pickedProfile(); found {
			model.openForm(model.profileService.CopyProfileForm(profile.Name))
		}
	}
	return model, nil
}

// listPage is how many rows a page key moves in a list.
const listPage = 10

func wrap(index, count int) int {
	if count <= 0 {
		return 0
	}
	return ((index % count) + count) % count
}

func clamp(index, count int) int {
	if count <= 0 {
		return 0
	}
	if index < 0 {
		return 0
	}
	if index > count-1 {
		return count - 1
	}
	return index
}

// pickerProblemRows is how many faults of the config the picker names before it counts
// the rest.
const pickerProblemRows = 3

// describePickerProblems returns the lines the picker draws for the faults of the config,
// with a blank line over them. A run with none draws nothing.
func describePickerProblems(problems []string) []string {
	if len(problems) == 0 {
		return nil
	}
	lines := []string{""}
	for at, problem := range problems {
		if at == pickerProblemRows {
			lines = append(lines, format.FormatCountOf(
				int64(len(problems)-at), "more problem", "more problems"))
			break
		}
		lines = append(lines, problem)
	}
	return lines
}

// isProfileOpen is true where a connection on this profile is already open.
func (model *Model) isProfileOpen(name string) bool {
	for _, connection := range model.workspace.ListConnections() {
		if connection.Profile().Name == name {
			return true
		}
	}
	return false
}

// pickedRow returns the row under the cursor.
func (model *Model) pickedRow() (present.PickerRow, bool) {
	return model.picker.findPickedRow(model.workspace.ListProfiles())
}

// pickedProfile returns the profile under the cursor. A group header has none.
func (model *Model) pickedProfile() (cfg.Profile, bool) {
	return model.picker.findPickedProfile(model.workspace.ListProfiles())
}

// shownProfiles returns the profiles that match the filter.
func (model *Model) listShownProfiles() []cfg.Profile {
	return model.picker.keepFilteredProfiles(model.workspace.ListProfiles())
}

// shownPickerRows returns the rows the list draws. A filter unfolds every group.
func (model *Model) listShownPickerRows() []present.PickerRow {
	return model.picker.buildShownRows(model.workspace.ListProfiles())
}

// focusProfile selects the profile of that name and unfolds its groups. An unlisted name
// selects the first row.
func (model *Model) focusProfile(name string) {
	model.picker.focusProfile(model.workspace.ListProfiles(), name)
}

// measureLongestEngineName returns the columns the longest engine name of the list takes.
func measureLongestEngineName(profiles []cfg.Profile) int {
	longest := 0
	for _, profile := range profiles {
		longest = max(longest, present.MeasureText(string(profile.Engine)))
	}
	return longest
}

// The unfocused filter field shows this placeholder. The focused field is empty, with the
// caret.
const pickerFilterHint = "filter connections"

// renderPickerFilter draws the filter field above the rows. renderCard pads every line, so
// the field is two columns narrower than the card. The match count is drawn beside a filter
// that is set.
func (model *Model) renderPickerFilter(cardWidth, count int) string {
	placeholder := pickerFilterHint
	if model.picker.filtersList() {
		placeholder = ""
	}
	return model.renderFilterBar(model.picker.filter, max(cardWidth-layout.CardChrome, 1),
		placeholder, count, " / ", model.picker.filtersList())
}

// pickerColumns is the width of the card and of each column of a profile row.
type pickerColumns struct {
	cardWidth    int
	nameWidth    int
	sourceWidth  int
	engineWidth  int
	targetWidth  int
	targetWidest int
	// markWidth is the column of the profile icons, and zero where no profile has one.
	markWidth int
}

// measurePickerColumns returns the widths of the card and of its columns on a screen of this
// width.
func measurePickerColumns(profiles []cfg.Profile, screenWidth int) pickerColumns {
	// The source column stands empty where no connection comes from a project file, so a
	// user without one loses no room to it.
	sourceWidth := 0
	if slices.ContainsFunc(profiles, func(profile cfg.Profile) bool {
		return profile.ProjectFile != ""
	}) {
		sourceWidth = pickerSourceWidth
	}
	// The columns are measured over every profile, filtered out ones included, so no
	// column moves while the filter changes.
	nameWidth, targetWidest, descriptionWidest, markWidth := narrowestPickerName, 0, 0, 0
	for _, profile := range profiles {
		if profile.Icon != "" {
			markWidth = max(markWidth, measureProfileIcon(profile.Icon)+1)
		}
		nameWidth = max(nameWidth,
			pickerIndentWidth*countGroupLevels(profile.Group)+present.MeasureText(profile.Name))
		targetWidest = max(targetWidest, present.MeasureText(cfg.DescribeProfileTarget(profile)))
		descriptionWidest = max(descriptionWidest, present.MeasureText(profile.Description))
	}
	nameWidth = min(nameWidth, pickerNameWidth)
	fixedWidth := pickerChrome + pickerOpenWidth + markWidth + nameWidth + pickerEnvWidth +
		pickerModeWidth + sourceWidth + pickerGap*3
	wanted := fixedWidth + measureLongestEngineName(profiles) + pickerGap + targetWidest
	if descriptionWidest > 0 {
		wanted += pickerDescriptionGap + descriptionWidest
	}
	cardWidth := layout.ResolveCardWidth(
		min(max(wanted, widestPickerCard), widestPickerContent), narrowestPickerCard, screenWidth)
	// The engine column is as wide as the longest engine name of every profile, filtered
	// out ones included, so no column moves while the filter changes. It stands only where
	// the target keeps its own room beside it.
	room := cardWidth - fixedWidth
	engineWidth := measureLongestEngineName(profiles)
	if room-engineWidth-pickerGap < pickerTargetWidth {
		engineWidth = 0
	} else {
		room -= engineWidth + pickerGap
	}
	return pickerColumns{
		cardWidth: cardWidth, nameWidth: nameWidth, sourceWidth: sourceWidth,
		engineWidth: engineWidth, targetWidth: max(room, pickerTargetWidth),
		targetWidest: targetWidest, markWidth: markWidth,
	}
}

// measureProfileIcon returns the cells a profile icon takes: one for an icon kind name, and
// the width of the character otherwise.
func measureProfileIcon(written string) int {
	if cfg.IsIconKind(written) {
		return 1
	}
	return present.MeasureText(written)
}

// describeProfileIcon returns the glyph of a profile icon: the glyph of an icon kind name, or
// the character itself.
func (model *Model) describeProfileIcon(written string) string {
	if cfg.IsIconKind(written) {
		return model.icons.Icon(cfg.IconKind(written))
	}
	return written
}

// renderPicker draws the connections of the config file and of the project file, one row
// each. The screen draws its own rows, because a row holds parts that each keep their own
// width.
func (model *Model) renderPicker() string {
	profiles := model.listShownProfiles()
	rows := model.listShownPickerRows()
	columns := measurePickerColumns(model.workspace.ListProfiles(), model.width)
	cardWidth := columns.cardWidth

	lines := []string{
		model.renderPickerFilter(cardWidth, len(profiles)),
		paintText(model.styles.Theme.Faint, model.styles.Theme.Panel,
			strings.Repeat("─", max(cardWidth-layout.CardChrome, 1))),
	}
	if len(profiles) == 0 {
		const prefix = "no connection in "
		empty := prefix + present.TruncatePath(
			cfg.ResolveConfigPath(), cardWidth-5-present.MeasureText(prefix))
		if model.picker.readFilterTerm() != "" {
			empty = "no match"
		}
		lines = append(lines, " "+model.styles.Muted().Render(
			present.TruncateText(empty, cardWidth-5)))
	}

	// Where the rows land on the screen, so a press opens the row it looks like. The card
	// stands in the middle of everything under the title bar, with a blank row inside its
	// border.
	problemLines := model.buildPickerProblemLines(cardWidth)
	extraRows := len(problemLines)
	if model.workspace.CountConnections() > 0 {
		extraRows++
	}
	if model.workspace.ReadConfig().Project.Path != "" {
		extraRows++
	}
	maxRows := max(model.height-2-pickerCardChrome-len(lines)-extraRows, 3)
	visibleCount := min(len(rows), maxRows)
	model.picker.offset = scrollTo(model.picker.cursor, model.picker.offset, maxRows, len(rows))
	cardRows := visibleCount + len(lines) + pickerCardChrome + extraRows
	left := roundHalfUp(model.width - cardWidth)
	// The card stands under the title bar, which takes the first row of the screen.
	cardTop := max(titleBarRows+roundHalfUp(model.height-2-cardRows), titleBarRows)
	model.layout.pickerRows = rowsHit{
		top:    cardTop + cardBodyRow + len(lines),
		offset: model.picker.offset,
		count:  visibleCount,
		from:   left + 1, to: left + cardWidth - 2,
	}

	thumb := buildScrollThumb(model.picker.offset, visibleCount, len(rows))
	inner := max(cardWidth-layout.CardChrome, 1)
	for at := 0; at < visibleCount; at++ {
		index := model.picker.offset + at
		pickerRow := rows[index]
		selected := index == model.picker.cursor
		var rendered string
		if pickerRow.IsGroup() {
			rendered = model.renderPickerGroup(pickerRow, selected, cardWidth)
		} else {
			rendered = model.renderPickerProfile(pickerRow, selected, columns)
		}
		if at < len(thumb) {
			rendered = model.styles.paintThumbColumn(rendered, thumb[at], inner-1, model.styles.Theme.Panel)
		}
		lines = append(lines, rendered)
	}

	// A config file the client could not read leaves the list empty, so the card says what
	// the file got wrong rather than letting the empty list stand for it.
	for _, line := range problemLines {
		if line == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, " "+model.styles.Error().Render(line))
	}

	keys := model.buildKeyLineOf(pickerKeySpecs, keyScene{})
	// The keys are cut rather than wrapped, because the card keeps one row for them.
	lines = model.appendCardKeyRow(
		lines, keys, cardWidth-4, cardTop+cardBodyRow, left+cardBodyColumn)
	if model.workspace.ReadConfig().Project.Path != "" {
		lines = append(lines, model.styles.Muted().Render(
			"project file "+present.TruncatePath(model.workspace.ReadConfig().Project.Path, cardWidth-17)))
	}
	if model.workspace.CountConnections() > 0 {
		text := model.icons.Icon(cfg.IconDot) + " already open"
		if model.showsKeyHints() && !model.picker.filtersList() {
			text += " · Esc returns to the workspace"
		}
		lines = append(lines, model.styles.Muted().Render(text))
	}

	return model.renderCard(" connections ", cardWidth, lines, plainCard)
}

// buildPickerProblemLines returns the problem of the last attempt and the faults of the
// config, wrapped to the card.
func (model *Model) buildPickerProblemLines(cardWidth int) []string {
	problemLines := []string{}
	if model.picker.problem != "" {
		problemLines = append(problemLines, "")
		problemLines = append(problemLines, layout.WrapWords(model.picker.problem, cardWidth-5)...)
	}
	for _, problem := range describePickerProblems(model.problems) {
		problemLines = append(problemLines, layout.WrapWords(problem, cardWidth-5)...)
	}
	return problemLines
}

// renderPickerProfile draws the row of one profile.
func (model *Model) renderPickerProfile(
	profileRow present.PickerRow, selected bool, columns pickerColumns,
) string {
	theme := model.styles.Theme
	targetWidth := columns.targetWidth
	profile := profileRow.Profile
	indent := strings.Repeat(" ", pickerIndentWidth*profileRow.Depth)
	name := present.FitText(indent+profile.Name, columns.nameWidth)
	environment := present.FitText(string(profile.Environment), pickerEnvWidth)
	mode := "  "
	if profile.AccessMode == cfg.AccessReadOnly {
		mode = "ro"
	}
	source := ""
	if profile.ProjectFile != "" {
		source = "project"
	}
	// The target column has one width on every row. A path is cut at its start, which keeps
	// the file name.
	description := ""
	shownTarget := targetWidth
	if profile.Description != "" && targetWidth > 2*pickerTargetWidth {
		shownTarget = min(columns.targetWidest, max(targetWidth/2, pickerTargetWidth))
		descRoom := max(targetWidth-shownTarget-pickerDescriptionGap, 0)
		description = present.TruncateText(profile.Description, descRoom)
	}
	target := present.TruncateText(cfg.DescribeProfileTarget(profile), shownTarget)
	if core.OpensFile(profile.Engine) {
		target = present.TruncatePath(cfg.DescribeProfileTarget(profile), shownTarget)
	}

	row := lipgloss.NewStyle().Background(theme.Panel)
	nameStyle := model.styles.Ink().Background(theme.Panel)
	if held := theme.FindProfileColor(profile.Color); held != nil {
		nameStyle = lipgloss.NewStyle().Foreground(held).Background(theme.Panel)
	}
	envStyle := lipgloss.NewStyle().
		Foreground(model.styles.EnvironmentColor(profile.Environment)).Background(theme.Panel)
	modeStyle := model.styles.Muted().Background(theme.Panel)
	targetStyle := model.styles.Faint().Background(theme.Panel)

	if selected {
		row = row.Background(theme.Accent)
		ink := lipgloss.NewStyle().Foreground(theme.OnAccent).Background(theme.Accent)
		nameStyle, envStyle, modeStyle, targetStyle = ink, ink, ink, ink
	}

	open := " "
	if model.isProfileOpen(profile.Name) {
		open = model.icons.Icon(cfg.IconDot)
	}

	// One line, not five columns, which would share the width and cut every name short.
	written := modeStyle.Render(present.FitText(open, pickerOpenWidth))
	if columns.markWidth > 0 {
		written += nameStyle.Render(present.FitText(
			model.describeProfileIcon(profile.Icon), columns.markWidth))
	}
	written += nameStyle.Render(name+" ") + envStyle.Render(environment+" ") +
		modeStyle.Render(mode+" ")
	if columns.sourceWidth > 0 {
		written += modeStyle.Render(present.FitText(source, columns.sourceWidth))
	}
	if columns.engineWidth > 0 {
		written += modeStyle.Render(
			present.FitText(string(profile.Engine), columns.engineWidth) + " ")
	}
	if description != "" {
		target = present.PadText(target, shownTarget+pickerDescriptionGap)
	}
	written += targetStyle.Render(target) + modeStyle.Render(description)
	return row.Width(columns.cardWidth - 2).Render(
		nameStyle.Render(model.buildRowGutter(selected)) + written)
}

const pickerIndentWidth = 2

func countGroupLevels(group string) int {
	if group == "" {
		return 0
	}
	return strings.Count(group, "/") + 1
}

// renderPickerGroup draws a group header: the fold mark, the last level of the path, and the
// profile count of a folded group.
func (model *Model) renderPickerGroup(row present.PickerRow, selected bool, cardWidth int) string {
	theme := model.styles.Theme
	ground, ink, faint := theme.Panel, theme.Text, theme.Muted
	if selected {
		ground, ink, faint = theme.Accent, theme.OnAccent, theme.OnAccent
	}
	folded := model.picker.folded[row.Group] && model.picker.readFilterTerm() == ""
	mark := cfg.IconFoldOpen
	count := ""
	if folded {
		mark = cfg.IconFoldClosed
		count = " " + strconv.Itoa(row.Count)
	}
	name := row.Group[strings.LastIndex(row.Group, "/")+1:]
	indent := strings.Repeat(" ", pickerIndentWidth*row.Depth)
	room := cardWidth - 2 - present.MeasureText(model.buildRowGutter(selected))
	head := present.TruncateText(
		indent+model.icons.Icon(mark)+" "+name, room-present.MeasureText(count))
	return lipgloss.NewStyle().Background(ground).Width(cardWidth - 2).Render(
		paintText(ink, ground, model.buildRowGutter(selected)+head) +
			paintText(faint, ground, count))
}

// renderCard draws a card with its title on the top border.
func (model *Model) renderCard(title string, width int, lines []string, destructive bool) string {
	return model.renderNotedCard(title, "", width, lines, destructive)
}

// renderNotedCard draws a card with its title and a note on the top border.
func (model *Model) renderNotedCard(
	title, note string, width int, lines []string, destructive bool,
) string {
	inner := max(width-4, 1)
	padded := make([]string, 0, len(lines)+2)
	padded = append(padded, "")
	for _, line := range lines {
		padded = append(padded, " "+padStyledOn(line, inner, model.styles.Theme.Panel)+" ")
	}
	padded = append(padded, "")

	return model.styles.RenderBox(BoxOptions{
		Width: width, Height: len(padded) + 2, Title: title, Note: note,
		Focused: true, Destructive: destructive, Lines: padded,
	})
}

// passwordLabel is drawn before the field of the password card.
const passwordLabel = "password  "

// renderPassword draws the field a password is typed into, and the profile it is for.
func (model *Model) renderPassword() string {
	theme := model.styles.Theme
	cardWidth := layout.ResolveCardWidth(
		widestPasswordCard, narrowestPasswordCard, model.width)
	profile := model.picker.pending

	opening := "connecting to "
	if model.picker.testsForm {
		opening = "testing "
	}
	lines := []string{
		model.styles.Muted().Render(opening) +
			model.styles.Ink().Render(profile.Name) +
			model.styles.Muted().Render(" · ") +
			paintText(model.styles.EnvironmentColor(profile.Environment), nil, string(profile.Environment)),
		model.styles.Muted().Render(present.TruncateText(model.picker.target, cardWidth-4)),
		"",
		model.styles.Muted().Render(passwordLabel) +
			model.renderField(model.picker.password, cardWidth-4-len(passwordLabel), FieldLook{
				Ground: theme.Header, Ink: theme.Text,
				Masked: true, Focused: !model.picker.keyringFocused,
			}),
	}
	if model.picker.offersKeyring() {
		lines = append(lines, "", model.renderKeyringBox(cardWidth))
	}
	lines = append(lines, "")

	connect := model.buildCardButton(cfg.ScopeList, keymap.ActionChooseRow,
		describePasswordUse(keyScene{model: model}))
	connect.primary = true
	cardRows := len(lines) + 1 + layout.CardChrome
	left := roundHalfUp(model.width - cardWidth)
	cardTop := titleBarRows + roundHalfUp(model.height-2-cardRows)
	lines = append(lines, model.renderButtonRow([]cardButton{
		connect, model.buildCardButton(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	}, noButtonFocus, cardTop+cardBodyRow+len(lines), left+cardBodyColumn))
	return model.renderNotedCard(" password ",
		model.renderEnvironmentBadge(profile.Environment), cardWidth, lines, plainCard)
}

// renderKeyringBox draws the box that keeps the typed password in the keyring of the
// operating system.
func (model *Model) renderKeyringBox(cardWidth int) string {
	mark := "[ ]"
	style := model.styles.Muted()
	if model.picker.keepInKeyring {
		mark = "[x]"
		style = model.styles.Ink()
	}
	if model.picker.keyringFocused {
		style = model.styles.Accent()
	}
	return style.Render(present.TruncateText(
		mark+" remember in the keyring", cardWidth-4))
}

// FieldLook says how one field of a form or a card is drawn.
type FieldLook struct {
	// Ground is what the field stands on. Only the field being typed into takes a ground
	// of its own, so a row of fields does not read as one dark block.
	Ground color.Color
	// Ink is the colour of the value. A field without the caret is quieter.
	Ink color.Color
	// Masked writes a dot per character, for a password.
	Masked bool
	// Focused is true for the field the caret is in, which draws the caret.
	Focused bool
	// Placeholder stands where the field is empty and does not hold the caret.
	Placeholder string
	// KeepsPlaceholder draws the placeholder in a field that is empty and holds the caret,
	// which is what the question of the chat does.
	KeepsPlaceholder bool
}

// renderDraftRows draws a multiline field and keeps the caret visible.
func (model *Model) renderDraftRows(
	buffer *app.EditorBuffer, width, rows int, look FieldLook,
) []string {
	if rows < 1 {
		rows = 1
	}
	if buffer.Text == "" {
		return append([]string{model.renderField(buffer, width, look)},
			buildBlankRows(look.Ground, width, rows-1)...)
	}

	held := buffer.Lines()
	caretLine, caretColumn := buffer.CaretPosition()
	offset := scrollTo(caretLine, 0, rows, len(held))
	columnOffset := 0
	if look.Focused {
		caretCells := present.MeasureText(format.SafeText(held[caretLine][:caretColumn]))
		columnOffset = max(caretCells+1-width, 0)
	}
	selectFrom, selectTo := buffer.SelectionRange()
	selects := look.Focused && buffer.HasSelection()
	lineFrom := 0
	for at := 0; at < offset; at++ {
		lineFrom += len(held[at]) + 1
	}

	drawn := make([]string, 0, rows)
	for at := offset; at < len(held) && len(drawn) < rows; at++ {
		if !look.Focused {
			// The field holds what the server sent, so what is drawn from it is made safe
			// first. The buffer keeps the value as it stands, because a save writes it back.
			drawn = append(drawn, padStyledOn(paintText(look.Ink, look.Ground,
				present.TruncateText(format.SafeText(held[at]), width)), width, look.Ground))
			continue
		}
		line := codeLine{
			text: held[at], width: width, columnOffset: columnOffset,
			caretColumn: caretColumn, showCaret: at == caretLine,
		}
		if selects {
			line.selectFrom, line.selectTo = resolveLineSelection(
				selectFrom-lineFrom, selectTo-lineFrom, len(held[at]))
		}
		drawn = append(drawn, model.renderCodeLineOn(look.Ground, line))
		lineFrom += len(held[at]) + 1
	}
	return append(drawn, buildBlankRows(look.Ground, width, rows-len(drawn))...)
}

// splitAtCaret returns the text before the caret, the character under it and the text after
// it. A caret at the end of the line stands on a blank, so the field always draws one.
func splitAtCaret(line string, caret int) (string, string, string) {
	runes := []rune(line)
	head := string(runes[:min(max(caret, 0), len(runes))])
	if caret < 0 || caret >= len(runes) {
		return head, " ", ""
	}
	return head, string(runes[caret]), string(runes[caret+1:])
}

// buildBlankRows returns the rows of a field that hold no line of the draft.
func buildBlankRows(ground color.Color, width, rows int) []string {
	blanks := make([]string, 0, max(0, rows))
	for range rows {
		blanks = append(blanks, paintBlanks(ground, width))
	}
	return blanks
}

// renderField draws a one-line field, with the caret where it stands.
func (model *Model) renderField(
	buffer *app.EditorBuffer, width int, look FieldLook,
) string {
	theme := model.styles.Theme
	if model.isButtonFocused() {
		look.Focused = false
	}
	style := lipgloss.NewStyle().Background(look.Ground).Foreground(look.Ink)

	written := buffer.Text
	if look.Masked {
		written = strings.Repeat("•", len([]rune(written)))
	}
	if written == "" && (!look.Focused || look.KeepsPlaceholder) {
		placeholder := model.styles.Muted().Background(look.Ground).
			Render(present.TruncateText(look.Placeholder, width))
		if !look.Focused {
			return style.Width(width).Render(placeholder)
		}
		// The caret stands on the first cell of the placeholder, because that is where a
		// typed character lands.
		return style.Width(width).Render(paintCaretOverStart(
			placeholder, theme.Accent, theme.OnAccent))
	}
	if !look.Focused {
		return style.Width(width).Render(present.TruncateText(written, width))
	}

	// The caret is drawn on the cell it stands on, so the field needs no cursor of its own.
	caret := len([]rune(written))
	if !look.Masked {
		caret = len([]rune(buffer.Text[:min(buffer.Caret, len(buffer.Text))]))
	}
	head, under, tail := splitAtCaret(written, caret)
	head = present.TruncateTextStart(head, width-present.MeasureText(under))
	tail = present.TruncateText(tail, width-present.MeasureText(head+under))
	caretStyle := lipgloss.NewStyle().Background(theme.Accent).Foreground(theme.OnAccent)
	return style.Width(width).Render(head + caretStyle.Render(under) + tail)
}

// readPasswordKey returns what one press does in the password prompt.
func (model *Model) readPasswordKey(key tea.Key) (tea.Model, tea.Cmd) {
	picker := &model.picker
	fields := cardFields{count: 1, typesText: true, step: func(step int) {
		picker.keyringFocused = picker.offersKeyring() && step != 0 && !picker.keyringFocused
	}}
	if picker.offersKeyring() {
		fields.count = 2
		if picker.keyringFocused {
			fields.cursor = 1
		}
	}
	if taken, next, command := model.readButtonKey(key, fields); taken {
		return next, command
	}
	if match, matched := model.keymap.MatchOnly(key, keymap.FindDialogActions("password"),
		cfg.ScopeDialog, cfg.ScopeList); matched {
		if held, command, ran := model.runPasswordAction(match.Action); ran {
			return held, command
		}
	}

	if key.Code == tea.KeyEscape {
		model.leavePasswordPrompt()
		return model, nil
	}
	model.picker.typePassword(key)
	return model, nil
}

// runPasswordAction runs one action of the password card, and reports whether the action
// belonged to the card.
func (model *Model) runPasswordAction(action keymap.ActionID) (tea.Model, tea.Cmd, bool) {
	picker := &model.picker
	switch action {
	case keymap.ActionClose:
		model.leavePasswordPrompt()
		return model, nil, true
	case keymap.ActionPreviousField, keymap.ActionNextField:
		picker.keyringFocused = picker.offersKeyring() && !picker.keyringFocused
		return model, nil, true
	case keymap.ActionToggleValue:
		if !picker.keyringFocused {
			return model, nil, false
		}
		picker.keepInKeyring = !picker.keepInKeyring
		return model, nil, true
	case keymap.ActionChooseRow:
		if picker.testsForm {
			held, command := model.testFormWithTypedPassword()
			return held, command, true
		}
		model.screen = ScreenConnecting
		return model, model.connectProfile(profiles.ConnectRequest{
			Name: picker.pending.Name, Password: picker.password.Text, Typed: true, Keep: picker.keepInKeyring,
		}), true
	}
	return model, nil, false
}

// leavePasswordPrompt returns to the screen that asked for the password.
func (model *Model) leavePasswordPrompt() {
	if model.picker.testsForm {
		model.picker.testsForm = false
		if model.form != nil {
			model.screen = ScreenEditingConnection
			return
		}
	}
	model.screen = ScreenPickingProfile
}

// pasteIntoPassword writes what the terminal pasted into the password field.
func (model *Model) pasteIntoPassword(written string) (tea.Model, tea.Cmd) {
	if model.confirm != nil {
		return model, nil
	}
	model.picker.password.Insert(flattenPaste(written))
	return model, nil
}

// flattenPaste turns the breaks of a paste into spaces, because a field is one line.
func flattenPaste(written string) string {
	written = strings.ReplaceAll(strings.ReplaceAll(written, "\r\n", " "), "\r", " ")
	return strings.ReplaceAll(written, "\n", " ")
}
