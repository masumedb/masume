package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/settings"
	"github.com/masumedb/masume/internal/cfg"
)

func useConfigFile(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := cfg.ResolveConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# a config file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestChangeSettingWritesTheFileAndKeepsTheSettings(t *testing.T) {
	path := useConfigFile(t)
	workspace := app.NewWorkspace()
	changed := settings.NewService(workspace).ChangeSetting(cfg.SettingsSources{}, nil, cfg.ItemWrapLines, "on")
	if changed.Problem != "" || !changed.Written || !changed.Sources.UI.WrapLines {
		t.Fatalf("the change returned %+v", changed)
	}
	if !workspace.ReadConfig().Settings.WrapLines {
		t.Error("the workspace keeps the settings before the change")
	}
	if written, err := os.ReadFile(path); err != nil || !strings.Contains(string(written), "wrap_lines = true") {
		t.Errorf("the config file holds %q, %v", written, err)
	}
}

func TestChangeSettingRefusesAWrongValue(t *testing.T) {
	useConfigFile(t)
	workspace := app.NewWorkspace()
	changed := settings.NewService(workspace).ChangeSetting(cfg.SettingsSources{}, nil, cfg.ItemChatTimeout, "soon")
	if changed.Problem == "" || changed.Written {
		t.Errorf("the change returned %+v", changed)
	}
}

func TestListAiSourcesListsEveryProvider(t *testing.T) {
	sources := settings.NewService(app.NewWorkspace()).ListAiSources()
	if len(sources) != len(cfg.AiProviderIDs) || sources[0].Kind != "provider" {
		t.Errorf("the sources are %+v", sources)
	}
}
