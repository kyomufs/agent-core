package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// cmdStatus сверяет манифест с диском: что сходится, что разошлось, чего нет.
// Возвращает ошибку, если есть хоть одно расхождение, — так команду можно
// ставить в проверку после sync или в CI.
// statusOut — приёмник вывода status: check подменяет его на io.Discard
// и печатает свои блоки сам.
var statusOut io.Writer = os.Stdout

func cmdStatus(root string, args []string) (map[string]int, error) {
	for _, a := range args {
		switch a {
		case "--short":
			statusShort = true
		default:
			return nil, fmt.Errorf("неизвестный аргумент: %s", a)
		}
	}
	m, err := LoadManifest(root)
	if err != nil {
		return nil, err
	}

	counts := map[string]int{}
	section := func(title string) {
		if statusShort {
			return
		}
		fmt.Fprintf(statusOut, "\n%s\n", title)
	}
	header := func() {
		if statusShort {
			return
		}
		fmt.Fprintf(statusOut, "%-22s %-7s %-26s %-26s %s\n", "COMPONENT", "TYPE", "WANT", "HAVE", "STATE")
	}

	section("RUNTIMES")
	header()

	// node: версия в маркере runtime/node/.version.
	want := m.Runtimes.Node
	have := ""
	l := layoutFor(root)
	if b, err := os.ReadFile(l.dataPath("runtime", "node", ".version")); err == nil {
		have = strings.TrimSpace(string(b))
	}
	counts[row("node", "node", want, have)]++

	// python: uv ставит каталог cpython-<ver>*, отдельного маркера нет.
	pyWant := m.Runtimes.Python
	pyHave := ""
	if pyWant != "" {
		if p := findPython(l.dataPath("runtime", "python"), pyWant); p != "" {
			pyHave = pyWant
		}
	}
	counts[row("python", "python", pyWant, pyHave)]++

	section("TOOLS")
	header()
	for _, t := range m.Tools {
		counts[toolRow(root, t)]++
	}

	section("DSH PROFILE")
	header()
	counts[profileRow(root)]++
	counts[renderRow(root)]++

	section("DSH HOME")
	header()
	counts[homeRow(root)]++
	counts[skillsRow(root)]++
	counts[envRow(root)]++

	ok, drift, missing := counts["ok"], counts["DRIFT"], counts["MISSING"]
	fmt.Fprintf(statusOut, "\nсходится %d · расходится %d · отсутствует %d\n", ok, drift, missing)
	if drift+missing > 0 {
		return counts, driftErr("состояние не совпадает с манифестом — запусти agent-core sync")
	}
	return counts, nil
}

// row печатает строку и возвращает состояние для счётчика.
// statusShort печатает только расхождения и итог.
var statusShort bool

func row(name, kind, want, have string) string {
	state := "ok"
	switch {
	case have == "":
		state = "MISSING"
	case want != "" && want != have:
		state = "DRIFT"
	}
	if collectRow != nil {
		collectRow(name, kind, want, have, state)
	}
	if want == "" {
		want = "-"
	}
	if have == "" {
		have = "-"
	}
	if !statusShort || state != "ok" {
		fmt.Fprintf(statusOut, "%-22s %-7s %-26s %-26s %s\n", name, kind, trim(want), trim(have), state)
	}
	return state
}

// rowState — вариант row для случаев, когда состояние известно заранее
// (дополнительные версии каталога, расхождение рендера).
func rowState(name, kind, want, have, state string) string {
	if collectRow != nil {
		collectRow(name, kind, want, have, state)
	}
	if want == "" {
		want = "-"
	}
	if have == "" {
		have = "-"
	}
	if !statusShort || state != "ok" {
		fmt.Fprintf(statusOut, "%-22s %-7s %-26s %-26s %s\n", name, kind, trim(want), trim(have), state)
	}
	return state
}

func trim(s string) string {
	if len([]rune(s)) <= 26 {
		return s
	}
	return string([]rune(s)[:25]) + "…"
}

// toolRow сверяет один инструмент по маркеру установки (uv/npm), каталогу
// версии (binary) или цели симлинка (link).
func toolRow(root string, t Tool) string {
	l := layoutFor(root)
	if t.provider() == "nix" {
		bin := t.targetBin(root)
		have := ""
		if _, ok := findInPath(root, bin); ok {
			have = t.Version
			if have == "" {
				have = "installed"
			}
		}
		return row(t.Name, "nix", t.Version, have)
	}
	switch t.Kind {
	case "uv":
		want := t.Package
		if t.Version != "" {
			want += "==" + t.Version
		}
		have, _ := os.ReadFile(l.dataPath("tools", t.Name, ".installed"))
		return row(t.Name, "uv", want, strings.TrimSpace(string(have)))
	case "npm":
		want := t.Package
		if t.Version != "" {
			want += "@" + t.Version
		}
		have, _ := os.ReadFile(l.dataPath("tools", t.Name, ".installed"))
		return row(t.Name, "npm", strings.Join(append([]string{want}, t.Extra...), " "), strings.TrimSpace(string(have)))
	case "binary":
		have := versionsIn(l.dataPath("tools", t.Name))
		if have == "" {
			return row(t.Name, "binary", t.Version, "")
		}
		// Старые версии остаются в tools/<name>/<version>/ намеренно: откат
		// делается правкой манифеста, а не переустановкой. Поэтому лишние
		// каталоги — не расхождение, важно наличие нужной версии.
		for _, v := range strings.Split(have, ",") {
			if v == t.Version {
				return rowState(t.Name, "binary", t.Version, have, "ok")
			}
		}
		return row(t.Name, "binary", t.Version, have)
	case "release", "go":
		// Каталог версии — признак установки; bin-линк проверяется отдельно,
		// иначе status врал MISSING на рабочих инструментах.
		if _, err := os.Stat(l.dataPath("tools", t.Name, t.Version)); err != nil {
			return row(t.Name, t.Kind, t.Version, "")
		}
		bin := t.Bin
		if bin == "" {
			bin = t.Name
		}
		if _, err := os.Stat(l.dataPath("bin", bin)); err != nil {
			return rowState(t.Name, t.Kind, t.Version, "нет bin/"+bin, "drift")
		}
		return rowState(t.Name, t.Kind, t.Version, t.Version, "ok")

	case "link":
		want := t.From
		if want == "" {
			want = "bin/" + t.Bin
		}
		target, err := os.Readlink(l.dataPath("bin", filepath.Base(toolPath(root, t))))
		if err != nil {
			return row(t.Name, "link", want, "")
		}
		return row(t.Name, "link", want, target)
	}
	return rowState(t.Name, t.Kind, "-", "-", "MISSING")
}

// versionsIn перечисляет непустые версии каталога инструмента.
func versionsIn(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// profileRow смотрит на живой профиль: после первого запуска package.json
// ведёт плагин-менеджер DSH, а agents/dsh/package.json — только начальная
// установка. Поэтому расхождение с шаблоном — норма, а не DRIFT.
func profileRow(root string) string {
	profile := layoutFor(root).profile()
	if _, err := os.Stat(filepath.Join(profile, "package.json")); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return rowState("profile", "pnpm", "package.json", "-", "MISSING")
		}
		return rowState("profile", "pnpm", "package.json", "-", "MISSING")
	}
	if _, err := os.Stat(filepath.Join(profile, "node_modules")); err != nil {
		return rowState("profile", "pnpm", "package.json", "нет node_modules", "MISSING")
	}
	if _, err := os.Stat(filepath.Join(profile, "pnpm-lock.yaml")); err != nil {
		return rowState("profile", "pnpm", "package.json", "нет pnpm-lock.yaml", "DRIFT")
	}
	return rowState("profile", "pnpm", "живой package.json", "на месте", "ok")
}

// renderRow сверяет cordis.patch.yml с результатом рендера шаблона: так
// видно устаревший конфиг после смены путей или манифеста.
func renderRow(root string) string {
	dst := layoutFor(root).livePatch()
	want, err := renderBytes(root)
	if err != nil {
		return rowState("render", "tmpl", "cordis.patch.yml", "ошибка шаблона", "MISSING")
	}
	have, err := os.ReadFile(dst)
	if err != nil {
		return rowState("render", "tmpl", "cordis.patch.yml", "-", "MISSING")
	}
	if !bytes.Equal(want, have) {
		return rowState("render", "tmpl", "cordis.patch.yml", "устарел", "DRIFT")
	}
	return rowState("render", "tmpl", "cordis.patch.yml", "актуален", "ok")
}

// homeRow проверяет, что дом DSH существует и в нём есть инструкции.
func homeRow(root string) string {
	home := layoutFor(root).home()
	// Дом DSH считается развёрнутым, когда есть профиль: AGENTS.md — личный
	// файл пользователя (DSH создаёт его сам), его отсутствие не поломка.
	if _, err := os.Stat(filepath.Join(home, "profiles")); err != nil {
		return rowState("home", "dir", "profiles/", "-", "MISSING")
	}
	return rowState("home", "dir", "profiles/", "есть", "ok")
}

// skillsRow считает скиллы в конфиге (в legacy — в доме DSH).
func skillsRow(root string) string {
	dir := layoutFor(root).skillsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return rowState("skills", "dir", "skills/", "-", "MISSING")
	}
	// Скилл — каталог с SKILL.md на верхнем уровне (плоская раскладка) или
	// симлинк на группу (skills/<группа>/<скилл>). Группы без SKILL.md не считаем.
	n := 0
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
			n++
		}
	}
	return rowState("skills", "dir", "skills/", fmt.Sprintf("%d скиллов", n), "ok")
}

// envRow проверяет файл окружения DSH (ключ модели).
func envRow(root string) string {
	fp := layoutFor(root).envFile()
	st, err := os.Stat(fp)
	if err != nil {
		return rowState("env", "file", "agents/dsh/env", "-", "MISSING")
	}
	if st.Mode().Perm()&0o077 != 0 {
		return rowState("env", "file", "0600", fmt.Sprintf("%04o", st.Mode().Perm()), "DRIFT")
	}
	return rowState("env", "file", "0600", "0600", "ok")
}
