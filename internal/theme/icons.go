package theme

import (
	"maps"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/query/editor"
)

// IconSet holds one glyph per object kind.
type IconSet map[cfg.IconKind]string

// plainIcons draw every glyph one column wide in a terminal that draws ambiguous characters
// narrow.
var plainIcons = IconSet{
	cfg.IconSchema: "◇", cfg.IconTable: "▦", cfg.IconView: "◈",
	cfg.IconMaterializedView: "◆", cfg.IconFunction: "ƒ", cfg.IconSequence: "№",
	cfg.IconType: "⊞", cfg.IconTrigger: "⚑", cfg.IconColumn: "⋮",
	cfg.IconIndex: "▤", cfg.IconPlan: "⊳",
	cfg.IconPrimaryKey: "◆", cfg.IconForeignKey: "→", cfg.IconRole: "●",
	cfg.IconRoles: "●", cfg.IconFavourites: "★", cfg.IconRecent: "↻",
	cfg.IconQuery: "≡", cfg.IconFolder: "▸", cfg.IconNote: "⚠", cfg.IconAi: "✦",
	cfg.IconProblem:    "✗",
	cfg.IconFoldClosed: "▸", cfg.IconFoldOpen: "▾", cfg.IconField: "▸",
	cfg.IconClose: "×", cfg.IconDot: "●", cfg.IconSortUp: "↑", cfg.IconSortDown: "↓",
	cfg.IconPrompt: "❯", cfg.IconStepBack: "‹", cfg.IconStepOn: "›",
	cfg.IconBanner: "⚑", cfg.IconNewTab: "+",
}

// asciiIcons are for a terminal or a font that draws the glyphs above as empty boxes.
var asciiIcons = IconSet{
	cfg.IconSchema: "~", cfg.IconTable: "T", cfg.IconView: "V",
	cfg.IconMaterializedView: "M", cfg.IconFunction: "f", cfg.IconSequence: "S",
	cfg.IconType: "Y", cfg.IconTrigger: "!", cfg.IconColumn: "c",
	cfg.IconIndex: "#", cfg.IconPlan: ">",
	cfg.IconPrimaryKey: "*", cfg.IconForeignKey: ">", cfg.IconRole: "o",
	cfg.IconRoles: "o", cfg.IconFavourites: "*", cfg.IconRecent: "@",
	cfg.IconQuery: "=", cfg.IconFolder: ">", cfg.IconNote: "!", cfg.IconAi: "*",
	cfg.IconProblem:    "x",
	cfg.IconFoldClosed: ">", cfg.IconFoldOpen: "v", cfg.IconField: ">",
	cfg.IconClose: "x", cfg.IconDot: "o", cfg.IconSortUp: "^", cfg.IconSortDown: "v",
	cfg.IconPrompt: ">", cfg.IconStepBack: "<", cfg.IconStepOn: ">",
	cfg.IconBanner: "!", cfg.IconNewTab: "+",
}

// nerdIcons are the glyphs of a Nerd Font. A terminal without that font draws an empty
// box for every one of them.
var nerdIcons = IconSet{
	cfg.IconSchema: "", cfg.IconTable: "", cfg.IconView: "",
	cfg.IconMaterializedView: "", cfg.IconFunction: "", cfg.IconSequence: "",
	cfg.IconType: "", cfg.IconTrigger: "", cfg.IconColumn: "",
	cfg.IconIndex: "▤", cfg.IconPlan: "⊳",
	cfg.IconPrimaryKey: "", cfg.IconForeignKey: "", cfg.IconRole: "",
	cfg.IconRoles: "", cfg.IconFavourites: "", cfg.IconRecent: "",
	cfg.IconQuery: "≡", cfg.IconFolder: "▸", cfg.IconNote: "", cfg.IconAi: "✦",
	cfg.IconProblem:    "✗",
	cfg.IconFoldClosed: "▸", cfg.IconFoldOpen: "▾", cfg.IconField: "▸",
	cfg.IconClose: "×", cfg.IconDot: "●", cfg.IconSortUp: "↑", cfg.IconSortDown: "↓",
	cfg.IconPrompt: "❯", cfg.IconStepBack: "‹", cfg.IconStepOn: "›",
	cfg.IconBanner: "⚑", cfg.IconNewTab: "+",
}

// BuildIconSet returns the glyphs of a set, with the ones the user chose over them. Every
// glyph of every set is replaced under `[ui.icon_glyphs]`, and a glyph written as nothing
// turns that one kind off.
func BuildIconSet(name cfg.IconSetName, chosen map[cfg.IconKind]string) IconSet {
	base := plainIcons
	switch name {
	case cfg.IconsASCII:
		base = asciiIcons
	case cfg.IconsNerd:
		base = nerdIcons
	}
	built := IconSet{}
	maps.Copy(built, base)
	maps.Copy(built, chosen)
	return built
}

// Icon returns the glyph of that kind.
func (icons IconSet) Icon(kind cfg.IconKind) string {
	return icons[kind]
}

// Prefix returns the glyph and the space after it, or nothing while icons are off.
func (icons IconSet) Prefix(kind cfg.IconKind) string {
	glyph := icons[kind]
	if glyph == "" {
		return ""
	}
	return glyph + " "
}

// FindIconRole returns the theme colour each kind of object is drawn in, as a theme file
// writes it.
func FindIconRole(kind cfg.IconKind) string {
	switch kind {
	case cfg.IconSchema, cfg.IconRole, cfg.IconRoles, cfg.IconQuery:
		return "accent_alt"
	case cfg.IconTable:
		return "accent"
	case cfg.IconView, cfg.IconMaterializedView, cfg.IconForeignKey, cfg.IconRecent, cfg.IconAi:
		return "info"
	case cfg.IconFunction:
		return "success"
	case cfg.IconSequence, cfg.IconPrimaryKey, cfg.IconFavourites:
		return "warning"
	case cfg.IconType:
		return "accent_warm"
	case cfg.IconIndex:
		return "accent_alt"
	case cfg.IconPlan:
		return "success"
	case cfg.IconTrigger:
		return "danger"
	case cfg.IconNote:
		return "error"
	case cfg.IconProblem, cfg.IconBanner:
		return "error"
	case cfg.IconFoldClosed, cfg.IconFoldOpen, cfg.IconField, cfg.IconPrompt,
		cfg.IconStepBack, cfg.IconStepOn, cfg.IconNewTab, cfg.IconSortUp, cfg.IconSortDown:
		return "accent"
	}
	// A close mark, a dot and every kind with no colour of its own stand quietly.
	return "muted"
}

// FindCompletionRole returns the theme colour of one suggestion. A keyword takes the colour
// of the editor, and a name from the catalog takes the colour of the tree, so both look the
// same everywhere.
func FindCompletionRole(kind editor.CompletionKind) string {
	switch kind {
	case editor.CompleteKeyword:
		return "accent"
	case editor.CompleteSchema:
		return FindIconRole(cfg.IconSchema)
	case editor.CompleteTable:
		return FindIconRole(cfg.IconTable)
	case editor.CompleteFunction:
		return FindIconRole(cfg.IconFunction)
	case editor.CompleteColumn:
		return "info"
	}
	return "muted"
}
