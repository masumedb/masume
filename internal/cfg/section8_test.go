package cfg

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadHeaderPathHandlesDottedQuotesAndComments(t *testing.T) {
	got, ok := readHeaderPath(`[profile."prod.us-east"] # primary`)
	if !ok || !slices.Equal(got, []string{"profile", "prod.us-east"}) {
		t.Fatalf("readHeaderPath = %v (%v), want [profile prod.us-east]", got, ok)
	}
}

func TestSaveThemeAndTablesHandleMultilineValuesWithoutCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	initial := "[ui]\ntheme = \"\"\"\nold\n\"\"\"\n\n[profile.shop] # comment\nengine = \"postgres\"\nother_hosts = [\n  \"h1:5432\",\n  \"h2:5432\",\n]\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveTheme("nord", path); err != nil {
		t.Fatalf("SaveTheme failed: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeDocument(string(written)); err != nil {
		t.Fatalf("SaveTheme produced invalid TOML:\n%s\nerr: %v", written, err)
	}
}

func TestBuildAgentUpdatePreservesEnv(t *testing.T) {
	update := buildAgentUpdate(AiConfig{
		Agents: map[string]AiAgentSettings{
			"claude": {Command: "claude", Args: []string{"--acp"}, Env: []string{"FOO=bar"}},
		},
	}, "claude")
	env, ok := update.Values["env"].([]string)
	if !ok || !slices.Equal(env, []string{"FOO=bar"}) {
		t.Errorf("buildAgentUpdate env = %#v, want [FOO=bar]", update.Values["env"])
	}
}
