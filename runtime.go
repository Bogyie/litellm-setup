package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/term"
)

func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func (l layout) launcher(id string) (string, []byte) {
	name := filepath.Join(l.Bin, id+"-bogyie")
	cmd := shellQuote(l.Exe) + " run " + id
	if runtime.GOOS == "windows" {
		return name + ".cmd", []byte("@echo off\r\n" + strings.ReplaceAll(cmd, "%", "%%") + " %*\r\n")
	}
	return name, []byte("#!/bin/sh\nexec " + cmd + " \"$@\"\n")
}

func runtimeOptions(app string, c config, key string, args []string) (map[string]string, []string, error) {
	env := map[string]string{}
	switch app {
	case "claude":
		env["ANTHROPIC_BASE_URL"] = c.Base
		env["ANTHROPIC_AUTH_TOKEN"] = key
		env["ANTHROPIC_MODEL"] = c.Model
		env["ANTHROPIC_CUSTOM_MODEL_OPTION"] = c.Model
		env["ANTHROPIC_CUSTOM_MODEL_OPTION_NAME"] = "Bogyie " + c.Model
		env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"] = "80000"
		env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "16384"
		env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = "100000"
		env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"] = "70"
		if len(args) >= 2 && args[0] == "--effort" && args[1] == "auto" {
			args = args[2:]
			env["ANTHROPIC_CUSTOM_HEADERS"] = "x-bogyie-effort: auto"
		}
		overrides := object{"claude-sonnet-4-6": c.Model}
		for _, family := range claudeModels[1:] {
			choice := c.Model
			if slices.Contains(c.Models, family) {
				choice = family
			}
			env["ANTHROPIC_DEFAULT_"+strings.ToUpper(family)+"_MODEL"] = choice
			overrides["claude-"+family+"-5-5"] = choice
		}
		settings, _ := json.Marshal(object{"modelOverrides": overrides})
		args = append([]string{"--settings", string(settings)}, args...)
	case "opencode":
		env["LITELLM_KEY"] = key
	case "openai":
		hasModel := false
		for _, arg := range args {
			flag, _, _ := strings.Cut(arg, "=")
			if flag == "--base-url" {
				return nil, nil, errors.New("서버 주소는 설정에서 변경하세요")
			}
			if flag == "--model" {
				hasModel = true
			}
		}
		if !hasModel && len(args) >= 2 && args[0] == "responses" && args[1] == "create" {
			args = append(args, "--model", c.Model)
		}
		env["OPENAI_API_KEY"] = key
		env["OPENAI_BASE_URL"] = c.Base + "/v1"
	default:
		return nil, nil, invalid
	}
	return env, args, nil
}

func runClient(l layout, id string, args []string) error {
	if !slices.Contains([]string{"claude", "openai", "opencode"}, id) {
		return invalid
	}
	raw, e := os.ReadFile(filepath.Join(l.Root, id+".json"))
	if e != nil {
		return e
	}
	var c config
	if json.Unmarshal(raw, &c) != nil || !validID(c.Model) {
		return invalid
	}
	if b, err := baseURL(c.Base); err != nil || b != c.Base {
		return invalid
	}
	if slices.Equal(args, []string{"--bogyie-models"}) {
		for _, m := range c.Models {
			if validID(m) {
				fmt.Println(m)
			}
		}
		return nil
	}
	key, e := credential(c.Store, c.Base)
	if e != nil {
		return e
	}
	extra, args, e := runtimeOptions(id, c, key, args)
	if e != nil {
		return e
	}
	cmd := exec.Command(id, args...)
	cmd.Stdout = os.Stdout
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	for _, pair := range os.Environ() {
		k, _, _ := strings.Cut(pair, "=")
		if id == "claude" && slices.Contains([]string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}, strings.ToUpper(k)) {
			continue
		}
		cmd.Env = append(cmd.Env, pair)
	}
	for k, v := range extra {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd.Run()
}

func emitKey(mode, base string) error {
	if term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("키를 터미널에 표시할 수 없습니다")
	}
	key, err := credential(mode, base)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, key)
	return err
}
