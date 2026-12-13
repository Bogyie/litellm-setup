package main

import (
	"bytes"
	"errors"
	"github.com/zalando/go-keyring"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLookup(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer example" {
			t.Error("bad auth")
		}
		if r.URL.Path != "/v1/models" {
			http.Redirect(w, r, server.URL, 302)
			return
		}
		w.Write([]byte(`{"data":[{"id":"auto"},{"id":"auto-image"},{"id":"auto-edit-uncensored-fallback"},{"id":"uncensored-chat"},{"id":"auto"},{"id":"embed","mode":"embedding"},{"id":"foo;echo bad"}]}`))
	}))
	defer server.Close()
	ids, e := listModels(server.URL+"/v1/", "example")
	if e != nil || !slices.Equal(ids, []string{"auto", "uncensored-chat"}) {
		t.Fatal(ids, e)
	}
	if _, e = listModels(server.URL+"/moved", "example"); e == nil {
		t.Fatal("followed redirect")
	}
	for _, v := range []string{"http://example.com", "https://foo:pw@example.com", "https://example.com?a=1", "file:///tmp/x"} {
		if _, e := baseURL(v); e == nil {
			t.Fatal(v)
		}
	}
}
func testLayout(t *testing.T) layout {
	t.Helper()
	for _, k := range []string{"CODEX_HOME", "PI_CODING_AGENT_DIR", "XDG_CONFIG_HOME"} {
		t.Setenv(k, "")
	}
	return locations(filepath.Join(t.TempDir(), "Setup Test"))
}
func example() config {
	return config{"https://example.org", "env", "auto", []string{"auto", "claude", "sol"}}
}
func TestInstallAgainAndRestore(t *testing.T) {
	l := testLayout(t)
	p := plan{}
	for _, a := range l.discover() {
		c := example()
		if a.ID == "claude-desktop" {
			c.Models = []string{"claude"}
		}
		if e := p.client(l, a, c, 2); e != nil {
			t.Fatal(a.ID, e)
		}
	}
	dir, e := p.apply(l, nil)
	if e != nil {
		t.Fatal(e)
	}
	second := plan{}
	for _, a := range l.discover() {
		if a.Err != nil || a.Old.Base != example().Base || len(a.Old.Models) == 0 {
			t.Fatal(a.ID, a.Err, a.Old)
		}
		c := example()
		if a.ID == "claude-desktop" {
			c.Models = []string{"claude"}
		}
		if e := second.client(l, a, c, 2); e != nil {
			t.Fatal(a.ID, e)
		}
	}
	for _, x := range second {
		t.Errorf("non-idempotent %s", x.Path)
	}
	restore, e := l.restorePlan(filepath.Base(dir))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = restore.apply(l, nil); e != nil || exists(l.Catalog) {
		t.Fatal(e)
	}
}
func TestExisting(t *testing.T) {
	src := []byte("# comment\nmodel = 'before'\n[agents]\nmax_threads=2\n[model_providers.bogyie]\nenv_key='LITELLM_KEY'\n")
	b, e := codexFile(src, "codex", "sol", "/tmp/test cli", "system", "https://example.org", "bogyie.models.json")
	if e != nil || !bytes.Contains(b, []byte("max_threads=2")) || bytes.Contains(b, []byte("env_key")) || !bytes.Contains(b, []byte("# comment")) {
		t.Fatal(e)
	}
	a := client{ID: "opencode", Raw: []byte("{// note\n\"provider\":{\"custom\":{}},}")}
	b, e = providerFile(a, example(), "", 1)
	if e != nil || !bytes.Contains(b, []byte("// note")) || !bytes.Contains(b, []byte("custom")) {
		t.Fatal(e, string(b))
	}
	if _, e = providerFile(a, example(), "", 2); e == nil {
		t.Fatal("mixing major versions")
	}
}
func TestRollback(t *testing.T) {
	l := testLayout(t)
	p := plan{}
	if e := write(l.Catalog, []byte("old"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := p.add(l.Catalog, []byte("old"), []byte("new"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := p.apply(l, func() error { return errors.New("locked") }); e == nil {
		t.Fatal("expected failure")
	}
	if v, _ := read(l.Catalog); string(v) != "old" {
		t.Fatal("rollback failed")
	}
	dir, e := p.apply(l, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(l.Catalog, []byte("edited"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = l.restorePlan(filepath.Base(dir)); e == nil {
		t.Fatal("overwrote newer changes")
	}
}
func TestKeys(t *testing.T) {
	keyring.MockInit()
	c := example()
	if e := saveKey(c.Base, "test-only"); e != nil {
		t.Fatal(e)
	}
	if _, e := credential("system", "https://another.example"); e == nil {
		t.Fatal("key reuse")
	}
	env, args, e := runtimeOptions("openai", c, "test-only", []string{"responses", "create"})
	if e != nil || env["OPENAI_BASE_URL"] != c.Base+"/v1" || !slices.Equal(args, []string{"responses", "create", "--model", "auto"}) {
		t.Fatal("OpenAI")
	}
	_, args, e = runtimeOptions("claude", c, "test-only", []string{"--effort", "auto"})
	if e != nil || strings.Contains(strings.Join(args, " "), "test-only") {
		t.Fatal("key in argv")
	}
}

func TestModelCategories(t *testing.T) {
	for name, want := range map[string]string{
		"auto-dev": auto, "auto-long-no-cn": noCN, "openai": brand, "sol": family,
		"api-auto": extra, "other-model": extra, "uncensored-chat": paid, "auto-uncensored-fallback": paid,
	} {
		if got := category(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
