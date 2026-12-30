package main

// where, env, completion, self-update — навигация и обслуживание.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func cmdWhere(root string) error {
	l := layoutFor(root)
	bin := strings.TrimSpace(os.Getenv("AGENT_CORE_BIN"))
	if bin == "" {
		if exe, err := os.Executable(); err == nil {
			bin = exe
		}
	}
	home := l.home()
	rows := [][2]string{
		{"конфиг", l.Config},
		{"данные", l.Data},
		{"состояние", l.State},
		{"кэш", l.Cache},
		{"бинарник", bin},
		{"манифест", l.manifest()},
		{"lock", l.lock()},
		{"профиль", l.profile()},
		{"DSH_HOME", home},
		{"режим", map[bool]string{true: "legacy (AGENT_HOME)", false: "XDG"}[l.Legacy]},
	}
	if gFlags.json {
		m := map[string]string{}
		for _, r := range rows {
			m[r[0]] = r[1]
		}
		return emitJSON(m)
	}
	for _, r := range rows {
		fmt.Printf("%-12s %s\n", r[0]+":", r[1])
	}
	return nil
}

func cmdEnv(root string) error {
	l := layoutFor(root)
	vars := map[string]string{
		"DSH_HOME": l.home(),
		"PATH":     pathWithTools(root),
	}
	if l.Legacy {
		vars["AGENT_HOME"] = root
	} else {
		vars["AGENT_CONFIG"] = l.Config
		vars["AGENT_DATA"] = l.Data
		vars["AGENT_STATE"] = l.State
		vars["AGENT_CACHE"] = l.Cache
	}
	if gFlags.json {
		return emitJSON(vars)
	}
	if l.Legacy {
		fmt.Printf("export AGENT_HOME=%s\n", vars["AGENT_HOME"])
	} else {
		fmt.Printf("export AGENT_CONFIG=%s\n", vars["AGENT_CONFIG"])
		fmt.Printf("export AGENT_DATA=%s\n", vars["AGENT_DATA"])
		fmt.Printf("export AGENT_STATE=%s\n", vars["AGENT_STATE"])
		fmt.Printf("export AGENT_CACHE=%s\n", vars["AGENT_CACHE"])
	}
	fmt.Printf("export DSH_HOME=%s\n", vars["DSH_HOME"])
	fmt.Printf("export PATH=%s\n", vars["PATH"])
	return nil
}

func cmdCompletion(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("использование: agent-core completion <bash|zsh|fish>")
	}
	commands := "sync plan render profile doctor web run list tools status install export import upgrade uninstall lock audit history rollback where env info completion self-update version help"
	switch args[0] {
	case "bash":
		fmt.Printf(`_agent_core() {
    local cur cmd
    cur="${COMP_WORDS[COMP_CWORD]}"
    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=($(compgen -W "%s" -- "$cur"))
    fi
}
complete -F _agent_core agent-core
`, commands)
	case "zsh":
		fmt.Printf(`#compdef agent-core
_agent_core() {
    local -a commands
    commands=(%s)
    if (( CURRENT == 2 )); then
        compadd -- $commands
    fi
}
_agent_core "$@"
`, commands)
	case "fish":
		for _, c := range strings.Fields(commands) {
			fmt.Printf("complete -c agent-core -f -n '__fish_use_subcommand' -a %s\n", c)
		}
	default:
		return fmt.Errorf("неизвестная оболочка %q (bash|zsh|fish)", args[0])
	}
	return nil
}

// cmdSelfUpdate обновляет исходники (git pull) и пересобирает бинарник.
func cmdSelfUpdate(root string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("self-update не принимает аргументов (глобальные: --dry-run)")
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return fmt.Errorf("%s не git-репозиторий исходников — обнови бинарь через install.sh или flake", root)
	}
	pull := exec.Command("git", "-C", root, "pull", "--ff-only")
	pull.Stdout, pull.Stderr = os.Stdout, os.Stderr
	if gFlags.dryRun {
		fmt.Println("self-update: git pull --ff-only (dry-run)")
		return nil
	}
	if err := pull.Run(); err != nil {
		return fmt.Errorf("git pull: %w", err)
	}
	binDir := layoutFor(root).dataPath("bin")
	if err := ensureDir(binDir); err != nil {
		return err
	}
	build := exec.Command("go", "build", "-o", filepath.Join(binDir, "agent-core"), "./src")
	build.Dir = root
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("сборка: %w", err)
	}
	fmt.Println("self-update: готово")
	return nil
}
