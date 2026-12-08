package tui

import (
	"image/color"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The write-plan dialog.

const (
	// writePlanLabelWidth is the column the values of the plan start in.
	writePlanLabelWidth = 10
	writePlanMeterWidth = 12
	// writePlanStatementRows is how many rows of the statement the card draws. The rest is
	// counted, so the answers stay on the card whatever the statement is.
	writePlanStatementRows = 8
)

// renderWritePlan draws the plan and its buttons. A write that a foreign key blocks opens
// with a headline.
func (model *Model) renderWritePlan(overlay app.Overlay, width int) string {
	plan := overlay.Plan
	buttons := model.buildWritePlanButtons(plan)
	badge := model.renderActiveEnvironmentBadge()
	widest := max(measureCardLines(
		model.renderWritePlanBody(plan, max(width-layout.CardChrome, 1))),
		model.measureButtonRow(buttons))
	width = fitCardWidth(width, widest, 0, overlay.Title, badge)
	lines := model.renderWritePlanBody(plan, max(width-layout.CardChrome, 1))

	model.recordCardBody()
	lines = append(lines, model.renderButtonRow(buttons, resolveWritePlanStart(buttons),
		cardBodyRow+len(lines), cardBodyColumn))
	card := model.renderNotedTextCard(overlay.Kind, overlay.Title,
		badge, "", width, lines, nil, len(lines), destructiveCard)
	return card
}

// renderWritePlanBody draws the lines of the plan above its buttons.
func (model *Model) renderWritePlanBody(plan app.WritePlanView, inner int) []string {
	lines := []string{}
	if plan.Headline != "" {
		lines = append(lines, model.renderWritePlanHeadline(plan, inner)...)
		lines = append(lines, "")
	}
	lines = append(lines, model.renderWritePlanStatement(plan.SQL, inner)...)
	lines = append(lines, "")
	lines = append(lines, model.renderWritePlanLines(plan, inner)...)
	return append(lines, "")
}

// resolveWritePlanStart returns the button of the plan with the keyboard focus when it opens:
// the button that opens the blocking rows, or cancel.
func resolveWritePlanStart(buttons []cardButton) int {
	if buttons[0].action == keymap.ActionChooseRow {
		return 0
	}
	return len(buttons) - 1
}

// buildWritePlanButtons returns the buttons of the plan. A blocked write leads with the
// button that opens the blocking rows, and run is a secondary button.
func (model *Model) buildWritePlanButtons(plan app.WritePlanView) []cardButton {
	run := model.buildCardButton(cfg.ScopeDialog, keymap.ActionAnswerYes, plan.RunLabel)
	cancel := model.buildCardButton(cfg.ScopeDialog, keymap.ActionClose, "cancel")
	if plan.Headline == "" {
		run.primary, run.destructive = true, true
		return []cardButton{run, cancel}
	}
	if plan.Blocker == nil {
		cancel.primary = true
		return []cardButton{run, cancel}
	}
	show := model.buildCardButton(cfg.ScopeList, keymap.ActionChooseRow, "show the blocking rows")
	show.primary = true
	return []cardButton{show, run, cancel}
}

// opensBlockingRows is true for a plan with a blocker whose rows a filter can match.
func opensBlockingRows(scene keyScene) bool {
	return scene.overlay.Plan.Blocker != nil
}

// describeWritePlanRun returns the label of the key that runs the write.
func describeWritePlanRun(scene keyScene) string {
	return scene.overlay.Plan.RunLabel
}

// renderWritePlanHeadline draws the sentence that the write fails, and one line per table
// that blocks it.
func (model *Model) renderWritePlanHeadline(plan app.WritePlanView, inner int) []string {
	theme := model.styles.Theme
	headline := model.writeProblemSign() + plan.Headline
	lines := []string{padStyledOn(paintBoldText(theme.Error, theme.Panel,
		present.TruncateText(headline, inner)), inner, theme.Panel)}
	for _, blocking := range plan.BlockingRows {
		for _, line := range layout.WrapWords(blocking, inner-2) {
			lines = append(lines, padStyledOn(
				paintText(theme.Text, theme.Panel, "  "+line), inner, theme.Panel))
		}
	}
	return lines
}

// renderWritePlanStatement draws the write, wrapped so the predicate is read in full.
func (model *Model) renderWritePlanStatement(sql string, inner int) []string {
	theme := model.styles.Theme
	wrapped := []string{}
	for line := range strings.SplitSeq(format.SafeLines(sql), "\n") {
		wrapped = append(wrapped, layout.WrapWords(line, inner)...)
	}

	// The colours are read off the text as drawn, so a wrapped line keeps them.
	highlights := buildSQLLineHighlights(strings.Join(wrapped, "\n"))
	shown := min(len(wrapped), writePlanStatementRows)

	lines := make([]string, 0, shown+1)
	for at := range shown {
		lines = append(lines, model.renderCodeLineOn(theme.Panel, codeLine{
			text: wrapped[at], spans: highlights[at], width: inner}))
	}
	if len(wrapped) > shown {
		lines = append(lines, padStyledOn(paintText(theme.Muted, theme.Panel,
			"… and "+format.FormatCountOf(int64(len(wrapped)-shown), "more line", "more lines")),
			inner, theme.Panel))
	}
	return lines
}

func (model *Model) renderWritePlanLines(plan app.WritePlanView, inner int) []string {
	lines := make([]string, 0, len(plan.Lines))
	for _, line := range plan.Lines {
		lines = append(lines, model.renderWritePlanLine(line, inner))
	}
	return lines
}

// renderWritePlanLine draws one line of the plan: the label, the value, and the meter of the
// share or the undo key after the value.
func (model *Model) renderWritePlanLine(line app.PlanLineView, inner int) string {
	theme := model.styles.Theme
	ink := model.resolveWritePlanInk(line.Tone)
	trailer := ""
	switch {
	case line.HasShare:
		trailer = paintText(ink, theme.Panel, "  "+present.BuildMeter(line.Share, 1, writePlanMeterWidth))
	case line.Undoable:
		trailer = paintText(theme.Muted, theme.Panel, "  "+
			model.registry.FormatActionChords(cfg.ScopeGlobal, keymap.ActionUndoWrite)+
			" undoes this write after execution")
	}
	label := present.FitText(line.Label, writePlanLabelWidth)
	room := max(inner-writePlanLabelWidth-measureStyledWidth(trailer), 1)

	written := paintText(theme.Muted, theme.Panel, label)
	written += paintText(ink, theme.Panel, present.TruncateText(line.Value, room))
	return padStyledOn(written+trailer, inner, theme.Panel)
}

// resolveWritePlanInk returns the colour of a tone of a plan line.
func (model *Model) resolveWritePlanInk(tone string) color.Color {
	theme := model.styles.Theme
	switch tone {
	case app.ToneMuted:
		return theme.Muted
	case app.ToneWarning:
		return theme.Warning
	case app.ToneError:
		return theme.Error
	}
	return theme.Text
}
