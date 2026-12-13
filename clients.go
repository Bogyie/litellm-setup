package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"
)

type object = map[string]any
type config struct {
	Base   string   `json:"base"`
	Store  string   `json:"store"`
	Model  string   `json:"model"`
	Models []string `json:"models"`
}
type client struct {
	ID, Label, Path            string
	Installed                  bool
	MakeDefault, UnsetDefault  bool
	CurrentDefault, StartModel string
	Old                        config
	Raw                        []byte
	Err                        error
}
type layout struct{ Home, Root, Catalog, Bin, Exe string }

func envDir(key, fallback string) string {
	if s := os.Getenv(key); filepath.IsAbs(s) {
		return s
	}
	return fallback
}
func locations(home string) layout {
	join := filepath.Join
	root := join(home, ".bogyie")
	bin := join(home, ".local", "bin")
	exe := "litellm-setup"
	if runtime.GOOS == "windows" {
		bin = join(root, "bin")
		exe += ".exe"
	}
	return layout{home, root, join(envDir("CODEX_HOME", join(home, ".codex")), "bogyie.models.json"), bin, join(root, exe)}
}
func exists(path string) bool { _, e := os.Stat(path); return e == nil }
func desktop(home, name string) bool {
	join := filepath.Join
	switch runtime.GOOS {
	case "darwin":
		return exists(join("/Applications", name+".app")) || exists(join(home, "Applications", name+".app"))
	case "windows":
		local := envDir("LOCALAPPDATA", join(home, "AppData", "Local"))
		for _, base := range []string{local, join(local, "Programs"), os.Getenv("ProgramFiles")} {
			if base != "" && exists(join(base, name, name+".exe")) {
				return true
			}
		}
		for _, pattern := range []string{"*." + name + "_*", name + "_*"} {
			if matches, _ := filepath.Glob(join(local, "Packages", pattern)); len(matches) > 0 {
				return true
			}
		}
	default:
		for _, folder := range []string{join(home, ".local/share/applications"), "/usr/share/applications", "/var/lib/flatpak/exports/share/applications"} {
			files, _ := os.ReadDir(folder)
			for _, f := range files {
				if strings.HasSuffix(f.Name(), ".desktop") && strings.Contains(strings.ToLower(f.Name()), strings.ToLower(name)) {
					return true
				}
			}
		}
	}
	return false
}

func (l layout) codexClient() client {
	a := client{ID: "codex", Label: "Codex CLI", Path: l.profilePath()}
	l.load(&a)
	return a
}

func (l layout) discover() []client {
	join := filepath.Join
	codex := filepath.Dir(l.Catalog)
	oc := join(envDir("XDG_CONFIG_HOME", join(l.Home, ".config")), "opencode", "opencode.json")
	if exists(oc + "c") {
		oc += "c"
	}
	items := []client{
		{ID: "codex", Label: "Codex CLI", Path: l.profilePath()},
		{ID: "desktop", Label: "Codex Desktop", Path: join(codex, "config.toml"), Installed: desktop(l.Home, "Codex")},
		{ID: "claude", Label: "Claude Code", Path: join(l.Root, "claude.json")},
		{ID: "claude-desktop", Label: "Claude Desktop", Path: join(l.Root, "claude-desktop.json"), Installed: desktop(l.Home, "Claude")},
		{ID: "pi", Label: "Pi", Path: join(envDir("PI_CODING_AGENT_DIR", join(l.Home, ".pi/agent")), "models.json")},
		{ID: "opencode", Label: "OpenCode", Path: oc},
		{ID: "openai", Label: "OpenAI CLI", Path: join(l.Root, "openai.json")},
	}
	for i := range items {
		l.load(&items[i])
	}
	return items
}

func (l layout) load(a *client) {
	if !strings.Contains(a.ID, "desktop") {
		_, err := exec.LookPath(a.ID)
		a.Installed = err == nil
	}
	a.Raw, a.Err = read(a.Path)
	if a.Err == nil {
		a.Old, a.Err = l.inspect(*a)
	}
	if a.Err != nil {
		a.Err = fmt.Errorf("%s 설정을 읽을 수 없습니다 · %s", a.Label, a.Path)
	}
}
func read(path string) ([]byte, error) {
	data, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	return data, e
}
func decode(data []byte) (object, error) {
	if len(data) == 0 {
		return object{}, nil
	}
	raw, e := hujson.Standardize(bytes.TrimPrefix(bytes.Clone(data), []byte{239, 187, 191}))
	if e != nil {
		return nil, e
	}
	var d object
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&d) != nil || d == nil {
		return nil, errors.New("잘못된 JSON 설정")
	}
	return d, nil
}
func nested(m object, keys ...string) object {
	for _, k := range keys {
		m, _ = m[k].(object)
	}
	return m
}
func str(v any) string { s, _ := v.(string); return s }
func rows(x any) []any { a, _ := x.([]any); return a }
func provider(app string) string {
	if app == "default" {
		return defaultProvider
	}
	if app == "desktop" {
		return "bogyie_desktop"
	}
	return "bogyie"
}
func (l layout) inspect(a client) (c config, err error) {
	if a.ID == "claude" && len(a.Raw) == 0 {
		data, _ := read(filepath.Join(l.Bin, "claude-bogyie"))
		if legacyLauncher(data) {
			c.Model = "claude"
			c.Models = claudeModels
			c.Store = "기존 실행 파일"
		}
	}
	var data object
	var list []any
	id := "id"
	switch a.ID {
	case "desktop", "codex":
		if err = toml.Unmarshal(a.Raw, &data); err != nil {
			return
		}
		name := provider(a.ID)
		if a.ID == "desktop" && data["model_provider"] == defaultProvider {
			name = defaultProvider
		}
		p := nested(data, "model_providers", name)
		if p == nil {
			return
		}
		c.Base = str(p["base_url"])
		c.Model = str(data["model"])
		c.Store = "인증 명령"
		if p["env_key"] != nil {
			c.Store = "env"
		}
		args := rows(nested(p, "auth")["args"])
		if len(args) == 3 && args[0] == "key" {
			c.Store = str(args[1])
		}
		path := str(data["model_catalog_json"])
		if path == "" {
			path = l.Catalog
		} else if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(a.Path), path)
		}
		raw, e := read(path)
		if e != nil {
			return c, e
		}
		data, err = decode(raw)
		list = rows(data["models"])
		id = "slug"
	case "pi", "opencode":
		data, err = decode(a.Raw)
		if err != nil {
			return
		}
		p := nested(data, "providers", "bogyie")
		if p == nil {
			p = nested(data, "provider", "bogyie")
		}
		if p == nil {
			return
		}
		if a.ID == "pi" {
			c.Base = str(p["baseUrl"])
			list = rows(p["models"])
			c.Store = "기존 설정"
			if strings.HasPrefix(str(p["apiKey"]), "!") {
				c.Store = "인증 명령"
			}
		} else {
			c.Base = str(nested(p, "settings")["baseURL"])
			if c.Base == "" {
				c.Base = str(nested(p, "options")["baseURL"])
			}
			c.Model = strings.TrimPrefix(str(data["model"]), "bogyie/")
			for k := range nested(p, "models") {
				if validID(k) {
					c.Models = append(c.Models, k)
				}
			}
			slices.Sort(c.Models)
			c.Store = "OpenCode"
		}
	case "claude-desktop":
		data, err = decode(a.Raw)
		c.Base = str(data["inferenceGatewayBaseUrl"])
		list = rows(data["inferenceModels"])
		id = "name"
		if len(a.Raw) > 0 {
			c.Store = "가져오기 파일"
		}
	default:
		if len(a.Raw) > 0 {
			err = json.Unmarshal(a.Raw, &c)
		}
	}
	for _, row := range list {
		m, _ := row.(object)
		if s := str(m[id]); validID(s) {
			c.Models = append(c.Models, s)
		}
	}
	if c.Base != "" {
		c.Base, _ = baseURL(c.Base)
	}
	return
}

func (a client) summary() string {
	state := "미감지"
	if a.Installed {
		state = "감지"
	}
	if a.Err != nil {
		return state + " · 설정 확인 필요"
	}
	if len(a.Old.Models) == 0 {
		if len(a.Raw) > 0 {
			return state + " · 기존 파일 있음"
		}
		return state + " · 미설정"
	}
	s := fmt.Sprintf("%s · 모델 %d개", state, len(a.Old.Models))
	if validID(a.Old.Model) {
		s += " · " + a.Old.Model
	}
	if slices.ContainsFunc(a.Old.Models, func(m string) bool { return category(m) == paid }) {
		s += " · Uncensored"
	}
	return s
}
func (l layout) profileList() []client {
	current := l.currentDefault()
	var profiles []client
	for _, name := range l.managedProfiles() {
		a := l.named(name).codexClient()
		a.Label += " · " + name
		if name == current {
			a.Label += " (기본 연결)"
		}
		profiles = append(profiles, a)
	}
	return profiles
}

func show(l layout, apps []client) {
	fmt.Println("Bogyie  /  로컬 클라이언트")
	if profiles := l.profileList(); len(profiles) > 0 {
		apps = append(profiles, slices.DeleteFunc(apps, func(a client) bool { return a.ID == "codex" })...)
	}
	for _, a := range apps {
		fmt.Printf("  %-17s %s\n", a.Label, a.summary())
		if len(a.Raw) > 0 || a.Err != nil {
			fmt.Println("    " + a.Path)
		}
		if a.Old.Base != "" {
			fmt.Println("    " + a.Old.Base)
		}
		for _, g := range categories {
			var ids []string
			for _, id := range a.Old.Models {
				if validID(id) && category(id) == g {
					ids = append(ids, id)
				}
			}
			if len(ids) > 0 {
				fmt.Printf("    %s  %s\n", g, strings.Join(ids, ", "))
			}
		}
	}
	if desktop(l.Home, "ChatGPT") {
		fmt.Println("  ChatGPT Desktop 감지 · 변경하지 않습니다")
	}
}
