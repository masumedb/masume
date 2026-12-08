package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/settings"
	"github.com/masumedb/masume/internal/cfg"
)

// writeTestConfig points the config directory at a new one that holds this config file.
func writeTestConfig(t *testing.T, text string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	dir := filepath.Join(home, "config", "masume")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAChangedSettingIsWrittenAndTheUISettingsFollow(t *testing.T) {
	writeTestConfig(t, "")
	service := settings.NewService(app.NewWorkspace())

	changed := service.ChangePageSetting(cfg.SectionAppearance, nil, cfg.ItemWrapLines, "on")

	if !changed.Saved || changed.UI == nil || !changed.UI.WrapLines {
		t.Errorf("the change returned %+v", changed)
	}
	if shared := service.ReadShared(); len(shared.Themes) == 0 || len(shared.Actions) == 0 {
		t.Errorf("the shared view has %d themes and %d actions", len(shared.Themes), len(shared.Actions))
	}
}

func TestTheKeysCarryTheNamesOfTheirChords(t *testing.T) {
	writeTestConfig(t, "")
	service := settings.NewService(app.NewWorkspace())

	view := service.ApplyUI()

	if len(view.Keys) == 0 || len(view.KeyNames) != len(view.Keys) {
		t.Fatalf("the view has %d chords and %d names", len(view.Keys), len(view.KeyNames))
	}
	for actionKey, chords := range view.Keys {
		if len(view.KeyNames[actionKey]) != len(chords) {
			t.Errorf("the action %s has the chords %v and the names %v", actionKey, chords, view.KeyNames[actionKey])
		}
	}
	page := service.ReadSettingsPage(cfg.SectionKeys, []string{"global"})
	named := false
	for _, item := range page.Items {
		named = named || len(item.Chords) > 0
	}
	if !named {
		t.Errorf("the keys page names no chord: %+v", page.Items)
	}
}

func TestARefusedChangeReturnsItsProblem(t *testing.T) {
	writeTestConfig(t, "")
	service := settings.NewService(app.NewWorkspace())

	changed := service.ChangePageSetting(cfg.SectionAppearance, nil, cfg.ItemNotifyAfter, "-3")

	if changed.Saved || changed.Problem == "" || changed.Message != "" {
		t.Errorf("the refused change returned %+v", changed)
	}
}

func TestARowThatRemovesAnAgentAsksFirst(t *testing.T) {
	writeTestConfig(t, "")
	workspace := app.NewWorkspace()
	service := settings.NewService(workspace)
	path := []string{cfg.PageAgents, "opencode"}
	for _, test := range []struct {
		choice string
		done   bool
	}{{app.AnswerYes, true}, {app.AnswerNo, false}, {"", false}} {
		asked := service.AskSettingAction(path, cfg.ItemRemoveAgent)
		if asked.Question == nil || asked.Question.Body != "Remove opencode from the config file?" || !asked.Question.Destructive {
			t.Fatalf("the remove asked %+v", asked)
		}

		answered := workspace.Answer(asked.Question.ID, app.Answer{Choice: test.choice})

		if answered.Done != test.done {
			t.Errorf("the answer %q returned %+v", test.choice, answered)
		}
	}
	if directory := service.AskSettingAction(nil, cfg.ItemPathPrefix+"/srv/notebooks"); directory.Question == nil ||
		directory.Question.Body != "Remove /srv/notebooks from the notebook directories?" {
		t.Errorf("the remove of a directory asked %+v", directory)
	}
	workspace.DropQuestion(0)
	if added := service.AskSettingAction(path, cfg.ItemAddAgent); !added.Done || added.Question != nil {
		t.Errorf("a row that removes nothing returned %+v", added)
	}
}

func TestAnMcpAccessChangeReachesTheProfileOfTheWorkspace(t *testing.T) {
	writeTestConfig(t, "[profile.shop]\nengine = \"sqlite\"\ndatabase = \"shop.db\"\n")
	workspace := app.NewWorkspace()
	loaded := workspace.ReloadConfig()
	service := settings.NewService(workspace)

	sources := cfg.SettingsSources{UI: loaded.Settings, Keys: loaded.Keys, Ai: loaded.Ai, Mcp: loaded.Mcp,
		Notebooks: loaded.Notebooks, Profiles: workspace.ListProfiles()}
	changed := service.ChangeSetting(
		sources, []string{cfg.PageConnections}, cfg.ItemProfilePrefix+"shop", string(cfg.McpReadOnly))
	if changed.Problem != "" {
		t.Fatalf("the change failed: %s", changed.Problem)
	}
	if profile, found := workspace.FindProfile("shop"); !found || profile.McpAccess != cfg.McpReadOnly {
		t.Errorf("the workspace holds the access %q", profile.McpAccess)
	}
}
