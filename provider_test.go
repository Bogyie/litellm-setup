package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

// A formatter may reuse the input buffer to normalize indentation. The
// original bytes must stay unchanged for conflict detection and backups.
func TestIndentedProviderUpdate(t *testing.T) {
	for _, id := range []string{"pi", "opencode"} {
		t.Run(id, func(t *testing.T) {
			l := testLayout(t)
			initial := pretty(object{"providers": object{"bogyie": object{"name": "old"}, "another": object{"name": "keep"}}})
			path := filepath.Join(l.Home, id+".json")
			if err := write(path, initial, 0600); err != nil {
				t.Fatal(err)
			}
			raw, err := read(path)
			if err != nil {
				t.Fatal(err)
			}
			a := client{ID: id, Path: path, Raw: raw}
			var p plan
			if err = p.client(l, a, example(), 2); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(initial, raw) {
				t.Fatal("formatting mutated original input")
			}
			dir, err := p.apply(l, nil)
			if err != nil {
				t.Fatal(err)
			}
			updated, _ := read(path)
			d, err := decode(updated)
			if err != nil || nested(d, "providers", "another")["name"] != "keep" {
				t.Fatal("unrelated provider changed")
			}
			restored, err := l.restorePlan(filepath.Base(dir))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = restored.apply(l, nil); err != nil {
				t.Fatal(err)
			}
			after, _ := read(path)
			if !bytes.Equal(after, initial) {
				t.Fatal("backup changed")
			}
		})
	}
}

func TestProviderConcurrentEdit(t *testing.T) {
	l := testLayout(t)
	path := filepath.Join(l.Home, "models.json")
	raw := pretty(object{"providers": object{}})
	if err := write(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var p plan
	if err := p.client(l, client{ID: "pi", Path: path, Raw: raw}, example(), 2); err != nil {
		t.Fatal(err)
	}
	next := append(bytes.Clone(raw), '\n')
	if err := write(path, next, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.apply(l, nil); err != conflict {
		t.Fatal("missed external edit", err)
	}
	now, _ := read(path)
	if !bytes.Equal(now, next) {
		t.Fatal("external edit lost")
	}
}

func TestClientInputs(t *testing.T) {
	c := example()
	c.Models = []string{"auto", "sol", "gpt-oss"}
	a := client{ID: "pi", Vision: map[string]bool{"auto": false, "sol": true, "gpt-oss": false}}
	raw, err := providerFile(a, c, "test", 2)
	if err != nil {
		t.Fatal(err)
	}
	data, err := decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	models := rows(nested(nested(data, "providers"), "bogyie")["models"])
	if len(models) != 3 {
		t.Fatal(models)
	}
	for i, id := range c.Models {
		codex := entry(id, i+1, a.Vision)["input_modalities"]
		pi := models[i].(object)["input"]
		expected := []string{"text"}
		if id == "sol" {
			expected = append(expected, "image")
		}
		for _, v := range []any{codex, pi} {
			if !bytes.Equal(pretty(v), pretty(expected)) {
				t.Fatal(id, v)
			}
		}
	}
}
