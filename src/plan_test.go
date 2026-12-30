package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActionFor(t *testing.T) {
	cases := map[string]string{"ok": "", "MISSING": "добавить", "DRIFT": "обновить"}
	for state, want := range cases {
		if got := actionFor(state); got != want {
			t.Errorf("actionFor(%q) = %q, хочу %q", state, got, want)
		}
	}
}

func TestDiffManifests(t *testing.T) {
	bundles := func(items ...string) map[string]any {
		list := make([]any, 0, len(items))
		for _, it := range items {
			list = append(list, it)
		}
		return map[string]any{"dsh": map[string]any{"profile": map[string]any{"bundles": list}}}
	}
	tpl := map[string]any{
		"dependencies": map[string]any{"a": "1.0.0", "b": "2.0.0"},
		"dsh":          bundles("x", "y")["dsh"],
	}
	live := map[string]any{
		"dependencies": map[string]any{"a": "1.0.1", "c": "3.0.0"},
		"dsh":          bundles("y", "z")["dsh"],
	}
	d := diffManifests(tpl, live)
	if len(d.versionDiff) != 1 || d.versionDiff[0].name != "a" {
		t.Fatalf("versionDiff = %+v", d.versionDiff)
	}
	if len(d.missingDeps) != 1 || d.missingDeps[0] != "b" {
		t.Fatalf("missingDeps = %v", d.missingDeps)
	}
	if len(d.extraDeps) != 1 || d.extraDeps[0] != "c" {
		t.Fatalf("extraDeps = %v", d.extraDeps)
	}
	if len(d.missingBundles) != 1 || d.missingBundles[0] != "x" {
		t.Fatalf("missingBundles = %v", d.missingBundles)
	}
	if len(d.extraBundles) != 1 || d.extraBundles[0] != "z" {
		t.Fatalf("extraBundles = %v", d.extraBundles)
	}
	if d.empty() {
		t.Fatal("diff должен быть непустым")
	}
}

func TestWriteOwnedRefusesForeign(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "package.json")
	if err := os.WriteFile(path, []byte("live"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeOwned(path, []byte("template"), 0o600, false, false); err == nil {
		t.Fatal("чужая запись должна быть отклонена без --force")
	}
	if b, _ := os.ReadFile(path); string(b) != "live" {
		t.Fatalf("файл изменён: %q", b)
	}
	if err := writeOwned(path, []byte("template"), 0o600, false, true); err != nil {
		t.Fatalf("с --force: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "template" {
		t.Fatalf("файл не обновлён: %q", b)
	}
}
