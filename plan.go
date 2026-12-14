package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type change struct {
	Path          string
	Before, After []byte
	OldMode, Mode os.FileMode
}
type plan []change

var conflict = errors.New("파일이 변경되었거나 일반 파일이 아닙니다. 다시 확인하세요")

func (p *plan) add(path string, old, data []byte, mode os.FileMode) error {
	var previous os.FileMode
	info, e := os.Lstat(path)
	if e == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s · %w", path, conflict)
		}
		previous = info.Mode().Perm()
	} else if !os.IsNotExist(e) {
		return e
	}
	if (info == nil) != (old == nil) {
		return conflict
	}
	for _, x := range *p {
		if x.Path == path {
			if !bytes.Equal(x.After, data) {
				return errors.New("같은 파일에 서로 다른 설정이 선택됐습니다")
			}
			return nil
		}
	}
	if bytes.Equal(old, data) && (mode != 0700 || previous&0100 != 0) {
		return nil
	}
	*p = append(*p, change{path, old, data, previous, mode})
	return nil
}

func (p *plan) client(l layout, a client, c config, version int) error {
	if a.Err != nil {
		return a.Err
	}
	var out []byte
	var err error
	switch a.ID {
	case "codex", "desktop":
		old, e := read(l.Catalog)
		if e != nil {
			return e
		}
		data, e := catalog(old, c.Models, a.Vision, a.window())
		if e != nil {
			return e
		}
		if e = p.add(l.Catalog, old, data, 0600); e != nil {
			return e
		}
		out, err = codexFile(a.Raw, a.ID, c.Model, l.Exe, c.Store, c.Base, filepath.Base(l.Catalog))
		if err == nil && a.ID == "codex" && (a.MakeDefault || a.UnsetDefault) {
			if a.StartModel != "" {
				c.Model = a.StartModel
			}
			err = p.codexDefault(l, a, c)
		}
	case "claude":
		out, err = l.claudeSettings(a.Raw, c)
	case "claude-desktop":
		out = claudeDesktop(c, l.Exe)
	case "pi", "opencode":
		helper := shellQuote(l.Exe) + " key " + c.Store + " " + shellQuote(c.Base)
		out, err = providerFile(a, c, helper, version)
	default:
		out = pretty(c)
	}
	if err != nil {
		return fmt.Errorf("%s · %w", a.Label, err)
	}
	if err = p.add(a.Path, a.Raw, out, 0600); err != nil {
		return err
	}
	if a.ID == "claude" {
		return p.removeClaudeLauncher(l)
	}
	if a.ID == "openai" || a.ID == "opencode" {
		path, data := l.launcher(a.ID)
		old, e := read(path)
		if e != nil {
			return e
		}
		if old != nil && !bytes.Contains(old, []byte(l.Exe)) && !bytes.Contains(old, []byte(filepath.Join(l.Root, "runtime.py"))) {
			return fmt.Errorf("기존 실행 파일과 충돌합니다 · %s", path)
		}
		if e = p.add(path, old, data, 0700); e != nil {
			return e
		}
		if a.ID == "opencode" {
			state := filepath.Join(l.Root, "opencode.json")
			before, e := read(state)
			if e != nil {
				return e
			}
			return p.add(state, before, pretty(c), 0600)
		}
	}
	return nil
}

func (p *plan) install(l layout) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	old, e := read(l.Exe)
	if e != nil {
		return e
	}
	data, e := os.ReadFile(exe)
	if e != nil {
		return e
	}
	return p.add(l.Exe, old, data, 0700)
}

func write(path string, data []byte, mode os.FileMode) error {
	if data == nil {
		return os.Remove(path)
	}
	dir := filepath.Dir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".setup-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(data); e == nil {
		e = f.Chmod(mode)
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

type record struct {
	Path              string
	Mode              os.FileMode
	Original, Applied string
}

func digest(data []byte) string {
	if data == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (p plan) apply(l layout, save func() error) (string, error) {
	dir := filepath.Join(l.Root, "backups", time.Now().Format("20060102-150405.000000000"))
	var records []record
	for i, x := range p {
		records = append(records, record{x.Path, x.OldMode, digest(x.Before), digest(x.After)})
		if x.Before != nil {
			if e := write(filepath.Join(dir, fmt.Sprint(i)), x.Before, 0600); e != nil {
				return "", e
			}
		}
	}
	if len(p) > 0 {
		if e := write(filepath.Join(dir, "manifest.json"), pretty(records), 0600); e != nil {
			return "", e
		}
	} else {
		dir = ""
	}
	var err error
	done := 0
	for _, x := range p {
		now, e := read(x.Path)
		if e != nil || digest(now) != digest(x.Before) {
			err = conflict
			break
		}
		if err = write(x.Path, x.After, x.Mode); err != nil {
			break
		}
		done++
	}
	if err == nil && save != nil {
		err = save()
	}
	if err != nil {
		for i := done - 1; i >= 0; i-- {
			x := p[i]
			if e := write(x.Path, x.Before, x.OldMode); e != nil {
				err = errors.Join(err, fmt.Errorf("복구 실패 · %s", x.Path))
			}
		}
	}
	return dir, err
}

func (l layout) restorePlan(name string) (plan, error) {
	if name == "" || name == "." || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return nil, invalid
	}
	dir := filepath.Join(l.Root, "backups", name)
	raw, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if e != nil {
		return nil, e
	}
	var list []record
	if json.Unmarshal(raw, &list) != nil {
		return nil, invalid
	}
	var p plan
	for i, r := range list {
		if !filepath.IsAbs(r.Path) {
			return nil, invalid
		}
		current, e := read(r.Path)
		if e != nil || digest(current) != r.Applied {
			return nil, fmt.Errorf("%s · %w", r.Path, conflict)
		}
		var before []byte
		if r.Original != "" {
			before, e = read(filepath.Join(dir, fmt.Sprint(i)))
			if e != nil || digest(before) != r.Original {
				return nil, invalid
			}
		}
		if e = p.add(r.Path, current, before, r.Mode); e != nil {
			return nil, e
		}
	}
	return p, nil
}

// Recognize only the unmodified launcher distributed before the Go CLI.
func legacyLauncher(data []byte) bool {
	return digest(data) == "7c06ab47a0d6c2a5d9df443eaba9f01e17816522a370d0f3f7d745b605ef8093"
}
