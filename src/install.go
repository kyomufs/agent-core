package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cmdInstall ставит user-юнит systemd, который поднимает DSH после входа в
// систему. Сам бинарь agent-core ставится отдельно: flake/install.sh.
func cmdInstall(root string, args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	systemd := fs.Bool("systemd", true, "поставить user-юнит agent-core.service")
	start := fs.Bool("start", true, "включить и запустить юнит")
	host := fs.String("host", "127.0.0.1", "адрес dsh web (0.0.0.0 — для доступа извне)")
	port := fs.Int("port", 3090, "порт dsh web")
	if err := fs.Parse(args); err != nil {
		return err
	}
	l := layoutFor(root)

	binPath := strings.TrimSpace(os.Getenv("AGENT_CORE_BIN"))
	if binPath == "" {
		if l.Legacy {
			own := l.dataPath("bin", "agent-core")
			if _, err := os.Stat(own); err != nil {
				if err := buildSelf(root); err != nil {
					return err
				}
			}
			binPath = own
		} else {
			exe, err := os.Executable()
			if err != nil {
				return fmt.Errorf("не найден бинарь agent-core: %w", err)
			}
			if real, err := filepath.EvalSymlinks(exe); err == nil {
				exe = real
			}
			binPath = exe
		}
	}
	if st, err := os.Stat(binPath); err != nil || st.IsDir() {
		return fmt.Errorf("бинарь %s недоступен", binPath)
	}
	fmt.Printf("бинарь: %s\n", binPath)

	if l.Legacy {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		linkPath := filepath.Join(home, ".local", "bin", "agent-core")
		if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
			return err
		}
		if err := os.Remove(linkPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Symlink(binPath, linkPath); err != nil {
			return err
		}
		fmt.Printf("симлинк: %s\n", linkPath)
	}

	if !*systemd {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	unit := filepath.Join(home, ".config", "systemd", "user", "agent-core.service")
	if err := os.MkdirAll(filepath.Dir(unit), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(unit, []byte(unitFile(root, binPath, *host, *port)), 0o644); err != nil {
		return err
	}
	fmt.Printf("юнит:   %s\n", unit)

	if !*start {
		return nil
	}
	if err := runCmd(home, "systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	if err := runCmd(home, "systemctl", "--user", "enable", "--now", "agent-core.service"); err != nil {
		return err
	}
	fmt.Printf("install: готово, DSH на http://%s:%d\n", *host, *port)
	fmt.Println("install: токен входа — journalctl --user -u agent-core")
	return nil
}

// buildSelf собирает agent-core из src/ в data-bin legacy-раскладки.
func buildSelf(root string) error {
	binDir := layoutFor(root).dataPath("bin")
	if err := ensureDir(binDir); err != nil {
		return err
	}
	tmp := filepath.Join(binDir, "agent-core.new")
	c := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", tmp, "./src")
	c.Dir = root
	c.Env = append(os.Environ(), "CGO_ENABLED=0")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("go build: %w (нужен Go 1.26+)", err)
	}
	if err := os.Rename(tmp, filepath.Join(binDir, "agent-core")); err != nil {
		return err
	}
	fmt.Printf("сборка: %s\n", filepath.Join(binDir, "agent-core"))
	return nil
}

func unitFile(root, binPath, host string, port int) string {
	l := layoutFor(root)
	var env string
	if l.Legacy {
		env = fmt.Sprintf("Environment=AGENT_HOME=%s\n", root)
	} else {
		env = fmt.Sprintf("Environment=AGENT_CONFIG=%s\nEnvironment=AGENT_DATA=%s\nEnvironment=AGENT_STATE=%s\nEnvironment=AGENT_CACHE=%s\n",
			l.Config, l.Data, l.State, l.Cache)
	}
	return fmt.Sprintf(`[Unit]
Description=agent-core: DSH web
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s run dsh --profile web --host %s --port %d --no-open
%sEnvironment=PATH=%s
EnvironmentFile=-%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, binPath, host, port, env, servicePath(root), l.envFile())
}
