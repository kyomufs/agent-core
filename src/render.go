package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

// cmdRender собирает cordis.patch.yml профиля DSH из шаблона: абсолютные
// пути заменяются на {{bin "name"}} и {{venv "name"}} этого каталога.
var templateStateRe = regexp.MustCompile(`\{\{\s*state\s+"([^"]+)"\s*\}\}`)

func cmdRender(root string, args []string) error {
	for _, a := range args {
		switch a {
		case "--force":
			// совместимость: раньше флаг означал «перезаписать без вопросов»
		default:
			return fmt.Errorf("неизвестный аргумент: %s", a)
		}
	}
	buf, err := renderBytes(root)
	if err != nil {
		return err
	}
	dst := layoutFor(root).livePatch()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	old, err := os.ReadFile(dst)
	switch {
	case err == nil && bytes.Equal(old, buf):
		info("render: %s (без изменений)", dst)
		return nil
	case err == nil:
		if gFlags.dryRun {
			info("render: %s изменится (dry-run, диск не тронут)", dst)
			return driftErr("render: конфиг устарел — запусти agent-core render")
		}
		// Живой конфиг могли править руками или плагины: прежнюю версию
		// сохраняем рядом, чтобы откат не требовал реконструкции.
		bak, err := backupFile(dst)
		if err != nil {
			return err
		}
		info("render: прежний %s сохранён в %s", dst, bak)
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if gFlags.dryRun {
		info("render: создаст %s (dry-run)", dst)
		return nil
	}
	if err := ensureHomeConfigLinks(root); err != nil {
		return err
	}
	if err := ensureTemplateStateDirs(root); err != nil {
		return err
	}
	if err := writeAtomic(dst, buf, 0o644); err != nil {
		return err
	}
	info("render: %s", dst)
	return nil
}

// ensureTemplateStateDirs создаёт state-каталоги, на которые ссылается
// шаблон через {{state "..."}}: MCP-серверы требуют существующий cwd.
func ensureTemplateStateDirs(root string) error {
	raw, err := os.ReadFile(layoutFor(root).templatePatch())
	if err != nil {
		return err
	}
	l := layoutFor(root)
	for _, m := range templateStateRe.FindAllSubmatch(raw, -1) {
		if err := os.MkdirAll(l.statePath(string(m[1])), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// renderBytes возвращает результат рендера шаблона, не трогая диск: тот же
// код использует status, чтобы показать устаревший конфиг.
func renderBytes(root string) ([]byte, error) {
	tplPath := layoutFor(root).templatePatch()
	raw, err := os.ReadFile(tplPath)
	if err != nil {
		return nil, err
	}
	return renderText(root, string(raw))
}

// renderText рендерит произвольный текст шаблона: тот же код проверяет
// обратный импорт (шаблон, собранный из живого конфига, должен давать его же).
func renderText(root, text string) ([]byte, error) {
	tpl, err := template.New("patch").Option("missingkey=error").Funcs(template.FuncMap{
		"bin":   func(n string) string { return templateBin(root, n) },
		"venv":  func(n string) string { return layoutFor(root).dataPath("tools", n, "venv") },
		"state": func(n string) string { return layoutFor(root).statePath(n) },
		// workspace — каталог, в котором DSH открывает сессию по умолчанию.
		// Нужен там, где сервер ищет файл относительно cwd, а cwd процесса —
		// домашний каталог (graphify: graphify-out/graph.json).
		"workspace": workspaceDir,
		// env — секрет из окружения или agents/dsh/env; в шаблоне остаётся
		// только имя переменной.
		"env": func(n string) (string, error) { return envValue(root, n) },
	}).Parse(text)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// workspaceDir возвращает каталог рабочей области DSH: DSH_WORKSPACE, если
// задан, иначе стандартный ~/Documents/deepseek-harness/default-workspace.
func workspaceDir() string {
	if w := os.Getenv("DSH_WORKSPACE"); w != "" {
		return w
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Documents", "deepseek-harness", "default-workspace")
}

// templateBin ищет исполняемый файл по имени: собственный bin, nix-профили,
// системный PATH. Если ничего не найдено — вернём путь собственного bin:
// diagnostics сообщит, что инструмент не установлен.
func templateBin(root, name string) string {
	if p, ok := findInPath(root, name); ok {
		return p
	}
	return layoutFor(root).dataPath("bin", name)
}

// envValue читает переменную окружения: сначала из процесса, затем из
// agents/dsh/env (KEY=VALUE, как в shell). Так секреты не попадают в git.
func envValue(root, name string) (string, error) {
	if v := os.Getenv(name); v != "" {
		return v, nil
	}
	raw, err := os.ReadFile(layoutFor(root).envFile())
	if err != nil {
		return "", fmt.Errorf("env %s: %w", name, err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok || key != name {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' && val[len(val)-1] == '"' || val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
		if val == "" {
			return "", fmt.Errorf("env %s пуст в agents/dsh/env", name)
		}
		return val, nil
	}
	return "", fmt.Errorf("env %s не задан: добавь его в окружение или agents/dsh/env", name)
}
