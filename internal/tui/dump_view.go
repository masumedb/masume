package tui

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The dump card contains the file and what the dump holds. A restore shows the picker
// first, then the file it runs.

// dumpLabelWidth is the column the mark and the name of a field share.
const dumpLabelWidth = 18

// renderDump draws the card of a dump: the picker, or the form.
func (model *Model) renderDump(overlay app.Overlay, width int) string {
	if overlay.Transfer.Dump.Stage == app.DumpPick {
		return model.renderDumpPicker(overlay, width)
	}
	return model.renderDumpForm(overlay, width)
}

// renderDumpPicker draws the directory the file is chosen out of.
func (model *Model) renderDumpPicker(overlay app.Overlay, width int) string {
	inner := max(width-layout.CardChrome, 1)
	lines := model.renderFilePicker(model.ActiveID(), inner)
	if overlay.Transfer.Problem != "" {
		lines = append(lines, "", model.styles.Error().Render(
			present.TruncateText(overlay.Transfer.Problem, inner)))
	}

	keys := model.buildCardKeys(app.OverlayDump, keyScene{overlay: overlay})
	model.recordCardBody()
	lines = model.appendCardKeyRow(lines, keys, width-4, cardBodyRow, cardBodyColumn)
	return model.renderCard(app.BuildDumpTitle(overlay.Transfer.Dump), width, lines, plainCard)
}

// renderDumpForm draws one row per setting, and the line that says what a run does.
func (model *Model) renderDumpForm(overlay app.Overlay, width int) string {
	held := overlay.Transfer.Dump
	fields := app.BuildDumpFields(held)
	valueWidth := max(width-layout.CardChrome-dumpLabelWidth, 8)

	model.layout.formChoices = nil
	lines := make([]string, 0, len(fields)+4)
	for at, field := range fields {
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
				cardBodyRow+at, cardBodyColumn+dumpLabelWidth, focused)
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
			fitFieldLabel(field.Label, dumpLabelWidth-present.MeasureText(marker)))+written)
	}

	note := model.styles.Muted().Render(
		present.TruncateText(app.DescribeDumpRun(held), width-4))
	if held.Running {
		note = model.renderProgress(held.Progress, width-4)
	}
	lines = append(lines, "", note)
	// The problem line is always counted, so the card keeps its height.
	text := app.FindDumpProblem(held)
	if text == "" {
		text = overlay.Transfer.Problem
	}
	lines = append(lines, model.styles.Error().Render(
		present.TruncateText(text, width-4)))

	keys := model.buildCardKeys(app.OverlayDump, keyScene{overlay: overlay})
	model.recordCardBody()
	lines = model.appendCardKeyRow(lines, keys, width-4, cardBodyRow, cardBodyColumn)
	model.layout.formRows = rowsHit{
		top: model.layout.cardBodyTop, count: len(fields),
		from: model.layout.cardBodyLeft - 1, to: model.layout.cardBodyLeft + width - 4,
	}
	return model.renderCard(app.BuildDumpTitle(held), width, lines, plainCard)
}
