package tui

import (
	"github.com/masumedb/masume/internal/app"
	paletteservice "github.com/masumedb/masume/internal/app/palette"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/present"
)

// helpPlaceholder is what the search line of the help asks for.
const helpPlaceholder = "filter keys"

// scrollHelpByCursor moves the help, which scrolls without a cursor of its own and so keeps
// how far it has scrolled where a list keeps its cursor. Without this a drag of its bar writes
// an offset the card never reads, and the bar returns a drag by standing still.
func scrollHelpByCursor(overlay *app.Overlay, offset int) {
	overlay.List.Cursor, overlay.List.Offset = offset, offset
}

// renderHelp draws every key that is bound, grouped the way a reader looks for one. A term
// drops the groups, and names the group of every row it kept.
func (model *Model) renderHelp(overlay app.Overlay, width int) string {
	term := model.readOverlayTerm(overlay)

	if term != "" {
		found := model.paletteService.ReadHelp(term)
		filter := model.renderSearchField(overlay, width, helpPlaceholder, len(found))
		keyWidth := measureHelpViewKeyWidth(found, width)
		sectionWidth := measureHelpViewSectionWidth(found, width-6-keyWidth)
		written := make([]string, 0, len(found))
		for _, row := range found {
			written = append(written, model.renderFoundHelpRow(row, keyWidth, sectionWidth, width))
		}
		return model.renderListCard(ListCard{
			Kind: app.OverlayHelp, Title: " help ", Filter: filter, Rows: written,
			Cursor: overlay.List.Cursor, Offset: overlay.List.Cursor, Width: width,
			Scrolls: scrollHelpByCursor,
			Keys:    model.buildCardKeys(app.OverlayHelp, keyScene{overlay: overlay}),
		})
	}

	written := []string{}
	total := 0
	for _, section := range help.ListSections(model.offersAi()) {
		written = append(written, paintText(model.styles.Theme.AccentAlt, model.styles.Theme.Panel, " "+section.Title))
		rows := []help.Row{}
		for _, entry := range section.Entries {
			// An action nothing is bound to has no row of its own: it is reached from the
			// palette until a chord is given to it.
			chord := help.DescribeKeys(model.registry, entry)
			if chord == "" {
				continue
			}
			rows = append(rows, help.Row{Chord: chord, Label: help.ReadText(entry)})
		}
		total += len(rows)
		keyWidth := measureHelpKeyWidth(rows, width)
		for _, row := range rows {
			written = append(written, model.renderHelpRow(row.Chord, row.Label, keyWidth, width))
		}
		// Every group keeps a blank row under it, the last one too.
		written = append(written, "")
	}
	filter := model.renderSearchField(overlay, width, helpPlaceholder, total)
	return model.renderListCard(ListCard{
		Kind: app.OverlayHelp, Title: " help ", Filter: filter, Rows: written,
		Cursor: overlay.List.Cursor, Offset: overlay.List.Cursor, Width: width,
		Scrolls: scrollHelpByCursor,
		Keys:    model.buildCardKeys(app.OverlayHelp, keyScene{overlay: overlay}),
	})
}

// measureHelpKeyWidth returns the width of the key column: the widest key of the rows, with
// the indent and the gap, and at most half the card.
func measureHelpKeyWidth(rows []help.Row, width int) int {
	widest := 0
	for _, row := range rows {
		widest = max(widest, present.MeasureText(row.Chord))
	}
	return min(helpKeyIndent+widest+helpColumnGap, max(width-4, 0)/2)
}

func measureHelpViewKeyWidth(rows []paletteservice.HelpRowView, width int) int {
	widest := 0
	for _, row := range rows {
		widest = max(widest, present.MeasureText(row.Chord))
	}
	return min(helpKeyIndent+widest+helpColumnGap, max(width-4, 0)/2)
}

func measureHelpViewSectionWidth(rows []paletteservice.HelpRowView, room int) int {
	widest := 0
	for _, row := range rows {
		widest = max(widest, present.MeasureText(row.Section))
	}
	return min(widest, max(room, 0)/2)
}

// renderHelpRow draws one row of the help: the keys, then what they do.
func (model *Model) renderHelpRow(chord, text string, keyWidth, width int) string {
	theme := model.styles.Theme
	room := max(width-4-keyWidth, 0)
	written := paintText(theme.Muted, theme.Panel, present.FitText("  "+chord, keyWidth)) +
		paintText(theme.Text, theme.Panel, present.TruncateText(text, room))
	return padStyledOn(" "+written, width-1, theme.Panel) +
		paintOn(theme.Panel, " ")
}

// renderFoundHelpRow draws one row the search kept, with its section on the right.
func (model *Model) renderFoundHelpRow(
	row paletteservice.HelpRowView, keyWidth, sectionWidth, width int,
) string {
	theme := model.styles.Theme
	labelWidth := max(width-6-keyWidth-sectionWidth, 0)
	written := paintText(theme.Muted, theme.Panel, present.FitText("  "+row.Chord, keyWidth)) +
		paintText(theme.Text, theme.Panel, present.FitText(
			present.TruncateText(row.Label, max(labelWidth-helpColumnGap, 0)), labelWidth)) +
		paintText(theme.Faint, theme.Panel, present.TruncateText(row.Section, sectionWidth))
	return padStyledOn(" "+written, width-1, theme.Panel) +
		paintOn(theme.Panel, " ")
}
