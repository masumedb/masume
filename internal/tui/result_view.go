package tui

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/build"
	"github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/tui/layout"
)

// needsResult is what a view says while nothing has run.
const needsResult = "run a query first"

// noCancelNote is drawn beside the wheel of a run on an engine that takes no cancel.
const noCancelNote = "this engine cannot stop a running statement"

// The widths of the result pane.
const (
	// The gutter numbers each row of the result, so the footer can name where the cursor is.
	gutterGap = 2
	// The gap between two columns of the grid.
	columnGap = 2
	// The key label at the left of the statement row, and the count at its right.
	stripChrome = 14
)

// renderResultPane draws the grid, the detail views, and the strips above them.
func (model *Model) renderResultPane(
	connection *app.Connection, tab *app.Tab, width, height int,
) []string {
	theme := model.styles.Theme
	// A prompt drawn at the foot of this pane leaves the pane looking as it did, because the
	// reader is still working in it.
	prompt, asking := model.findPanePrompt(
		connection, app.PromptSearch, app.PromptWhere, app.PromptGoToColumn)
	focused := model.holdsFocus(tab, app.PaneResult) && (asking || !connection.Overlay.IsOpen())
	inner := width - 2
	body := max(height-2, 1)

	// The views of a tab are read once for the frame, because each one asks the language
	// whether the server has a plan for the statement.
	views := tab.Views(connection.Session)
	drawn := app.ResolveDrawnView(views, tab.View)

	promptRows := []string{}
	if asking {
		promptRows = model.renderPromptBar(prompt, inner)
		body -= len(promptRows)
	}

	lines := []string{}

	// A result belongs to a statement, so the statements are the outer row and the views of
	// the one selected sit under it.
	statements := tab.Results.Results()
	if len(statements) > 1 {
		lines = append(lines, model.renderStatementStrip(
			tab, inner, model.layout.resultTop+1+len(lines)))
		body--
	}

	// A view is a way of looking at a result, so the strip waits for one: on the first
	// screen a reader sees, a row of views that all show nothing reads as an interface that
	// is already broken.
	if tab.Kind == app.TabTable || tab.Results.State().Kind != app.QueryIdle {
		lines = append(lines, model.renderViewStrip(views, drawn, inner,
			len(statements) > 1, model.layout.resultTop+1+len(lines)))
		body--
	}

	// The strip that names the sort and the filter belongs to every view that draws the
	// rows they shape. A reader who filtered in the tree has to be told what is hidden and
	// how to bring it back, the same way the grid tells them.
	banner := model.describeBanner(connection, tab)
	if DrawsResultRows(drawn) && banner != "" {
		lines = append(lines, model.renderBanner(connection, tab, drawn, banner, inner,
			model.layout.resultTop+1+len(lines), model.editorLeft+1))
		body--
	}
	if body < 1 {
		body = 1
	}

	var bottomTitle, bottomNote string
	if drawn == app.ViewData {
		shape := model.buildGridShape(connection, tab)
		size, where := model.describeGridFooter(tab, shape)
		if size != "" {
			bottomTitle = " " + size + " "
		}
		if where != "" {
			bottomNote = paintText(theme.Muted, theme.Panel, " "+where+" ")
		}
		// The first row of the rows on screen, so a press lands on the cell it looks
		// like. The header takes the row above them.
		model.layout.gridHeaderRow = model.layout.resultTop + 1 + len(lines)
		model.layout.gridRows.top = model.layout.gridHeaderRow + 1
		lines = append(lines, model.renderGrid(connection, tab, shape, inner, body)...)
	} else {
		size, where := model.describeDocumentFooter(connection, tab, drawn)
		if size != "" {
			bottomTitle = " " + size + " "
		}
		if where != "" {
			bottomNote = paintText(theme.Muted, theme.Panel, " "+where+" ")
		}
		if body < 1 {
			body = 1
		}
		// Where the body of the view starts on the screen, so the bar it draws is
		// recorded at the rows it stands on.
		model.layout.detailTop = model.layout.resultTop + 1 + len(lines)
		lines = append(lines, model.renderDetailView(
			connection, tab, drawn, inner, body, model.layout.detailTop)...)
	}
	if asking {
		model.promptCaretRow = model.layout.resultTop + 1 + len(lines) - titleBarRows
		model.promptCaretColumn = model.layout.paneFrom + 1 + model.promptCaretCell
	}
	lines = append(lines, promptRows...)

	return model.styles.RenderBoxRows(BoxOptions{
		Width: width, Height: height, Focused: focused, Faded: model.drawingAside,
		Title:       model.labelResultTitle(tab, model.describeResultTitle(connection, tab, drawn)),
		BottomTitle: bottomTitle, BottomNote: bottomNote,
		Lines: lines, Ground: theme.Panel,
	})
}

// describeResultTitle names what this pane shows: a relation, an object, or a statement, with
// the view after it.
func (model *Model) describeResultTitle(
	connection *app.Connection, tab *app.Tab, drawn app.ResultView,
) string {
	subject := "result"
	switch tab.Kind {
	case app.TabTable:
		subject = model.icons.Prefix(present.TableIcons[tab.Table.Kind]) +
			tab.Table.Schema + "." + tab.Table.Name
	case app.TabObject:
		subject = model.icons.Prefix(cfg.IconKind(tab.Object.Kind)) +
			tab.Object.Schema + "." + tab.Object.Name
	case app.TabCompare:
		subject = tab.Compare.DescribeTitle()
	}

	// The view name after the subject, so `▦ public.orders · indexes` says whose indexes
	// these are.
	subtitle := string(drawn)
	if drawn == app.ViewData {
		subtitle = model.describeDataTitle(tab)
		if editable, _ := connection.ResolveEditable(tab); editable &&
			tab.Results.State().Kind == app.QuerySucceeded {
			subtitle += " · editable"
		}
	}
	if pinned, found := model.workspace.FindPinnedResult(); drawn == app.ViewCompare && found {
		subtitle = "compare with " + pinned.Label
	}
	if drawn == app.ViewPlan && tab.ViewData.Kind == app.DataPlan {
		subtitle = "plan · estimated"
		if tab.ViewData.Plan.Analyzed {
			subtitle = "plan · analyzed"
		}
	}
	if subtitle == "" {
		return " " + subject + " "
	}
	return " " + subject + " · " + subtitle + " "
}

// describeDataTitle writes how far the run of the statement on screen got.
func (model *Model) describeDataTitle(tab *app.Tab) string {
	state := tab.Results.State()
	switch state.Kind {
	case app.QueryRunning:
		return "running…"
	case app.QueryFailed:
		return "failed"
	case app.QueryIdle:
		return ""
	}
	return format.FormatDuration(state.Result.Elapsed)
}

// renderStatementStrip draws the statements of a batch, and which of them the pane draws.
func (model *Model) renderStatementStrip(tab *app.Tab, width, row int) string {
	theme := model.styles.Theme
	statements := tab.Results.Results()
	labelWidth := layout.PlanLabelWidth(len(statements), width-stripChrome)

	written := []string{}
	// The strip opens at the first column inside the border of the pane.
	left := model.editorLeft + 1
	chips := make([]chipHit, 0, len(statements))
	for at, entry := range statements {
		active := at == tab.Results.ActiveIndex()
		ground := theme.Header
		ink := theme.Text
		prefix := ""
		switch entry.State.Kind {
		case app.QueryFailed:
			prefix = model.writeProblemSign()
			if active {
				ground = theme.Error
				ink = model.styles.InkOn(theme.Error)
			} else {
				ink = theme.Error
			}
		case app.QueryRunning:
			prefix = readSpinnerFrame(model.spinnerAt) + " "
			if active {
				ground = theme.Accent
				ink = theme.OnAccent
			} else {
				ink = theme.Accent
			}
		default:
			if active {
				ground = theme.Success
				ink = model.styles.InkOn(theme.Success)
			}
		}
		text := prefix + present.TruncateText(entry.Label, max(labelWidth-present.MeasureText(prefix), 1))
		chip := paintText(ink, ground, " "+text+" ")
		chips = append(chips, chipHit{
			index: at, row: row, from: left, to: left + measureStyledWidth(chip) - 1,
		})
		left += measureStyledWidth(chip) + 1
		written = append(written, chip+
			paintOn(theme.Header, " "))
	}
	model.layout.statementChips = chips

	keys := model.buildKeyLineOf(statementStripKeySpecs, keyScene{
		tab: tab,
		text: strconv.Itoa(tab.Results.ActiveIndex()+1) + " of " +
			strconv.Itoa(len(statements)),
	})
	// The keys are held against the right end of the strip, which opens at the first
	// column inside the border of the pane.
	counted := model.writeKeyLine(keys, theme.Header, row,
		model.editorLeft+width-measureKeyLine(keys))
	return model.styles.RenderStrip(
		theme.Header, width, strings.Join(written, ""), counted)
}

// renderViewStrip draws the row of views under the result title, with the key that steps
// through them.
func (model *Model) renderViewStrip(
	views []app.ResultView, drawn app.ResultView, width int, indented bool, row int,
) string {
	theme := model.styles.Theme
	// Each named chip carries the glyph of its view before its name, so the plan is made
	// against a name that is as wide as the chip will be. A set that draws no glyph leaves
	// the chip the width of its name.
	names := make([]string, 0, len(views))
	activeIndex := 0
	for at, view := range views {
		names = append(names, string(view)+model.describeViewGlyph(view))
		if view == drawn {
			activeIndex = at
		}
	}

	// The strip drops the hint first, and the names of the other views second, so every view
	// keeps a number to press in a narrow pane.
	room := width
	indent := ""
	if indented {
		indent = " └ "
		room -= present.MeasureText(indent)
	}
	plan := layout.PlanViewStrip(names, activeIndex, room)

	written := []string{}
	// The strip opens at the first column inside the border of the pane, after the indent
	// that ties it to the statement above it.
	left := model.editorLeft + 1 + present.MeasureText(indent)
	chips := make([]chipHit, 0, len(views))
	if indented {
		written = append(written, paintText(theme.Muted, theme.Background, indent))
	}
	for at, view := range views {
		active := view == drawn
		ground := theme.Background
		numberInk := theme.Muted
		nameInk := theme.Text
		if active {
			ground = theme.Accent
			numberInk, nameInk = theme.OnAccent, theme.OnAccent
		}

		chip := paintText(numberInk, ground, " "+strconv.Itoa(at+1))
		// The glyph of the view stands between its number and its name, so a strip
		// that dropped the names still reads as a row of views.
		if glyph := model.describeViewGlyph(view); glyph != "" {
			iconInk := model.styles.IconColor(viewIcons[view])
			if active {
				iconInk = theme.OnAccent
			}
			chip += paintText(iconInk, ground, glyph)
		}
		if plan.Named || active {
			chip += paintText(nameInk, ground, " "+string(view))
		}
		chip += paintOn(ground, " ")
		chips = append(chips, chipHit{
			index: at, row: row, from: left, to: left + measureStyledWidth(chip) - 1,
		})
		left += measureStyledWidth(chip)
		written = append(written, chip)
	}
	model.layout.viewChips = chips

	strip := strings.Join(written, "")
	hint := ""
	if len(views) > 1 && plan.ShowsHint {
		keys := model.buildKeyLineOf(viewStripKeySpecs, keyScene{})
		if measureStyledWidth(strip)+measureKeyLine(keys)+2 <= width {
			// The strip keeps one blank column at its right end, so the keys stop before it.
			hint = model.writeKeyLine(keys, theme.Background, row,
				model.editorLeft+width-measureKeyLine(keys))
		}
	}
	// The chips carry their own padding, so the strip adds none at the left.
	gap := max(width-measureStyledWidth(strip)-measureStyledWidth(hint)-1, 0)
	ground := lipgloss.NewStyle().Background(theme.Background)
	return padStyledOn(truncateStyled(
		strip+ground.Render(strings.Repeat(" ", gap))+hint+ground.Render(" "), width),
		width, theme.Background)
}

// describeViewGlyph returns the glyph a view carries on its chip, with the blank before it,
// and nothing where the set draws no glyph for it.
func (model *Model) describeViewGlyph(view app.ResultView) string {
	glyph := model.icons.Icon(viewIcons[view])
	if glyph == "" {
		return ""
	}
	return " " + glyph
}

// viewIcons names the glyph each view carries on its chip, so a reader picks a view by its
// mark as well as by its name.
var viewIcons = map[app.ResultView]cfg.IconKind{
	app.ViewTree:        cfg.IconFolder,
	app.ViewData:        cfg.IconTable,
	app.ViewFields:      cfg.IconColumn,
	app.ViewColumns:     cfg.IconColumn,
	app.ViewIndexes:     cfg.IconIndex,
	app.ViewConstraints: cfg.IconPrimaryKey,
	app.ViewDDL:         cfg.IconQuery,
	app.ViewPlan:        cfg.IconPlan,
	app.ViewStatistics:  cfg.IconSequence,
	app.ViewDiff:        cfg.IconTable,
	app.ViewCompare:     cfg.IconTable,
}

// describeBanner writes the rewrites the grid laid on, with or without a request to the server.
func (model *Model) describeBanner(connection *app.Connection, tab *app.Tab) string {
	shape := model.buildGridShape(connection, tab)
	names := make([]string, 0, len(shape.Columns))
	for _, column := range shape.Columns {
		names = append(names, column.Name)
	}

	parts := []string{}
	if written := tab.RewriteSummary(connection.Session); written != "" {
		parts = append(parts, written)
	}
	if written := present.DescribeScreenFilter(tab.Screen, names); written != "" {
		parts = append(parts, written)
	}
	return strings.Join(parts, " · ")
}

// DrawsResultRows is true for a view that draws the rows the read answered, rather than
// something about them. Those views carry the strip that names the sort and the filter, and
// a read run again lands back on the one the reader was working in.
func DrawsResultRows(drawn app.ResultView) bool {
	return drawn == app.ViewData || drawn == app.ViewTree
}

// resolveRewriteScope returns the scope the keys of the banner are bound in, which is the
// scope of the view the banner stands over.
func resolveRewriteScope(drawn app.ResultView) cfg.KeyScope {
	if drawn == app.ViewTree {
		return cfg.ScopeDocument
	}
	return cfg.ScopeGrid
}

// renderBanner draws removable filter/sort chips and actions for the active result rewrites.
func (model *Model) renderBanner(
	connection *app.Connection, tab *app.Tab, drawn app.ResultView, banner string, width, row, left int,
) string {
	theme := model.styles.Theme
	ink := model.styles.InkOn(theme.Warning)
	style := lipgloss.NewStyle().Foreground(ink).Background(theme.Warning)

	scope := resolveRewriteScope(drawn)
	clear := model.registry.FormatFirstActionChord(scope, keymap.ActionClearRewrites) + " clear"
	keys, dropped, reveal := clear, "", ""
	if len(tab.Filter) > 1 {
		dropped = model.registry.FormatFirstActionChord(scope, keymap.ActionPopFilter) +
			" remove the last filter"
		keys = dropped + " · " + clear
	}
	if tab.HasRewrite() && !tab.EditorVisible() {
		if chord := model.registry.FormatFirstActionChord(cfg.ScopeGlobal, keymap.ActionRevealSQL); chord != "" {
			reveal = chord + " reveal SQL"
			keys = reveal + " · " + keys
		}
	}
	if !model.showsKeyHints() {
		keys, dropped, reveal = "", "", ""
	}

	at := left + width - 1 - present.MeasureText(keys)
	if reveal != "" {
		model.recordButton(row, at, present.MeasureText(reveal), cfg.ScopeGlobal, keymap.ActionRevealSQL)
		at += present.MeasureText(reveal) + 3
	}
	if dropped != "" {
		model.recordButton(row, at, present.MeasureText(dropped), scope, keymap.ActionPopFilter)
		at += present.MeasureText(dropped) + 3
	}
	if clear != "" && keys != "" {
		model.recordButton(row, at, present.MeasureText(clear), scope, keymap.ActionClearRewrites)
	}

	model.layout.bannerChips = nil
	iconPrefix := model.icons.Prefix(resolveBannerIcon(tab))
	leftRoom := max(width-present.MeasureText(keys)-3, 10)
	leftText := model.renderBannerChips(connection, tab, iconPrefix, banner, leftRoom, row, left+1)
	return model.styles.RenderStrip(theme.Warning, width, leftText, style.Render(keys))
}

func (model *Model) renderBannerChips(
	connection *app.Connection, tab *app.Tab, iconPrefix, fallback string, room, row, left int,
) string {
	theme := model.styles.Theme
	ink := model.styles.InkOn(theme.Warning)
	chipGround := theme.Header
	chipInk := theme.Text
	closeGlyph := model.icons.Icon(cfg.IconClose)
	if closeGlyph == "" {
		closeGlyph = "×"
	}

	type chipSpec struct {
		kind  string
		index int
		label string
	}
	specs := []chipSpec{}
	for at, sort := range tab.Sort {
		specs = append(specs, chipSpec{
			kind: "sort", index: at,
			label: sort.Column + " " + string(sort.Direction),
		})
	}
	dialect := connection.Session.Dialect()
	for at, step := range tab.Filter {
		label := step.Column
		if inlined := build.InlineFilter([]core.FilterStep{step}, dialect); inlined != nil && inlined.Text != "" {
			label = inlined.Text
		}
		specs = append(specs, chipSpec{kind: "filter", index: at, label: label})
	}
	shape := model.buildGridShape(connection, tab)
	names := make([]string, 0, len(shape.Columns))
	for _, column := range shape.Columns {
		names = append(names, column.Name)
	}
	if screenDesc := present.DescribeScreenFilter(tab.Screen, names); screenDesc != "" {
		specs = append(specs, chipSpec{kind: "screen", index: 0, label: screenDesc})
	}
	if len(specs) == 0 {
		return paintText(ink, theme.Warning, iconPrefix+fallback)
	}

	var out strings.Builder
	out.WriteString(paintText(ink, theme.Warning, iconPrefix))
	used := present.MeasureText(iconPrefix)
	x := left + used
	for _, spec := range specs {
		text := " " + present.TruncateText(spec.label, max(room-used-6, 8)) + " " + closeGlyph + " "
		w := present.MeasureText(text)
		if used+w > room && used > present.MeasureText(iconPrefix) {
			break
		}
		out.WriteString(paintText(chipInk, chipGround, text))
		model.layout.bannerChips = append(model.layout.bannerChips, bannerChipHit{
			kind: spec.kind, index: spec.index, row: row, from: x, to: x + w - 1,
		})
		out.WriteString(paintOn(theme.Warning, " "))
		used += w + 1
		x += w + 1
	}
	return out.String()
}

// resolveBannerIcon returns the glyph of the banner: the sort arrow while the banner names
// only a sort, and the filter flag otherwise.
func resolveBannerIcon(tab *app.Tab) cfg.IconKind {
	if len(tab.Filter) > 0 || !tab.Screen.IsEmpty() || len(tab.Sort) == 0 {
		return cfg.IconBanner
	}
	if tab.Sort[0].Direction == core.SortDescending {
		return cfg.IconSortDown
	}
	return cfg.IconSortUp
}

// buildNoRowsHints returns the lines under "no rows": the filters on the result, and the key
// that clears them.
func (model *Model) buildNoRowsHints(connection *app.Connection, tab *app.Tab) []Hint {
	banner := model.describeBanner(connection, tab)
	if banner == "" {
		return nil
	}
	hints := []Hint{{Label: banner}}
	if chord := model.registry.FormatFirstActionChord(
		cfg.ScopeGrid, keymap.ActionClearRewrites); chord != "" {
		hints = append(hints, Hint{Key: chord, Label: "clear the filters"})
	}
	return hints
}

// renderGrid draws the header, the rows and the cursor of the result grid.
func (model *Model) renderGrid(
	connection *app.Connection, tab *app.Tab, shape GridShape, width, height int,
) []string {
	theme := model.styles.Theme
	state := tab.Results.State()

	// The wheel of a run shows the key that stops it, and the note where the engine takes
	// no cancel.
	stop := model.buildKeyLineOf(runningKeySpecs, keyScene{connection: connection})
	note := ""
	if !keymap.AnswersFor(connection.Session.Capabilities(), keymap.NeedsCancelsRunning) {
		note = noCancelNote
	}

	switch state.Kind {
	case app.QueryIdle:
		title := "run a query to see rows here"
		if tab.Kind == app.TabNotebook {
			title = "run a cell to see rows here"
		}
		return model.renderEmptyState(width, height, title, model.buildIdleHints(tab))
	case app.QueryRunning:
		return model.renderWaitingBlock(waitBlock{
			label: "running…", since: model.findRunStart(tab), stop: stop, note: note,
			top: model.layout.gridHeaderRow, left: model.editorLeft + 1,
		}, width, height)
	case app.QueryFailed:
		if fault, found := model.findFailureFault(connection, tab); found {
			return model.renderFailure(tab, fault, state.Message, width, height)
		}
		lines := model.wrapMessage(state.Message, width, height, theme.Error)
		held := len(lines)
		for held > 0 && lines[held-1] == "" {
			held--
		}
		lines = append(lines[:held], model.renderFailedStatement(tab, width, held)...)
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}
	if len(shape.Columns) == 0 {
		return model.renderEmptyState(width, height,
			"the statement returned no result set", []Hint{{Label: model.describeOutcome(state)}})
	}

	// The gutter numbers each row of the result, so the footer can name where the cursor is.
	total := len(shape.Rows)
	gutterWidth := present.MeasureText(format.FormatCount(int64(total))) + gutterGap
	if total == 0 {
		gutterWidth = 0
	}

	rows := max(height-1, 1)
	paneState := model.readPaneView(tab)
	paneState.gridRow = clamp(paneState.gridRow, len(shape.Text))
	paneState.gridColumn = clamp(paneState.gridColumn, len(shape.Columns))
	paneState.gridRowOffset = scrollFrom(
		paneState.gridRow, paneState.gridRowOffset, rows, len(shape.Text), paneState.gridRolled)

	shape.Widths = layout.FitColumnWidths(
		shape.Widths, paneState.columnWidths, width-gutterWidth, columnGap)
	model.layout.gridWidths = shape.Widths
	plan := model.followColumnCursor(tab, shape, width-gutterWidth)
	visible := model.resolveVisibleColumns(tab, plan, len(shape.Columns))
	hidden := countHiddenColumns(tab, plan, len(shape.Columns))
	visible, hidden = peekTrailingColumn(tab, &shape, plan, visible, hidden, gutterWidth, width)

	lines := []string{model.renderGridHeader(tab, shape, visible, hidden, gutterWidth, width)}
	for at := paneState.gridRowOffset; at < len(shape.Text) && len(lines) <= rows; at++ {
		lines = append(lines, model.renderGridRow(
			tab, shape, visible, at, gutterWidth, width))
	}
	model.recordGridColumns(shape, visible, gutterWidth, width, len(lines)-1, paneState.gridRowOffset)
	for at := range tab.Pending.Inserts {
		if len(lines) > rows {
			break
		}
		lines = append(lines, model.renderStagedInsertRow(
			tab.Pending.Inserts[at], shape, visible, at, gutterWidth, width))
	}
	if len(shape.Text) == 0 && len(tab.Pending.Inserts) == 0 {
		lines = append(lines, model.renderEmptyState(width, max(height-1, 1), "no rows",
			model.buildNoRowsHints(connection, tab))...)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	// The bar stands over the last cell of each row, so a result taller than the pane
	// says how much of it is on screen. The header takes the first row, so the track of the
	// bar starts under it.
	model.drawScrollTrack(lines[1:], scrollView{
		offset: paneState.gridRowOffset, rows: rows, total: len(shape.Text),
		// A drag that reaches the foot of a result the server has more of asks for the
		// next page, as a roll of the wheel to the same place does.
		moveTo: func(offset int) tea.Cmd {
			paneState.gridRowOffset, paneState.gridRolled = offset, true
			return model.approachDrawnGridEnd(connection, tab)
		},
	}, model.layout.gridRows.top, model.editorLeft+1, width, theme.Panel)
	return lines
}

// recordGridColumns keeps where each column was drawn, so a press lands on the cell it
// looks like. The pane starts after the object tree, and the gutter holds the row numbers.
func (model *Model) recordGridColumns(
	shape GridShape, visible []int, gutterWidth, width, drawn, offset int,
) {
	// The strip starts at the first column inside the border of the pane, every row opens
	// with a blank, and the gutter of row numbers follows it.
	left := model.editorLeft + 2 + gutterWidth
	columns := make([]columnHit, 0, len(visible))
	edges := make([]columnHit, 0, len(visible))
	// A column cut at the edge of the pane covers only the cells drawn.
	right := model.editorLeft + width
	for _, index := range visible {
		if left > right {
			break
		}
		room := shape.Widths[index] + columnGap
		columns = append(columns, columnHit{
			index: index, from: left, to: min(left+room-1, right),
		})
		// The gap after a column is the border between it and the next one, and a drag on
		// it sets how wide the column is.
		if left+room-1 <= right {
			edges = append(edges, columnHit{
				index: index, from: left + room - columnGap, to: left + room - 1,
			})
		}
		left += room
	}
	model.layout.gridColumns = columns
	model.layout.columnEdges = edges
	model.layout.gridRows.count = drawn
	model.layout.gridRows.offset = offset
	model.layout.gridRows.from = model.editorLeft + 1
	model.layout.gridRows.to = model.editorLeft + width
}

// followColumnCursor plans the columns that fit, and moves the window until the column under
// the cursor is one of them. A window that keeps the cursor outside would leave the reader
// with a cursor they cannot see. A window the wheel moved sideways keeps where it was rolled
// to, and its cursor may stand off screen.
func (model *Model) followColumnCursor(
	tab *app.Tab, shape GridShape, available int,
) layout.ColumnPlan {
	// The window counts places among the columns it scrolls through, in the order they are
	// drawn. The frozen columns take their room first.
	window := tab.BuildColumnWindow(len(shape.Widths))
	widths := make([]int, 0, len(window.Scrolling))
	for _, index := range window.Scrolling {
		widths = append(widths, shape.Widths[index])
	}
	for _, index := range window.Frozen {
		available -= shape.Widths[index] + columnGap
	}
	planColumns := func() layout.ColumnPlan {
		return layout.PlanVisibleColumns(layout.ColumnPlanInput{
			Widths: widths, ColumnOffset: model.readPaneView(tab).gridColumnOffset,
			Available: available, Gap: columnGap,
		})
	}

	if model.readPaneView(tab).gridColumnRolled {
		paneState := model.readPaneView(tab)
		paneState.gridColumnOffset = clamp(paneState.gridColumnOffset, len(widths))
		return planColumns()
	}

	plan := planColumns()
	place := slices.Index(window.Scrolling, model.readPaneView(tab).gridColumn)
	if place < 0 {
		return plan
	}
	// A column wider than the pane can leave the cursor outside the window it was moved to,
	// so the window is moved again, and never more times than there are columns.
	for step := 0; step <= len(widths); step++ {
		switch {
		case place < plan.WindowStart:
			model.readPaneView(tab).gridColumnOffset = place
		case place >= plan.WindowStart+plan.VisibleCount:
			model.readPaneView(tab).gridColumnOffset = place - plan.VisibleCount + 1
		default:
			return plan
		}
		plan = planColumns()
	}
	return plan
}

// hiddenColumns is how many columns stand outside the window at each edge, which the header
// counts for the reader.
type hiddenColumns struct {
	left  int
	right int
}

// countHiddenColumns counts the columns the window leaves out at each edge. A frozen column is
// always drawn, so it is never counted.
func countHiddenColumns(tab *app.Tab, plan layout.ColumnPlan, count int) hiddenColumns {
	scrolling := len(tab.BuildColumnWindow(count).Scrolling)
	start := min(plan.WindowStart, scrolling)
	return hiddenColumns{
		left:  start,
		right: scrolling - min(plan.WindowStart+plan.VisibleCount, scrolling),
	}
}

// resolveVisibleColumns returns the columns drawn, in order: the frozen ones, then the window.
func (model *Model) resolveVisibleColumns(
	tab *app.Tab, plan layout.ColumnPlan, count int,
) []int {
	window := tab.BuildColumnWindow(count)
	start := min(plan.WindowStart, len(window.Scrolling))
	end := min(plan.WindowStart+plan.VisibleCount, len(window.Scrolling))
	return append(window.Frozen, window.Scrolling[start:end]...)
}

// peekTrailingColumn includes a truncated preview of the next off-screen column when a wide
// column would otherwise leave a large empty gap on the right side of the grid.
func peekTrailingColumn(
	tab *app.Tab, shape *GridShape, plan layout.ColumnPlan,
	visible []int, hidden hiddenColumns, gutterWidth, width int,
) ([]int, hiddenColumns) {
	const (
		trailingPreviewMin = 12
		trailingReserve    = 5
	)
	if hidden.right <= 0 {
		return visible, hidden
	}
	window := tab.BuildColumnWindow(len(shape.Columns))
	nextAt := plan.WindowStart + plan.VisibleCount
	if nextAt < 0 || nextAt >= len(window.Scrolling) {
		return visible, hidden
	}
	used := 1 + gutterWidth
	for _, index := range visible {
		used += shape.Widths[index] + columnGap
	}
	remaining := width - used - trailingReserve
	if remaining < trailingPreviewMin {
		return visible, hidden
	}
	nextIndex := window.Scrolling[nextAt]
	if remaining >= shape.Widths[nextIndex] {
		return visible, hidden
	}
	shape.Widths[nextIndex] = remaining
	hidden.right--
	return append(visible, nextIndex), hidden
}

// renderGridHeader draws the names of the columns, with the sort mark on the ones
// sorted by. The name of the column under the cursor is drawn on the accent, and a
// frozen column takes the second accent, so both are told apart at a glance.
func (model *Model) renderGridHeader(
	tab *app.Tab, shape GridShape, visible []int, hidden hiddenColumns,
	gutterWidth, width int,
) string {
	theme := model.styles.Theme
	ground := theme.Header
	focused := model.holdsFocus(tab, app.PaneResult)

	// Every name lays its own ground, so the header needs no second pass to ground it, and
	// the cells it covers are counted as they are written rather than measured again.
	written := strings.Builder{}
	written.Grow(width + (len(visible)+1)*cellEscapeBytes)
	used := 1 + gutterWidth
	if gutterWidth > 0 {
		writeBlanksOn(&written, ground, used-gutterGap)
		writeTextOn(&written, theme.Muted, ground, gridGutterRule)
	} else {
		writeBlanksOn(&written, ground, used)
	}

	for pos, index := range visible {
		name := shape.Columns[index].Name
		label := name
		if index < len(shape.Labels) {
			label = shape.Labels[index]
		}
		// A name too long for the column is cut before the sort mark, so the mark stays.
		if mark := strings.TrimPrefix(label, name); mark != label && mark != "" &&
			present.MeasureText(label) > shape.Widths[index] {
			label = present.TruncateText(name,
				max(shape.Widths[index]-present.MeasureText(mark), 1)) + mark
		}

		highlighted := index == model.readPaneView(tab).gridColumn && focused
		ink, cell := theme.Accent, ground
		switch {
		case highlighted:
			ink, cell = theme.OnAccent, theme.Accent
		case tab.Frozen[index]:
			ink = theme.AccentAlt
		}

		frozenEdge := tab.Frozen[index] && pos+1 < len(visible) && !tab.Frozen[visible[pos+1]]
		// The gap to the next column carries the ground of this one, so the highlight
		// over a name is as wide as the highlight over its values.
		opening := resolveBoldOpening(ink, cell)
		written.WriteString(opening)
		written.WriteString(fitGridCell(label, shape.Widths[index], shape.Numeric[index]))
		if frozenEdge {
			written.WriteString(resetSequence)
			divInk := theme.Faint
			if highlighted {
				divInk = theme.OnAccent
			}
			writeTextOn(&written, divInk, cell, "│")
			writeBlanksOn(&written, ground, columnGap-1)
		} else {
			writeBlanks(&written, columnGap)
			written.WriteString(resetSequence)
		}
		used += shape.Widths[index] + columnGap
	}

	row := written.String()
	if used > width {
		row = padStyledOn(truncateStyled(row, width), width, ground)
	} else if used < width {
		row += paintBlanks(ground, width-used)
	}
	return model.paintHiddenColumnMarks(row, hidden, gutterWidth, ground)
}

// paintHiddenColumnMarks writes how many columns stand outside the window at each edge of the
// header. A mark is laid over the row rather than set inside it, because a mark in the flow
// would take cells from the columns and move every column with them.
func (model *Model) paintHiddenColumnMarks(
	line string, hidden hiddenColumns, gutterWidth int, ground color.Color,
) string {
	if hidden.left > 0 {
		// The mark stands over the gutter, which the header leaves blank. A count wider than
		// the gutter is dropped, so it does not cover the rule.
		counted := model.icons.Icon(cfg.IconStepBack) + strconv.Itoa(hidden.left)
		if present.MeasureText(counted) > gutterWidth+1-gutterGap {
			counted = model.icons.Icon(cfg.IconStepBack)
		}
		line = model.styles.paintOverStart(line, counted, ground)
	}
	if hidden.right > 0 {
		line = model.styles.paintOverEnd(line,
			strconv.Itoa(hidden.right)+model.icons.Icon(cfg.IconStepOn), ground)
	}
	return line
}

// waitBlock says what a pane draws while it waits: the label of the wait, when it began, and
// the key that stops it where the wait can be stopped.
type waitBlock struct {
	label string
	since time.Time
	// The key that stops the wait, and where the block lands on the screen, so a press on
	// the word runs it.
	stop      *KeyLine
	top, left int
	// note is drawn where the stop key would be, for a wait no key stops.
	note string
}

// renderWaitingBlock draws the wheel of a wait in the middle of the pane, where an empty pane
// draws what it waits for, so a wait reads the same way whichever view is waiting. A wait that
// can be stopped names the key beside the wheel, and a press on the word stops it.
func (model *Model) renderWaitingBlock(wait waitBlock, width, height int) []string {
	written := model.renderThinkingLine(
		wait.label, wait.since, model.styles.Theme.Panel)
	text := ""
	switch {
	case !wait.stop.isEmpty():
		text = "  " + wait.stop.buildText()
	case wait.note != "":
		text = "  " + wait.note
	}

	wheel := measureStyledWidth(written)
	left := max((width-wheel-present.MeasureText(text))/2, 0)
	switch {
	case !wait.stop.isEmpty():
		written += paintOn(model.styles.Theme.Panel, "  ") +
			model.writeKeyLine(wait.stop, model.styles.Theme.Panel,
				wait.top+roundHalfUp(height-1), wait.left+left+wheel+2)
	case wait.note != "":
		written += paintText(model.styles.Theme.Muted, model.styles.Theme.Panel, text)
	}

	return centerRows([]string{strings.Repeat(" ", left) + written}, height)
}

// findRunStart returns when the statement on screen began to run.
func (model *Model) findRunStart(tab *app.Tab) time.Time {
	if active := tab.Results.Active(); active != nil {
		return active.StartedAt
	}
	return time.Time{}
}

// renderGridRow draws one row of the grid: the gutter, then each cell of the window.
func (model *Model) renderGridRow(
	tab *app.Tab, shape GridShape, visible []int, at, gutterWidth, width int,
) string {
	theme := model.styles.Theme
	rowIndex := shape.RowIndexes[at]
	focused := model.holdsFocus(tab, app.PaneResult)
	onCursor := at == model.readPaneView(tab).gridRow
	deleted := tab.Pending.DeletedRows[rowIndex]

	// The row under the cursor and a row staged for removal both stand out from the
	// zebra stripe the rest of the grid carries.
	ground := theme.Panel
	if at%2 == 1 {
		ground = theme.Zebra
	}
	// The cursor row keeps its ground when the grid loses the focus.
	if deleted || onCursor {
		ground = theme.Header
	}

	gutterInk := theme.Muted
	switch {
	case onCursor && focused:
		gutterInk = theme.Accent
	case onCursor:
		gutterInk = theme.Text
	}
	// The row grows a cell at a time, so it is built in one buffer rather than joined
	// again for every column. Every cell lays its own ground, so the row needs no second
	// pass to ground it, and the cells it covers are counted as they are written rather
	// than measured again at the end.
	written := strings.Builder{}
	written.Grow(width + (len(visible)+1)*cellEscapeBytes)
	gutterMark := " "
	if deleted {
		gutterMark = "-"
	} else if hasStagedRowEdit(tab.Pending, rowIndex) {
		gutterMark = "*"
		gutterInk = theme.Success
	}
	used := 1 + gutterWidth
	writeTextOn(&written, gutterInk, ground,
		gutterMark+layout.FitTextRight(format.FormatCount(int64(rowIndex+1)), gutterWidth-gutterGap))
	writeTextOn(&written, theme.Muted, ground, gridGutterRule)

	for pos, index := range visible {
		cell := ""
		if index < len(shape.Text[at]) {
			cell = shape.Text[at][index]
		}

		// A staged edit is drawn as the value it will write, so the grid shows what
		// will run. Naming a cell to look one up costs more than the whole of the rest
		// of the cell, so a grid with nothing staged asks nothing.
		staged := false
		if len(tab.Pending.Edits) > 0 {
			if edit, held := tab.Pending.Edits[core.BuildEditKey(rowIndex, index)]; held {
				cell = core.DescribeCellValue(edit.Value)
				if edit.Value.Kind == core.CellNull {
					cell = format.NullDisplay
				}
				staged = true
			}
		}
		if cell == "" {
			cell = format.EmptyTextDisplay
		}
		if shape.Numeric[index] && !staged {
			cell = layout.AlignDecimal(cell, shape.Fractions[index])
		}

		// Every cell sets its own ground, otherwise the cursor highlight bleeds across
		// the rest of the row. The column of the cursor carries the ground of the row of
		// the cursor, so the two cross on the cell and a wide grid says where the cursor
		// is without a search.
		onColumn := index == model.readPaneView(tab).gridColumn && focused
		highlighted := onCursor && onColumn
		r0, r1, c0, c1, hasRange := model.readPaneView(tab).readGridSelectionRange()
		inRange := hasRange && at >= r0 && at <= r1 &&
			isInVisualColumnRange(tab.ListDrawnColumns(len(shape.Columns)), c0, c1, index)
		cellGround := ground
		switch {
		case highlighted:
			cellGround = theme.Accent
		case inRange && !deleted:
			cellGround = theme.Selection
		case onColumn && !deleted:
			cellGround = theme.Header
		case onCursor && index == model.readPaneView(tab).gridColumn:
			cellGround = theme.Selection
		}

		ink := theme.Text
		switch {
		case highlighted:
			ink = theme.OnAccent
		case deleted:
			ink = theme.Error
		case staged:
			ink = theme.Success
		case cell == format.NullDisplay || cell == format.EmptyTextDisplay:
			ink = theme.Muted
		}

		frozenEdge := tab.Frozen[index] && pos+1 < len(visible) && !tab.Frozen[visible[pos+1]]
		writeTextOn(&written, ink, cellGround,
			fitGridCell(cell, shape.Widths[index], shape.Numeric[index]))
		if frozenEdge {
			divInk := theme.Faint
			if highlighted {
				divInk = theme.OnAccent
			}
			writeTextOn(&written, divInk, cellGround, "│")
			writeBlanksOn(&written, ground, columnGap-1)
		} else {
			writeBlanksOn(&written, cellGround, columnGap)
		}
		used += shape.Widths[index] + columnGap
	}
	// A plan that keeps the columns inside the pane leaves nothing to cut, so the cut is
	// kept for the row that overflows it.
	if used > width {
		return padStyledOn(truncateStyled(written.String(), width), width, ground)
	}
	writeBlanksOn(&written, ground, width-used)
	return written.String()
}

// gridGutterRule is drawn between the row numbers and the first column.
const gridGutterRule = "│ "

// fitGridCell fits a cell to its column, against the right edge in a column of numbers.
func fitGridCell(text string, width int, numeric bool) string {
	if numeric {
		return layout.FitTextRight(text, width)
	}
	return present.FitText(text, width)
}

// buildGutterText writes a row number into the gutter, which holds it against its right
// edge and keeps one cell of air before the first column.
func buildGutterText(label string, gutterWidth int) string {
	if gutterWidth == 0 {
		return ""
	}
	room := max(gutterWidth-1-present.MeasureText(label), 0)
	return strings.Repeat(" ", room) + label + " "
}

// describeOutcome writes what a statement with no result set did.
func (model *Model) describeOutcome(state app.QueryState) string {
	if state.Result.HasAffected {
		return format.FormatRowCount(state.Result.Affected) + " affected · " +
			format.FormatDuration(state.Result.Elapsed)
	}
	return format.FormatDuration(state.Result.Elapsed)
}

// renderEmptyState draws a pane with nothing in it: what it waits for, and the key for it.
func (model *Model) renderEmptyState(width, height int, title string, keys []Hint) []string {
	if !model.showsKeyHints() {
		keys = keepKeylessHints(keys)
	}
	// The block stands in the middle of the pane. A line in the top corner of a tall
	// pane looks like a leftover, not like a hint.
	block := []string{model.styles.Muted().Render(present.TruncateText(title, width-2))}
	if len(keys) > 0 {
		// Two blank rows stand between the title and the keys.
		block = append(block, "", "")
		keyWidth := 0
		for _, hint := range keys {
			if hint.Key != "" {
				keyWidth = max(keyWidth, present.MeasureText(hint.Key)+emptyStateKeyGap)
			}
		}
		for _, hint := range keys {
			block = append(block,
				model.styles.Accent().Render(present.PadText(hint.Key, keyWidth))+
					model.styles.Faint().Render(hint.Label))
		}
	}

	// The title stands on its own, and the keys line up as one block under it, so both
	// sit in the middle of the pane. A title is a line of text, which keeps the odd cell
	// on its right; the keys are a block, which keeps it on its left.
	widest := 0
	for _, line := range block[1:] {
		if measured := measureStyledWidth(line); measured > widest {
			widest = measured
		}
	}
	centre := func(line string, left int) string {
		if left < 0 {
			left = 0
		}
		return strings.Repeat(" ", left) + line
	}

	drawn := make([]string, 0, len(block))
	drawn = append(drawn, centre(block[0], (width-measureStyledWidth(block[0]))/2))
	for _, line := range block[1:] {
		drawn = append(drawn, centre(line, roundHalfUp(width-widest)))
	}
	return centerRows(drawn, height)
}

// emptyStateKeyGap is the gap between the key column and the label column of an empty pane.
const emptyStateKeyGap = 2

func (model *Model) renderStagedInsertRow(
	inserted map[string]any, shape GridShape, visible []int, insertIndex, gutterWidth, width int,
) string {
	theme := model.styles.Theme
	ground := theme.Panel
	if insertIndex%2 == 1 {
		ground = theme.Zebra
	}
	written := strings.Builder{}
	written.Grow(width + (len(visible)+1)*cellEscapeBytes)
	used := 1 + gutterWidth
	writeTextOn(&written, theme.Success, ground,
		"+"+layout.FitTextRight("new", gutterWidth-gutterGap))
	writeTextOn(&written, theme.Muted, ground, gridGutterRule)
	location := model.settings.TimeZone.ResolveLocation()
	for _, index := range visible {
		cell := format.NullDisplay
		ink := theme.Muted
		if index < len(shape.Columns) {
			if value, held := inserted[shape.Columns[index].Name]; held && value != nil {
				cell = core.CollapseWhitespace(format.SafeText(
					format.FormatColumnForViewer(value, shape.Columns[index], location)))
				if cell == "" {
					cell = format.EmptyTextDisplay
				} else {
					ink = theme.Success
				}
			}
		}
		writeTextOn(&written, ink, ground,
			fitGridCell(cell, shape.Widths[index], shape.Numeric[index]))
		writeBlanksOn(&written, ground, columnGap)
		used += shape.Widths[index] + columnGap
	}
	if used > width {
		return padStyledOn(truncateStyled(written.String(), width), width, ground)
	}
	writeBlanksOn(&written, ground, width-used)
	return written.String()
}

func hasStagedRowEdit(pending core.PendingChanges, rowIndex int) bool {
	for _, edit := range pending.Edits {
		if edit.RowIndex == rowIndex {
			return true
		}
	}
	return false
}

// buildIdleHints returns the keys of a result pane with nothing run yet. An action with no
// chord is left out.
func (model *Model) buildIdleHints(tab *app.Tab) []Hint {
	type idleHint struct {
		scope  cfg.KeyScope
		action keymap.ActionID
		label  string
	}
	shown := []idleHint{
		{cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run the statement"},
		{cfg.ScopeTree, keymap.ActionOpenNode, "open the object selected in the tree"},
		{cfg.ScopeGlobal, keymap.ActionShowHistory, "open query history"},
	}
	if model.offersAi() {
		shown = append(shown, idleHint{cfg.ScopeGlobal, keymap.ActionShowAiChat, "ask AI to write a query"})
	}
	switch tab.Kind {
	case app.TabNotebook:
		shown = []idleHint{
			{cfg.ScopeNotebook, keymap.ActionRunCell, "run the cell"},
			{cfg.ScopeGlobal, keymap.ActionRunBatch, "run every cell"},
			{cfg.ScopeNotebook, keymap.ActionAddCellBelow, "add a cell"},
		}
	case app.TabBuilder:
		shown = []idleHint{
			{cfg.ScopeBuilder, keymap.ActionAddBuilderTable, "add a table"},
			{cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run the query"},
		}
	}
	hints := []Hint{}
	for _, hint := range shown {
		if key := model.registry.FormatFirstActionChord(hint.scope, hint.action); key != "" {
			hints = append(hints, Hint{Key: key, Label: hint.label})
		}
	}
	return hints
}

// wrapMessage draws a message over several rows, so a long error is read whole. It opens
// with the mark a fault carries in the editor, and the rows under the first line up with it,
// so a failure reads the same way in both panes.
func (model *Model) wrapMessage(
	message string, width, height int, ink color.Color,
) []string {
	ground := model.styles.Theme.Panel
	style := lipgloss.NewStyle().Foreground(ink).Background(ground)
	written := model.writeProblemSign()
	sign := paintText(ink, ground, written)
	indent := paintBlanks(ground, present.MeasureText(written))
	wrapped := lipgloss.NewStyle().
		Width(max(width-2-present.MeasureText(written), 1)).Render(message)

	lines := []string{}
	for line := range strings.SplitSeq(wrapped, "\n") {
		if len(lines) >= height {
			break
		}
		opening := indent
		if len(lines) == 0 {
			opening = sign
		}
		lines = append(lines, " "+opening+style.Render(line))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

// mostFailedStatementLines is the most lines of the failed statement the result pane draws.
const mostFailedStatementLines = 4

// renderFailedStatement draws the failed statement under the fault, and the key that selects
// it in the editor where the editor holds it. at is the pane row of the first line.
func (model *Model) renderFailedStatement(tab *app.Tab, width, at int) []string {
	theme := model.styles.Theme
	ground := theme.Panel
	active := tab.Results.Active()
	if active == nil || strings.TrimSpace(active.Source) == "" {
		return nil
	}
	indent := paintBlanks(ground, 1+present.MeasureText(model.writeProblemSign()))
	room := max(width-2-measureStyledWidth(indent), 1)
	lines := []string{""}
	written := strings.Split(strings.TrimSpace(active.Source), "\n")
	for index, line := range written {
		if index == mostFailedStatementLines {
			lines = append(lines, indent+paintText(theme.Faint, ground, "…"))
			break
		}
		lines = append(lines, indent+paintText(theme.Muted, ground,
			present.TruncateText(strings.TrimRight(line, " \t"), room)))
	}
	if _, _, found := tab.Editor.FindStatement(active.Source); !found ||
		tab.Kind == app.TabNotebook || !tab.EditorVisible() {
		return lines
	}
	chord := model.registry.FormatFirstActionChord(cfg.ScopeGrid, keymap.ActionOpenRow)
	if chord == "" || !model.showsKeyHints() {
		return lines
	}
	key := chord + " select the statement"
	model.recordButton(model.layout.gridHeaderRow+at+len(lines)+1,
		model.editorLeft+1+measureStyledWidth(indent), present.MeasureText(key),
		cfg.ScopeGrid, keymap.ActionOpenRow)
	return append(lines, "", indent+paintText(theme.Accent, ground, chord)+
		paintText(theme.Faint, ground, " select the statement"))
}

// renderFailure draws a failed run whose fault the editor also found: the fault and its
// place, the suggested name, and the server message under them.
func (model *Model) renderFailure(
	tab *app.Tab, fault editor.Diagnostic, message string, width, height int,
) []string {
	theme := model.styles.Theme
	ground := theme.Panel
	indent := paintBlanks(ground, 1+present.MeasureText(model.writeProblemSign()))

	at := editor.ResolvePosition(tab.Editor.Text, fault.Start)
	place := "line " + strconv.Itoa(at.Line) + ", column " + strconv.Itoa(at.Column)
	headline := model.writeProblemSign() + strings.ReplaceAll(fault.Message, "\n", " ")
	room := max(width-2-present.MeasureText(place)-2, 1)
	lines := []string{paintOn(ground, " ") +
		padStyledOn(paintText(theme.Error, ground, present.TruncateText(headline, room)),
			width-2-present.MeasureText(place), ground) +
		paintText(theme.Muted, ground, place)}

	if fault.Suggestion != "" {
		line := indent + paintText(theme.Muted, ground, "did you mean ") +
			paintText(theme.Accent, ground, fault.Suggestion) +
			paintText(theme.Muted, ground, "?")
		if chord := model.registry.FormatFirstActionChord(
			cfg.ScopeGlobal, keymap.ActionApplySuggestion); chord != "" && model.showsKeyHints() {
			key := chord + " replace"
			model.recordButton(model.layout.gridHeaderRow+len(lines),
				model.editorLeft+1+measureStyledWidth(line)+3, present.MeasureText(key),
				cfg.ScopeGlobal, keymap.ActionApplySuggestion)
			line += paintOn(ground, "   ") + paintText(theme.Accent, ground, chord) +
				paintText(theme.Faint, ground, " replace")
		}
		lines = append(lines, line)
	}

	lines = append(lines, model.renderFailedStatement(tab, width, len(lines))...)
	lines = append(lines, "")
	detail := lipgloss.NewStyle().Width(max(width-2-measureStyledWidth(indent), 1)).
		Render("server: " + message)
	for written := range strings.SplitSeq(detail, "\n") {
		lines = append(lines, indent+paintText(theme.Faint, ground, written))
	}
	paneState := model.readPaneView(tab)
	maxOffset := max(len(lines)-height, 0)
	paneState.gridRowOffset = min(max(paneState.gridRowOffset, 0), maxOffset)
	lines = lines[paneState.gridRowOffset:]
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// resolveViewContent returns what the view drawn shows. The statistics of a statement and the
// fields of a result are read from the result itself, so they are built for the frame that
// draws them rather than asked for.
func (model *Model) resolveViewContent(tab *app.Tab, drawn app.ResultView) app.PaneContent {
	switch drawn {
	case app.ViewTree:
		return app.PaneContent{Kind: app.DataTree}
	case app.ViewStatistics:
		return app.PaneContent{Kind: app.DataStatistics, Statistics: tab.BuildStatistics()}
	case app.ViewCompare:
		return model.resolveRowDiff(tab)
	case app.ViewFields:
		active := tab.Results.Active()
		if active == nil || active.State.Kind != app.QuerySucceeded {
			return app.PaneContent{Kind: app.DataIdle, Reason: needsResult}
		}
		return app.PaneContent{
			Kind: app.DataResultColumns, ResultColumns: active.State.Result.Columns,
		}
	}
	return tab.ViewData
}

// renderDetailView draws the view that is not the grid: the columns, the indexes, the
// constraints, the DDL, the statistics or the plan.
func (model *Model) renderDetailView(
	connection *app.Connection, tab *app.Tab, drawn app.ResultView, width, height, top int,
) []string {
	theme := model.styles.Theme
	content := model.resolveViewContent(tab, drawn)

	switch content.Kind {
	case app.DataTree:
		return model.renderDocumentTree(connection, tab, width, height)
	case app.DataLoading:
		return model.renderWaitingBlock(waitBlock{
			label: "reading…", since: content.StartedAt,
		}, width, height)
	case app.DataIdle:
		return model.renderEmptyState(width, height, content.Reason, nil)
	case app.DataFailed:
		return model.wrapMessage(content.Message, width, height, theme.Error)
	case app.DataDDL:
		return model.renderWideLines(tab, content.Lines, width, height)
	case app.DataDiff:
		return model.renderDiff(tab, content.DiffLines, width, height)
	case app.DataRowDiff:
		return model.renderRowDiff(tab, content.RowDiff, width, height)
	case app.DataStatistics:
		return model.renderStatistics(tab, content.Statistics, width, height)
	case app.DataPlan:
		return model.renderPlan(tab, content.Plan, width, height, top)
	case app.DataColumns:
		return model.renderTable(tab,
			model.buildColumnRows(content.Columns, content.ForeignKeys), width, height)
	case app.DataResultColumns:
		return model.renderTable(tab, buildResultFieldRows(
			connection.DescribeResultFields(tab, content.ResultColumns)), width, height)
	case app.DataIndexes:
		return model.renderTable(tab, model.buildIndexRows(content.Indexes), width, height)
	case app.DataConstraints:
		return model.renderTable(tab,
			model.buildConstraintRows(content.Constraints), width, height)
	}
	return model.renderEmptyState(width, height, "no details", nil)
}

// detailTable is the header and the rows of a read-only table.
type detailTable struct {
	Headers []string
	Rows    [][]string
	// True for a row the relation is keyed by, whose name carries the second accent.
	Accented []bool
	// NameColumn is the column of the row names.
	NameColumn int
}

// detailGap is the gap between one column of a detail table and the next.
const detailGap = 2

// buildColumnRows writes the columns of a relation as a table.
func (model *Model) buildColumnRows(
	columns []db.ColumnDetail, keys []db.ForeignKey,
) detailTable {
	table := detailTable{Headers: []string{"column", "type", "nullable", "default", "key"}}
	for _, column := range columns {
		nullable := "no"
		if column.Nullable {
			nullable = "yes"
		}
		table.Rows = append(table.Rows, []string{
			markKeyRow(column.IsPrimaryKey) + column.Name, column.DataType, nullable,
			column.DefaultValue, describeColumnKey(column, keys),
		})
		table.Accented = append(table.Accented, column.IsPrimaryKey)
	}
	return table
}

// describeColumnKey returns the keys a column is part of: PK, and the target of each
// foreign key that starts from it.
func describeColumnKey(column db.ColumnDetail, keys []db.ForeignKey) string {
	parts := []string{}
	if column.IsPrimaryKey {
		parts = append(parts, "PK")
	}
	for _, key := range keys {
		at := slices.Index(key.Columns, column.Name)
		if at < 0 {
			continue
		}
		target := key.TargetTable
		if at < len(key.TargetColumns) {
			target += "." + key.TargetColumns[at]
		}
		parts = append(parts, "→ "+target)
	}
	return strings.Join(parts, " · ")
}

// keyRowMark stands before the name of a row the server keys a relation by.
const keyRowMark = "◆ "

// markKeyRow writes the mark before a name, and the room it takes before every other
// name, so the names of a table line up.
func markKeyRow(keyed bool) string {
	if keyed {
		return keyRowMark
	}
	return "  "
}

// buildResultFieldRows writes the fields of a result as a table.
func buildResultFieldRows(fields []app.ResultField) detailTable {
	table := detailTable{
		Headers: []string{"#", "column", "type", "nullable", "key", "source"}, NameColumn: 1,
	}
	for at, field := range fields {
		key := ""
		switch {
		case field.PrimaryKey:
			key = "PK"
		case field.ForeignKey != "":
			key = "→ " + field.ForeignKey
		}
		table.Rows = append(table.Rows, []string{
			strconv.Itoa(at + 1), markKeyRow(field.PrimaryKey) + field.Name, field.Type,
			field.Nullable, key, field.Source,
		})
		table.Accented = append(table.Accented, field.PrimaryKey)
	}
	return table
}

// buildIndexRows writes the indexes of a relation as a table.
func (model *Model) buildIndexRows(indexes []db.IndexDetail) detailTable {
	table := detailTable{Headers: []string{"index", "unique", "definition"}}
	for _, index := range indexes {
		unique := "no"
		if index.IsUnique {
			unique = "yes"
		}
		table.Rows = append(table.Rows, []string{
			markKeyRow(index.IsPrimary) + index.Name, unique, index.Definition,
		})
		table.Accented = append(table.Accented, index.IsPrimary)
	}
	return table
}

// buildConstraintRows writes the constraints of a relation as a table.
func (model *Model) buildConstraintRows(constraints []db.ConstraintDetail) detailTable {
	table := detailTable{Headers: []string{"constraint", "kind", "definition"}}
	for _, constraint := range constraints {
		table.Rows = append(table.Rows, []string{
			"  " + constraint.Name, string(constraint.Kind), constraint.Definition,
		})
	}
	return table
}

// renderTable draws a read-only table, with its columns measured from their content.
// Long values in the last column wrap under that column.
func (model *Model) renderTable(
	tab *app.Tab, table detailTable, width, height int,
) []string {
	paneState := model.readPaneView(tab)
	if len(table.Rows) == 0 {
		return model.renderEmptyState(width, height, "no entries", nil)
	}

	theme := model.styles.Theme
	widths := layout.PlanDetailColumns(table.Headers, table.Rows, width-2, detailGap)
	rows := max(height-1, 1)

	gap := strings.Repeat(" ", detailGap)
	var header strings.Builder
	header.WriteString(paintOn(theme.Header, " "))
	for at, name := range table.Headers {
		header.WriteString(paintText(theme.Accent, theme.Header, present.FitText(name, widths[at])+gap))
	}
	headerLine := padStyledOn(header.String(), width, theme.Header)

	lastColumn := len(widths) - 1
	prefixWidth := 1
	for column := 0; column < lastColumn; column++ {
		prefixWidth += widths[column] + detailGap
	}

	drawn := make([]string, 0, len(table.Rows))
	for at, row := range table.Rows {
		ground := theme.Panel
		if at%2 == 1 {
			ground = theme.Zebra
		}
		// The name of a row the relation is keyed by carries the second accent.
		nameInk := theme.Text
		if at < len(table.Accented) && table.Accented[at] {
			nameInk = theme.AccentAlt
		}

		var head strings.Builder
		head.WriteString(paintOn(ground, " "))
		for column := 0; column < lastColumn && column < len(row); column++ {
			ink := theme.Text
			if column == table.NameColumn {
				ink = nameInk
			}
			head.WriteString(paintText(ink, ground, present.FitText(row[column], widths[column])+gap))
		}
		if lastColumn < 0 || lastColumn >= len(row) {
			drawn = append(drawn, padStyledOn(head.String(), width, ground))
			continue
		}
		lastInk := theme.Text
		if lastColumn == table.NameColumn {
			lastInk = nameInk
		}
		lastWidth := max(widths[lastColumn], 1)
		wrapped := layout.WrapWords(core.CollapseWhitespace(row[lastColumn]), lastWidth)
		if len(wrapped) == 0 {
			wrapped = []string{""}
		}
		for line, part := range wrapped {
			prefix := head.String()
			if line > 0 {
				prefix = paintOn(ground, strings.Repeat(" ", prefixWidth))
			}
			drawn = append(drawn, padStyledOn(
				prefix+paintText(lastInk, ground, present.FitText(part, lastWidth)+gap),
				width, ground))
		}
	}

	paneState.detailOffset = clampOffset(paneState.detailOffset, rows, len(drawn))
	bodyLines := make([]string, 0, rows)
	for at := paneState.detailOffset; at < len(drawn) && len(bodyLines) < rows; at++ {
		bodyLines = append(bodyLines, drawn[at])
	}
	for len(bodyLines) < rows {
		bodyLines = append(bodyLines, "")
	}
	bodyLines = model.drawScrollTrack(bodyLines, scrollView{
		offset: paneState.detailOffset, rows: rows, total: len(drawn),
		moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
	}, model.layout.detailTop+1, model.editorLeft+1, width, theme.Panel)
	return append([]string{headerLine}, bodyLines...)
}

// statisticLabelGap is the space between the widest statistic label and the values.
const statisticLabelGap = 2

// renderStatistics draws what a statement with no result set did: the label of each line in
// the muted ink, and the line that reports what changed marked.
func (model *Model) renderStatistics(
	tab *app.Tab, held []app.Statistic, width, height int,
) []string {
	theme := model.styles.Theme
	if len(held) == 0 {
		return model.renderEmptyState(width, height, "no statistics to show", nil)
	}
	paneState := model.readPaneView(tab)
	paneState.detailOffset = clampOffset(paneState.detailOffset, height, len(held))

	labelWidth := 0
	for _, line := range held {
		labelWidth = max(labelWidth, present.MeasureText(line.Label))
	}
	labelWidth += statisticLabelGap
	room := max(width-1-labelWidth, 1)
	lines := make([]string, 0, height)
	for at := model.readPaneView(tab).detailOffset; at < len(held) && len(lines) < height; at++ {
		line := held[at]
		written := present.TruncateText(line.Value, room)
		value := paintText(theme.Text, theme.Panel, written)
		if line.Leading {
			value = model.styles.Bold(theme.AccentAlt, theme.Panel).Render(written)
		}
		lines = append(lines, paintOn(theme.Panel, " ")+
			paintText(theme.Muted, theme.Panel,
				present.PadText(line.Label, labelWidth))+value)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return model.drawScrollTrack(lines, scrollView{
		offset: model.readPaneView(tab).detailOffset, rows: height, total: len(held),
		moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
	}, model.layout.detailTop, model.editorLeft+1, width, theme.Panel)
}

// renderLines draws a block of text, coloured as SQL where it is a definition.
func (model *Model) renderLines(
	tab *app.Tab, held []string, width, height, top int, asSQL bool,
) []string {
	theme := model.styles.Theme
	if len(held) == 0 {
		return model.renderEmptyState(width, height, "no text", nil)
	}
	paneState := model.readPaneView(tab)
	paneState.detailOffset = clampOffset(paneState.detailOffset, height, len(held))

	// A definition is SQL, so it is coloured the way the editor colours a statement.
	highlights := map[int][]lineHighlight{}
	if asSQL {
		highlights = buildSQLLineHighlights(strings.Join(held, "\n"))
	}

	lines := make([]string, 0, height)
	for at := model.readPaneView(tab).detailOffset; at < len(held) && len(lines) < height; at++ {
		lines = append(lines, paintOn(theme.Panel, " ")+
			model.renderCodeLine(codeLine{
				text: held[at], spans: highlights[at], width: width - 1}))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	// The bar stands over the last cell of each row, so a definition taller than the pane
	// says how much of it is on screen.
	return model.drawScrollTrack(lines, scrollView{
		offset: model.readPaneView(tab).detailOffset, rows: height, total: len(held),
		moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
	}, top, model.editorLeft+1, width, theme.Panel)
}

// renderWideLines draws the DDL, coloured as SQL. A line wider than the pane is cut with an
// ellipsis at each cut edge, and the view scrolls sideways.
func (model *Model) renderWideLines(
	tab *app.Tab, held []string, width, height int,
) []string {
	theme := model.styles.Theme
	if len(held) == 0 {
		return model.renderEmptyState(width, height, "no text", nil)
	}
	paneState := model.readPaneView(tab)
	paneState.detailOffset = clampOffset(paneState.detailOffset, height, len(held))
	textWidth := max(width-2, 1)
	model.readPaneView(tab).detailColumnOffset = clampOffset(
		model.readPaneView(tab).detailColumnOffset, textWidth, measureWidestLine(held, 0, len(held)))

	highlights := buildSQLLineHighlights(strings.Join(held, "\n"))
	cut := paintText(theme.Muted, theme.Panel, "…")
	lines := make([]string, 0, height)
	for at := model.readPaneView(tab).detailOffset; at < len(held) && len(lines) < height; at++ {
		cells := present.MeasureText(held[at])
		left := paintOn(theme.Panel, " ")
		if model.readPaneView(tab).detailColumnOffset > 0 && cells > 0 {
			left = cut
		}
		drawn := codeLine{text: held[at], spans: highlights[at], width: textWidth,
			columnOffset: model.readPaneView(tab).detailColumnOffset}
		right := paintOn(theme.Panel, " ")
		if cells-model.readPaneView(tab).detailColumnOffset > textWidth {
			drawn.width = textWidth - 1
			right = cut + right
		}
		lines = append(lines, left+model.renderCodeLine(drawn)+right)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return model.drawScrollTrack(lines, scrollView{
		offset: model.readPaneView(tab).detailOffset, rows: height, total: len(held),
		moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
	}, model.layout.detailTop, model.editorLeft+1, width, theme.Panel)
}

// The widths of the plan tree: the narrowest label, the row counts and the time of a node
// alone.
const (
	narrowestPlanLabel = 12
	planRowsWidth      = 28
	planTimeWidth      = 10
	// planBarWidth is the bar that draws the share of the run one node took, and
	// wholeShare is the whole that share is measured against.
	planBarWidth = 8
	wholeShare   = 1.0
)

// renderPlan draws the plan as a tree, or as the server sent it. The strip over it
// says what the plan cost and which keys read it another way.
func (model *Model) renderPlan(
	tab *app.Tab, plan query.QueryPlan, width, height int, row int,
) []string {
	paneState := model.readPaneView(tab)
	theme := model.styles.Theme
	keys := model.buildKeyLineOf(planStripKeySpecs, keyScene{tab: tab})
	// The strip opens at the first column inside the border of the pane, and its keys are
	// held against the right end of it.
	left := model.editorLeft + 1
	written := model.writeKeyLine(keys, theme.Header, row, left+width-1-measureKeyLine(keys))
	lines := []string{model.styles.RenderStrip(theme.Header, width,
		model.buildPlanCostLine(plan, row, left+1), written)}

	body := height - 1
	if tab.RawPlan {
		return append(lines,
			model.renderLines(tab, strings.Split(plan.Raw, "\n"), width, body,
				model.layout.detailTop+1, false)...)
	}

	lines = append(lines, model.renderPlanHeader(plan, width))
	body--

	// A node with a detail takes a second row, so the rows are built first and then
	// the window is taken from them.
	drawn := []string{}
	for at, row := range result.FlattenPlan(plan) {
		drawn = append(drawn, model.renderPlanRow(plan, row, at, width))
		if row.Node.Detail != "" {
			drawn = append(drawn, model.renderPlanDetail(row, at, width))
		}
	}

	paneState.detailOffset = clampOffset(paneState.detailOffset, body, len(drawn))
	bodyLines := make([]string, 0, max(body, 0))
	for at := paneState.detailOffset; at < len(drawn) && len(bodyLines) < body; at++ {
		bodyLines = append(bodyLines, drawn[at])
	}
	for len(bodyLines) < body {
		bodyLines = append(bodyLines, "")
	}
	if body > 0 {
		bodyLines = model.drawScrollTrack(bodyLines, scrollView{
			offset: paneState.detailOffset, rows: body, total: len(drawn),
			moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
		}, model.layout.detailTop+2, left, width, theme.Panel)
	}
	return append(lines, bodyLines...)
}

// planColumns holds the responsive metric widths of the plan tree.
type planColumns struct {
	rowsWidth    int
	timeWidth    int
	totalWidth   int
	barWidth     int
	percentWidth int
}

const planPercentWidth = 5

func buildPlanColumns(plan query.QueryPlan, width int) planColumns {
	cols := planColumns{rowsWidth: planRowsWidth, timeWidth: planTimeWidth}
	if plan.Analyzed {
		cols.totalWidth = planTimeWidth
		cols.barWidth = planBarWidth
		cols.percentWidth = planPercentWidth
	}
	const comfortablePlanLabel = 24
	available := width - comfortablePlanLabel - 3
	total := func() int {
		return cols.rowsWidth + cols.timeWidth + cols.totalWidth + cols.barWidth + cols.percentWidth
	}
	if total() > available && cols.totalWidth > 0 {
		cols.totalWidth = 0
	}
	if total() > available && cols.barWidth > 0 {
		cols.barWidth = 0
		cols.percentWidth = 0
	}
	if total() > available {
		cols.rowsWidth = max(available-cols.timeWidth, narrowestPlanLabel)
	}
	return cols
}

// renderPlanHeader draws the names of the columns of the plan tree.
func (model *Model) renderPlanHeader(plan query.QueryPlan, width int) string {
	theme := model.styles.Theme
	cols := buildPlanColumns(plan, width)
	right := present.FitText("rows", cols.rowsWidth) + present.PadText("self", cols.timeWidth)
	if cols.totalWidth > 0 {
		right += present.PadText("total", cols.totalWidth)
	}
	if cols.barWidth > 0 {
		right += present.PadText("share", cols.barWidth+cols.percentWidth)
	}
	return model.styles.RenderStrip(theme.Header, width,
		paintText(theme.Muted, theme.Header, "node"), paintText(theme.Muted, theme.Header, right))
}

// buildPlanCostLine writes what the plan cost. An estimate is one key away from the real
// times, and the key is the one bound now, drawn as a key a press runs.
func (model *Model) buildPlanCostLine(plan query.QueryPlan, row, left int) string {
	theme := model.styles.Theme
	cost := paintText(theme.AccentAlt, theme.Header, result.DescribePlanCost(plan))
	if plan.Analyzed || !plan.Measurable {
		return cost
	}
	keys := model.buildKeyLineOf(planCostKeySpecs, keyScene{})
	if keys.isEmpty() {
		return cost
	}
	measured := present.MeasureText(result.DescribePlanCost(plan) + hintSeparator)
	return cost + paintText(theme.Faint, theme.Header, hintSeparator) +
		model.writeKeyLine(keys, theme.Header, row, left+measured)
}

// renderPlanRow draws one node of the plan: its label, the rows it answered, its own
// time, and the share of the run it took.
func (model *Model) renderPlanRow(
	plan query.QueryPlan, row result.PlanRow, at, width int,
) string {
	theme := model.styles.Theme
	ground := theme.Panel
	if at%2 == 1 {
		ground = theme.Zebra
	}

	labelInk := theme.Text
	switch {
	case row.Slowest:
		labelInk = theme.Error
	case row.Depth == 0:
		labelInk = theme.AccentAlt
	}

	cols := buildPlanColumns(plan, width)
	figures := cols.rowsWidth + cols.timeWidth + cols.totalWidth + cols.barWidth + cols.percentWidth
	room := max(width-figures-3, narrowestPlanLabel)
	label := paintText(labelInk, ground, present.TruncateText(buildPlanBranch(row.Rails)+row.Node.Label, room))

	countInk := theme.Muted
	if row.Misestimated {
		countInk = theme.Warning
	}
	timeInk := theme.Muted
	if row.Slowest {
		timeInk = theme.Error
	}
	right := paintText(countInk, ground, present.FitText(result.DescribePlanRows(row.Node), cols.rowsWidth)) +
		paintText(timeInk, ground, present.PadText(result.DescribePlanTime(row.Node.SelfMs, row.Node.HasSelfMs), cols.timeWidth))
	if cols.totalWidth > 0 {
		right += paintText(theme.Muted, ground,
			present.PadText(result.DescribePlanTime(row.Node.TotalMs, row.Node.HasTotalMs), cols.totalWidth))
	}
	if cols.barWidth > 0 {
		barInk := theme.Accent
		if row.Slowest {
			barInk = theme.Error
		}
		percent := strconv.Itoa(int(row.Share*100+0.5)) + "%"
		right += paintText(barInk, ground, present.BuildMeter(row.Share, wholeShare, cols.barWidth)) +
			paintText(theme.Muted, ground, present.PadText(percent, cols.percentWidth))
	}

	return model.styles.RenderStrip(ground, width, label, right)
}

// renderPlanDetail draws the line under a node that says what it read.
func (model *Model) renderPlanDetail(row result.PlanRow, at, width int) string {
	ground := model.styles.Theme.Panel
	if at%2 == 1 {
		ground = model.styles.Theme.Zebra
	}
	written := "  " + buildPlanRails(row.Rails) + row.Node.Detail
	return padStyledOn(paintText(model.styles.Theme.Muted, ground, " "+present.TruncateText(written, max(width-2, 1))),
		width, ground)
}

// buildPlanBranch returns the tree glyphs before the label of a node.
func buildPlanBranch(rails []bool) string {
	if len(rails) == 0 {
		return ""
	}
	branch := "└ "
	if rails[len(rails)-1] {
		branch = "├ "
	}
	return "  " + buildPlanRails(rails[:len(rails)-1]) + branch
}

// buildPlanRails returns one column per level, with a rail where a later sibling follows.
func buildPlanRails(rails []bool) string {
	var written strings.Builder
	for _, rail := range rails {
		if rail {
			written.WriteString("│ ")
		} else {
			written.WriteString("  ")
		}
	}
	return written.String()
}
