package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cmdRun запускает агента из своих bin/ с PATH этого каталога и DSH_HOME.
func cmdRun(root string, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("укажи агента: agent-core run dsh [аргументы]")
	}
	name, rest := args[0], args[1:]
	bin, err := resolveBin(root, name)
	if err != nil {
		return err
	}
	c := exec.Command(bin, rest...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	env := append(os.Environ(), "PATH="+pathWithTools(root))
	if name == "dsh" {
		env = append(env, "DSH_HOME="+layoutFor(root).home())
	}
	c.Env = env
	return c.Run()
}

// resolveBin выбирает бинарь агента. Сначала собственный data/bin, затем
// PATH (dsh может прийти из nix); для dsh отдельно учитывается DSH_BIN.
func resolveBin(root, name string) (string, error) {
	l := layoutFor(root)
	own := l.dataPath("bin", name)
	if _, err := os.Stat(own); err == nil {
		return own, nil
	}
	if name == "dsh" {
		if p := strings.TrimSpace(os.Getenv("DSH_BIN")); p != "" {
			if _, err := os.Stat(p); err != nil {
				return "", fmt.Errorf("DSH_BIN=%s: %w", p, err)
			}
			return p, nil
		}
	}
	if p, ok := findInPath(root, name); ok {
		return p, nil
	}
	return "", fmt.Errorf("нет %s — сначала agent-core sync", filepath.Join(own))
}
