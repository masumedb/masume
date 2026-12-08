package cfg

import (
	"strconv"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
)

// IconKind is the kind of one tree row. The config file uses these words.
type IconKind string

// The kinds a tree row can have.
const (
	IconSchema           IconKind = "schema"
	IconTable            IconKind = "table"
	IconView             IconKind = "view"
	IconMaterializedView IconKind = "materialized-view"
	IconFunction         IconKind = "function"
	IconSequence         IconKind = "sequence"
	IconType             IconKind = "type"
	IconTrigger          IconKind = "trigger"
	IconColumn           IconKind = "column"
	IconIndex            IconKind = "index"
	IconPlan             IconKind = "plan"
	IconPrimaryKey       IconKind = "primary-key"
	IconForeignKey       IconKind = "foreign-key"
	IconRole             IconKind = "role"
	IconRoles            IconKind = "roles"
	IconFavourites       IconKind = "favourites"
	IconRecent           IconKind = "recent"
	IconQuery            IconKind = "query"
	IconFolder           IconKind = "folder"
	IconNote             IconKind = "note"
	IconAi               IconKind = "ai"
	IconProblem          IconKind = "problem"

	// Icons for controls, actions, and states.
	IconFoldClosed IconKind = "fold-closed"
	IconFoldOpen   IconKind = "fold-open"
	IconField      IconKind = "field"
	IconClose      IconKind = "close"
	IconDot        IconKind = "dot"
	IconSortUp     IconKind = "sort-up"
	IconSortDown   IconKind = "sort-down"
	IconPrompt     IconKind = "prompt"
	IconStepBack   IconKind = "step-back"
	IconStepOn     IconKind = "step-on"
	IconBanner     IconKind = "banner"
	IconNewTab     IconKind = "new-tab"
)

// IconKinds lists every kind a config file can set a glyph for.
var IconKinds = []IconKind{
	IconSchema, IconTable, IconView, IconMaterializedView, IconFunction, IconSequence,
	IconType, IconTrigger, IconColumn, IconIndex, IconPlan, IconPrimaryKey, IconForeignKey,
	IconRole, IconRoles, IconFavourites, IconRecent, IconQuery, IconFolder, IconNote, IconAi,
	IconProblem,
	IconFoldClosed, IconFoldOpen, IconField, IconClose, IconDot, IconSortUp, IconSortDown,
	IconPrompt, IconStepBack, IconStepOn, IconBanner, IconNewTab,
}

// IsIconKind is true if the text is a kind name.
func IsIconKind(written string) bool {
	for _, kind := range IconKinds {
		if string(kind) == written {
			return true
		}
	}
	return false
}

// IconSetName is the tree glyph set.
type IconSetName string

// An empty glyph in `[ui.icon_glyphs]` hides one icon kind in either set.
const (
	IconsPlain IconSetName = "plain"
	IconsASCII IconSetName = "ascii"
	// IconsNerd are the glyphs of a Nerd Font, which a terminal without that font draws
	// as empty boxes.
	IconsNerd IconSetName = "nerd"
)

// IconSetNames lists the sets a config file can use.
var IconSetNames = []IconSetName{IconsPlain, IconsASCII, IconsNerd}

// DescribeIconSetNames returns the supported sets and the instruction to hide an icon.
func DescribeIconSetNames() string {
	written := make([]string, 0, len(IconSetNames))
	for _, name := range IconSetNames {
		written = append(written, string(name))
	}
	return "The sets are " + strings.Join(written, ", ") +
		". An empty glyph hides one icon kind."
}

// FindIconSetName parses the text as a set name.
func FindIconSetName(written string) (IconSetName, bool) {
	return core.FindAllowed(IconSetNames, written)
}

// KeyHintsMode is how many key hints the interface shows. The config file uses these words.
type KeyHintsMode string

// The modes a config file can set.
const (
	// KeyHintsFull shows every key hint.
	KeyHintsFull KeyHintsMode = "full"
	// KeyHintsMain shows the primary key hints only.
	KeyHintsMain KeyHintsMode = "main"
	// KeyHintsOff hides every key hint. The readouts stay.
	KeyHintsOff KeyHintsMode = "off"
)

// KeyHintsModes lists the modes a config file can use.
var KeyHintsModes = []KeyHintsMode{KeyHintsFull, KeyHintsMain, KeyHintsOff}

// DescribeKeyHintsModes returns the supported modes.
func DescribeKeyHintsModes() string {
	written := make([]string, 0, len(KeyHintsModes))
	for _, mode := range KeyHintsModes {
		written = append(written, string(mode))
	}
	return "The modes are " + strings.Join(written, ", ") + "."
}

// FindKeyHintsMode parses the text as a mode name.
func FindKeyHintsMode(written string) (KeyHintsMode, bool) {
	return core.FindAllowed(KeyHintsModes, written)
}

// TimeZoneMode is the zone the grid shows a moment in. The config file uses these words.
type TimeZoneMode string

// The zones a config file can set.
const (
	// TimeZoneServer shows a moment in the zone the server returns.
	TimeZoneServer TimeZoneMode = "server"
	// TimeZoneUTC shows a moment in UTC.
	TimeZoneUTC TimeZoneMode = "utc"
	// TimeZoneLocal shows a moment in the zone of this computer.
	TimeZoneLocal TimeZoneMode = "local"
)

// TimeZoneModes lists the zones a config file can use.
var TimeZoneModes = []TimeZoneMode{TimeZoneServer, TimeZoneUTC, TimeZoneLocal}

// DescribeTimeZoneModes returns the supported zones.
func DescribeTimeZoneModes() string {
	written := make([]string, 0, len(TimeZoneModes))
	for _, mode := range TimeZoneModes {
		written = append(written, string(mode))
	}
	return "The zones are " + strings.Join(written, ", ") + "."
}

// FindTimeZoneMode parses the text as a zone name.
func FindTimeZoneMode(written string) (TimeZoneMode, bool) {
	return core.FindAllowed(TimeZoneModes, written)
}

// ResolveLocation returns the location of the zone, or nil for the zone the server returns.
func (mode TimeZoneMode) ResolveLocation() *time.Location {
	switch mode {
	case TimeZoneUTC:
		return time.UTC
	case TimeZoneLocal:
		return time.Local
	}
	return nil
}

// UISettings is the app configuration under `[ui]`.
type UISettings struct {
	IconSet IconSetName
	// A glyph the user selected for one kind, for example a Nerd Font glyph.
	IconGlyphs        map[IconKind]string
	HideSystemSchemas bool
	// True for an editor that wraps a long line onto the rows under it.
	WrapLines bool
	// The key hints mode of the bars, the strips, the borders and the cards.
	KeyHints KeyHintsMode
	TimeZone TimeZoneMode
	// The run time after which a finished run posts a desktop notification while the
	// terminal is not focused. Zero is off.
	NotifyAfter time.Duration
	// The name of the colour theme, or empty for the default theme.
	Theme string
	// Colours set here and not in a theme file. They are applied over the selected theme.
	Colors ThemeTables
	// The colour settings under `[ui]` that could not be read.
	ColorProblems []string
	// Unsupported icon kinds or sets under `[ui]`.
	Problems []string
}

// DefaultNotifyAfter is the run time after which a finished run posts a notification.
const DefaultNotifyAfter = 10 * time.Second

// SystemThemeName is the theme that follows the colours of the terminal.
const SystemThemeName = "system"

// DefaultUISettings returns the default interface settings.
func DefaultUISettings() UISettings {
	return UISettings{
		IconSet:           IconsPlain,
		IconGlyphs:        map[IconKind]string{},
		HideSystemSchemas: true,
		KeyHints:          KeyHintsFull,
		TimeZone:          TimeZoneServer,
		NotifyAfter:       DefaultNotifyAfter,
		Colors:            NewThemeTables(),
	}
}

// ParseUISettings reads `[ui]` with defaults for invalid settings.
func ParseUISettings(document Table) UISettings {
	settings := DefaultUISettings()
	ui, present := FindSection(document, "ui")
	if !present {
		return settings
	}

	if written, named := FindString(ui, "icons"); named {
		if set, known := FindIconSetName(written); known {
			settings.IconSet = set
		} else {
			settings.Problems = append(settings.Problems,
				"icons: unsupported set \""+written+"\". Using "+
					string(settings.IconSet)+". "+DescribeIconSetNames())
		}
	}

	if glyphs, isTable := FindTable(ui["icon_glyphs"]); isTable {
		for _, kind := range sortedKeys(glyphs) {
			if !IsIconKind(kind) {
				settings.Problems = append(settings.Problems,
					"icon_glyphs: unsupported icon kind \""+kind+"\"")
				continue
			}
			written, isText := glyphs[kind].(string)
			if !isText {
				settings.Problems = append(settings.Problems,
					"icon_glyphs: \""+kind+"\" must be a string")
				continue
			}
			settings.IconGlyphs[IconKind(kind)] = written
		}
	}

	if hidden, isFlag := FindBool(ui, "hide_system_schemas"); isFlag {
		settings.HideSystemSchemas = hidden
	}
	if wraps, isFlag := FindBool(ui, "wrap_lines"); isFlag {
		settings.WrapLines = wraps
	}
	if written, named := FindString(ui, "key_hints"); named {
		if mode, known := FindKeyHintsMode(written); known {
			settings.KeyHints = mode
		} else {
			settings.Problems = append(settings.Problems,
				"key_hints: unsupported mode \""+written+"\". Using "+
					string(settings.KeyHints)+". "+DescribeKeyHintsModes())
		}
	}
	if written, named := FindString(ui, "timezone"); named {
		if mode, known := FindTimeZoneMode(written); known {
			settings.TimeZone = mode
		} else {
			settings.Problems = append(settings.Problems,
				"timezone: unsupported zone \""+written+"\". Using "+
					string(settings.TimeZone)+". "+DescribeTimeZoneModes())
		}
	}
	if seconds, named := FindInteger(ui, "notify_after"); named {
		if seconds >= 0 {
			settings.NotifyAfter = time.Duration(seconds) * time.Second
		} else {
			settings.Problems = append(settings.Problems,
				"notify_after: "+strconv.Itoa(seconds)+" is below zero. Using "+
					strconv.Itoa(int(settings.NotifyAfter/time.Second))+".")
		}
	}
	settings.Theme, _ = FindString(ui, "theme")

	tables, problems := ParseThemeTables(ui)
	settings.Colors = tables
	settings.ColorProblems = problems
	return settings
}
