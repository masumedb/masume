package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

func TestWorkspaceKeepsTheProfilesSortedByName(t *testing.T) {
	workspace := app.NewWorkspace()
	workspace.SetConfig(cfg.LoadedConfig{Profiles: []cfg.Profile{{Name: "beta"}, {Name: "delta"}}})
	workspace.KeepProfile("delta", cfg.Profile{Name: "alpha"})
	workspace.KeepProfile("", cfg.Profile{Name: "gamma"})
	names := []string{}
	for _, profile := range workspace.ListProfiles() {
		names = append(names, profile.Name)
	}
	if len(names) != 3 || names[0] != "alpha" || names[1] != "beta" || names[2] != "gamma" {
		t.Fatalf("the profiles are %v, wanted alpha, beta, gamma", names)
	}
	workspace.DropProfile("beta")
	if _, found := workspace.FindProfile("beta"); found || len(workspace.ListProfiles()) != 2 {
		t.Fatalf("the dropped profile stays: %v", workspace.ListProfiles())
	}
}

func TestWorkspaceReloadKeepsTheProfilesOfNoFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Chdir(home)
	path := filepath.Join(home, "masume", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	written := "[profile.shop]\nengine = \"sqlite\"\ndatabase = \"shop.db\"\n"
	if err := os.WriteFile(path, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := app.NewWorkspace()
	workspace.SetConfig(cfg.LoadedConfig{Profiles: []cfg.Profile{{Name: "target"}, {Name: "gone", InConfigFile: true}}})
	loaded := workspace.ReloadConfig()
	names := []string{}
	for _, profile := range loaded.Profiles {
		names = append(names, profile.Name)
	}
	if len(names) != 2 || names[0] != "target" || names[1] != "shop" {
		t.Fatalf("the profiles are %v, wanted target, shop", names)
	}
}
