package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"golang.org/x/term"
)

var version = "dev"
var cancel = errors.New("취소했습니다")

const help = `litellm-setup              대화형 설정
litellm-setup --claude-default  저장한 모델을 claude 기본 실행에 적용
litellm-setup --codex-default  기존 Codex 프로필을 기본으로 적용하거나 해제
litellm-setup --status     로컬 앱 및 설정 확인
litellm-setup --check      주소와 키 확인 후 허용 모델 조회
litellm-setup --dry-run    설정 변경 미리보기
litellm-setup --restore    백업 선택 및 복원
litellm-setup --version    버전 확인`

func confirm(title string, initial bool) (bool, error) {
	v := initial
	err := huh.NewConfirm().Title(title).Affirmative("예").Negative("아니요").Value(&v).Run()
	return v, err
}
func pick(title string, opts []huh.Option[string], v string) (string, error) {
	e := huh.NewSelect[string]().Title(title).Options(opts...).Height(min(len(opts)+2, 12)).Value(&v).Run()
	return v, e
}
func multi(title string, labels, values, defaults []string) ([]string, error) {
	opts := []huh.Option[string]{}
	for i, v := range values {
		opts = append(opts, huh.NewOption(labels[i], v).Selected(slices.Contains(defaults, v)))
	}
	var result []string
	err := huh.NewMultiSelect[string]().Title(title).Description("↑↓ 이동   Space 선택   Enter 확인   Ctrl+C 취소").
		Options(opts...).Height(min(len(opts)+3, 14)).Value(&result).Run()
	return result, err
}
func selectApps(apps []client) ([]client, error) {
	var labels, ids, defaults []string
	for _, a := range apps {
		label := a.Label + " · " + a.summary()
		if a.ID == "codex" && len(a.Old.Models) > 0 {
			label = "Codex CLI · 프로필 선택 또는 추가"
		}
		if a.ID == "claude" {
			label += " · 기본 연결 변경"
		}
		labels = append(labels, label)
		ids = append(ids, a.ID)
		if a.Err == nil && a.ID != "claude" && !strings.Contains(a.ID, "desktop") && (a.Installed || len(a.Old.Models) > 0) {
			defaults = append(defaults, a.ID)
		}
	}
	selection, e := multi("1   설정할 앱", labels, ids, defaults)
	if e != nil {
		return nil, e
	}
	var out []client
	for _, a := range apps {
		if !slices.Contains(selection, a.ID) {
			continue
		}
		if a.ID == "claude" {
			ok, err := confirm("claude 기본 연결과 /model을 LiteLLM으로 바꾸고 이전 실행 파일을 제거할까요?", false)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if a.Err != nil && a.ID != "codex" && a.ID != "desktop" {
			return nil, a.Err
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, cancel
	}
	return out, nil
}

type connection struct {
	Vision          map[string]bool
	Base, Mode, Key string
	Save            bool
	IDs             []string
}

func connect(l layout) (connection, error) {
	var c connection
	data, err := read(filepath.Join(l.Root, "server.json"))
	if err != nil {
		return c, err
	}
	var last struct{ Base string }
	if len(data) > 0 && json.Unmarshal(data, &last) != nil {
		return c, invalid
	}
	c.Base, _ = baseURL(last.Base)
	err = huh.NewInput().Title("2   LiteLLM 서버 주소").Description("HTTPS 주소를 입력하세요. /v1은 생략할 수 있습니다.").Value(&c.Base).
		Validate(func(s string) error { _, e := baseURL(s); return e }).Run()
	if err != nil {
		return c, err
	}
	c.Base, err = baseURL(c.Base)
	if err != nil {
		return c, err
	}
	fmt.Println("연결 대상  " + c.Base)
	saved, _ := credential("system", c.Base)
	opts := []huh.Option[string]{}
	if saved != "" {
		opts = append(opts, huh.NewOption("이 주소에 저장한 키 사용", "system"))
	}
	if os.Getenv("LITELLM_KEY") != "" {
		opts = append(opts, huh.NewOption("LITELLM_KEY 환경변수 사용 · 별도 저장 안 함", "env"))
	}
	opts = append(opts, huh.NewOption("새 키 입력 · 적용 시 OS 암호 저장소에 저장", "new"))
	for {
		c.Mode, err = pick("인증  ·  "+c.Base, opts, opts[0].Value)
		if err != nil {
			return c, err
		}
		c.Save = c.Mode == "new"
		if c.Save {
			c.Mode = "system"
			c.Key = ""
			err = huh.NewInput().Title("LiteLLM 가상 키").EchoMode(huh.EchoModePassword).Value(&c.Key).Run()
			if err != nil {
				return c, err
			}
			c.Key = strings.TrimSpace(c.Key)
		} else if c.Mode == "env" {
			c.Key = os.Getenv("LITELLM_KEY")
		} else {
			c.Key = saved
		}
		c.IDs, c.Vision, err = listModels(c.Base, c.Key)
		if err == nil {
			fmt.Printf("연결 확인  ·  채팅 경로 %d개\n", len(c.IDs))
			return c, nil
		}
		again, e := confirm(err.Error()+" · 키를 다시 선택할까요?", true)
		if e != nil {
			return c, e
		}
		if !again {
			return c, cancel
		}
	}
}

func intersection(values, allowed []string) []string {
	var v []string
	for _, s := range values {
		if slices.Contains(allowed, s) {
			v = append(v, s)
		}
	}
	return v
}

func chooseModels(label string, ids, old []string) ([]string, error) {
	groups := map[string][]string{}
	for _, id := range ids {
		g := category(id)
		groups[g] = append(groups[g], id)
	}
	var labels, values, defaults []string
	for _, g := range categories {
		list := groups[g]
		if len(list) == 0 {
			continue
		}
		labels = append(labels, fmt.Sprintf("%s   %d", g, len(list)))
		values = append(values, g)
		if len(intersection(old, list)) > 0 || len(old) == 0 && g != paid && g != extra {
			defaults = append(defaults, g)
		}
	}
	selected, e := multi("3   "+label+" · 모델 그룹", labels, values, defaults)
	if e != nil {
		return nil, e
	}
	var models []string
	for _, g := range selected {
		list := groups[g]
		prev := intersection(old, list)
		if len(prev) == 0 && g != paid && g != extra {
			prev = list
		}
		m, e := multi(label+" · "+g, list, list, prev)
		if e != nil {
			return nil, e
		}
		models = append(models, m...)
	}
	if len(models) == 0 {
		return nil, errors.New("선택한 모델이 없습니다")
	}
	return models, nil
}
func defaultModel(a client, models []string) (string, error) {
	initial := models[0]
	preferred := []string{a.Old.Model, "auto", "auto-no-cn", "claude"}
	if a.ID == "claude" {
		preferred = []string{a.Old.Model, "claude", "sonnet", "auto"}
	}
	for _, m := range preferred {
		if slices.Contains(models, m) {
			initial = m
			break
		}
	}
	if len(models) == 1 || a.ID == "pi" || a.ID == "claude-desktop" {
		return initial, nil
	}
	return pick(a.Label+" · 기본 모델", huh.NewOptions(models...), initial)
}
func ocVersion(a client) (int, error) {
	d, _ := decode(a.Raw)
	def := "2"
	if d["provider"] != nil {
		def = "1"
	} else if d["providers"] == nil && a.Installed {
		if v, err := exec.Command("opencode", "--version").Output(); err == nil && strings.HasPrefix(strings.TrimPrefix(strings.TrimSpace(string(v)), "v"), "1.") {
			def = "1"
		}
	}
	v, e := pick("OpenCode 버전", huh.NewOptions("2", "1"), def)
	if v == "1" {
		return 1, e
	}
	return 2, e
}

func (l layout) configure(apps []client, c connection) (plan, []string, error) {
	var p plan
	var tips []string
	common := false
	var err error
	if len(apps) > 1 {
		common, err = confirm("선택한 앱에 같은 모델 목록을 적용할까요?", false)
		if err != nil {
			return nil, nil, err
		}
	}
	window := defaultContextWindow
	for _, a := range apps {
		if a.ID != "pi" && a.ID != "opencode" && a.ID != "codex" && a.ID != "desktop" {
			continue
		}
		err = huh.NewSelect[int]().Title("선택한 모델의 컨텍스트 창").
			Description("Pi, Codex, OpenCode에 등록할 입력·출력 합계입니다. 실제 요청에는 서버의 모델별 한도가 적용됩니다.").
			Options(huh.NewOption("1M · 1,000,000 토큰 (기본)", defaultContextWindow),
				huh.NewOption("512K · 512,000 토큰", 512000), huh.NewOption("256K · 256,000 토큰", 256000),
				huh.NewOption("128K · 128,000 토큰", 128000), huh.NewOption("64K · 64,000 토큰", 64000)).
			Value(&window).Run()
		if err != nil {
			return nil, nil, err
		}
		break
	}
	var shared []string
	if common {
		shared, err = chooseModels("공통", c.IDs, apps[0].Old.Models)
		if err != nil {
			return nil, nil, err
		}
	}
	for _, a := range apps {
		models := shared
		if a.ID == "claude-desktop" {
			valid := intersection(claudeModels, c.IDs)
			if common {
				valid = intersection(valid, shared)
			}
			if len(valid) == 0 {
				fmt.Println("Claude Desktop · 지원할 Claude 별칭이 없어 건너뜁니다")
				continue
			}
			defaults := intersection(a.Old.Models, valid)
			if len(defaults) == 0 {
				defaults = valid
			}
			models, err = multi("Claude Desktop · 가져올 별칭", valid, valid, defaults)
		} else if !common {
			old := intersection(a.Old.Models, c.IDs)
			if len(old) > 0 {
				keep, e := confirm(a.Label+" · 현재 허용되는 기존 모델을 유지할까요?", true)
				if e != nil {
					return nil, nil, e
				}
				if keep {
					models = old
				}
			}
			if len(models) == 0 {
				models, err = chooseModels(a.Label, c.IDs, a.Old.Models)
			}
		}
		if err != nil {
			return nil, nil, err
		}
		if len(models) == 0 {
			continue
		}
		m, e := defaultModel(a, models)
		if e != nil {
			return nil, nil, e
		}
		ver := 2
		if a.ID == "opencode" {
			ver, e = ocVersion(a)
			if e != nil {
				return nil, nil, e
			}
		}
		a.ContextWindow = window
		a.Vision = c.Vision
		profile := config{c.Base, c.Mode, m, models}
		if a.MakeDefault {
			a.StartModel = m
			if a.CurrentDefault == l.profile() || category(m) == paid {
				a.StartModel, e = l.startModel(profile, a.CurrentDefault == l.profile())
				if e != nil {
					return nil, nil, e
				}
			}
			fmt.Println("  codex · 기본 시작 모델 " + a.StartModel)
		}
		if e = p.client(l, a, profile, ver); e != nil {
			return nil, nil, e
		}
		fmt.Printf("  %s · %d개", a.Label, len(models))
		if a.ID != "claude-desktop" && a.ID != "pi" {
			fmt.Print(" · 기본 " + m)
		}
		fmt.Println()
		for _, s := range models {
			if category(s) == paid {
				fmt.Println("  주의 · Uncensored 경로는 종량제 비용이 발생할 수 있습니다")
				break
			}
		}
		switch a.ID {
		case "codex":
			tips = append(tips, "codex --no-daemon --profile "+l.profile())
			if a.MakeDefault {
				tips = append(tips, "기본 실행  codex  ·  Desktop과 IDE는 재시작하세요")
			}
			if a.UnsetDefault {
				tips = append(tips, "이전 Codex 기본 설정을 복원했습니다")
			}
		case "claude":
			tips = append(tips, "claude 실행 후 /model")
		case "claude-desktop":
			tips = append(tips, "Claude Desktop → Developer → Configure Third-Party Inference → Import configuration → "+a.Path)
		case "pi":
			tips = append(tips, "pi --model bogyie/"+m)
		default:
			path, _ := l.launcher(a.ID)
			tips = append(tips, path)
		}
	}
	if len(tips) == 0 {
		return nil, nil, cancel
	}
	path := filepath.Join(l.Root, "server.json")
	before, e := read(path)
	if e != nil {
		return nil, nil, e
	}
	if err = p.add(path, before, pretty(object{"base": c.Base}), 0600); err != nil {
		return nil, nil, err
	}
	if err = p.install(l); err != nil {
		return nil, nil, err
	}
	return p, tips, nil
}

func finish(l layout, p plan, dry bool, save func() error) error {
	if len(p) == 0 && save == nil {
		fmt.Println("변경 사항이 없습니다")
		return nil
	}
	fmt.Println("\n변경 예정")
	for _, x := range p {
		op := "수정"
		if x.Before == nil {
			op = "생성"
		} else if x.After == nil {
			op = "삭제"
		}
		fmt.Println("  " + op + "  " + x.Path)
	}
	if save != nil {
		fmt.Println("  이 서버의 공용 가상 키를 OS 암호 저장소에 저장합니다")
	}
	if dry {
		fmt.Println("미리보기 · 저장하지 않았습니다")
		return nil
	}
	ok, e := confirm("변경 사항을 적용할까요?", false)
	if e != nil {
		return e
	}
	if !ok {
		return cancel
	}
	dir, e := p.apply(l, save)
	if dir != "" {
		fmt.Println("백업  " + dir)
	}
	if e == nil {
		fmt.Println("완료")
	}
	return e
}

func start(args []string) error {
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	l := locations(home)
	if len(args) == 3 && args[0] == "key" {
		return emitKey(args[1], args[2])
	}
	if len(args) >= 2 && args[0] == "run" {
		return runClient(l, args[1], args[2:])
	}
	if len(args) > 1 {
		return errors.New(help)
	}
	action := ""
	if len(args) == 1 {
		action = args[0]
	}
	switch action {
	case "--version":
		fmt.Println(version)
		return nil
	case "--help", "-h":
		fmt.Println(help)
		return nil
	case "--status":
		show(l, l.discover())
		return nil
	case "--dry-run", "--restore", "--check", "--codex-default", "--claude-default", "":
	default:
		return errors.New(help)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("대화형 터미널에서 실행하세요")
	}
	fmt.Println("LiteLLM Setup  " + version)
	if action == "--claude-default" {
		return l.migrateClaude()
	}
	if action == "--codex-default" {
		return l.switchDefault()
	}
	if action == "--restore" {
		folder := filepath.Join(l.Root, "backups")
		dirs, _ := os.ReadDir(folder)
		var names []string
		for _, d := range dirs {
			if d.IsDir() && exists(filepath.Join(folder, d.Name(), "manifest.json")) {
				names = append(names, d.Name())
			}
		}
		if len(names) == 0 {
			return errors.New("Go 설정기 백업이 없습니다")
		}
		slices.Reverse(names)
		n, e := pick("파일 백업 복원 · 저장된 키는 유지됩니다", huh.NewOptions(names...), names[0])
		if e != nil {
			return e
		}
		p, e := l.restorePlan(n)
		if e != nil {
			return e
		}
		return finish(l, p, false, nil)
	}
	if action == "--check" {
		c, e := connect(l)
		if e != nil {
			return e
		}
		for _, s := range c.IDs {
			fmt.Println("  " + s)
		}
		return nil
	}
	apps := l.discover()
	if profiles := l.profileList(); len(profiles) > 0 {
		for _, a := range profiles {
			fmt.Println("  " + a.Label + " · " + a.summary())
		}
		for i, a := range apps {
			if a.ID == "codex" {
				apps[i] = profiles[0]
				apps[i].Label = "Codex CLI"
				break
			}
		}
	}
	selected, e := selectApps(apps)
	if e != nil {
		return e
	}
	l, selected, e = l.selectProfile(selected)
	if e != nil {
		return e
	}
	c, e := connect(l)
	if e != nil {
		return e
	}
	p, tips, e := l.configure(selected, c)
	if e != nil {
		return e
	}
	var save func() error
	if c.Save {
		save = func() error { return saveKey(c.Base, c.Key) }
	}
	if c.Mode == "env" {
		fmt.Println("앱 실행 환경에도 LITELLM_KEY가 필요합니다.")
	}
	if e = finish(l, p, action == "--dry-run", save); e != nil {
		return e
	}
	if action != "--dry-run" {
		for _, s := range tips {
			fmt.Println("  " + s)
		}
	}
	return nil
}
func main() {
	if err := start(os.Args[1:]); err != nil {
		if x, ok := err.(*exec.ExitError); ok {
			os.Exit(x.ExitCode())
		}
		if errors.Is(err, huh.ErrUserAborted) || errors.Is(err, cancel) {
			fmt.Println(cancel)
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
