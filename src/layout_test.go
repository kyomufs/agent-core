package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutXDG(t *testing.T) {
	for _, k := range []string{"AGENT_HOME", "AGENT_CONFIG", "AGENT_DATA", "AGENT_STATE", "AGENT_CACHE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", "/home/tester")
	l, err := defaultLayout()
	if err != nil {
		t.Fatal(err)
	}
	want := layout{
		Config: "/home/tester/.config/agent-core",
		Data:   "/home/tester/.local/share/agent-core",
		State:  "/home/tester/.local/state/agent-core",
		Cache:  "/home/tester/.cache/agent-core",
	}
	if l != want {
		t.Fatalf("layout = %+v, want %+v", l, want)
	}
	if l.home() != "/home/tester/.local/share/agent-core/dsh-home" {
		t.Fatalf("home = %q", l.home())
	}
	if l.manifest() != "/home/tester/.config/agent-core/manifest/tools.yaml" {
		t.Fatalf("manifest = %q", l.manifest())
	}
}

func TestResolveOldPaths(t *testing.T) {
	l := layout{
		Config: "/c", Data: "/d", State: "/s", Cache: "/k",
	}
	cases := map[string]string{
		"agents/dsh/home/skills/x": "/d/dsh-home/skills/x",
		"agents/dsh/package.json":  "/c/agents/dsh/package.json",
		"manifest/tools.yaml":      "/c/manifest/tools.yaml",
		"tools/uv/1/uv":            "/d/tools/uv/1/uv",
		"runtime/node":             "/d/runtime/node",
		"state/generations":        "/s/generations",
		"cache/x.tar.gz":           "/k/x.tar.gz",
		"agent-core.lock":          "/c/agent-core.lock",
	}
	for rel, want := range cases {
		if got := l.resolve(rel); got != want {
			t.Errorf("resolve(%q) = %q, want %q", rel, got, want)
		}
	}
}

func TestProviderNixAndTemplateCommands(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "manifest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "agents", "dsh"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `version: 1
runtimes:
  node: "1"
  python: "3"
tools:
  - name: nix-tool
    kind: binary
    provider: nix
    bin: nix-tool
    version: "1.0"
  - name: missing-nix
    kind: binary
    provider: nix
    bin: missing-nix
`
	if err := os.WriteFile(filepath.Join(root, "manifest", "tools.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	tool := filepath.Join(binDir, "nix-tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lsp := filepath.Join(binDir, "my-lsp")
	if err := os.WriteFile(lsp, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tpl := "insert:\n  command: " + lsp + "\n  command: {{bin \"mcp-template\"}}\n"
	if err := os.WriteFile(filepath.Join(root, "agents", "dsh", "cordis.patch.yml.tmpl"), []byte(tpl), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	if _, err := LoadManifest(root); err != nil {
		t.Fatal(err)
	}
	gFlags.root = root
	oldLayout := gLayout
	t.Cleanup(func() { gLayout = oldLayout; gFlags.root = "" })
	findRoot()
	infos, err := inspectTools(root)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]toolInfo{}
	for _, i := range infos {
		byName[i.Name] = i
	}
	if got := byName["nix-tool"]; !got.Exists || got.Provider != "nix" || got.Version != "1.0" {
		t.Errorf("nix-tool = %+v", got)
	}
	if got := byName["missing-nix"]; got.Exists || got.Manager != "nix" {
		t.Errorf("missing-nix = %+v", got)
	}
	if got := byName["my-lsp"]; !got.Exists || got.Path != lsp || got.InTemplate != true {
		t.Errorf("my-lsp = %+v", got)
	}
	if got := byName["mcp-template"]; got.InTemplate != true || got.InManifest != false {
		t.Errorf("mcp-template = %+v", got)
	}
}

func TestImportTargetLegacyState(t *testing.T) {
	l := layout{Config: "/r", Data: "/r", State: "/r", Cache: "/r", Legacy: true}
	got, ok := importTarget(l, "state/generations/1")
	if !ok || got != "/r/state/generations/1" {
		t.Fatalf("legacy state = %q, %v", got, ok)
	}
	got, ok = importTarget(l, "dsh-home/skills/x")
	if !ok || got != "/r/agents/dsh/home/skills/x" {
		t.Fatalf("legacy home = %q, %v", got, ok)
	}
}

func TestImportTarget(t *testing.T) {
	l := layout{Config: "/c", Data: "/d", State: "/s", Cache: "/k"}
	cases := map[string]string{
		"manifest/tools.yaml":        "/c/manifest/tools.yaml",
		"dsh-home/skills/a/SKILL.md": "/c/skills/a/SKILL.md",
		"dsh-home/AGENTS.md":         "/c/AGENTS.md",
		"state/generations/1":        "/s/generations/1",
		"tools/x":                    "/d/tools/x",
		"runtime/node":               "/d/runtime/node",
	}
	for in, want := range cases {
		got, ok := importTarget(l, in)
		if !ok || got != want {
			t.Errorf("importTarget(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}
