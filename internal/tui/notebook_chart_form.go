package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// chartFormLabelWidth is the width of the names of the rows of the form.
const chartFormLabelWidth = 16

// openChartForm opens the form of the focused chart cell.
func (model *Model) openChartForm(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if !tab.OpenChartForm() {
		return model, nil
	}
	connection.Open(app.Overlay{Kind: app.OverlayChart, Draft: app.NewEditorBuffer("", 0)})
	return model, nil
}

// StepChartField moves the cursor of the form through its rows.
func StepChartField(overlay *app.Overlay, step int) {
	overlay.Field = clamp(overlay.Field+step, chartFieldCount)
}

// chartFieldCount is how many rows the form holds.
const chartFieldCount = 6

// StepChartChoice steps the value of the row under the cursor.
func (model *Model) StepChartChoice(tab *app.Tab, overlay *app.Overlay, step int) {
	if tab.Notebook == nil || tab.Notebook.ChartForm == nil {
		return
	}
	fields := tab.BuildChartFields(*tab.Notebook.ChartForm)
	field := fields[clamp(overlay.Field, len(fields))]
	if len(field.Choices) == 0 {
		return
	}
	app.ChooseChartValue(tab.Notebook.ChartForm, field.Key, stepThroughChoices(field.Choices, field.Value, step))
}

// stepThroughChoices returns the choice after this one, and wraps at the ends. A value that
// is none of the choices steps to the first one.
func stepThroughChoices(choices []string, held string, step int) string {
	at := 0
	for index, choice := range choices {
		if choice == held {
			at = index
		}
	}
	count := len(choices)
	return choices[((at+step)%count+count)%count]
}

// applyChartForm writes the form onto the cell it was opened for.
func (model *Model) applyChartForm(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	message, problem := tab.ApplyChartForm()
	if problem != "" {
		connection.ShowError(problem)
		return model, nil
	}
	connection.CloseEveryOverlay()
	if message != "" {
		connection.Show(message)
	}
	return model, nil
}

// renderChartForm draws the form of a chart cell.
func (model *Model) renderChartForm(tab *app.Tab, overlay app.Overlay, width int) string {
	form := app.ChartRequest{}
	if tab.Notebook != nil && tab.Notebook.ChartForm != nil {
		form = *tab.Notebook.ChartForm
	}
	fields := tab.BuildChartFields(form)
	valueWidth := max(width-layout.CardChrome-chartFormLabelWidth, 8)

	model.layout.formChoices = nil
	lines := make([]string, 0, len(fields)+3)
	for at, field := range fields {
		focused := at == clamp(overlay.Field, len(fields))
		marker := "  "
		labelStyle := model.styles.Muted()
		if focused {
			marker = present.FitText(model.icons.Icon(cfg.IconField), fieldMarkerWidth)
			labelStyle = model.styles.Accent()
		}
		written := model.styles.Muted().Render(
			truncateFieldValue(field, valueWidth))
		if len(field.Choices) > 0 {
			written = model.renderChoiceField(field.Value, valueWidth, at,
				cardBodyRow+at, cardBodyColumn+chartFormLabelWidth, focused)
		}
		lines = append(lines, labelStyle.Render(marker+fitFieldLabel(
			field.Label, chartFormLabelWidth-present.MeasureText(marker)))+written)
	}

	// The problem line is always counted, so the card keeps its height.
	lines = append(lines, model.styles.Error().Render(
		present.TruncateText(tab.FindChartProblem(form), width-4)))

	model.recordCardBody()
	apply := model.buildCardButton(cfg.ScopeDialog, keymap.ActionSaveForm, "apply")
	apply.primary = true
	lines = append(lines, "")
	lines = append(lines, model.renderButtonRow([]cardButton{
		apply, model.buildCardButton(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	}, noButtonFocus, cardBodyRow+len(lines), cardBodyColumn))
	model.layout.formRows = rowsHit{
		top: model.layout.cardBodyTop, count: len(fields),
		from: model.layout.cardBodyLeft - 1, to: model.layout.cardBodyLeft + width - 4,
	}
	return model.renderCard(" chart cell ", width, lines, plainCard)
}
