package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/zalando/go-keyring"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/secret"
)

// useMockKeyring points the keyring at one in memory, so a case neither reads nor writes the
// keyring of the person running the tests.
func useMockKeyring(t *testing.T) {
	t.Helper()
	held := secret.IsAvailable
	keyring.MockInit()
	secret.IsAvailable = func() bool { return true }
	t.Cleanup(func() { secret.IsAvailable = held })
}

// useNoKeyring points the client at a machine that has none.
func useNoKeyring(t *testing.T) {
	t.Helper()
	held := secret.IsAvailable
	secret.IsAvailable = func() bool { return false }
	t.Cleanup(func() { secret.IsAvailable = held })
}

// buildPromptingProfile returns a connection whose password only the user can give.
func buildPromptingProfile(name string) cfg.Profile {
	return cfg.Profile{
		Name: name, Engine: core.EnginePostgres, Host: "db.internal", Port: 5432,
		Database: name, User: "reader", Auth: cfg.AuthPrompt,
		Environment: cfg.EnvironmentProd, AccessMode: cfg.AccessWrite,
		PageSize: cfg.DefaultPageSize, InConfigFile: true,
	}
}

func TestThePasswordCardOffersTheKeyring(t *testing.T) {
	useMockKeyring(t)
	model := buildOfflineModel(t, 160, 48)
	model.picker.askPassword(buildPromptingProfile("shop"))

	drawn := stripEscapes(model.renderPassword())
	if !strings.Contains(drawn, "[ ] remember in the keyring") {
		t.Fatalf("the card does not offer the keyring:\n%s", drawn)
	}

	model.readPasswordKey(tea.Key{Code: tea.KeySpace, Text: " "})
	if model.picker.keepInKeyring || model.picker.password.Text != " " {
		t.Fatalf("Space in the field ticked the box or typed %q", model.picker.password.Text)
	}
	model.readPasswordKey(tea.Key{Code: tea.KeyTab})
	model.readPasswordKey(tea.Key{Code: tea.KeySpace, Text: " "})
	if !model.picker.keepInKeyring {
		t.Fatal("Space on the box did not tick it")
	}
	if !strings.Contains(stripEscapes(model.renderPassword()), "[x] remember in the keyring") {
		t.Error("the ticked box is not drawn as ticked")
	}
}

// The box costs a row, so a machine with no keyring is not offered one it cannot use.
func TestThePasswordCardOffersNoKeyringWithoutOne(t *testing.T) {
	useNoKeyring(t)
	model := buildOfflineModel(t, 160, 48)
	model.picker.askPassword(buildPromptingProfile("shop"))

	if strings.Contains(stripEscapes(model.renderPassword()), "keyring") {
		t.Error("the card offers a keyring the machine does not have")
	}
	model.readPasswordKey(tea.Key{Code: tea.KeyTab})
	model.readPasswordKey(tea.Key{Code: tea.KeySpace, Text: " "})
	if model.picker.keepInKeyring {
		t.Error("Space ticked a box the card does not draw")
	}
}

// A profile that already reads the keyring opens with the box ticked: the keyring is where
// its password belongs, and it holds none yet.
func TestTheKeyringBoxStartsTickedForAKeyringProfile(t *testing.T) {
	useMockKeyring(t)
	model := buildOfflineModel(t, 160, 48)

	profile := buildPromptingProfile("shop")
	profile.Auth = cfg.AuthKeyring
	model.picker.askPassword(profile)
	if !model.picker.keepInKeyring {
		t.Error("a profile that reads the keyring opens with the box clear")
	}

	model.picker.askPassword(buildPromptingProfile("other"))
	if model.picker.keepInKeyring {
		t.Error("a profile that asks the user opens with the box ticked")
	}
}

// The password of a connection goes with it, so the keyring keeps no secret for a connection
// that is gone.
func TestRemovingAConnectionRemovesItsStoredPassword(t *testing.T) {
	useMockKeyring(t)
	useConfigFile(t)
	model := buildOfflineModel(t, 160, 48)

	profile := buildPromptingProfile("shop")
	profile.Auth = cfg.AuthKeyring
	if err := secret.SavePassword(profile.Name, "hunter2"); err != nil {
		t.Fatalf("the password was not stored: %v", err)
	}
	setWorkspaceProfiles(model.workspace, []cfg.Profile{profile})

	model.askDeleteProfile(profile)
	if model.confirm == nil {
		t.Fatal("the client did not ask before the removal")
	}
	finishServices(model, model.confirm.Answer(true))

	if _, found, _ := secret.FindPassword(profile.Name); found {
		t.Error("the keyring still holds the password of a connection that was removed")
	}
}

func TestAPasteReachesThePasswordField(t *testing.T) {
	useNoKeyring(t)
	model := buildOfflineModel(t, 160, 48)
	model.screen = ScreenPromptingPassword
	model.picker.askPassword(buildPromptingProfile("shop"))

	next, _ := model.Update(tea.PasteMsg{Content: "s3cret\n"})
	typed := next.(*Model).picker.password.Text
	if typed != "s3cret " {
		t.Fatalf("the paste answers %q", typed)
	}
}

// A copy of a connection that reads the keyring gets an item of its own with the same
// password, and the item of the copied connection stays.
func TestADuplicateCopiesTheKeyringPasswordToItsOwnItem(t *testing.T) {
	useMockKeyring(t)
	configPath := useConfigFile(t)
	model := buildOfflineModel(t, 160, 48)

	profile := buildPromptingProfile("shop")
	profile.Auth = cfg.AuthKeyring
	if err := secret.SavePassword(profile.Name, "hunter2"); err != nil {
		t.Fatalf("the password was not stored: %v", err)
	}
	setWorkspaceProfiles(model.workspace, []cfg.Profile{profile})
	model.screen = ScreenPickingProfile
	model.runPickerAction(keymap.Match{Action: keymap.ActionDuplicateConnection})
	if model.screen != ScreenEditingConnection || model.form == nil || model.form.Copying != "shop" ||
		cfg.ReadField(model.form.Fields, "name") != "shop-copy" {
		t.Fatalf("the duplicate opened %q", model.screen)
	}
	if drawn := stripEscapes(model.renderForm()); !strings.Contains(drawn, "duplicate shop") {
		t.Errorf("the form is drawn as:\n%s", drawn)
	}

	model.finishStep(model.saveForm())
	if model.screen != ScreenPickingProfile || len(model.workspace.ListProfiles()) != 2 {
		t.Fatalf("the save left %q with %d profiles", model.screen, len(model.workspace.ListProfiles()))
	}
	for _, name := range []string{"shop", "shop-copy"} {
		if password, found, _ := secret.FindPassword(name); !found || password != "hunter2" {
			t.Errorf("the keyring holds %q, %v under %s", password, found, name)
		}
	}
	written, err := os.ReadFile(configPath)
	if err != nil || !strings.Contains(string(written), "[profile.shop-copy]") {
		t.Errorf("the config file holds %q, %v", written, err)
	}
}
