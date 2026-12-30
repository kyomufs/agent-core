// agent-core — инструменты агента, конфиг DSH и сверка раскладки.
//
// Команды: sync, render, doctor, run, list, status, install, export, upgrade.
package main

import (
	"fmt"
	"os"
	"runtime"
)

const version = "0.1.0"

// Подставляются install.sh через -ldflags "-X main.buildCommit=... -X main.buildDate=...".
var (
	buildCommit = "unknown"
	buildDate   = "unknown"
)

func main() {
	args := parseGlobal(os.Args[1:])
	root, err := findRoot()
	if err != nil {
		fail(err)
	}

	cmd := "help"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}

	switch cmd {
	case "sync":
		err = cmdSync(root, args)
	case "plan":
		err = cmdPlan(root, args)
	case "render":
		err = cmdRender(root, args)
	case "profile":
		err = cmdProfile(root, args)
	case "doctor":
		err = cmdDoctor(root, args)
	case "web":
		err = cmdWeb(root, args)
	case "run":
		err = cmdRun(root, args)
	case "list":
		err = cmdList(root, args)
	case "status":
		if gFlags.json {
			err = cmdStatusJSON(root)
		} else {
			_, err = cmdStatus(root, args)
		}
	case "tools":
		err = cmdTools(root, args)
	case "info":
		err = cmdInfo(root)
	case "install":
		err = cmdInstall(root, args)
	case "export":
		err = cmdExport(root, args)
	case "import":
		err = cmdImport(root, args)
	case "upgrade":
		err = cmdUpgrade(root, args)
	case "uninstall":
		err = cmdUninstall(root, args)
	case "lock":
		err = cmdLock(root, args)
	case "audit":
		err = cmdAudit(root, args)
	case "history":
		err = cmdHistory(root, args)
	case "rollback":
		err = cmdRollback(root, args)
	case "where":
		err = cmdWhere(root)
	case "env":
		err = cmdEnv(root)
	case "completion":
		err = cmdCompletion(args)
	case "self-update":
		err = cmdSelfUpdate(root, args)
	case "version", "-V", "--version":
		err = cmdVersion()
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		err = fmt.Errorf("неизвестная команда %q", cmd)
	}
	if err != nil {
		fail(err)
	}
}

func cmdVersion() error {
	if gFlags.json {
		return emitJSON(map[string]string{
			"version": version,
			"commit":  buildCommit,
			"date":    buildDate,
			"go":      runtime.Version(),
		})
	}
	fmt.Printf("agent-core %s (%s, %s)\n", version, buildCommit, buildDate)
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "agent-core:", err)
	os.Exit(exitCode(err))
}

func usage() {
	fmt.Fprintf(os.Stderr, `agent-core %s — инструменты агента и конфиг DSH

  agent-core plan      только показать, что изменит sync (exit 2 — есть расхождения)
  agent-core sync      скачать рантаймы, инструменты и зависимости профиля DSH
  agent-core render    собрать конфиг DSH из agents/dsh/cordis.patch.yml.tmpl
  agent-core doctor    проверить MCP (initialize + tools/list) и LSP (initialize)
  agent-core web       локальная веб-панель состояния (только loopback, без автозапуска проверок)
  agent-core run dsh   запустить DSH с PATH из данных и DSH_HOME
  agent-core list      что установлено, что нет
  agent-core status    сверка манифеста с диском: сходится, разошлось, отсутствует
  agent-core tools     откуда взят и где стоит каждый инструмент (--json)
  agent-core info      раскладка каталогов и пути
  agent-core profile   состав плагинов DSH: status, sync (шаблон → профиль), import (профиль → репозиторий)
  agent-core install   поставить user-юнит systemd (--host, --port; бинарь ставится flake/install.sh)
  agent-core export    упаковать чистый конфиг в tar.gz (--with-tools, --with-state)
  agent-core import    распаковать такой архив на новой машине (до sync)
  agent-core upgrade   сверить версии с апстримами (--apply — обновить манифест и sync)
  agent-core lock      записать фактическое состояние в agent-core.lock (--dry-run — только показать)
  agent-core audit     сверить lock с диском (exit 2 — расхождения)
  agent-core history   список поколений (снапшотов) состояния
  agent-core rollback  откатить файлы из поколения (id|last)
  agent-core where     пути установки
  agent-core env       export-строки для текущей оболочки (--json — машинный формат)
  agent-core completion подсказки для bash|zsh|fish
  agent-core self-update обновить исходники (git pull) и пересобрать бинарник (legacy-режим)
  agent-core uninstall снять юнит и симлинк (--purge — удалить и данные)
  agent-core version   версия, коммит и дата сборки (--json — машинный формат)

Глобальные флаги: --root DIR (или AGENT_HOME), --dry-run, --json, --quiet,
--verbose, --yes. Коды возврата: 0 — сходится, 1 — ошибка, 2 — есть расхождения
(plan/status/profile status).

Конфиг: %s (AGENT_CONFIG / ~/.config/agent-core), данные — XDG data/state/cache.
Старый режим: --root DIR или AGENT_HOME.
`, version, rootOr("~/.config/agent-core"))
}

func rootOr(def string) string {
	if r, err := findRoot(); err == nil {
		return r
	}
	return def
}
