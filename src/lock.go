package main

// lock и audit — воспроизводимость установки.
//
// lock фиксирует фактическое состояние (версии инструментов, sha256
// скачанных архивов, отпечатки профиля) в agent-core.lock. audit сверяет
// его с диском и манифестом: расхождение — код 2.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const lockName = "agent-core.lock"

type lockTool struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Provider string `json:"provider,omitempty"`
	Version  string `json:"version"`
	Bin      string `json:"bin,omitempty"`
	Path     string `json:"path,omitempty"`
	Sha256   string `json:"sha256,omitempty"`
}

type lockFile struct {
	Version   int               `json:"version"`
	Generated string            `json:"generated"`
	Tools     []lockTool        `json:"tools"`
	Profile   map[string]string `json:"profile,omitempty"`
}

// lockProfileFiles — файлы профиля, отпечатки которых пишутся в lock.
var lockProfileFiles = []string{
	"agents/dsh/package.json",
	"agents/dsh/home/profiles/web/package.json",
	"agents/dsh/home/profiles/web/cordis.patch.yml",
}

func installedVersion(root, name string) string {
	l := layoutFor(root)
	if b, err := os.ReadFile(l.dataPath("tools", name, ".installed")); err == nil {
		return strings.TrimSpace(string(b))
	}
	return versionsIn(l.dataPath("tools", name))
}

// archiveSha ищет скачанный архив инструмента в cache/files и считает sha256.
func archiveSha(root, name, version string) string {
	dir := layoutFor(root).cachePath("files")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	prefix := name + "-" + version
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	return ""
}

func fileSha256(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// buildLock собирает текущее состояние установки.
func buildLock(root string) (*lockFile, error) {
	m, err := LoadManifest(root)
	if err != nil {
		return nil, err
	}
	l := &lockFile{
		Version:   1,
		Generated: time.Now().UTC().Format(time.RFC3339),
		Profile:   map[string]string{},
	}
	for _, t := range m.Tools {
		if t.provider() != "agent" {
			entry := lockTool{
				Name:     t.Name,
				Kind:     t.Kind,
				Provider: t.provider(),
				Version:  t.Version,
				Bin:      t.targetBin(root),
			}
			if t.provider() == "nix" {
				if p, ok := findInPath(root, entry.Bin); ok {
					entry.Path = p
				}
			}
			l.Tools = append(l.Tools, entry)
			continue
		}
		v := installedVersion(root, t.Name)
		if t.Kind == "link" {
			v = ""
			bin := t.Bin
			if bin == "" {
				bin = filepath.Base(t.From)
			}
			if _, err := os.Stat(layoutFor(root).dataPath("bin", bin)); err == nil {
				v = t.From
				if v == "" {
					v = bin
				}
			}
		}
		l.Tools = append(l.Tools, lockTool{
			Name:     t.Name,
			Kind:     t.Kind,
			Provider: t.provider(),
			Version:  v,
			Bin:      t.targetBin(root),
			Sha256:   archiveSha(root, t.Name, v),
		})
	}
	sort.Slice(l.Tools, func(i, j int) bool { return l.Tools[i].Name < l.Tools[j].Name })
	for _, f := range lockProfileFiles {
		if sum := fileSha256(layoutFor(root).resolve(f)); sum != "" {
			l.Profile[f] = sum
		}
	}
	return l, nil
}

func loadLock(root string) (*lockFile, error) {
	data, err := os.ReadFile(layoutFor(root).lock())
	if err != nil {
		return nil, err
	}
	var l lockFile
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", lockName, err)
	}
	return &l, nil
}

// cmdLock пишет agent-core.lock; при --dry-run только печатает.
func cmdLock(root string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("lock не принимает аргументов (глобальные: --dry-run, --json)")
	}
	l, err := buildLock(root)
	if err != nil {
		return err
	}
	if gFlags.json {
		return emitJSON(l)
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if gFlags.dryRun {
		fmt.Print(string(data))
		return nil
	}
	if err := writeAtomic(layoutFor(root).lock(), data, 0o644); err != nil {
		return err
	}
	fmt.Printf("lock: записан %s (%d инструментов)\n", lockName, len(l.Tools))
	return nil
}

type auditRow struct {
	Name  string `json:"name"`
	Lock  string `json:"lock"`
	Disk  string `json:"disk"`
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
}

// cmdAudit сверяет lock с диском; расхождение — код 2.
func cmdAudit(root string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("audit не принимает аргументов (глобальные: --json)")
	}
	l, err := loadLock(root)
	if err != nil {
		return fmt.Errorf("нет %s — сначала agent-core lock (%w)", lockName, err)
	}
	rows, drift := auditRowsFor(root, l)
	if gFlags.json {
		if err := emitJSON(rows); err != nil {
			return err
		}
	} else {
		fmt.Printf("%-24s %-10s %-10s %s\n", "КОМПОНЕНТ", "LOCK", "ДИСК", "СОСТОЯНИЕ")
		for _, r := range rows {
			fmt.Printf("%-24s %-10s %-10s %s\n", r.Name, r.Lock, r.Disk, r.State)
		}
	}
	if drift > 0 {
		return driftErr("расхождений с %s: %d — запусти agent-core sync", lockName, drift)
	}
	return nil
}

// auditRowsFor сверяет записи lock с диском. Возвращает строки и число
// расхождений; используется и CLI, и веб-панелью.
func auditRowsFor(root string, l *lockFile) ([]auditRow, int) {
	rows := make([]auditRow, 0, len(l.Tools))
	drift := 0
	for _, t := range l.Tools {
		if t.Provider == "nix" {
			disk := ""
			if _, ok := findInPath(root, t.Bin); ok {
				disk = t.Version
			}
			row := auditRow{Name: t.Name, Lock: t.Version, Disk: disk, State: "ok"}
			if disk == "" {
				row.State = "MISSING"
				drift++
			}
			rows = append(rows, row)
			continue
		}
		disk := installedVersion(root, t.Name)
		if t.Kind == "link" {
			bin := t.Bin
			if bin == "" {
				bin = filepath.Base(t.Version)
			}
			if bin == "" {
				bin = t.Name
			}
			disk = ""
			if _, err := os.Stat(layoutFor(root).dataPath("bin", bin)); err == nil {
				disk = t.Version
			}
		}
		row := auditRow{Name: t.Name, Lock: t.Version, Disk: disk, State: "ok"}
		if disk == "" {
			row.State = "MISSING"
			drift++
		} else if disk != t.Version {
			row.State = "VERSION"
			drift++
		}
		rows = append(rows, row)
	}
	for f, want := range l.Profile {
		have := fileSha256(layoutFor(root).resolve(f))
		state := "ok"
		if have == "" {
			state = "MISSING"
		} else if have != want {
			state = "CHANGED"
		}
		if state != "ok" {
			drift++
		}
		rows = append(rows, auditRow{Name: filepath.Base(f), Lock: short(want), Disk: short(have), State: state, Note: f})
	}
	return rows, drift
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
