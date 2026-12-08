package tui

import (
	"image/color"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/theme"
)

// IconColor returns the colour each kind of object is drawn in.
func (styles *Styles) IconColor(kind cfg.IconKind) color.Color {
	return styles.Theme.FindColor(theme.FindIconRole(kind))
}

// CompletionKindColor returns the colour of one suggestion.
func (styles *Styles) CompletionKindColor(kind editor.CompletionKind) color.Color {
	return styles.Theme.FindColor(theme.FindCompletionRole(kind))
}
