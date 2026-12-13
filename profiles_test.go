package main

import (
	"bytes"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestProfileNames(t *testing.T) {
	l := testLayout(t)
	for _, name := range []string{"", "../test", "a/b", "a\\b", "a.b", "a b", "-x", "A\n", "LPT1", "con", "Nul"} {
		if l.newProfile(name) == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if err := l.newProfile("QA_team-1"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{l.named("work").profilePath(), l.named("other").Catalog} {
		if err := write(path, []byte("model='existing'"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if len(l.managedProfiles()) != 0 || l.newProfile("work") == nil || l.newProfile("other") == nil {
		t.Fatal("unmanaged files must not be replaced")
	}
}

func profilePlan(t *testing.T, l layout, c config, enable bool) plan {
	t.Helper()
	a := l.codexClient()
	a.CurrentDefault = l.currentDefault()
	a.MakeDefault = enable
	a.UnsetDefault = !enable && a.CurrentDefault == l.profile()
	var p plan
	if err := p.client(l, a, c, 2); err != nil {
		t.Fatal(err)
	}
	return p
}
func applyProfile(t *testing.T, l layout, c config, enable bool) {
	t.Helper()
	if _, err := profilePlan(t, l, c, enable).apply(l, nil); err != nil {
		t.Fatal(err)
	}
}

func TestNamedProfiles(t *testing.T) {
	l := testLayout(t)
	work := l.named("QA_team-1")
	src := []byte("# keep this\nmodel = 'old'\nmodel_provider = 'custom'\nmodel_auto_compact_token_limit=12000\n[model_providers.custom]\nname='My provider'\n[agents]\nmax_threads = 9\n")
	if err := write(l.globalPath(), src, 0600); err != nil {
		t.Fatal(err)
	}
	applyProfile(t, l, example(), false)
	c := config{"https://work.example.org", "system", "sol", []string{"sol"}}
	applyProfile(t, work, c, false)
	if got, _ := read(l.globalPath()); !bytes.Equal(src, got) {
		t.Fatal("changed global config without opt-in")
	}
	if !slices.Equal(l.managedProfiles(), []string{"QA_team-1", "bogyie"}) || !reflect.DeepEqual(work.codexClient().Old, c) || !reflect.DeepEqual(l.codexClient().Old, example()) {
		t.Fatal(l.managedProfiles(), work.codexClient().Old, l.codexClient().Old)
	}
	applyProfile(t, work, c, true)
	if work.currentDefault() != "QA_team-1" {
		t.Fatal(work.currentDefault())
	}
	if p := profilePlan(t, work, c, true); len(p) != 0 {
		t.Fatal("not idempotent", p[0].Path, string(p[0].Before), string(p[0].After))
	}
	if p := profilePlan(t, l, example(), false); len(p) != 0 {
		t.Fatal("changed another default")
	}
	now, _ := read(l.globalPath())
	if !bytes.Contains(now, []byte("model_auto_compact_token_limit=12000")) || !bytes.Contains(now, []byte("# keep this")) || bytes.Contains(now, []byte("[apps.")) {
		t.Fatal(string(now))
	}
	extra := []byte("\n[projects.'workspace']\ntrust_level='trusted'\n")
	if err := os.WriteFile(l.globalPath(), append(now, extra...), 0600); err != nil {
		t.Fatal(err)
	}
	applyProfile(t, l, example(), true)
	if l.currentDefault() != "bogyie" {
		t.Fatal("switch failed")
	}
	applyProfile(t, l, example(), false)
	got, _ := read(l.globalPath())
	var actual, want object
	if toml.Unmarshal(got, &actual) != nil || toml.Unmarshal(append(src, extra...), &want) != nil || !reflect.DeepEqual(actual, want) {
		t.Fatal("restore failed", string(got))
	}
}

func TestDefaultFromScratch(t *testing.T) {
	l := testLayout(t).named("work")
	applyProfile(t, l, example(), true)
	if p := profilePlan(t, l, example(), true); len(p) != 0 {
		t.Fatal("not idempotent", p[0].Path)
	}
	applyProfile(t, l, example(), false)
	if exists(l.globalPath()) || !exists(l.Catalog) || !exists(l.profilePath()) {
		t.Fatal("default removal should only remove global file")
	}
}

func TestIndependentStartup(t *testing.T) {
	l := testLayout(t)
	if err := write(l.Exe, []byte("demo"), 0700); err != nil {
		t.Fatal(err)
	}
	c := example()
	c.Model = "sol"
	applyProfile(t, l, c, false)
	old, err := l.existingConnection()
	if err != nil || !reflect.DeepEqual(old, c) {
		t.Fatal(err, old)
	}
	a := l.codexClient()
	a.MakeDefault = true
	a.StartModel = "auto"
	var p plan
	if err := p.client(l, a, c, 2); err != nil {
		t.Fatal(err)
	}
	for _, x := range p {
		if x.Path == a.Path || x.Path == l.Catalog {
			t.Fatal("changed profile or catalog")
		}
	}
	if _, err := p.apply(l, nil); err != nil {
		t.Fatal(err)
	}
	if l.codexClient().Old.Model != "sol" || l.discover()[1].Old.Model != "auto" {
		t.Fatal("startup model mismatch")
	}
	if err := write(a.Path, bytes.Replace(a.Raw, []byte("litellm-setup"), []byte("other-command"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = l.existingConnection(); err == nil {
		t.Fatal("accepted unrelated auth command")
	}
}

func TestExternalDefaultEdits(t *testing.T) {
	l := testLayout(t)
	applyProfile(t, l, example(), true)
	raw, _ := read(l.globalPath())
	raw = bytes.Replace(raw, []byte("https://example.org"), []byte("https://changed.example.org"), 1)
	if err := write(l.globalPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	var p plan
	if p.codexDefault(l, client{CurrentDefault: l.profile(), UnsetDefault: true}, config{}) == nil {
		t.Fatal("overwrote external provider edits")
	}
}
