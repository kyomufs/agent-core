package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// toolInfo — результат поиска одного инструмента: что обещал манифест, чем
// он реально поставлен и где лежит.
type toolInfo struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Provider   string `json:"provider"`
	Manager    string `json:"manager"`
	Version    string `json:"version"`
	Path       string `json:"path"`
	Exists     bool   `json:"exists"`
	InManifest bool   `json:"in_manifest"`
	InTemplate bool   `json:"in_template"`
	MCP        bool   `json:"mcp,omitempty"`
	Note       string `json:"note,omitempty"`
	Bin        string `json:"-"`
}

var (
	templateBinRe = regexp.MustCompile(`\{\{\s*bin\s+"([^"]+)"`)
	templateCmdRe = regexp.MustCompile(`(?m)^[ \t]*command:[ \t]*(\S+)[ \t]*$`)
)

// templateBins собирает команды из шаблона: {{bin "x"}} и обычные
// command: имя/путь (например LSP из nix-профиля). Значение — подсказка пути.
func templateBins(root string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(layoutFor(root).templatePatch())
	if err != nil {
		return out
	}
	for _, m := range templateBinRe.FindAllStringSubmatch(string(data), -1) {
		out[m[1]] = ""
	}
	for _, m := range templateCmdRe.FindAllStringSubmatch(string(data), -1) {
		v := strings.Trim(m[1], `"'`)
		if v == "" || strings.Contains(v, "{{") {
			continue
		}
		name := filepath.Base(v)
		if _, ok := out[name]; !ok || v != name {
			out[name] = v
		}
	}
	return out
}

func manifestByBin(m *Manifest, root string) map[string]Tool {
	out := map[string]Tool{}
	if m == nil {
		return out
	}
	for _, t := range m.Tools {
		out[t.targetBin(root)] = t
		if t.Bin != "" {
			out[t.Bin] = t
		}
		for _, b := range t.Bins {
			out[b] = t
		}
	}
	return out
}

func toolKey(t Tool, root string) string {
	return t.targetBin(root)
}

func managerForPath(root, path string) string {
	if path == "" {
		return ""
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		real = path
	}
	l := layoutFor(root)
	agentBin := real
	if p, err := filepath.Abs(path); err == nil {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			agentBin = r
		}
	}
	if strings.HasPrefix(agentBin, "/nix/store/") {
		if strings.HasPrefix(path, "/run/current-system/") {
			return "nix-system"
		}
		if strings.Contains(path, ".nix-profile/") || strings.Contains(path, "/etc/profiles/") {
			return "nix-profile"
		}
		return "nix"
	}
	toolsRoot := l.dataPath("tools") + string(filepath.Separator)
	if strings.HasPrefix(agentBin, toolsRoot) {
		if strings.Contains(agentBin, string(filepath.Separator)+"node_modules"+string(filepath.Separator)) {
			return "npm"
		}
		if strings.Contains(agentBin, string(filepath.Separator)+"venv"+string(filepath.Separator)) {
			return "uv"
		}
		return "agent"
	}
	binRoot := l.dataPath("bin")
	if strings.HasPrefix(path, binRoot+string(filepath.Separator)) || path == binRoot {
		return "agent"
	}
	if strings.HasPrefix(path, "/home/") && strings.Contains(path, "/.local/bin/") {
		return "user"
	}
	return "path"
}

func resolveTool(root string, m *Manifest, t Tool, tplBins map[string]string) toolInfo {
	info := toolInfo{
		Name:       t.Name,
		Kind:       t.Kind,
		Provider:   t.provider(),
		InManifest: true,
		InTemplate: hasKey(tplBins, t.targetBin(root)) || hasKey(tplBins, t.Name),
		MCP:        t.MCP,
		Version:    t.Version,
		Bin:        t.targetBin(root),
	}
	bin := t.targetBin(root)
	switch t.provider() {
	case "nix":
		info.Version = t.Version
		if p, ok := findInPath(root, bin); ok {
			info.Path = p
			info.Exists = true
			info.Manager = managerForPath(root, p)
		} else {
			info.Manager = "nix"
			info.Note = "не найден в PATH"
		}
	default:
		expected := toolPath(root, t)
		info.Path = expected
		if expected != "" {
			if _, err := os.Stat(expected); err == nil {
				info.Exists = true
			}
		}
		if !info.Exists {
			if p, ok := findInPath(root, bin); ok && p != expected {
				info.Path = p
				info.Exists = true
				info.Note = "найден вне собственного bin"
			}
		}
		if info.Exists {
			info.Manager = managerForPath(root, info.Path)
			if info.Manager == "" || info.Manager == "path" {
				switch t.Kind {
				case "npm":
					info.Manager = "npm"
				case "uv":
					info.Manager = "uv"
				case "link":
					info.Manager = "link"
				default:
					info.Manager = "agent"
				}
			}
		} else {
			info.Manager = "missing"
			info.Note = "не установлен"
		}
	}
	if t.provider() == "nix" {
		info.Version = t.Version
	}
	return info
}

func inspectTools(root string) ([]toolInfo, error) {
	m, err := LoadManifest(root)
	if err != nil {
		return nil, err
	}
	tplBins := templateBins(root)
	var out []toolInfo
	seen := map[string]bool{}
	for _, t := range m.Tools {
		info := resolveTool(root, m, t, tplBins)
		out = append(out, info)
		seen[t.Name] = true
		seen[t.targetBin(root)] = true
	}
	var extra []string
	for bin := range tplBins {
		if !seen[bin] {
			extra = append(extra, bin)
		}
	}
	sort.Strings(extra)
	for _, bin := range extra {
		hint := tplBins[bin]
		info := toolInfo{Name: bin, Kind: "command", InManifest: false, InTemplate: true, Manager: "missing", Note: "в шаблоне, но не в манифесте"}
		if hint != "" && filepath.IsAbs(hint) {
			info.Path = hint
			if st, err := os.Stat(hint); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
				info.Exists = true
				info.Manager = managerForPath(root, hint)
			}
		} else if p, ok := findInPath(root, bin); ok {
			info.Path = p
			info.Exists = true
			info.Manager = managerForPath(root, p)
		}
		out = append(out, info)
	}
	return out, nil
}

func hasKey(m map[string]string, k string) bool {
	_, ok := m[k]
	return ok
}

func managerLabel(manager string) string {
	switch manager {
	case "agent":
		return "agent (манифест)"
	case "npm":
		return "npm (манифест)"
	case "uv":
		return "uv (манифест)"
	case "link":
		return "link (манифест)"
	case "nix":
		return "nix"
	case "nix-system":
		return "nix system"
	case "nix-profile":
		return "nix profile"
	case "not-in-manifest":
		return "не в манифесте"
	case "missing":
		return "отсутствует"
	default:
		if manager == "" {
			return "?"
		}
		return manager
	}
}

func cmdTools(root string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("tools не принимает аргументов (глобальный: --json)")
	}
	tools, err := inspectTools(root)
	if err != nil {
		return err
	}
	if gFlags.json {
		return emitJSON(tools)
	}
	fmt.Printf("%-24s %-12s %-12s %-16s %s\n", "ИНСТРУМЕНТ", "ВИД", "ПРОВАЙДЕР", "ОТКУДА", "ПУТЬ")
	missing := 0
	for _, t := range tools {
		if !t.Exists {
			missing++
		}
		path := t.Path
		if !t.Exists && path != "" {
			path += " (нет)"
		}
		fmt.Printf("%-24s %-12s %-12s %-16s %s\n", t.Name, t.Kind, t.Provider, managerLabel(t.Manager), path)
	}
	if missing > 0 {
		return driftErr("не найдено инструментов: %d", missing)
	}
	return nil
}

func cmdInfo(root string) error {
	l := layoutFor(root)
	if gFlags.json {
		return emitJSON(map[string]string{
			"config": l.Config,
			"data":   l.Data,
			"state":  l.State,
			"cache":  l.Cache,
			"legacy": fmt.Sprintf("%v", l.Legacy),
		})
	}
	mode := "XDG"
	if l.Legacy {
		mode = "legacy (--root/AGENT_HOME)"
	}
	fmt.Printf("раскладка: %s\n", mode)
	fmt.Printf("конфиг:    %s\n", l.Config)
	fmt.Printf("данные:    %s\n", l.Data)
	fmt.Printf("состояние: %s\n", l.State)
	fmt.Printf("кэш:       %s\n", l.Cache)
	return nil
}

func findFirstLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line := strings.SplitN(string(data), "\n", 2)[0]
	return strings.TrimSpace(line)
}
