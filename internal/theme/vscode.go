package theme

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/masumedb/masume/internal/cfg"
)

// vscodeTheme is the part of a VS Code colour theme file the import reads.
type vscodeTheme struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Include     string            `json:"include"`
	Colors      map[string]string `json:"colors"`
	TokenColors []vscodeTokenRule `json:"tokenColors"`
}

// vscodeTokenRule is one rule of `tokenColors`. Scope is a string or a list of strings.
type vscodeTokenRule struct {
	Scope    json.RawMessage `json:"scope"`
	Settings struct {
		Foreground string `json:"foreground"`
		FontStyle  string `json:"fontStyle"`
	} `json:"settings"`
}

// vscodeColorSources are the VS Code colour keys of each masume colour, in order of
// preference.
var vscodeColorSources = []struct {
	name    string
	sources []string
}{
	{"panel", []string{"editor.background"}},
	{"background", []string{"sideBar.background", "activityBar.background", "panel.background", "editorGroupHeader.tabsBackground"}},
	{"header", []string{"editorGroupHeader.tabsBackground", "tab.inactiveBackground", "titleBar.activeBackground", "sideBarSectionHeader.background"}},
	{"border", []string{"panel.border", "editorGroup.border", "sideBar.border", "tab.border", "contrastBorder"}},
	{"border_focus", []string{"focusBorder"}},
	{"selection", []string{"editor.selectionBackground", "list.activeSelectionBackground"}},
	{"text", []string{"editor.foreground", "foreground"}},
	{"muted", []string{"descriptionForeground", "editorLineNumber.activeForeground", "tab.inactiveForeground"}},
	{"faint", []string{"editorLineNumber.foreground", "editorWhitespace.foreground"}},
	{"accent", []string{"button.background", "activityBarBadge.background", "textLink.foreground", "focusBorder"}},
	{"on_accent", []string{"button.foreground", "activityBarBadge.foreground"}},
	{"info", []string{"editorInfo.foreground", "terminal.ansiBlue"}},
	{"success", []string{"terminal.ansiGreen", "gitDecoration.addedResourceForeground"}},
	{"warning", []string{"editorWarning.foreground", "terminal.ansiYellow"}},
	{"danger", []string{"terminal.ansiRed", "gitDecoration.deletedResourceForeground"}},
	{"error", []string{"editorError.foreground", "errorForeground"}},
}

// vscodeTokenColors are the masume colours a token scope fills where no VS Code colour key
// sets them.
var vscodeTokenColors = []struct {
	name   string
	scopes []string
}{
	{"accent_alt", []string{"entity.name.type", "support.class", "storage.type"}},
	{"accent_warm", []string{"constant.numeric", "constant"}},
	{"info", []string{"entity.name.function", "support.function"}},
	{"success", []string{"string"}},
	{"danger", []string{"invalid", "keyword.control"}},
}

// vscodeSyntaxScopes are the token scopes of each masume highlight, in order of preference.
var vscodeSyntaxScopes = []struct {
	kind   HighlightKind
	scopes []string
}{
	{"keyword", []string{"keyword", "storage"}},
	{"type", []string{"storage.type", "support.type", "entity.name.type"}},
	{"string", []string{"string"}},
	{"comment", []string{"comment"}},
	{"number", []string{"constant.numeric", "constant"}},
	{"identifier", []string{"variable", "variable.other"}},
	{"quoted", []string{"string.quoted.double", "variable.other.quoted"}},
	{"operator", []string{"keyword.operator"}},
	{"parameter", []string{"variable.parameter"}},
}

// ImportedTheme is a theme built from a VS Code colour theme.
type ImportedTheme struct {
	// Name is the theme file name without `.toml`, and Title the name a person reads.
	Name  string
	Title string
	// Text is the theme file.
	Text string
	// Unmapped lists the colours and highlights the VS Code theme sets no value for. Each
	// one keeps the value of the theme the import extends.
	Unmapped []string
}

// StripJSONComments returns JSON text without `//` and `/* */` comments and without a comma
// before a closing bracket, as VS Code allows in a theme file.
func StripJSONComments(text []byte) []byte {
	kept := make([]byte, 0, len(text))
	inString := false
	for at := 0; at < len(text); at++ {
		character := text[at]
		switch {
		case inString:
			kept = append(kept, character)
			if character == '\\' && at+1 < len(text) {
				at++
				kept = append(kept, text[at])
			} else if character == '"' {
				inString = false
			}
		case character == '"':
			inString = true
			kept = append(kept, character)
		case character == '/' && at+1 < len(text) && text[at+1] == '/':
			for at < len(text) && text[at] != '\n' {
				at++
			}
			if at < len(text) {
				kept = append(kept, '\n')
			}
		case character == '/' && at+1 < len(text) && text[at+1] == '*':
			end := strings.Index(string(text[at+2:]), "*/")
			if end < 0 {
				at = len(text)
			} else {
				at += end + 3
			}
			kept = append(kept, ' ')
		default:
			kept = append(kept, character)
		}
	}
	return dropTrailingCommas(kept)
}

// dropTrailingCommas removes a comma that only white space parts from a closing bracket.
func dropTrailingCommas(text []byte) []byte {
	kept := make([]byte, 0, len(text))
	inString := false
	for at := 0; at < len(text); at++ {
		character := text[at]
		if inString {
			kept = append(kept, character)
			if character == '\\' && at+1 < len(text) {
				at++
				kept = append(kept, text[at])
			} else if character == '"' {
				inString = false
			}
			continue
		}
		if character == '"' {
			inString = true
		}
		if character == ',' {
			next := at + 1
			for next < len(text) && unicode.IsSpace(rune(text[next])) {
				next++
			}
			if next < len(text) && (text[next] == '}' || text[next] == ']') {
				continue
			}
		}
		kept = append(kept, character)
	}
	return kept
}

// parseVSCodeColor returns a VS Code colour as an opaque colour: `#rgb`, `#rgba`, `#rrggbb`
// or `#rrggbbaa`, with the alpha laid over the ground.
func parseVSCodeColor(written string, ground color.Color) (color.Color, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(written), "#")
	if len(hex) == 3 || len(hex) == 4 {
		long := make([]byte, 0, 2*len(hex))
		for _, digit := range []byte(hex) {
			long = append(long, digit, digit)
		}
		hex = string(long)
	}
	if len(hex) != 6 && len(hex) != 8 {
		return nil, false
	}
	value, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return nil, false
	}
	alpha := uint64(255)
	if len(hex) == 8 {
		alpha = value & 0xff
		value >>= 8
	}
	opaque := color.RGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 0xff}
	if alpha == 255 || ground == nil {
		return opaque, true
	}
	return MixColors(ground, opaque, float64(alpha)/255), true
}

// readTokenScopes returns the scopes of a rule. A selector with a space is a nested scope
// and is left out.
func readTokenScopes(raw json.RawMessage) []string {
	written := []string{}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		written = strings.Split(one, ",")
	} else {
		_ = json.Unmarshal(raw, &written)
	}
	scopes := []string{}
	for _, scope := range written {
		scope = strings.TrimSpace(scope)
		if scope != "" && !strings.Contains(scope, " ") {
			scopes = append(scopes, scope)
		}
	}
	return scopes
}

// findTokenRule returns the rule whose scope is closest to the wanted scope: the scope
// itself, or the nearest scope above it.
func findTokenRule(rules []vscodeTokenRule, wanted string) (vscodeTokenRule, bool) {
	best, bestLength := vscodeTokenRule{}, -1
	for _, rule := range rules {
		for _, scope := range readTokenScopes(rule.Scope) {
			matches := scope == wanted || strings.HasPrefix(wanted, scope+".")
			if matches && len(scope) > bestLength {
				best, bestLength = rule, len(scope)
			}
		}
	}
	return best, bestLength >= 0
}

// ConvertVSCodeTheme builds a masume theme from the text of a VS Code colour theme file.
// fileName is the name of the file without its extension, for a theme without a name.
func ConvertVSCodeTheme(text []byte, fileName string) (ImportedTheme, error) {
	var source vscodeTheme
	if err := json.Unmarshal(StripJSONComments(text), &source); err != nil {
		return ImportedTheme{}, fmt.Errorf("not a VS Code theme file: %w", err)
	}
	if len(source.Colors) == 0 && len(source.TokenColors) == 0 {
		return ImportedTheme{}, errors.New("the file has no colors and no tokenColors")
	}
	title := strings.TrimSpace(source.Name)
	if title == "" {
		title = fileName
	}

	colors := map[string]color.Color{}
	unmapped := []string{}
	readColor := func(key string) (color.Color, bool) {
		written, held := source.Colors[key]
		if !held {
			return nil, false
		}
		ground := colors["panel"]
		if ground == nil {
			ground = colors["background"]
		}
		return parseVSCodeColor(written, ground)
	}
	for _, entry := range vscodeColorSources {
		for _, key := range entry.sources {
			if held, found := readColor(key); found {
				colors[entry.name] = held
				break
			}
		}
	}
	for _, entry := range vscodeTokenColors {
		if colors[entry.name] != nil {
			continue
		}
		for _, scope := range entry.scopes {
			rule, found := findTokenRule(source.TokenColors, scope)
			if !found || rule.Settings.Foreground == "" {
				continue
			}
			if held, parsed := parseVSCodeColor(rule.Settings.Foreground, colors["panel"]); parsed {
				colors[entry.name] = held
				break
			}
		}
	}
	if colors["background"] == nil && colors["panel"] != nil {
		colors["background"] = colors["panel"]
	}
	if colors["header"] == nil && colors["background"] != nil {
		colors["header"] = colors["background"]
	}
	if colors["panel"] != nil && colors["text"] != nil {
		colors["zebra"] = MixColors(colors["panel"], colors["text"], 0.04)
		if colors["muted"] == nil {
			colors["muted"] = MixColors(colors["panel"], colors["text"], 0.7)
		}
		if colors["faint"] == nil {
			colors["faint"] = MixColors(colors["panel"], colors["text"], 0.45)
		}
	}

	appearance := cfg.AppearanceDark
	switch {
	case strings.Contains(source.Type, "light"):
		appearance = cfg.AppearanceLight
	case source.Type == "" && colors["panel"] != nil && CalculateRelativeLuminance(colors["panel"]) > 0.5:
		appearance = cfg.AppearanceLight
	}
	extends := FallbackName
	if appearance == cfg.AppearanceLight {
		extends = "ayu-light"
	}

	var written strings.Builder
	fmt.Fprintf(&written, "title = %s\nappearance = %q\nextends = %q\n\n[colors]\n",
		quoteTitle(title), appearance, extends)
	for _, name := range ListColorNames() {
		if held := colors[name]; held != nil {
			fmt.Fprintf(&written, "%s = %q\n", name, WriteHex(held))
			continue
		}
		if !derivedColors[name] {
			unmapped = append(unmapped, name)
		}
	}

	written.WriteString("\n[syntax]\n")
	for _, entry := range vscodeSyntaxScopes {
		line, found := buildSyntaxLine(source.TokenColors, entry.scopes, colors["panel"])
		if !found {
			unmapped = append(unmapped, "syntax "+string(entry.kind))
			continue
		}
		fmt.Fprintf(&written, "%s = { %s }\n", entry.kind, line)
	}
	if source.Include != "" {
		unmapped = append(unmapped, "include "+source.Include)
	}

	return ImportedTheme{
		Name: buildThemeFileName(title, fileName), Title: title,
		Text: written.String(), Unmapped: unmapped,
	}, nil
}

// buildSyntaxLine returns the inline table of one highlight from the first scope a rule
// colours.
func buildSyntaxLine(rules []vscodeTokenRule, scopes []string, ground color.Color) (string, bool) {
	for _, scope := range scopes {
		rule, found := findTokenRule(rules, scope)
		if !found {
			continue
		}
		held, parsed := parseVSCodeColor(rule.Settings.Foreground, ground)
		if !parsed {
			continue
		}
		parts := []string{fmt.Sprintf("fg = %q", WriteHex(held))}
		style := strings.Fields(rule.Settings.FontStyle)
		for _, flag := range []string{"bold", "italic", "underline"} {
			if slices.Contains(style, flag) {
				parts = append(parts, flag+" = true")
			}
		}
		return strings.Join(parts, ", "), true
	}
	return "", false
}

// quoteTitle returns a title as a TOML string, without control characters.
func quoteTitle(title string) string {
	clean := strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return -1
		}
		return character
	}, strings.ToValidUTF8(title, ""))
	return strconv.Quote(clean)
}

// buildThemeFileName returns the file name of a theme: the title in lower case, with a dash
// for every run of other characters.
func buildThemeFileName(title, fileName string) string {
	for _, written := range []string{title, fileName} {
		var name strings.Builder
		dash := false
		for _, character := range strings.ToLower(written) {
			if character < unicode.MaxASCII && (unicode.IsLetter(character) || unicode.IsDigit(character)) {
				if dash && name.Len() > 0 {
					name.WriteByte('-')
				}
				name.WriteRune(character)
				dash = false
				continue
			}
			dash = true
		}
		if name.Len() > 0 {
			return name.String()
		}
	}
	return "imported"
}

// ImportVSCodeThemeFile reads a VS Code colour theme file and writes it as a new theme file
// into the themes directory. A name that a shipped theme, a theme file or `system` already
// uses gets a number.
func ImportVSCodeThemeFile(path, directory string) (ImportedTheme, string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return ImportedTheme{}, "", err
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	imported, err := ConvertVSCodeTheme(text, base)
	if err != nil {
		return ImportedTheme{}, "", err
	}
	taken := map[string]bool{SystemName: true}
	for _, document := range NewRegistry().ListDocuments() {
		taken[document.Name] = true
	}
	name := imported.Name
	for count := 2; ; count++ {
		_, statErr := os.Stat(filepath.Join(directory, name+".toml"))
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return ImportedTheme{}, "", statErr
		}
		if !taken[name] && errors.Is(statErr, os.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s-%d", imported.Name, count)
	}
	imported.Name = name
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return ImportedTheme{}, "", err
	}
	written := filepath.Join(directory, name+".toml")
	if err := os.WriteFile(written, []byte(imported.Text), 0o644); err != nil {
		return ImportedTheme{}, "", err
	}
	return imported, written, nil
}

// DescribeThemeImport returns the line that reports an import.
func DescribeThemeImport(imported ImportedTheme) string {
	line := fmt.Sprintf("imported %s as theme %q", imported.Title, imported.Name)
	if len(imported.Unmapped) == 0 {
		return line
	}
	return line + " · not mapped: " + strings.Join(imported.Unmapped, ", ")
}
