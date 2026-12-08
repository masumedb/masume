package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/present"
)

// Shared interactive form controls for the settings screen and dialog forms.
// Controls sit on a recessed track distinct from both the card panel and the focused row
// highlight (Selection), so active states keep their true semantic colors without inverting
// against an accent row bar.

// controlTrackGround returns a background that visually separates a control track from the
// row it sits on.
func (model *Model) controlTrackGround(focused bool) color.Color {
	if focused {
		return model.styles.Theme.Panel
	}
	return model.styles.Theme.Header
}

// renderToggleSwitch draws a fixed-width pill switch whose thumb slides left (off) to right
// (on). Both states share the same cell width so toggling never shifts surrounding text.
func (model *Model) renderToggleSwitch(on, focused bool) (string, int) {
	theme := model.styles.Theme
	dot := model.icons.Icon(cfg.IconDot)
	if on {
		label := "  on  "
		if dot != "" {
			label = " on  " + dot + " "
		}
		return paintBoldText(model.styles.InkOn(theme.Success), theme.Success, label),
			present.MeasureText(label)
	}
	track := model.controlTrackGround(focused)
	label := " off  "
	if dot != "" {
		offDot := dot
		if dot == "●" {
			offDot = "○"
		}
		label = " " + offDot + " off "
	}
	ink := theme.Muted
	if focused {
		ink = theme.Text
	}
	return paintText(ink, track, label), present.MeasureText(label)
}

// isSegmentedChoices reports whether a list of choices fits a compact inline segmented switch
// rather than a dropdown menu.
func isSegmentedChoices(choices []string) bool {
	if len(choices) < 2 || len(choices) > mostSegmentedChoices {
		return false
	}
	for _, choice := range choices {
		if present.MeasureText(choice) > widestSegmentedChoice {
			return false
		}
	}
	return true
}

// renderSegmentedControl draws 2..4 short choices inside a unified recessed track. The active
// choice is always an accent pill, while inactive choices sit quietly on the track.
func (model *Model) renderSegmentedControl(
	choices []string, active string, focused bool, rowGround color.Color, maxWidth int,
) (string, int, bool) {
	theme := model.styles.Theme
	if !isSegmentedChoices(choices) {
		return "", 0, false
	}
	track := model.controlTrackGround(focused)
	trackWidth := 0
	for _, choice := range choices {
		trackWidth += present.MeasureText(" " + choice + " ")
	}
	if trackWidth > maxWidth {
		return "", 0, false
	}

	var drawn strings.Builder
	measured := trackWidth
	backIcon := model.icons.Icon(cfg.IconStepBack)
	onIcon := model.icons.Icon(cfg.IconStepOn)
	showArrows := focused && backIcon != "" && onIcon != "" &&
		trackWidth+present.MeasureText(backIcon+"  "+onIcon) <= maxWidth
	if showArrows {
		drawn.WriteString(paintText(theme.Accent, rowGround, backIcon+" "))
		measured += present.MeasureText(backIcon + " ")
	}
	for _, choice := range choices {
		segment := " " + choice + " "
		if choice == active {
			drawn.WriteString(paintBoldText(theme.OnAccent, theme.Accent, segment))
		} else {
			drawn.WriteString(paintText(theme.Muted, track, segment))
		}
	}
	if showArrows {
		drawn.WriteString(paintText(theme.Accent, rowGround, " "+onIcon))
		measured += present.MeasureText(" " + onIcon)
	}
	return drawn.String(), measured, true
}

// renderSelectControl draws a boxed dropdown control for settings with many or long options.
// Unfocused it shows a clean dropdown pill (`value ▾`); focused it highlights the dropdown
// arrow and shows the current index when room permits.
func (model *Model) renderSelectControl(
	value string, choices []string, focused bool, maxWidth int,
) (string, int) {
	theme := model.styles.Theme
	track := model.controlTrackGround(focused)
	written := value
	if written == "" {
		written = "not set"
	}
	dropIcon := model.icons.Icon(cfg.IconFoldOpen)
	if dropIcon == "" {
		dropIcon = "v"
	}
	leftPad := " "
	rightMark := " " + dropIcon + " "
	if focused {
		leftPad = " " + model.icons.Icon(cfg.IconStepBack) + " "
		rightMark = " " + dropIcon + " " + model.icons.Icon(cfg.IconStepOn) + " "
	}
	chrome := present.MeasureText(leftPad + rightMark)

	counter := ""
	if focused && len(choices) > 1 {
		if idx := slices.Index(choices, value); idx >= 0 {
			candidate := fmt.Sprintf(" %d/%d", idx+1, len(choices))
			if chrome+present.MeasureText(written)+present.MeasureText(candidate) <= maxWidth {
				counter = candidate
			}
		}
	}

	valueRoom := max(maxWidth-chrome-present.MeasureText(counter), 1)
	written = present.TruncateText(written, valueRoom)

	markInk := theme.Faint
	if focused {
		markInk = theme.Accent
	}
	valDrawn := paintText(theme.Text, track, written)
	if focused {
		valDrawn = paintBoldText(theme.Text, track, written)
	}
	var out strings.Builder
	out.WriteString(paintText(markInk, track, leftPad))
	out.WriteString(valDrawn)
	if counter != "" {
		out.WriteString(paintText(theme.Faint, track, counter))
	}
	out.WriteString(paintText(markInk, track, rightMark))
	return out.String(), present.MeasureText(leftPad + written + counter + rightMark)
}
