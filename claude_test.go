package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNativeClaude(t *testing.T) {
	l := testLayout(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(l.Home, "alternative config"))
	c := example()
	c.Models = []string{"auto", "auto-bulk", "auto-code", "auto-dev", "auto-fast", "auto-general", "auto-long", "auto-reason", "auto-review", "auto-vision"}
	legacy := filepath.Join(l.Root, "claude.json")
	launcher, old := l.launcher("claude")
	original := []byte(`{"model":"other","hooks":{"Stop":[]},"enabledPlugins":{"example":true},"env":{"KEEP":"yes"}}`)
	for path, content := range map[string][]byte{legacy: pretty(c), launcher: old, l.claudePath(): original} {
		if err := write(path, content, 0700); err != nil {
			t.Fatal(err)
		}
	}
	a := client{ID: "claude", Path: l.claudePath()}
	l.load(&a)
	if !reflect.DeepEqual(a.Old, c) {
		t.Fatal("legacy choices missing", a.Old)
	}
	var p plan
	if err := p.client(l, a, a.Old, 2); err != nil {
		t.Fatal(err)
	}
	dir, err := p.apply(l, nil)
	if err != nil || exists(launcher) {
		t.Fatal("launcher not removed", err)
	}
	l.load(&a)
	if !reflect.DeepEqual(a.Old, c) {
		t.Fatal("picker changed", a.Old)
	}
	data, err := decode(a.Raw)
	if err != nil || data["model"] != "auto" || nested(data, "modelPicker")["replaceBuiltInOptions"] != true || data["apiKeyHelper"] != l.claudeHelper(c) || nested(data, "env")["KEEP"] != "yes" || nested(data, "enabledPlugins")["example"] != true || nested(data, "hooks")["Stop"] == nil {
		t.Fatal("incorrect settings")
	}
	if err = os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	l.load(&a)
	if !reflect.DeepEqual(a.Old, c) {
		t.Fatal("legacy file still required")
	}
	var again plan
	if err := again.client(l, a, c, 2); err != nil || len(again) != 0 {
		t.Fatal("repeat migration changed settings", err)
	}
	restore, err := l.restorePlan(filepath.Base(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restore.apply(l, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := read(l.claudePath())
	if !bytes.Equal(raw, original) || !exists(launcher) {
		t.Fatal("restore failed")
	}
}

func TestClaudeConflicts(t *testing.T) {
	l := testLayout(t)
	for _, raw := range []string{`{"apiKeyHelper":"custom"}`, `{"env":{"ANTHROPIC_API_KEY":"old"}}`} {
		if _, err := l.claudeSettings([]byte(raw), example()); err == nil {
			t.Fatal("overwrote user auth")
		}
	}
	path, _ := l.launcher("claude")
	if err := write(path, []byte("custom"), 0700); err != nil {
		t.Fatal(err)
	}
	var p plan
	if p.removeClaudeLauncher(l) == nil || len(p) > 0 {
		t.Fatal("removed custom script")
	}
}
