package detect

import (
	"strings"
	"testing"
)

func TestWindowsKubeQuotingAndPasswordCommand(t *testing.T) {
	source := &kubeSource{context: "kind-dev"}
	cmd, err := source.buildPasswordCommandForOS("windows", "shop", keyReference{
		Name: "db-secret",
		Key:  "password",
	})
	if err != nil {
		t.Fatalf("buildPasswordCommandForOS failed: %v", err)
	}
	wantOutput := `"go-template={{index .data ` + "`password`" + ` | base64decode}}"`
	if !strings.Contains(cmd, wantOutput) {
		t.Errorf("windows password command = %q, want substring %q", cmd, wantOutput)
	}
	if strings.Contains(cmd, `\"`) {
		t.Errorf("windows password command must not contain backslash-escaped quotes: %q", cmd)
	}

	for _, bad := range []string{`foo" & calc`, `%PATH%`, `!VAR!`, "a\nb", "a\x00b"} {
		if _, err := quoteArgumentForOS("windows", bad); err == nil {
			t.Errorf("quoteArgumentForOS(windows, %q) succeeded, want error", bad)
		}
	}
	if _, err := source.buildPasswordCommandForOS("windows", "shop", keyReference{
		Name: "db-secret",
		Key:  "bad`key",
	}); err == nil {
		t.Error("buildPasswordCommandForOS accepted backtick in Windows secret key")
	}
}

func TestBuildProfilesFromPodsAssignsDistinctLocalPorts(t *testing.T) {
	raw := `{"items": [
	  {"metadata": {"name": "db-1", "namespace": "shop"}, "status": {"phase": "Running"},
	   "spec": {"containers": [{"name": "pg", "image": "postgres:18"}]}},
	  {"metadata": {"name": "db-2", "namespace": "shop"}, "status": {"phase": "Running"},
	   "spec": {"containers": [{"name": "pg", "image": "postgres:18"}]}},
	  {"metadata": {"name": "db-3", "namespace": "shop"}, "status": {"phase": "Running"},
	   "spec": {"containers": [{"name": "pg", "image": "postgres:18"}]}}
	]}`
	profiles, err := BuildProfilesFromPods([]byte(raw), "kind-dev", func(...string) ([]byte, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("BuildProfilesFromPods failed: %v", err)
	}
	if len(profiles) != 3 {
		t.Fatalf("got %d profiles, want 3", len(profiles))
	}
	seen := map[int]bool{}
	for _, p := range profiles {
		if seen[p.Port] {
			t.Errorf("duplicate local port %d assigned across detected pods", p.Port)
		}
		seen[p.Port] = true
	}
}
