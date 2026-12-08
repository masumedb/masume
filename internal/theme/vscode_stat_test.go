package theme

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportVSCodeThemeFileDoesNotLoopOnNonNotExistStatError(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "sample.json")
	if err := os.WriteFile(source, []byte(`{"name":"Sample","type":"dark","colors":{"editor.background":"#111111","editor.foreground":"#eeeeee"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Passing a regular file as the themes directory causes os.Stat(filepath.Join(notADir, ...)) to fail with ENOTDIR.
	notADir := filepath.Join(dir, "blocker")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ImportVSCodeThemeFile(source, notADir); err == nil {
		t.Fatal("ImportVSCodeThemeFile succeeded with a regular file as target directory")
	}
}
