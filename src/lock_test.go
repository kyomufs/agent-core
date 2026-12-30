package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestBuildLockCollectsVersionsAndSha(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "manifest", "tools.yaml"), `version: 1
tools:
  - name: uv
    kind: binary
    bin: uv
    version: "0.13.9"
  - name: mcp-searxng
    kind: npm
    bin: mcp-searxng
    version: "2.13.0"
`)
	writeFile(t, filepath.Join(root, "tools", "uv", ".installed"), "0.13.9\n")
	writeFile(t, filepath.Join(root, "tools", "mcp-searxng", ".installed"), "2.13.0\n")
	archive := filepath.Join(root, "cache", "files", "uv-0.13.9.tar.gz")
	writeFile(t, archive, "archive-bytes")
	writeFile(t, filepath.Join(root, "agents", "dsh", "package.json"), `{"name":"stub"}`)

	l, err := buildLock(root)
	if err != nil {
		t.Fatalf("buildLock: %v", err)
	}
	if len(l.Tools) != 2 {
		t.Fatalf("ожидалось 2 инструмента, получено %d", len(l.Tools))
	}
	if l.Tools[0].Name != "mcp-searxng" || l.Tools[0].Sha256 != "" {
		t.Fatalf("неверная запись npm: %+v", l.Tools[0])
	}
	if l.Tools[1].Name != "uv" {
		t.Fatalf("ожидался uv вторым: %+v", l.Tools)
	}
	want := sha256.Sum256([]byte("archive-bytes"))
	if l.Tools[1].Sha256 != hex.EncodeToString(want[:]) {
		t.Fatalf("sha256 архива: %q", l.Tools[1].Sha256)
	}
	if l.Profile["agents/dsh/package.json"] == "" {
		t.Fatalf("нет отпечатка package.json: %+v", l.Profile)
	}
}

func TestCmdLockWritesAndAuditPasses(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "manifest", "tools.yaml"), `version: 1
tools:
  - name: uv
    kind: binary
    bin: uv
    version: "0.13.9"
`)
	writeFile(t, filepath.Join(root, "tools", "uv", ".installed"), "0.13.9\n")

	if err := cmdLock(root, nil); err != nil {
		t.Fatalf("cmdLock: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, lockName))
	if err != nil {
		t.Fatalf("lock не записан: %v", err)
	}
	var got lockFile
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("lock не JSON: %v", err)
	}
	if got.Version != 1 || len(got.Tools) != 1 {
		t.Fatalf("неверный lock: %+v", got)
	}
	if err := cmdAudit(root, nil); err != nil {
		t.Fatalf("audit должен пройти: %v", err)
	}
}

func TestCmdAuditReportsDrift(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "manifest", "tools.yaml"), `version: 1
tools:
  - name: uv
    kind: binary
    bin: uv
    version: "0.13.9"
`)
	writeFile(t, filepath.Join(root, "tools", "uv", ".installed"), "0.13.9\n")
	if err := cmdLock(root, nil); err != nil {
		t.Fatalf("cmdLock: %v", err)
	}
	writeFile(t, filepath.Join(root, "tools", "uv", ".installed"), "0.14.0\n")
	err := cmdAudit(root, nil)
	if err == nil {
		t.Fatal("audit должен вернуть ошибку расхождения")
	}
	if exitCode(err) != 2 {
		t.Fatalf("ожидался код 2, получен %d (%v)", exitCode(err), err)
	}
}
