package theme

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
)

// sampleVSCodeTheme is a small VS Code theme with comments, a trailing comma and a colour
// with alpha.
const sampleVSCodeTheme = `{
	// The name a person reads.
	"name": "Sample Night",
	"type": "dark",
	"colors": {
		"editor.background": "#1e1e2e",
		"editor.foreground": "#cdd6f4", /* the text */
		"sideBar.background": "#181825",
		"focusBorder": "#89b4fa",
		"button.background": "#89b4fa",
		"editor.selectionBackground": "#89b4fa40",
		"terminal.ansiGreen": "#a6e3a1",
		"terminal.ansiRed": "#f38ba8",
		"editorWarning.foreground": "#f9e2af",
		"editorError.foreground": "#f38ba8",
		"textLink.foreground": "http://not-a-colour",
	},
	"tokenColors": [
		{ "scope": "comment", "settings": { "foreground": "#6c7086", "fontStyle": "italic" } },
		{ "scope": ["keyword", "storage"], "settings": { "foreground": "#cba6f7", "fontStyle": "bold" } },
		{ "scope": "string, string.quoted", "settings": { "foreground": "#a6e3a1" } },
		{ "scope": "constant.numeric", "settings": { "foreground": "#fab387" } },
		{ "scope": "source.sql keyword", "settings": { "foreground": "#000000" } },
	],
}`

func TestStripJSONCommentsKeepsSlashesInsideStrings(t *testing.T) {
	stripped := string(StripJSONComments([]byte(`{"a": "x // y", /* c */ "b": [1, 2,], }`)))
	if stripped != `{"a": "x // y",   "b": [1, 2] }` {
		t.Errorf("the text read %q", stripped)
	}
}

func TestConvertVSCodeThemeMapsTheColoursAndTheTokens(t *testing.T) {
	imported, err := ConvertVSCodeTheme([]byte(sampleVSCodeTheme), "sample")
	if err != nil {
		t.Fatalf("the convert failed: %v", err)
	}
	if imported.Name != "sample-night" || imported.Title != "Sample Night" {
		t.Errorf("the theme is named %q, %q", imported.Name, imported.Title)
	}
	for _, line := range []string{
		`panel = "#1e1e2e"`, `background = "#181825"`, `text = "#cdd6f4"`,
		`border_focus = "#89b4fa"`, `accent = "#89b4fa"`, `success = "#a6e3a1"`,
		`selection = "#394461"`, `accent_warm = "#fab387"`,
		`comment = { fg = "#6c7086", italic = true }`,
		`keyword = { fg = "#cba6f7", bold = true }`, `number = { fg = "#fab387" }`,
	} {
		if !strings.Contains(imported.Text, line) {
			t.Errorf("the theme has no line %q:\n%s", line, imported.Text)
		}
	}
	for _, name := range []string{"info", "border", "syntax parameter"} {
		if !slices.Contains(imported.Unmapped, name) {
			t.Errorf("the import does not report %q as unmapped: %v", name, imported.Unmapped)
		}
	}
	if slices.Contains(imported.Unmapped, "zebra") || slices.Contains(imported.Unmapped, "text") {
		t.Errorf("the import reports a mapped colour: %v", imported.Unmapped)
	}

	document, err := cfg.DecodeDocument(imported.Text)
	if err != nil {
		t.Fatalf("the theme file does not decode: %v", err)
	}
	parsed, problems := cfg.ParseThemeDocument(document, imported.Name)
	if len(problems) != 0 {
		t.Errorf("the theme file has problems: %v", problems)
	}
	registry := NewRegistry()
	registry.RegisterDocuments([]cfg.ThemeDocument{parsed})
	resolved, found := registry.FindResolvedTheme(imported.Name)
	if !found || len(resolved.Problems) != 0 {
		t.Errorf("the theme does not resolve: %v", resolved.Problems)
	}
	if WriteHex(resolved.Theme.Panel) != "#1e1e2e" {
		t.Errorf("the panel resolved to %s", WriteHex(resolved.Theme.Panel))
	}
}

func TestConvertVSCodeThemeRefusesAFileWithoutColours(t *testing.T) {
	if _, err := ConvertVSCodeTheme([]byte(`{"name": "x"}`), "x"); err == nil {
		t.Error("a file without colours converted")
	}
	if _, err := ConvertVSCodeTheme([]byte(`not json`), "x"); err == nil {
		t.Error("a file that is not JSON converted")
	}
}

func TestImportVSCodeThemeFileWritesANewFileUnderAFreeName(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(t.TempDir(), "one-dark.json")
	text := strings.Replace(sampleVSCodeTheme, `"Sample Night"`, `"One Dark"`, 1)
	if err := os.WriteFile(source, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	first, path, err := ImportVSCodeThemeFile(source, directory)
	if err != nil {
		t.Fatalf("the import failed: %v", err)
	}
	if first.Name != "one-dark-2" || path != filepath.Join(directory, "one-dark-2.toml") {
		t.Errorf("the import wrote %q at %q", first.Name, path)
	}
	second, _, err := ImportVSCodeThemeFile(source, directory)
	if err != nil || second.Name != "one-dark-3" {
		t.Errorf("the second import wrote %q: %v", second.Name, err)
	}
	documents, problems := cfg.ReadThemeDocuments(directory)
	if len(documents) != 2 || len(problems) != 0 {
		t.Errorf("the directory reads %d themes and %v", len(documents), problems)
	}
}
