package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPruneToolVersionsKeepsCurrentAndPrevious(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "tools", "computer-use")
	for _, v := range []string{"v0.1.0", "v0.2.0", "v0.4.1", "v0.4.2", "v0.4.3", "v0.4.4"} {
		if err := os.MkdirAll(filepath.Join(base, v, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, v, "bin", "computer-used"), []byte(v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, ".installed"), []byte("current"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := pruneToolVersions(root, "computer-use", "v0.4.4"); err != nil {
		t.Fatal(err)
	}

	for _, v := range []string{"v0.4.4", "v0.4.3"} {
		if _, err := os.Stat(filepath.Join(base, v, "bin", "computer-used")); err != nil {
			t.Errorf("версия %s должна остаться: %v", v, err)
		}
	}
	for _, v := range []string{"v0.1.0", "v0.2.0", "v0.4.1", "v0.4.2"} {
		if _, err := os.Stat(filepath.Join(base, v)); !os.IsNotExist(err) {
			t.Errorf("старая версия %s должна быть удалена, stat err = %v", v, err)
		}
	}
	if _, err := os.Stat(filepath.Join(base, ".installed")); err != nil {
		t.Errorf("маркер .installed должен остаться: %v", err)
	}
}

func TestPruneToolVersionsSortsNumerically(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "tools", "demo")
	for _, v := range []string{"v0.8.0", "v0.9.0", "v0.10.0", "v0.11.0"} {
		if err := os.MkdirAll(filepath.Join(base, v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneToolVersions(root, "demo", "v0.11.0"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if len(left) != 2 || left[0] != "v0.10.0" || left[1] != "v0.11.0" {
		t.Fatalf("остались %v, ожидались v0.10.0 и v0.11.0", left)
	}
}

func TestPruneToolVersionsCurrentMissingIsNoop(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "tools", "demo")
	for _, v := range []string{"v1.0.0", "v2.0.0"} {
		if err := os.MkdirAll(filepath.Join(base, v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneToolVersions(root, "demo", "v3.0.0"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("при отсутствии текущей версии ничего удалять нельзя, осталось %d", len(entries))
	}
}
