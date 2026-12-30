package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// globalFlags — то, что понимает любая команда: корень, режим и вывод.
type globalFlags struct {
	root    string
	dryRun  bool
	json    bool
	quiet   bool
	verbose bool
	yes     bool
}

var gFlags globalFlags

// exitErr задаёт код возврата, отличный от 1: 2 — «есть расхождения»
// (как plan в terraform: 0 — сходится, 1 — ошибка, 2 — изменения).
type exitErr struct {
	code int
	msg  string
}

func (e *exitErr) Error() string { return e.msg }

func driftErr(format string, a ...any) error {
	return &exitErr{code: 2, msg: fmt.Sprintf(format, a...)}
}

// exitCode переводит ошибку команды в код возврата.
func exitCode(err error) int {
	var ee *exitErr
	if errors.As(err, &ee) {
		return ee.code
	}
	return 1
}

// parseGlobal вынимает глобальные флаги из args. Флаги команд остаются.
func parseGlobal(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		name, val, hasVal := strings.Cut(args[i], "=")
		take := func() string {
			if hasVal {
				return val
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch name {
		case "--root":
			gFlags.root = take()
		case "--dry-run":
			gFlags.dryRun = true
		case "--json":
			gFlags.json = true
		case "--quiet":
			gFlags.quiet = true
		case "--verbose":
			gFlags.verbose = true
		case "--yes":
			gFlags.yes = true
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// info печатает ход работы; --quiet его глушит.
func info(format string, a ...any) {
	if !gFlags.quiet {
		fmt.Fprintf(os.Stdout, format+"\n", a...)
	}
}

// verbose печатает подробности; включается --verbose.
func verbose(format string, a ...any) {
	if gFlags.verbose && !gFlags.quiet {
		fmt.Fprintf(os.Stdout, format+"\n", a...)
	}
}

func warn(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "agent-core: "+format+"\n", a...)
}

func emitJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
