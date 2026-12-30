package main

// generations — снапшоты состояния перед изменением и откат.
//
// sync (и rollback) складывают копии файлов в state/generations/<id>/files,
// рядом meta.json. history показывает историю, rollback возвращает файлы
// из выбранного поколения, предварительно сохранив текущие через backupFile.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// generationFiles — то, что попадает в снапшот.
var generationFiles = []string{
	"manifest/tools.yaml",
	lockName,
	"agents/dsh/package.json",
	"agents/dsh/home/profiles/web/package.json",
	"agents/dsh/home/profiles/web/cordis.patch.yml",
	"agents/dsh/home/cordis.patch.yml",
}

type generationMeta struct {
	ID     string   `json:"id"`
	Time   string   `json:"time"`
	Reason string   `json:"reason"`
	Files  []string `json:"files"`
	Absent []string `json:"absent,omitempty"`
}

func generationsDir(root string) string {
	return layoutFor(root).statePath("generations")
}

// snapshot сохраняет текущее состояние; ошибки чтения отдельных файлов
// пропускаются — снапшот не должен ломать основную команду.
func snapshot(root, reason string) (string, error) {
	dir := generationsDir(root)
	id := time.Now().Format("20060102-150405")
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, id)); os.IsNotExist(err) {
			break
		}
		id = fmt.Sprintf("%s-%d", time.Now().Format("20060102-150405"), i)
	}
	base := filepath.Join(dir, id)
	if err := os.MkdirAll(filepath.Join(base, "files"), 0o755); err != nil {
		return "", err
	}
	meta := generationMeta{ID: id, Time: time.Now().Format(time.RFC3339), Reason: reason}
	for _, f := range generationFiles {
		data, err := os.ReadFile(layoutFor(root).resolve(f))
		if err != nil {
			meta.Absent = append(meta.Absent, f)
			continue
		}
		dst := filepath.Join(base, "files", f)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := writeAtomic(dst, data, 0o644); err != nil {
			return "", err
		}
		meta.Files = append(meta.Files, f)
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeAtomic(filepath.Join(base, "meta.json"), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	return id, nil
}

func listGenerations(root string) ([]generationMeta, error) {
	entries, err := os.ReadDir(generationsDir(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []generationMeta
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(generationsDir(root), e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var meta generationMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func cmdHistory(root string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("history не принимает аргументов (глобальные: --json)")
	}
	gens, err := listGenerations(root)
	if err != nil {
		return err
	}
	if gFlags.json {
		return emitJSON(gens)
	}
	if len(gens) == 0 {
		fmt.Println("поколений нет — sync ещё не создавал снапшотов")
		return nil
	}
	fmt.Printf("%-18s %-20s %s\n", "ID", "КОГДА", "ПРИЧИНА")
	for _, g := range gens {
		fmt.Printf("%-18s %-20s %s\n", g.ID, g.Time, g.Reason)
	}
	return nil
}

// rollback восстанавливает файлы поколения, сохраняя текущие в .bak.
func rollback(root, id string) (int, error) {
	gens, err := listGenerations(root)
	if err != nil {
		return 0, err
	}
	if len(gens) == 0 {
		return 0, fmt.Errorf("поколений нет — откатывать нечего")
	}
	if id == "last" {
		id = gens[len(gens)-1].ID
	}
	var meta *generationMeta
	for i := range gens {
		if gens[i].ID == id {
			meta = &gens[i]
			break
		}
	}
	if meta == nil {
		return 0, fmt.Errorf("поколение %q не найдено (см. agent-core history)", id)
	}
	restored := 0
	for _, f := range meta.Absent {
		dst := layoutFor(root).resolve(f)
		if _, err := os.Stat(dst); err != nil {
			continue
		}
		if _, err := backupFile(dst); err != nil {
			return restored, err
		}
		if err := os.Remove(dst); err != nil {
			return restored, err
		}
		restored++
	}
	for _, f := range meta.Files {
		data, err := os.ReadFile(filepath.Join(generationsDir(root), id, "files", f))
		if err != nil {
			return restored, fmt.Errorf("%s: %w", f, err)
		}
		dst := layoutFor(root).resolve(f)
		if _, err := os.Stat(dst); err == nil {
			if _, err := backupFile(dst); err != nil {
				return restored, err
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return restored, err
		}
		mode := os.FileMode(0o644)
		if info, err := os.Stat(dst); err == nil {
			mode = info.Mode().Perm()
		}
		if err := writeAtomic(dst, data, mode); err != nil {
			return restored, err
		}
		restored++
	}
	return restored, nil
}

func cmdRollback(root string, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("использование: agent-core rollback <id|last>")
	}
	n, err := rollback(root, args[0])
	if err != nil {
		return err
	}
	fmt.Printf("rollback: восстановлено файлов %d из поколения %s\n", n, args[0])
	return nil
}
