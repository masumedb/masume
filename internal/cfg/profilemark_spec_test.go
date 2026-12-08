package cfg_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
)

func TestLoadConfigReadsTheColourAndIconOfAProfile(t *testing.T) {
	path := writeConfig(t, `
[profile.shop]
engine = "sqlite"
database = "shop.db"
color = "accent_alt"
icon = "🛒"

[profile.hex]
engine = "sqlite"
database = "hex.db"
color = "#12ab9f"
icon = "table"
`)
	loaded := cfg.LoadConfig(path)
	if len(loaded.Problems) != 0 {
		t.Fatalf("the load reported %v", loaded.Problems)
	}
	shop := findProfile(t, loaded, "shop")
	if shop.Color != "accent_alt" || shop.Icon != "🛒" {
		t.Errorf("shop read color %q and icon %q", shop.Color, shop.Icon)
	}
	hex := findProfile(t, loaded, "hex")
	if hex.Color != "#12ab9f" || hex.Icon != "table" {
		t.Errorf("hex read color %q and icon %q", hex.Color, hex.Icon)
	}
}

func TestLoadConfigSkipsAProfileWithAWrongColourOrIcon(t *testing.T) {
	path := writeConfig(t, `
[profile.colour]
engine = "sqlite"
database = "a.db"
color = "purple"

[profile.icon]
engine = "sqlite"
database = "b.db"
icon = "ab"
`)
	loaded := cfg.LoadConfig(path)
	if len(loaded.Profiles) != 0 || len(loaded.Problems) != 2 {
		t.Fatalf("the load kept %d profiles and reported %v", len(loaded.Profiles), loaded.Problems)
	}
	text := loaded.Problems[0].Describe() + "\n" + loaded.Problems[1].Describe()
	for _, wanted := range []string{"color must be", "icon must be"} {
		if !strings.Contains(text, wanted) {
			t.Errorf("the problems %q do not contain %q", text, wanted)
		}
	}
}

func TestBuildProfileFromFieldsReadsTheColourAndIcon(t *testing.T) {
	source := buildFormProfile()
	fields := cfg.BuildFormFields(source, true, nil)
	fields = cfg.ApplyFieldChange(fields, "color", "warning")
	fields = cfg.ApplyFieldChange(fields, "icon", "★")
	held, err := cfg.BuildProfileFromFields(fields, source, true)
	if err != nil {
		t.Fatalf("the form does not read back: %v", err)
	}
	if held.Color != "warning" || held.Icon != "★" {
		t.Errorf("the form read color %q and icon %q", held.Color, held.Icon)
	}

	fields = cfg.ApplyFieldChange(fields, "color", "#abc")
	_, err = cfg.BuildProfileFromFields(fields, source, true)
	var formErr cfg.FormError
	if !errors.As(err, &formErr) || formErr.Field != "color" {
		t.Errorf("a short hex colour gave %v", err)
	}
}

func TestSaveProfileToFileWritesTheColourAndIcon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	profile := buildFormProfile()
	profile.Color, profile.Icon = "info", "schema"
	if err := cfg.SaveProfileToFile(profile, "", path); err != nil {
		t.Fatalf("the save failed: %v", err)
	}
	saved := findProfile(t, cfg.LoadConfig(path), profile.Name)
	if saved.Color != "info" || saved.Icon != "schema" {
		t.Errorf("the file read back color %q and icon %q", saved.Color, saved.Icon)
	}
}
