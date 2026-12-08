package theme

import (
	"slices"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
)

func TestEveryColorNameFindsAColor(t *testing.T) {
	resolved, found := NewRegistry().FindResolvedTheme(FallbackName)
	if !found {
		t.Fatal("the fallback theme did not resolve")
	}
	for _, name := range ListColorNames() {
		if resolved.Theme.FindColor(name) == nil {
			t.Errorf("the colour %q has no value", name)
		}
	}
	if resolved.Theme.FindColor("no-such-colour") != nil {
		t.Error("an unknown name found a colour")
	}
}

func TestTheProfileColourNamesAreTheThemeColourNames(t *testing.T) {
	if !slices.Equal(cfg.ColorNames, ListColorNames()) {
		t.Errorf("cfg.ColorNames %v differ from the theme colours %v", cfg.ColorNames, ListColorNames())
	}
}

func TestFindProfileColorReadsANameAndAHexValue(t *testing.T) {
	resolved, _ := NewRegistry().FindResolvedTheme(FallbackName)
	colors := resolved.Theme.Colors
	if WriteHex(colors.FindProfileColor("info")) != WriteHex(colors.Info) {
		t.Error("the name info did not find the info colour")
	}
	if WriteHex(colors.FindProfileColor("#12ab9f")) != "#12ab9f" {
		t.Errorf("the hex value read as %s", WriteHex(colors.FindProfileColor("#12ab9f")))
	}
	if colors.FindProfileColor("") != nil {
		t.Error("an empty colour found a colour")
	}
}
