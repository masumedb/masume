package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The import dialog contains file options, column mappings, and a review before writing.

// importLabelWidth is the width of the label of one row.
const importLabelWidth = 30

// importedProblemRows is how many refused rows the review lists. The rest are counted.
const importedProblemRows = 5

// renderImport draws the card of an import: the picker, the form, or the review.
func (model *Model) renderImport(overlay app.Overlay, width int) string {
	switch overlay.Transfer.Import.Stage {
	case app.ImportPick:
		return model.renderImportPicker(overlay, width)
	case app.ImportReview:
		return model.renderImportReview(overlay, width)
	}
	return model.renderImportForm(overlay, width)
}

// renderImportPicker draws the directory the file is chosen out of.
func (model *Model) renderImportPicker(overlay app.Overlay, width int) string {
	inner := width - layout.CardChrome
	lines := model.renderFilePicker(model.ActiveID(), inner)
	if overlay.Transfer.Problem != "" {
		lines = append(lines, "", model.styles.Error().Render(
			present.TruncateText(overlay.Transfer.Problem, inner)))
	}

	choose := model.buildCardButton(cfg.ScopeList, keymap.ActionChooseRow, "choose")
	choose.primary = true
	return model.renderImportCard(overlay, width, lines, []cardButton{
		choose, model.buildCardButton(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	})
}

// renderImportCard draws a stage of the import with its buttons under the lines.
func (model *Model) renderImportCard(
	overlay app.Overlay, width int, lines []string, buttons []cardButton,
) string {
	model.recordCardBody()
	lines = append(lines, "")
	lines = append(lines, model.renderButtonRow(buttons, noButtonFocus, cardBodyRow+len(lines), cardBodyColumn))
	return model.renderNotedCard(app.BuildImportTitle(overlay.Transfer.Import),
		model.renderActiveEnvironmentBadge(), width, lines, plainCard)
}

// The rows the import form and the import review keep besides their content: the card
// borders and the blank row inside each, the problem or notice line, and the buttons with the
// blank row over them.
const (
	importFormChrome   = 9
	importReviewChrome = 8
)

// renderImportForm draws one row per setting and one row per column of the file.
func (model *Model) renderImportForm(overlay app.Overlay, width int) string {
	form := overlay.Transfer
	fields := app.BuildImportFields(*form)
	valueWidth := max(width-layout.CardChrome-importLabelWidth, 8)

	model.layout.formChoices = nil
	sourceFields := len(fields)
	for at, field := range fields {
		if strings.HasPrefix(field.Key, app.MappingKeyPrefix) {
			sourceFields = at
			break
		}
	}
	// The column rows scroll where the card would not fit the screen. The source rows,
	// the two headings, the problem line, the buttons and the card chrome keep their rows.
	columns := len(fields) - sourceFields
	room := max(model.height-2-sourceFields-importFormChrome, 3)
	first, shown := 0, columns
	if columns > room {
		shown = room - 1
		focus := max(overlay.Field-sourceFields, 0)
		if held := model.Active(); held != nil && held.Overlay.Kind == overlay.Kind {
			connectionState := model.readConnectionView(held)
			first = scrollTo(focus, connectionState.importColumnOffset, shown, columns)
			connectionState.importColumnOffset = first
		}
	}

	lines := make([]string, 0, len(fields)+5)
	lines = append(lines, model.renderFieldHeading("source"))
	for at, field := range fields {
		if at == sourceFields {
			lines = append(lines, model.renderFieldHeading("columns"))
		}
		if at >= sourceFields && (at-sourceFields < first || at-sourceFields >= first+shown) {
			continue
		}
		focused := at == overlay.Field
		marker := "  "
		labelStyle := model.styles.Muted()
		if focused {
			marker = present.FitText(model.icons.Icon(cfg.IconField), fieldMarkerWidth)
			labelStyle = model.styles.Accent()
		}

		value := field.Value
		written := model.styles.Muted().Render(
			truncateFieldValue(field, valueWidth))
		switch {
		case len(field.Choices) > 0:
			written = model.renderChoiceField(value, valueWidth, at,
				cardBodyRow+len(lines), cardBodyColumn+importLabelWidth, focused)
		case focused:
			buffer := overlay.Draft
			if buffer == nil {
				buffer = app.NewEditorBuffer(value, len(value))
			}
			written = model.renderField(buffer, valueWidth, FieldLook{
				Ground: model.styles.Theme.Header, Ink: model.styles.Theme.Text,
				Focused: true, Placeholder: field.Label,
			})
		}
		lines = append(lines, labelStyle.Render(marker+
			fitFieldLabel(field.Label, importLabelWidth-present.MeasureText(marker)))+written)
	}

	if shown < columns {
		lines = append(lines, model.styles.Faint().Render(fmt.Sprintf(
			"  %d of %d columns", shown, columns)))
	}

	// The problem line is always counted, so the card keeps its height. A card that is
	// writing draws how far it has come on that line instead.
	text := app.FindImportProblem(*form, model.readActiveDialect())
	if text == "" {
		text = form.Problem
	}
	line := model.styles.Error().Render(present.TruncateText(text, width-4))
	if form.Import.Running && form.Import.Progress.IsStarted() {
		line = model.renderProgress(form.Import.Progress, width-4)
	}
	lines = append(lines, line)

	count, gap := len(fields), 0
	if sourceFields < len(fields) {
		count, gap = sourceFields+shown+1, sourceFields
	}
	model.layout.formRows = rowsHit{
		top: cardBodyRow + 1, count: count, gap: gap, skip: first,
		from: cardBodyColumn - 1, to: cardBodyColumn + width - 4,
	}
	advance := model.buildCardButton(cfg.ScopeDialog, keymap.ActionSaveForm,
		app.DescribeImportAdvance(form.Import))
	advance.primary = true
	return model.renderImportCard(overlay, width, lines, []cardButton{
		advance, model.buildCardButton(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	})
}

// describeImportStep describes what Enter does on the row under the cursor. The row that
// holds the path opens the file picker again, whatever stage the form stands at.
func describeImportStep(overlay app.Overlay) string {
	if !overlay.Transfer.Import.Running && readImportFieldKey(overlay) == "path" {
		return "choose another file"
	}
	return app.DescribeImportAdvance(overlay.Transfer.Import)
}

// renderImportReview draws what the import would do: the rows it would write, the rows it
// cannot, and the SQL that would run.
func (model *Model) renderImportReview(overlay app.Overlay, width int) string {
	held := overlay.Transfer.Import
	inner := width - layout.CardChrome

	lines := []string{
		model.styles.Ink().Render(present.TruncateText(app.DescribeImportSummary(held), inner)),
		model.styles.Muted().Render(present.TruncateText(
			held.Plan.Path+" → "+app.DescribeImportTable(held), inner)),
		"",
	}

	if held.Running && held.Progress.IsStarted() {
		lines = append(lines,
			model.renderProgress(held.Progress, inner), "")
	}
	if held.Report.Refused > 0 {
		lines = append(lines, model.styles.Error().Render(present.TruncateText(
			app.DescribeImportCount(held, held.Report.Refused)+
				" will be skipped:", inner)))
		for at, problem := range held.Report.Problems {
			if at >= importedProblemRows {
				break
			}
			lines = append(lines, model.styles.Muted().Render(present.TruncateText(
				"  line "+strconv.Itoa(problem.Line)+"  "+
					app.DescribeRowProblem(problem), inner)))
		}
		lines = append(lines, "")
	}

	// The statements take the rows the screen has left, and the rest is counted.
	sql := []string{}
	for _, statement := range held.Statements {
		sql = append(sql, strings.Split(statement, "\n")...)
		sql = append(sql, "")
	}
	room := max(model.height-2-len(lines)-importReviewChrome, 3)
	if len(sql) > room {
		hidden := len(sql) - (room - 1)
		sql = append(sql[:room-1], "… "+format.FormatCountOf(
			int64(hidden), "more line", "more lines"), "")
	}
	for _, line := range sql {
		lines = append(lines, model.styles.Faint().Render(present.TruncateText(line, inner)))
	}

	if overlay.Transfer.Problem != "" {
		lines = append(lines, model.styles.Error().Render(
			present.TruncateText(overlay.Transfer.Problem, inner)), "")
	}

	write := model.buildCardButton(cfg.ScopeDialog, keymap.ActionSaveForm, app.DescribeImportRun(held))
	write.primary = true
	return model.renderImportCard(overlay, width, lines[:len(lines)-1], []cardButton{
		write, model.buildCardButton(cfg.ScopeDialog, keymap.ActionStepBack, "back to the form"),
	})
}
