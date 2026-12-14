package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"
)

func pretty(v any) []byte   { raw, _ := json.MarshalIndent(v, "", "  "); return append(raw, '\n') }
func quote(s string) string { b, _ := json.Marshal(s); return string(b) }
func ensure(m object, k string) object {
	if m[k] == nil {
		m[k] = object{}
	}
	return nested(m, k)
}

var invalid = errors.New("기존 설정을 안전하게 병합할 수 없습니다")

// Only change simple managed TOML keys. Verify the full parsed result so
// multiline strings, dotted keys or unusual headers cannot change other data.
func codexFile(src []byte, id, model, exe, mode, base, catalogName string) ([]byte, error) {
	if len(src) == 0 && id == "codex" {
		src = []byte("[agents]\nmax_threads = 3\n\n[apps._default]\nenabled = false\n")
	}
	expected := object{}
	if toml.Unmarshal(src, &expected) != nil {
		return nil, invalid
	}
	name := provider(id)
	parents := ensure(expected, "model_providers")
	if parents == nil {
		return nil, invalid
	}
	conn := ensure(parents, name)
	if conn == nil {
		return nil, invalid
	}
	auth := ensure(conn, "auth")
	if auth == nil {
		return nil, invalid
	}
	table := "model_providers." + name
	settings := codexSettings(model, name, catalogName)
	settings = slices.DeleteFunc(settings, func(u update) bool { return strings.HasPrefix(u.key, "model_auto_compact") && expected[u.key] != nil })
	return patchTOML(src, expected, []section{
		{"", expected, settings},
		{table, conn, []update{
			{"name", "Bogyie"}, {"base_url", base + "/v1"}, {"wire_api", "responses"},
			{"supports_websockets", false}, {"env_key", nil},
		}},
		{table + ".auth", auth, []update{{"command", exe}, {"args", []any{"key", mode, base}}}},
	})
}

type update struct {
	key   string
	value any
}
type section struct {
	name    string
	target  object
	updates []update
}

func codexSettings(model, name, catalogName string) []update {
	return []update{
		{"model", model}, {"model_provider", name}, {"model_catalog_json", catalogName},
		{"service_tier", "default"}, {"model_reasoning_effort", "auto"},
		{"model_auto_compact_token_limit", int64(70000)}, {"model_auto_compact_token_limit_scope", "total"},
	}
}

func patchTOML(src []byte, expected object, sections []section) ([]byte, error) {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n"), "\n")
	for _, section := range sections {
		start := 0
		if section.name != "" {
			h := "[" + section.name + "]"
			idx := slices.IndexFunc(lines, func(s string) bool { v, _, _ := strings.Cut(s, "#"); return strings.TrimSpace(v) == h })
			if idx < 0 {
				lines = append(lines, "", h)
				start = len(lines)
			} else {
				start = idx + 1
			}
		}
		end := start
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), "[") {
			end++
		}
		for _, change := range section.updates {
			k, v := change.key, change.value
			if reflect.DeepEqual(section.target[k], v) {
				continue
			}
			idx := start
			for idx < end {
				left, _, _ := strings.Cut(lines[idx], "=")
				if strings.TrimSpace(left) == k {
					break
				}
				idx++
			}
			if v == nil {
				delete(section.target, k)
				if idx < end {
					lines = slices.Delete(lines, idx, idx+1)
					end--
				}
				continue
			}
			section.target[k] = v
			data, _ := json.Marshal(v)
			line := k + " = " + string(data)
			if idx < end {
				lines[idx] = line
			} else {
				lines = slices.Insert(lines, end, line)
				end++
			}
		}
	}
	result := []byte(strings.Join(lines, "\n") + "\n")
	var check object
	if toml.Unmarshal(result, &check) != nil || !reflect.DeepEqual(check, expected) {
		return nil, invalid
	}
	return result, nil
}

func (a client) window() int {
	if a.ContextWindow > 0 {
		return a.ContextWindow
	}
	return defaultContextWindow
}

func entry(id string, priority int, vision map[string]bool, window int) object {
	levels := []object{}
	for _, v := range []string{"auto", "low", "medium", "high"} {
		levels = append(levels, object{"effort": v, "description": v})
	}
	modes := []string{"text"}
	if image, known := vision[id]; image || (!known && (category(id) == auto || category(id) == noCN)) {
		modes = append(modes, "image")
	}
	return object{"slug": id, "display_name": "Bogyie · " + id, "description": category(id), "priority": priority, "visibility": "list", "supported_in_api": true,
		"default_reasoning_level": "auto", "supported_reasoning_levels": levels, "shell_type": "unified_exec",
		"truncation_policy": object{"mode": "tokens", "limit": 10000}, "context_window": window, "max_context_window": window,
		"input_modalities": modes, "supports_search_tool": false, "experimental_supported_tools": []string{},
		"default_reasoning_summary": "none", "support_verbosity": false,
		"base_instructions": "You are Codex, a coding assistant. Follow project instructions, preserve unrelated edits, and verify changes before reporting results."}
}

func catalog(src []byte, ids []string, vision map[string]bool, window int) ([]byte, error) {
	data, e := decode(src)
	if e != nil {
		return nil, invalid
	}
	var models []any
	for i, id := range ids {
		models = append(models, entry(id, i+1, vision, window))
	}
	// Retain user-added models outside the managed display-name namespace.
	if data["models"] != nil && rows(data["models"]) == nil {
		return nil, invalid
	}
	for _, v := range rows(data["models"]) {
		m, ok := v.(object)
		if !ok {
			return nil, invalid
		}
		if !strings.HasPrefix(str(m["display_name"]), "Bogyie · ") && !slices.Contains(ids, str(m["slug"])) {
			models = append(models, v)
		}
	}
	data["models"] = models
	return pretty(data), nil
}

// Patch only our provider entry so comments elsewhere in JSONC survive.
func providerFile(a client, c config, helper string, version int) ([]byte, error) {
	src := bytes.TrimPrefix(a.Raw, []byte{239, 187, 191})
	if len(src) == 0 {
		src = []byte("{}")
	}
	// hujson.Format can rewrite whitespace in the parse buffer. Keep a.Raw
	// byte-identical to the on-disk file for backups and conflict checks.
	doc, e := hujson.Parse(bytes.Clone(src))
	if e != nil {
		return nil, invalid
	}
	data, e := decode(src)
	if e != nil {
		return nil, invalid
	}
	field := "providers"
	if a.ID == "opencode" && version == 1 {
		field = "provider"
	}
	if a.ID == "opencode" && (version == 1 && data["providers"] != nil || version == 2 && data["provider"] != nil) {
		return nil, errors.New("OpenCode 버전과 설정 형식이 다릅니다")
	}
	patch := func(path string, v any) error {
		return doc.Patch(pretty([]object{{"op": "add", "path": path, "value": v}}))
	}
	if data[field] == nil {
		if e = patch("/"+field, object{}); e != nil {
			return nil, invalid
		}
	}
	p := ensure(data, field)
	if p == nil {
		return nil, invalid
	}
	b := ensure(p, "bogyie")
	if b == nil {
		return nil, invalid
	}
	if a.ID == "pi" {
		b["api"] = "openai-completions"
		b["apiKey"] = "!" + helper
		b["baseUrl"] = c.Base + "/v1"
		old := map[string]object{}
		if b["models"] != nil && rows(b["models"]) == nil {
			return nil, invalid
		}
		for _, v := range rows(b["models"]) {
			m, ok := v.(object)
			if !ok {
				return nil, invalid
			}
			old[str(m["id"])] = m
		}
		models := []object{}
		for _, id := range c.Models {
			m := old[id]
			if m == nil {
				m = object{"id": id, "maxTokens": 16384}
			}
			m["contextWindow"] = a.window()
			if image, known := a.Vision[id]; known {
				m["input"] = []string{"text"}
				if image {
					m["input"] = []string{"text", "image"}
				}
			}
			models = append(models, m)
		}
		b["models"] = models
	} else {
		b["name"] = "Bogyie"
		fieldName := "settings"
		if version == 1 {
			fieldName = "options"
			b["npm"] = "@ai-sdk/openai-compatible"
		} else {
			b["env"] = []string{"LITELLM_KEY"}
			b["package"] = "@opencode/ai/providers/openai-compatible"
		}
		opts := ensure(b, fieldName)
		if opts == nil {
			return nil, invalid
		}
		opts["baseURL"] = c.Base + "/v1"
		if version == 1 {
			opts["apiKey"] = "{env:LITELLM_KEY}"
		} else {
			delete(opts, "apiKey")
		}
		items := object{}
		for _, m := range c.Models {
			model := nested(b, "models", m)
			if model == nil {
				if nested(b, "models")[m] != nil {
					return nil, invalid
				}
				model = object{"name": "Bogyie · " + m}
			}
			limit := ensure(model, "limit")
			if limit == nil {
				return nil, invalid
			}
			limit["context"] = a.window()
			if version == 1 && limit["output"] == nil {
				limit["output"] = 16384
			}
			items[m] = model
		}
		b["models"] = items
		if e = patch("/model", "bogyie/"+c.Model); e != nil {
			return nil, invalid
		}
	}
	if e = patch("/"+field+"/bogyie", b); e != nil {
		return nil, invalid
	}
	doc.Format()
	out := doc.Pack()
	if a.ID == "pi" && !json.Valid(out) {
		return nil, fmt.Errorf("Pi models.json · %w", invalid)
	}
	return out, nil
}

func claudeDesktop(c config, exe string) []byte {
	var items []object
	for _, m := range c.Models {
		v := object{"name": m}
		if m != "claude" {
			v["behavesAs"] = "claude-" + m + "-5-5"
		}
		items = append(items, v)
	}
	return pretty(object{"inferenceProvider": "gateway", "inferenceGatewayBaseUrl": c.Base, "inferenceGatewayAuthScheme": "bearer", "inferenceCredentialKind": "helper-script", "inferenceCredentialHelper": exe, "inferenceCredentialHelperArgs": []string{"key", c.Store, c.Base}, "inferenceModels": items})
}
