package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Current Codex versions only load named overlays via --profile. Mirror just
// the connection and model settings into config.toml for unprofiled clients.
const defaultProvider = "litellm_setup_default"

type defaultState struct {
	Before, After object
	Block         string
}

func activeProfile(data object) string {
	if data["model_provider"] != defaultProvider {
		return ""
	}
	file := str(data["model_catalog_json"])
	name, ok := strings.CutSuffix(file, ".models.json")
	if !ok || validProfile(name) != nil {
		return ""
	}
	return name
}

func (l layout) globalPath() string {
	return filepath.Join(filepath.Dir(l.Catalog), "config.toml")
}

func (p *plan) codexDefault(l layout, a client, c config) error {
	path := l.globalPath()
	src, err := read(path)
	if err != nil {
		return err
	}
	data := object{}
	if toml.Unmarshal(src, &data) != nil {
		return invalid
	}
	statePath := filepath.Join(l.Root, "codex-default-"+digest([]byte(path))[:16]+".toml")
	saved, err := read(statePath)
	if err != nil {
		return err
	}
	var prev defaultState
	var next []byte
	out := src
	active := activeProfile(data)
	if active != a.CurrentDefault || (a.UnsetDefault && active != l.profile()) {
		return conflict
	}
	if active != "" {
		if toml.Unmarshal(saved, &prev) != nil || prev.Block == "" || !bytes.Contains(src, []byte(prev.Block)) {
			return errors.New("Codex 기본 연결이 외부에서 변경됐습니다. config.toml과 백업을 확인하세요")
		}
		// Keep unrelated changes, including project trust entries Codex adds later.
		out = bytes.Replace(src, []byte(prev.Block), nil, 1)
		stripped := object{}
		if toml.Unmarshal(out, &stripped) != nil || nested(stripped, "model_providers", defaultProvider) != nil {
			return invalid
		}
		var restore []update
		for _, u := range codexSettings("", "", "") {
			if v, ok := prev.After[u.key]; ok && reflect.DeepEqual(v, stripped[u.key]) {
				restore = append(restore, update{u.key, prev.Before[u.key]})
			}
		}
		out, err = patchTOML(out, stripped, []section{{"", stripped, restore}})
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(out)) == 0 {
			out = nil
		}
	}
	if a.MakeDefault {
		original := object{}
		if toml.Unmarshal(out, &original) != nil || nested(original, "model_providers", defaultProvider) != nil {
			return invalid
		}
		out, err = codexFile(out, "default", c.Model, l.Exe, c.Store, c.Base, filepath.Base(l.Catalog))
		if err != nil {
			return err
		}
		applied := object{}
		if toml.Unmarshal(out, &applied) != nil {
			return invalid
		}
		idx := bytes.LastIndex(out, []byte("\n[model_providers."+defaultProvider+"]\n"))
		if idx < 0 {
			return invalid
		}
		state := defaultState{Before: object{}, After: object{}, Block: string(out[idx:])}
		for _, u := range codexSettings("", "", "") {
			if !reflect.DeepEqual(original[u.key], applied[u.key]) {
				if v := original[u.key]; v != nil {
					state.Before[u.key] = v
				}
				state.After[u.key] = applied[u.key]
			}
		}
		next, err = toml.Marshal(state)
		if err != nil {
			return err
		}
	}
	if err = p.add(statePath, saved, next, 0600); err != nil {
		return err
	}
	return p.add(path, src, out, 0600)
}
