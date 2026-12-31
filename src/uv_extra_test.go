package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUVToolExtraPackages(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "uv.log")
	t.Setenv("UV_TEST_LOG", logPath)
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$UV_TEST_LOG"
if [ "$1" = "venv" ]; then
  for last; do :; done
  mkdir -p "$last/bin"
  : > "$last/bin/python"
fi
`
	if err := os.WriteFile(filepath.Join(bin, "uv"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	tool := Tool{
		Name:    "graphify",
		Kind:    "uv",
		Package: "graphifyy[mcp,svg]",
		Version: "0.9.132",
		Bin:     "python",
		Extra:   []string{"scipy==1.18.1"},
	}
	py := "/usr/bin/python3"
	if err := uvTool(root, py, tool); err != nil {
		t.Fatalf("uvTool: %v", err)
	}

	wantMarker := "graphifyy[mcp,svg]==0.9.132 scipy==1.18.1"
	marker := filepath.Join(root, "tools", "graphify", ".installed")
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != wantMarker {
		t.Fatalf("marker = %q, want %q", got, wantMarker)
	}
	lines := uvTestLog(t, logPath)
	if len(lines) != 2 {
		t.Fatalf("uv calls = %d, want 2: %q", len(lines), lines)
	}
	wantInstall := "pip install --python " + filepath.Join(root, "tools", "graphify", "venv", "bin", "python") + " " + wantMarker
	if lines[1] != wantInstall {
		t.Fatalf("install call = %q, want %q", lines[1], wantInstall)
	}

	oldOut := statusOut
	statusOut = io.Discard
	t.Cleanup(func() { statusOut = oldOut })
	if got := toolRow(root, tool); got != "ok" {
		t.Fatalf("status after install = %q, want ok", got)
	}

	if err := uvTool(root, py, tool); err != nil {
		t.Fatalf("second uvTool: %v", err)
	}
	if got := len(uvTestLog(t, logPath)); got != 2 {
		t.Fatalf("unchanged tool made extra uv calls: %d", got)
	}

	tool.Extra = []string{"scipy==1.19.0"}
	if got := toolRow(root, tool); got != "DRIFT" {
		t.Fatalf("status after extra change = %q, want DRIFT", got)
	}
	if err := uvTool(root, py, tool); err != nil {
		t.Fatalf("third uvTool: %v", err)
	}
	lines = uvTestLog(t, logPath)
	if len(lines) != 4 {
		t.Fatalf("uv calls after extra change = %d, want 4: %q", len(lines), lines)
	}
	wantInstall = "pip install --python " + filepath.Join(root, "tools", "graphify", "venv", "bin", "python") + " graphifyy[mcp,svg]==0.9.132 scipy==1.19.0"
	if lines[3] != wantInstall {
		t.Fatalf("reinstall call = %q, want %q", lines[3], wantInstall)
	}
	data, err = os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != "graphifyy[mcp,svg]==0.9.132 scipy==1.19.0" {
		t.Fatalf("updated marker = %q", got)
	}
}

func uvTestLog(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}
