package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func (l layout) claudePath() string {
	return filepath.Join(envDir("CLAUDE_CONFIG_DIR", filepath.Join(l.Home, ".claude")), "settings.json")
}

func (l layout) claudeHelper(c config) string {
	return shellQuote(l.Exe) + " key " + c.Store + " " + shellQuote(c.Base)
}

func (l layout) claudeConfig(raw []byte) (config, error) {
	data, err := decode(raw)
	if err != nil {
		return config{}, err
	}
	base := str(nested(data, "env")["ANTHROPIC_BASE_URL"])
	for _, store := range []string{"system", "env"} {
		c := config{Base: base, Store: store, Model: str(data["model"])}
		if base == "" || data["apiKeyHelper"] != l.claudeHelper(c) {
			continue
		}
		for _, row := range rows(nested(data, "modelPicker")["options"]) {
			item, _ := row.(object)
			if id := str(item["model"]); validID(id) {
				c.Models = append(c.Models, id)
			}
		}
		return c, nil
	}
	// A previous release stored model choices alongside its launcher.
	legacy, err := read(filepath.Join(l.Root, "claude.json"))
	if err != nil {
		return config{}, err
	}
	var c config
	if len(legacy) > 0 {
		err = json.Unmarshal(legacy, &c)
	} else if old, _ := read(filepath.Join(l.Bin, "claude-bogyie")); legacyLauncher(old) {
		c = config{Model: "claude", Models: claudeModels, Store: "기존 실행 파일"}
	}
	return c, err
}

func (l layout) claudeSettings(raw []byte, c config) ([]byte, error) {
	base, err := baseURL(c.Base)
	if err != nil || base != c.Base || (c.Store != "env" && c.Store != "system") || !slices.Contains(c.Models, c.Model) {
		return nil, invalid
	}
	data, err := decode(raw)
	if err != nil {
		return nil, invalid
	}
	env := ensure(data, "env")
	if env == nil {
		return nil, invalid
	}
	if helper := str(data["apiKeyHelper"]); helper != "" && !strings.HasPrefix(helper, shellQuote(l.Exe)+" key ") {
		return nil, errors.New("다른 apiKeyHelper가 설정되어 있습니다. 기존 인증 설정을 확인하세요")
	}
	for _, key := range []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"} {
		if env[key] != nil {
			return nil, fmt.Errorf("기존 %s 인증 설정과 충돌합니다", key)
		}
	}
	options := []object{}
	for _, id := range c.Models {
		if !validID(id) {
			return nil, invalid
		}
		options = append(options, object{"model": id, "label": "LiteLLM · " + id, "description": category(id)})
	}
	data["model"] = c.Model
	data["modelPicker"] = object{"replaceBuiltInOptions": true, "options": options}
	data["apiKeyHelper"] = l.claudeHelper(c)
	env["ANTHROPIC_BASE_URL"] = c.Base
	delete(env, "ANTHROPIC_MODEL")
	env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"] = "80000"
	env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "16384"
	env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = "100000"
	env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"] = "70"
	overrides := ensure(data, "modelOverrides")
	if overrides == nil {
		return nil, invalid
	}
	overrides["claude-sonnet-4-6"] = c.Model
	for _, family := range claudeModels[1:] {
		choice := c.Model
		if slices.Contains(c.Models, family) {
			choice = family
		}
		env["ANTHROPIC_DEFAULT_"+strings.ToUpper(family)+"_MODEL"] = choice
		overrides["claude-"+family+"-5-5"] = choice
	}
	return pretty(data), nil
}

func (p *plan) removeClaudeLauncher(l layout) error {
	path, generated := l.launcher("claude")
	old, err := read(path)
	if err != nil {
		return err
	}
	if old == nil {
		return nil
	}
	if !bytes.Equal(old, generated) && !legacyLauncher(old) {
		return fmt.Errorf("직접 수정한 실행 파일은 삭제하지 않습니다 · %s", path)
	}
	return p.add(path, old, nil, 0700)
}

func (l layout) migrateClaude() error {
	a := client{ID: "claude", Label: "Claude Code", Path: l.claudePath()}
	l.load(&a)
	if a.Err != nil {
		return a.Err
	}
	if len(a.Old.Models) == 0 || a.Old.Base == "" {
		return errors.New("대화형 설정에서 Claude Code를 먼저 설정하세요")
	}
	var p plan
	if err := p.client(l, a, a.Old, 0); err != nil {
		return err
	}
	if err := p.install(l); err != nil {
		return err
	}
	fmt.Printf("claude · %s · 기본 %s · 모델 %d개\n", a.Old.Base, a.Old.Model, len(a.Old.Models))
	fmt.Println("Claude Code의 기본 연결을 LiteLLM으로 변경하고 이전 실행 파일을 제거합니다.")
	return finish(l, p, false, nil)
}
