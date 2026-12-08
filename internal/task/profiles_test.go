package task

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/secret"
)

// TestMain points the keyring at one in memory.
func TestMain(m *testing.M) {
	keyring.MockInit()
	os.Exit(m.Run())
}

// useMockKeyring reports the keyring in memory as available for one test.
func useMockKeyring(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	held := secret.IsAvailable
	secret.IsAvailable = func() bool { return true }
	t.Cleanup(func() { secret.IsAvailable = held })
}

// writeConfigFile writes a config file under a temporary config home and returns its path.
func writeConfigFile(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Chdir(home)
	path := cfg.ResolveConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBuildProfileCopyNameSkipsTheTakenNames(t *testing.T) {
	profiles := []cfg.Profile{{Name: "shop"}, {Name: "shop-copy"}, {Name: "shop-copy2"}}
	if name := BuildProfileCopyName(profiles, "shop"); name != "shop-copy3" {
		t.Errorf("the copy is named %q", name)
	}
	if name := BuildProfileCopyName(profiles, "lab"); name != "lab-copy" {
		t.Errorf("the copy is named %q", name)
	}
}

func TestSaveProfileCopyWritesANewProfileWithItsOwnKeyringItem(t *testing.T) {
	useMockKeyring(t)
	path := writeConfigFile(t, "[profile.shop]\nengine = \"postgres\"\nhost = \"db.internal\"\n"+
		"database = \"shop\"\nuser = \"reader\"\nauth = \"keyring\"\ndescription = \"orders\"\n")
	if err := secret.SavePassword("shop", "s3cret"); err != nil {
		t.Fatal(err)
	}
	profiles := cfg.LoadConfigForWorkingDirectory(path).Profiles
	copied := BuildProfileCopy(profiles[0], profiles)
	fields := cfg.BuildFormFields(copied, true, nil)
	profile, err := cfg.BuildProfileFromFields(fields, copied, true)
	if err != nil {
		t.Fatal(err)
	}

	saved := SaveProfileCopy(profile, "shop", profiles, nil, nil)
	if saved.FormProblem != nil || saved.Problem != "" || saved.Notice != "" || saved.Profile.Name != "shop-copy" {
		t.Fatalf("the save answered %+v", saved)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "[profile.shop]") || !strings.Contains(string(written), "[profile.shop-copy]") {
		t.Fatalf("the config file holds %q", written)
	}
	for _, name := range []string{"shop", "shop-copy"} {
		if password, found, _ := secret.FindPassword(name); !found || password != "s3cret" {
			t.Errorf("the keyring holds %q, %v under %s", password, found, name)
		}
	}
	reloaded := cfg.LoadConfigForWorkingDirectory(path).Profiles
	if len(reloaded) != 2 || reloaded[1].Auth != cfg.AuthKeyring || reloaded[1].Description != "orders" {
		t.Errorf("the profiles are %+v", reloaded)
	}
}

func TestSaveProfileCopyKeepsATypedPassword(t *testing.T) {
	useMockKeyring(t)
	path := writeConfigFile(t, "[profile.shop]\nengine = \"postgres\"\nhost = \"db.internal\"\n"+
		"database = \"shop\"\nuser = \"reader\"\nauth = \"keyring\"\n")
	if err := secret.SavePassword("shop", "s3cret"); err != nil {
		t.Fatal(err)
	}
	profiles := cfg.LoadConfigForWorkingDirectory(path).Profiles
	copied := BuildProfileCopy(profiles[0], profiles)
	copied.Password = "other"

	saved := SaveProfileCopy(copied, "shop", profiles, nil, nil)
	if saved.Problem != "" || saved.Notice != "" {
		t.Fatalf("the save answered %+v", saved)
	}
	if password, _, _ := secret.FindPassword("shop-copy"); password != "other" {
		t.Errorf("the copy has the password %q", password)
	}
	if password, _, _ := secret.FindPassword("shop"); password != "s3cret" {
		t.Errorf("the copied profile has the password %q", password)
	}
}
