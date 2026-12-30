package main

// upgrade и uninstall — обслуживание установки.
//
// upgrade сверяет версии инструментов с тем, что лежит в апстримах, и по
// --apply переписывает манифест, досинхронизирует каталог и перерисовывает
// профиль DSH. uninstall снимает юнит и симлинк, не трогая tools/ и state/.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type upgradeRow struct {
	Name    string
	Current string
	Latest  string
	Kind    string
	Note    string
}

func cmdUpgrade(root string, args []string) error {
	apply := false
	only := ""
	timeout := 2 * time.Minute
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--apply":
			apply = true
		case "--only":
			if i+1 >= len(args) {
				return fmt.Errorf("--only требует имя инструмента")
			}
			i++
			only = args[i]
		case "--timeout":
			if i+1 >= len(args) {
				return fmt.Errorf("--timeout требует значение")
			}
			i++
			d, err := time.ParseDuration(args[i])
			if err != nil {
				return fmt.Errorf("--timeout: %w", err)
			}
			timeout = d
		default:
			return fmt.Errorf("неизвестный флаг %q", args[i])
		}
	}

	m, err := LoadManifest(root)
	if err != nil {
		return err
	}

	var rows []upgradeRow
	for _, t := range m.Tools {
		if only != "" && t.Name != only {
			continue
		}
		row := upgradeRow{Name: t.Name, Current: t.Version, Kind: t.Kind}
		if t.provider() != "agent" {
			row.Note = "ставится через " + t.provider()
			rows = append(rows, row)
			continue
		}
		switch t.Kind {
		case "npm":
			row.Latest, row.Note = npmLatest(root, t.Package, timeout)
		case "binary":
			row.Latest, row.Note = binaryLatest(t.URL, timeout)
		case "uv":
			row.Current, row.Latest, row.Note = uvLatest(root, t, timeout)
		case "link":
			row.Note = "ставится вручную"
		}
		if row.Latest == "" && row.Note == "" {
			row.Note = "версия не определена"
		}
		if row.Current == "" {
			row.Current = "—"
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })

	fmt.Printf("%-26s %-10s %-10s %s\n", "TOOL", "CURRENT", "LATEST", "STATUS")
	outdated := 0
	for _, r := range rows {
		var status string
		switch {
		case r.Latest == "":
			status = r.Note
		case r.Current == r.Latest:
			status = "ok"
		default:
			status = "обновить"
			outdated++
		}
		fmt.Printf("%-26s %-10s %-10s %s\n", r.Name, r.Current, r.Latest, status)
	}

	if outdated == 0 {
		fmt.Println("\nвсе инструменты на последних версиях")
		return nil
	}
	if !apply {
		fmt.Printf("\nобновить: agent-core upgrade --apply%s\n",
			map[bool]string{true: " --only " + only, false: ""}[only != ""])
		return nil
	}

	if err := bumpManifest(root, rows); err != nil {
		return err
	}
	if err := cmdSync(root, nil); err != nil {
		return fmt.Errorf("sync после обновления: %w", err)
	}
	if err := cmdRender(root, nil); err != nil {
		return fmt.Errorf("render после обновления: %w", err)
	}
	if err := cmdLock(root, nil); err != nil {
		return fmt.Errorf("lock после обновления: %w", err)
	}
	fmt.Println("\nманифест обновлён, инструменты досинхронизированы, lock обновлён")
	return nil
}

// npmLatest спрашивает у реестра последнюю версию пакета.
func npmLatest(root, pkg string, timeout time.Duration) (string, string) {
	if pkg == "" {
		return "", "нет package"
	}
	out, err := runOut(root, timeout, layoutFor(root).dataPath("runtime", "node", "bin", "npm"),
		"view", pkg, "version")
	if err != nil {
		return "", "npm view: " + shortErr(err)
	}
	return strings.TrimSpace(out), ""
}

// binaryLatest берёт последний тег GitHub-релиза из url вида
// https://github.com/<owner>/<repo>/releases/download/v{version}/…
func binaryLatest(url string, timeout time.Duration) (string, string) {
	parts := strings.Split(url, "/")
	idx := -1
	for i, p := range parts {
		if p == "releases" {
			idx = i
			break
		}
	}
	if idx < 3 {
		return "", "нет github-релиза"
	}
	repo := parts[idx-2] + "/" + parts[idx-1]
	cmd := exec.Command("gh", "api", "repos/"+repo+"/releases/latest", "--jq", ".tag_name")
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	if timeout > 0 {
		cmd.WaitDelay = timeout
	}
	out, err := cmd.Output()
	if err != nil {
		return "", "gh: " + shortErr(err)
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "v"), ""
}

// uvLatest возвращает установленную и последнюю версии пакета в venv
// инструмента: uv знает про устаревшие, а установленную версию берём
// из importlib.metadata.
func uvLatest(root string, t Tool, timeout time.Duration) (string, string, string) {
	py := layoutFor(root).dataPath("tools", t.Name, "venv", "bin", "python")
	if _, err := os.Stat(py); err != nil {
		return "", "", "не установлен"
	}
	base := strings.TrimSuffix(strings.SplitN(t.Package, "[", 2)[0], " ")

	cmd := exec.Command("uv", "pip", "list", "--outdated", "--format", "json", "--python", py)
	out, err := cmd.Output()
	if err != nil {
		return "", "", "uv: " + shortErr(err)
	}
	var pkgs []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Latest  string `json:"latest_version"`
	}
	if err := json.Unmarshal(out, &pkgs); err != nil {
		return "", "", "uv json: " + shortErr(err)
	}
	for _, p := range pkgs {
		if strings.EqualFold(p.Name, base) {
			return p.Version, p.Latest, ""
		}
	}

	ver, err := runOut(root, timeout, py, "-c",
		fmt.Sprintf("import importlib.metadata as m; print(m.version(%q))", base))
	if err != nil {
		return "", "", "версия не определена"
	}
	return strings.TrimSpace(ver), strings.TrimSpace(ver), ""
}

// bumpManifest переписывает строки version у обновляемых инструментов,
// сохраняя комментарии и порядок. Отсутствующую строку version добавляет
// после package.
func bumpManifest(root string, rows []upgradeRow) error {
	path := layoutFor(root).manifest()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	updates := map[string]string{}
	for _, r := range rows {
		if r.Latest != "" && r.Current != r.Latest {
			updates[r.Name] = r.Latest
		}
	}

	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	var out []string
	var block []string
	cur := ""
	flush := func() {
		if cur == "" {
			return
		}
		if v, ok := updates[cur]; ok {
			block = bumpToolBlock(block, v)
		}
		out = append(out, block...)
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- name:") {
			flush()
			cur = strings.TrimSpace(strings.TrimPrefix(trimmed, "- name:"))
			block = []string{line}
			continue
		}
		if cur == "" {
			out = append(out, line)
			continue
		}
		block = append(block, line)
	}
	flush()
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

// bumpToolBlock заменяет version у инструмента, не добавляя второй ключ.
// Старый версионный алгоритм вставлял version после package и затем заменял
// уже существующую строку version — при повторном upgrade YAML ломался.
func bumpToolBlock(block []string, version string) []string {
	seen := false
	var updated []string
	for _, line := range block {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "version:") {
			if seen {
				continue
			}
			seen = true
			updated = append(updated, "    version: \""+version+"\"")
			continue
		}
		updated = append(updated, line)
	}
	if seen {
		return updated
	}
	var with []string
	inserted := false
	for _, line := range updated {
		with = append(with, line)
		if !inserted && strings.HasPrefix(strings.TrimSpace(line), "package:") {
			with = append(with, "    version: \""+version+"\"")
			inserted = true
		}
	}
	if !inserted {
		with = append(with, "    version: \""+version+"\"")
	}
	return with
}

func cmdUninstall(root string, args []string) error {
	keepService, purge := false, false
	for _, a := range args {
		switch a {
		case "--keep-service":
			keepService = true
		case "--purge":
			purge = true
		default:
			return fmt.Errorf("неизвестный флаг %q", a)
		}
	}
	l := layoutFor(root)
	if purge && !gFlags.yes {
		return fmt.Errorf("--purge удалит tools/, runtime/, state/, cache/ и DSH home — повтори с --yes")
	}
	unit := filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user", "agent-core.service")
	// Чужой каталог не должен снимать ваш юнит: трогаем только тот, что
	// указывает на этот конфиг (legacy-юнит содержит старый root).
	if data, err := os.ReadFile(unit); err == nil {
		txt := string(data)
		if !strings.Contains(txt, root) && !strings.Contains(txt, l.Config) {
			keepService = true
		} else if !l.Legacy && !strings.Contains(txt, l.Data) {
			keepService = true
		}
	}
	linkTarget := filepath.Join(os.Getenv("HOME"), ".local", "bin", "agent-core")
	if fi, err := os.Lstat(linkTarget); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			linkTarget = ""
		} else if tgt, err := os.Readlink(linkTarget); err == nil && !strings.HasPrefix(tgt, root) && !strings.HasPrefix(tgt, l.Data) {
			fmt.Printf("симлинк %s ведёт в %s — не трогаю\n", linkTarget, tgt)
			linkTarget = ""
		}
	}
	if !keepService {
		for _, step := range [][]string{
			{"--user", "disable", "--now", "agent-core"},
			{"--user", "daemon-reload"},
		} {
			cmd := exec.Command("systemctl", step...)
			if out, err := cmd.CombinedOutput(); err != nil {
				fmt.Printf("systemctl %s: %v (%s)\n", strings.Join(step, " "), err, strings.TrimSpace(string(out)))
			}
		}
		if err := os.Remove(unit); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	link := linkTarget
	if link != "" {
		if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Printf("снято: юнит %s, симлинк %s\n", unit, link)
	if purge {
		for _, p := range []string{l.dataPath("tools"), l.dataPath("runtime"), l.State, l.Cache, l.home()} {
			if err := os.RemoveAll(p); err != nil {
				return fmt.Errorf("удаление %s: %w", p, err)
			}
			fmt.Printf("удалено: %s\n", p)
		}
		return nil
	}
	fmt.Printf("сохранено: конфиг %s, данные %s, состояние %s\n", l.Config, l.Data, l.State)
	return nil
}

// runOut запускает команду и возвращает stdout; stderr попадает в ошибку.
func runOut(root string, timeout time.Duration, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+pathWithTools(root))
	if timeout > 0 {
		cmd.WaitDelay = timeout
	}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}
