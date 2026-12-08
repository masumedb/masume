package redis

import (
	"slices"
	"testing"
)

func TestBuildValueCommandPreservesTTLWithKeepTTL(t *testing.T) {
	cmd, err := buildValueCommand("session:1", "string", "new-val")
	if err != nil {
		t.Fatalf("buildValueCommand failed: %v", err)
	}
	want := []string{"session:1", "new-val", "KEEPTTL"}
	if cmd.name != "SET" || !slices.Equal(cmd.args, want) {
		t.Errorf("command = %s %v, want SET %v", cmd.name, cmd.args, want)
	}
}

func TestAdaptKeepTTLUsesAScriptBeforeRedis6(t *testing.T) {
	keep := RedisCommand{Name: "SET", Args: []string{"session:1", "new-val", "KEEPTTL"}}
	if adapted := adaptKeepTTL(keep, "5.0.14"); adapted.Name != "EVAL" ||
		!slices.Equal(adapted.Args[1:], []string{"1", "session:1", "new-val"}) {
		t.Errorf("on 5.0.14 the command is %s %v", adapted.Name, adapted.Args)
	}
	for _, version := range []string{"6.0.0", "7.2.4", ""} {
		if adapted := adaptKeepTTL(keep, version); adapted.Name != "SET" {
			t.Errorf("on %q the command is %s", version, adapted.Name)
		}
	}
}
