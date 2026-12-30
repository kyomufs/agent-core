package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotAndRollbackRestoresFiles(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "agents", "dsh", "home", "profiles", "web", "package.json")
	writeFile(t, pkg, `{"deps":"before"}`)

	id, err := snapshot(root, "test")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := os.Stat(filepath.Join(generationsDir(root), id, "meta.json")); err != nil {
		t.Fatalf("meta.json не создан: %v", err)
	}

	writeFile(t, pkg, `{"deps":"after"}`)
	n, err := rollback(root, "last")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if n == 0 {
		t.Fatal("rollback не восстановил ни одного файла")
	}
	data, err := os.ReadFile(pkg)
	if err != nil {
		t.Fatalf("чтение package.json: %v", err)
	}
	if strings.TrimSpace(string(data)) != `{"deps":"before"}` {
		t.Fatalf("содержимое не восстановлено: %s", data)
	}
	matches, err := filepath.Glob(pkg + ".bak-*")
	if err != nil || len(matches) == 0 {
		t.Fatalf("нет бэкапа перезаписанного файла: %v", err)
	}
}

func TestRollbackRemovesFilesAbsentInSnapshot(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "manifest", "tools.yaml"), "version: 1\ntools: []\n")
	if _, err := snapshot(root, "before-pkg"); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	pkg := filepath.Join(root, "agents", "dsh", "home", "profiles", "web", "package.json")
	writeFile(t, pkg, `{"deps":"new"}`)
	if _, err := rollback(root, "last"); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if _, err := os.Stat(pkg); !os.IsNotExist(err) {
		t.Fatalf("файл, отсутствовавший в снапшоте, должен быть удалён: %v", err)
	}
}

func TestSnapshotCreatesDistinctIDs(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "manifest", "tools.yaml"), "version: 1\ntools: []\n")
	first, err := snapshot(root, "a")
	if err != nil {
		t.Fatalf("snapshot 1: %v", err)
	}
	second, err := snapshot(root, "b")
	if err != nil {
		t.Fatalf("snapshot 2: %v", err)
	}
	if first == second {
		t.Fatalf("id поколений совпали: %s", first)
	}
	gens, err := listGenerations(root)
	if err != nil {
		t.Fatalf("listGenerations: %v", err)
	}
	if len(gens) != 2 || gens[0].Reason != "a" || gens[1].Reason != "b" {
		t.Fatalf("неверная история: %+v", gens)
	}
}
