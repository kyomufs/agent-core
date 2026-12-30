package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureHomeConfigLinksMigrates(t *testing.T) {
	root := t.TempDir()
	l := layout{
		Config: filepath.Join(root, "config"),
		Data:   filepath.Join(root, "data"),
		State:  filepath.Join(root, "state"),
		Cache:  filepath.Join(root, "cache"),
	}
	oldLayout := gLayout
	gLayout = l
	t.Cleanup(func() { gLayout = oldLayout })

	if err := os.MkdirAll(filepath.Join(l.liveSkills(), "go", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.liveSkills(), "go", "demo", "SKILL.md"), []byte("demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.liveAgents(), []byte("rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ensureHomeConfigLinks(l.Config); err != nil {
		t.Fatalf("ensureHomeConfigLinks: %v", err)
	}
	if _, err := os.Stat(filepath.Join(l.skillsDir(), "go", "demo", "SKILL.md")); err != nil {
		t.Fatalf("навык не перенесён в конфиг: %v", err)
	}
	if _, err := os.Stat(l.agentsFile()); err != nil {
		t.Fatalf("AGENTS.md не перенесён в конфиг: %v", err)
	}
	for _, link := range []string{l.liveSkills(), l.liveAgents()} {
		st, err := os.Lstat(link)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s не симлинк: %v", link, err)
		}
	}

	// Повторный вызов идемпотентен.
	if err := ensureHomeConfigLinks(l.Config); err != nil {
		t.Fatalf("повторный ensureHomeConfigLinks: %v", err)
	}
}

func TestEnsureHomeConfigLinksConflict(t *testing.T) {
	root := t.TempDir()
	l := layout{
		Config: filepath.Join(root, "config"),
		Data:   filepath.Join(root, "data"),
		State:  filepath.Join(root, "state"),
		Cache:  filepath.Join(root, "cache"),
	}
	oldLayout := gLayout
	gLayout = l
	t.Cleanup(func() { gLayout = oldLayout })

	if err := os.MkdirAll(l.liveSkills(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(l.skillsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureHomeConfigLinks(l.Config); err == nil {
		t.Fatal("ожидалась ошибка конфликта skills")
	}
}

func TestEnsureHomeConfigLinksLegacyNoop(t *testing.T) {
	root := t.TempDir()
	l := layout{Config: root, Data: root, State: root, Cache: root, Legacy: true}
	oldLayout := gLayout
	gLayout = l
	t.Cleanup(func() { gLayout = oldLayout })

	if err := os.MkdirAll(l.liveSkills(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureHomeConfigLinks(root); err != nil {
		t.Fatalf("legacy ensureHomeConfigLinks: %v", err)
	}
	st, err := os.Lstat(l.liveSkills())
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("legacy skills не должен стать симлинком: %v", err)
	}
}
