package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/pelletier/go-toml/v2"
)

func validProfile(name string) error {
	if len(name) == 0 || len(name) > 64 || name[0] == '-' || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
		return errors.New("영문, 숫자, _ 또는 -로 1~64자까지 입력하세요. 첫 글자에 -는 쓸 수 없습니다")
	}
	upper := strings.ToUpper(name)
	switch upper {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return errors.New("Windows에서 예약된 이름입니다")
	}
	return nil
}

func (l layout) profile() string {
	return strings.TrimSuffix(filepath.Base(l.Catalog), ".models.json")
}
func (l layout) named(name string) layout {
	l.Catalog = filepath.Join(filepath.Dir(l.Catalog), name+".models.json")
	return l
}
func (l layout) profilePath() string {
	return filepath.Join(filepath.Dir(l.Catalog), l.profile()+".config.toml")
}

func (l layout) managedProfiles() []string {
	files, _ := os.ReadDir(filepath.Dir(l.Catalog))
	var names []string
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".config.toml")
		if !ok || !f.Type().IsRegular() || validProfile(name) != nil {
			continue
		}
		sub := l.named(name)
		raw, err := read(sub.profilePath())
		var d object
		if err != nil || toml.Unmarshal(raw, &d) != nil || d["model_provider"] != provider("codex") || nested(d, "model_providers", provider("codex")) == nil {
			continue
		}
		file := str(d["model_catalog_json"])
		if file == filepath.Base(sub.Catalog) || file == sub.Catalog {
			names = append(names, name)
		}
	}
	return names
}

func (l layout) newProfile(name string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	sub := l.named(name)
	for _, path := range []string{sub.profilePath(), sub.Catalog} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return errors.New("같은 이름의 설정이나 모델 파일이 있습니다. 다른 이름을 입력하세요")
		}
	}
	return nil
}

func (l layout) currentDefault() string {
	raw, _ := read(l.globalPath())
	var data object
	if toml.Unmarshal(raw, &data) != nil {
		return ""
	}
	return activeProfile(data)
}

func (l layout) chooseProfile(current string) (string, error) {
	names := l.managedProfiles()
	name := ""
	if len(names) > 0 {
		opts := []huh.Option[string]{}
		initial := names[0]
		for _, n := range names {
			label := n
			if n == current {
				label += " · 현재 기본"
				initial = n
			}
			opts = append(opts, huh.NewOption(label, n))
		}
		opts = append(opts, huh.NewOption("+ 새 프로필 만들기", ""))
		selected, err := pick("Codex 프로필", opts, initial)
		if err != nil || selected != "" {
			return selected, err
		}
	}
	if l.newProfile("bogyie") == nil {
		name = "bogyie"
	}
	err := huh.NewInput().Title("새 Codex 프로필 이름").Description("영문, 숫자, - 또는 _  ·  예시 work, personal-2").Value(&name).Validate(l.newProfile).Run()
	return name, err
}

func (l layout) selectProfile(apps []client) (layout, []client, error) {
	hasCLI := slices.ContainsFunc(apps, func(a client) bool { return a.ID == "codex" })
	hasDesktop := slices.ContainsFunc(apps, func(a client) bool { return a.ID == "desktop" })
	if !hasCLI && !hasDesktop {
		return l, apps, nil
	}
	current := l.currentDefault()
	name, err := l.chooseProfile(current)
	if err != nil {
		return l, nil, err
	}
	l = l.named(name)
	a := l.codexClient()
	if a.Err != nil {
		return l, nil, a.Err
	}
	a.CurrentDefault = current
	a.Label = "Codex · " + name
	fmt.Println("예  ·  codex 실행 후 /model에서 LiteLLM 모델 선택")
	fmt.Println("      CLI, Desktop, IDE의 기본 연결과 모델 목록이 LiteLLM으로 바뀝니다.")
	if current == name {
		fmt.Println("아니요  ·  이전 기본 모델과 연결 복원")
	} else {
		fmt.Println("아니요  ·  codex --profile " + name + " 실행 시에만 사용")
		if current != "" {
			fmt.Println("현재 기본 프로필  " + current)
		}
	}
	a.MakeDefault, err = confirm("Codex 기본 프로필로 사용할까요?  ·  "+name, current == name)
	if err != nil {
		return l, nil, err
	}
	if !a.MakeDefault && !hasCLI && current != name {
		rest := slices.DeleteFunc(apps, func(a client) bool { return a.ID == "desktop" })
		if len(rest) == 0 {
			return l, nil, cancel
		}
		return l, rest, nil
	}
	a.UnsetDefault = current == name && !a.MakeDefault
	if !a.MakeDefault && hasDesktop && !a.UnsetDefault {
		fmt.Println("Codex Desktop에는 새 프로필을 적용하지 않습니다.")
	}
	rest := slices.DeleteFunc(apps, func(a client) bool { return a.ID == "codex" || a.ID == "desktop" })
	return l, append([]client{a}, rest...), nil
}

// Reuse only connections with the installed setup helper. Never copy arbitrary
// profile commands, literal credentials or other settings into the global file.
func (l layout) existingConnection() (config, error) {
	a := l.codexClient()
	c := a.Old
	var data object
	if a.Err != nil || c.Base == "" || len(c.Models) == 0 || toml.Unmarshal(a.Raw, &data) != nil {
		return config{}, invalid
	}
	p := nested(data, "model_providers", provider("codex"))
	auth := nested(p, "auth")
	args := rows(auth["args"])
	validHelper := exists(l.Exe) && auth["command"] == l.Exe && len(args) == 3 && args[0] == "key" && args[2] == c.Base && (c.Store == "env" || c.Store == "system")
	if !validHelper || data["model_provider"] != provider("codex") || p["base_url"] != c.Base+"/v1" || p["wire_api"] != "responses" {
		return config{}, errors.New("이전 인증 방식입니다. 대화형 설정에서 먼저 연결을 갱신하세요")
	}
	return c, nil
}

func (l layout) switchDefault() error {
	current := l.currentDefault()
	opts := []huh.Option[string]{}
	initial := ""
	for _, n := range l.managedProfiles() {
		label := n
		if n == current {
			label += " · 현재 기본"
		}
		opts = append(opts, huh.NewOption(label, n))
		if initial == "" || n == current {
			initial = n
		}
	}
	if current != "" {
		opts = append(opts, huh.NewOption("기본 사용 해제 · 이전 설정 복원", ""))
	}
	if len(opts) == 0 {
		return errors.New("먼저 대화형 설정에서 Codex 프로필을 만드세요")
	}
	name, err := pick("Codex 기본 프로필 · CLI, Desktop, IDE", opts, initial)
	if err != nil {
		return err
	}
	a := client{CurrentDefault: current, MakeDefault: name != "", UnsetDefault: name == ""}
	var c config
	if a.MakeDefault {
		l = l.named(name)
		c, err = l.existingConnection()
		if err != nil {
			return err
		}
		fmt.Println("기본 연결  " + c.Base + "  ·  프로필 없이 /model에서 선택")
		c.Model, err = l.startModel(c, current == name)
		if err != nil {
			return err
		}
		if category(c.Model) == paid {
			fmt.Println("선택한 기본 모델은 종량제 비용이 발생할 수 있습니다.")
		}
		fmt.Printf("기본 프로필 %s · 시작 모델 %s · 모델 %d개 유지\n", name, c.Model, len(c.Models))
	} else {
		l = l.named(current)
	}
	var p plan
	if err = p.codexDefault(l, a, c); err != nil {
		return err
	}
	return finish(l, p, false, nil)
}

func (l layout) startModel(c config, active bool) (string, error) {
	model := c.Model
	if active {
		raw, _ := read(l.globalPath())
		var global object
		if toml.Unmarshal(raw, &global) == nil {
			model = str(global["model"])
		}
	}
	if !slices.Contains(c.Models, model) || category(model) == paid && !active {
		model = c.Models[0]
		if slices.Contains(c.Models, "auto") {
			model = "auto"
		}
	}
	return pick("프로필 없이 실행할 때 시작 모델", huh.NewOptions(c.Models...), model)
}
