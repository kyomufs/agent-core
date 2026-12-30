package main

// Раскладка agent-core: конфиг (чистый, переносимый, можно держать в git)
// отдельно от данных, состояния и кэша. Старый единый корень (--root или
// AGENT_HOME) поддерживается как legacy-режим.

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

const configDirName = "agent-core"

type layout struct {
	Config string
	Data   string
	State  string
	Cache  string
	Legacy bool
}

var gLayout layout

// findRoot выбирает корень конфига: --root/AGENT_HOME (старый единый
// каталог) или XDG-раскладка по умолчанию.
func findRoot() (string, error) {
	if gFlags.root != "" || os.Getenv("AGENT_HOME") != "" {
		v := gFlags.root
		if v == "" {
			v = os.Getenv("AGENT_HOME")
		}
		abs, err := filepath.Abs(v)
		if err != nil {
			return "", err
		}
		gLayout = layout{Config: abs, Data: abs, State: abs, Cache: abs, Legacy: true}
		return abs, nil
	}
	l, err := defaultLayout()
	if err != nil {
		return "", err
	}
	gLayout = l
	return l.Config, nil
}

func layoutFor(root string) layout {
	if gLayout.Config != "" && !gLayout.Legacy && gLayout.Config == root {
		return gLayout
	}
	return layout{Config: root, Data: root, State: root, Cache: root, Legacy: true}
}

func absPath(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	return filepath.Abs(p)
}

func xdgDir(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		if abs, err := filepath.Abs(v); err == nil {
			return abs
		}
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join("/tmp", configDirName)
	}
	return filepath.Join(home, fallback)
}

func defaultLayout() (layout, error) {
	var l layout
	var err error
	if l.Config, err = absPath(os.Getenv("AGENT_CONFIG")); err != nil {
		return l, err
	}
	if l.Config == "" {
		l.Config = filepath.Join(xdgDir("XDG_CONFIG_HOME", ".config"), configDirName)
	}
	if l.Data, err = absPath(os.Getenv("AGENT_DATA")); err != nil {
		return l, err
	}
	if l.Data == "" {
		l.Data = filepath.Join(xdgDir("XDG_DATA_HOME", filepath.Join(".local", "share")), configDirName)
	}
	if l.State, err = absPath(os.Getenv("AGENT_STATE")); err != nil {
		return l, err
	}
	if l.State == "" {
		l.State = filepath.Join(xdgDir("XDG_STATE_HOME", filepath.Join(".local", "state")), configDirName)
	}
	if l.Cache, err = absPath(os.Getenv("AGENT_CACHE")); err != nil {
		return l, err
	}
	if l.Cache == "" {
		l.Cache = filepath.Join(xdgDir("XDG_CACHE_HOME", ".cache"), configDirName)
	}
	return l, nil
}

func (l layout) cfgPath(parts ...string) string {
	return filepath.Join(append([]string{l.Config}, parts...)...)
}

func (l layout) dataPath(parts ...string) string {
	if l.Legacy {
		return filepath.Join(append([]string{l.Config}, parts...)...)
	}
	return filepath.Join(append([]string{l.Data}, parts...)...)
}

func (l layout) statePath(parts ...string) string {
	if l.Legacy {
		return filepath.Join(append([]string{l.Config, "state"}, parts...)...)
	}
	return filepath.Join(append([]string{l.State}, parts...)...)
}

func (l layout) cachePath(parts ...string) string {
	if l.Legacy {
		return filepath.Join(append([]string{l.Config, "cache"}, parts...)...)
	}
	return filepath.Join(append([]string{l.Cache}, parts...)...)
}

func (l layout) home() string {
	if l.Legacy {
		return filepath.Join(l.Config, "agents", "dsh", "home")
	}
	return filepath.Join(l.Data, "dsh-home")
}

func (l layout) profile() string {
	return filepath.Join(l.home(), "profiles", "web")
}

// skillsDir и agentsFile — личные файлы DSH. В XDG-режиме они живут в
// конфиге и переносятся вместе с ним; в дом DSH попадают симлинками.
func (l layout) skillsDir() string {
	if l.Legacy {
		return filepath.Join(l.home(), "skills")
	}
	return l.cfgPath("skills")
}

func (l layout) agentsFile() string {
	if l.Legacy {
		return filepath.Join(l.home(), "AGENTS.md")
	}
	return l.cfgPath("AGENTS.md")
}

func (l layout) liveSkills() string {
	return filepath.Join(l.home(), "skills")
}

func (l layout) liveAgents() string {
	return filepath.Join(l.home(), "AGENTS.md")
}

func (l layout) manifest() string {
	return filepath.Join(l.Config, "manifest", "tools.yaml")
}

func (l layout) lock() string {
	return filepath.Join(l.Config, lockName)
}

func (l layout) templateManifest() string {
	return filepath.Join(l.Config, "agents", "dsh", "package.json")
}

func (l layout) templatePatch() string {
	return filepath.Join(l.Config, "agents", "dsh", "cordis.patch.yml.tmpl")
}

func (l layout) envFile() string {
	return filepath.Join(l.Config, "agents", "dsh", "env")
}

func (l layout) liveManifest() string {
	return filepath.Join(l.profile(), "package.json")
}

func (l layout) livePatch() string {
	return filepath.Join(l.profile(), "cordis.patch.yml")
}

func (l layout) patchSnapshot() string {
	return filepath.Join(l.profile(), ".agent-core-render.yml")
}

// resolve переводит относительный путь старой раскладки (так хранятся
// поколения и lock) в физический путь текущей.
func (l layout) resolve(rel string) string {
	rel = filepath.ToSlash(filepath.Clean(rel))
	switch {
	case rel == "agents/dsh/home" || strings.HasPrefix(rel, "agents/dsh/home/"):
		rest := strings.TrimPrefix(rel, "agents/dsh/home")
		rest = strings.TrimPrefix(rest, "/")
		return filepath.Join(l.home(), rest)
	case rel == "manifest" || strings.HasPrefix(rel, "manifest/"):
		return l.cfgPath(rel)
	case strings.HasPrefix(rel, "agents/dsh/"):
		return l.cfgPath(rel)
	case rel == lockName:
		return l.lock()
	case rel == "tools" || strings.HasPrefix(rel, "tools/") ||
		rel == "runtime" || strings.HasPrefix(rel, "runtime/") ||
		rel == "bin" || strings.HasPrefix(rel, "bin/"):
		return l.dataPath(rel)
	case rel == "state" || strings.HasPrefix(rel, "state/"):
		rest := strings.TrimPrefix(rel, "state")
		rest = strings.TrimPrefix(rest, "/")
		return l.statePath(rest)
	case rel == "cache" || strings.HasPrefix(rel, "cache/"):
		rest := strings.TrimPrefix(rel, "cache")
		rest = strings.TrimPrefix(rest, "/")
		return l.cachePath(rest)
	default:
		return l.cfgPath(rel)
	}
}

func currentUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "user"
}

// pathList — каталоги поиска исполняемых файлов в порядке приоритета:
// собственный bin агента, затем nix-окружения, затем пользовательский и
// системный PATH.
func pathList(root string) []string {
	l := layoutFor(root)
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if seen[d] {
			return
		}
		seen[d] = true
		dirs = append(dirs, d)
	}
	add(l.dataPath("bin"))
	home, _ := os.UserHomeDir()
	if home != "" {
		add(filepath.Join("/etc/profiles/per-user", currentUser(), "bin"))
		add(filepath.Join(home, ".nix-profile", "bin"))
		add(filepath.Join(home, ".local", "bin"))
	}
	add("/run/current-system/sw/bin")
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		add(d)
	}
	return dirs
}

func pathWithTools(root string) string {
	return strings.Join(pathList(root), string(os.PathListSeparator))
}

// servicePath — PATH для systemd-юнита: только постоянные каталоги, без
// унаследованного PATH оболочки/девшела (там бывают старый ~/.agent/bin и
// временные /nix/store/...-wrapper каталоги).
func servicePath(root string) string {
	l := layoutFor(root)
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if seen[d] {
			return
		}
		seen[d] = true
		dirs = append(dirs, d)
	}
	add(l.dataPath("bin"))
	home, _ := os.UserHomeDir()
	if home != "" {
		add(filepath.Join("/etc/profiles/per-user", currentUser(), "bin"))
		add(filepath.Join(home, ".nix-profile", "bin"))
		add(filepath.Join(home, ".local", "bin"))
	}
	add("/run/current-system/sw/bin")
	add("/run/wrappers/bin")
	add("/usr/local/bin")
	add("/usr/bin")
	add("/bin")
	return strings.Join(dirs, string(os.PathListSeparator))
}

// resolveCommonPath возвращает физический путь файла (с раскрытием
// симлинков), если он есть в одном из каталогов поиска.
func resolvePathIn(dirs []string, name string) (string, bool) {
	if strings.ContainsRune(name, filepath.Separator) {
		if st, err := os.Stat(name); err == nil && !st.IsDir() {
			return name, true
		}
		return "", false
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if st.Mode()&0o111 == 0 {
			continue
		}
		return p, true
	}
	return "", false
}

func findInPath(root, name string) (string, bool) {
	return resolvePathIn(pathList(root), name)
}

func mustAbs(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func ensureDir(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("каталог %s: %w", path, err)
	}
	return nil
}
