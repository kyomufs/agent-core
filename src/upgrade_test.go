package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBumpManifestReplacesVersionWithoutDuplicate(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "manifest", "tools.yaml")
	writeFile(t, path, `version: 1
tools:
  - name: pnpm
    kind: npm
    package: pnpm
    version: "12.26.0"
    bin: pnpm
  - name: markitdown
    kind: uv
    package: markitdown-mcp
    bin: markitdown-mcp
`)

	rows := []upgradeRow{{Name: "pnpm", Current: "12.26.0", Latest: "12.29.0"}}
	if err := bumpManifest(root, rows); err != nil {
		t.Fatalf("bumpManifest: %v", err)
	}
	rows = []upgradeRow{{Name: "pnpm", Current: "12.29.0", Latest: "12.30.0"}}
	if err := bumpManifest(root, rows); err != nil {
		t.Fatalf("bumpManifest second pass: %v", err)
	}
	rows = []upgradeRow{{Name: "markitdown", Current: "", Latest: "1.0.0"}}
	if err := bumpManifest(root, rows); err != nil {
		t.Fatalf("bumpManifest insert: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data := string(raw)
	if strings.Count(data, "version: \"12.30.0\"") != 1 {
		t.Fatalf("ожидалась одна версия pnpm, получено:\n%s", data)
	}
	if strings.Count(data, "version: \"1.0.0\"") != 1 {
		t.Fatalf("ожидалась одна версия markitdown, получено:\n%s", data)
	}
	if strings.Contains(data, "12.26.0") || strings.Contains(data, "12.29.0") {
		t.Fatalf("осталась старая версия pnpm:\n%s", data)
	}
}
