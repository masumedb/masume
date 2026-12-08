package cfg

import (
	"slices"
	"strings"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// ColorNames lists every colour role of a theme, as a theme file writes it.
var ColorNames = []string{
	"background", "panel", "header", "zebra", "border", "border_focus", "selection",
	"text", "muted", "faint", "accent", "accent_alt", "accent_warm", "on_accent",
	"info", "success", "warning", "danger", "error", "env_dev", "env_test", "env_prod",
}

// FindProfileColorProblem returns the fault of a profile colour, or an empty string for a
// theme colour name or a #rrggbb value.
func FindProfileColorProblem(written string) string {
	if written == "" || slices.Contains(ColorNames, written) {
		return ""
	}
	if IsHexColor(written) && len(written) == len("#rrggbb") {
		return ""
	}
	return "color must be a theme colour name or #rrggbb"
}

// FindProfileIconProblem returns the fault of a profile icon, or an empty string for one
// character or an icon kind name.
func FindProfileIconProblem(written string) string {
	if written == "" || IsIconKind(written) {
		return ""
	}
	cluster := graphemes.FromString(written).First()
	if len(cluster) == len(written) && strings.TrimSpace(written) == written {
		return ""
	}
	return "icon must be one character or an icon name"
}
