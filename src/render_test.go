package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderEnvFromProfileFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "agents", "dsh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "env"), []byte("export AGENT_TEST_SECRET='abc123'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT_TEST_SECRET", "")

	got, err := renderText(root, `token: {{env "AGENT_TEST_SECRET"}}`)
	if err != nil {
		t.Fatalf("renderText: %v", err)
	}
	if string(got) != "token: abc123" {
		t.Fatalf("got %q", got)
	}
}

func TestRenderEnvMissingIsError(t *testing.T) {
	t.Setenv("AGENT_TEST_MISSING", "")
	_, err := renderText(t.TempDir(), `token: {{env "AGENT_TEST_MISSING"}}`)
	if err == nil || !strings.Contains(err.Error(), "AGENT_TEST_MISSING") {
		t.Fatalf("ожидалась ошибка про AGENT_TEST_MISSING, got %v", err)
	}
}

func TestDetemplatePatchHidesProvidermuxToken(t *testing.T) {
	t.Setenv("PROVIDERMUX_TOKEN", "secret-token-value")
	got, err := detemplatePatch(t.TempDir(), "token: secret-token-value\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "secret-token-value") || !strings.Contains(string(got), `{{env "PROVIDERMUX_TOKEN"}}`) {
		t.Fatalf("секрет остался в шаблоне: %q", got)
	}
}

func TestEnsureTemplateStateDirs(t *testing.T) {
	root := t.TempDir()
	l := layoutFor(root)
	if err := os.MkdirAll(filepath.Dir(l.templatePatch()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.templatePatch(), []byte(`cwd: {{state "graphify"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureTemplateStateDirs(root); err != nil {
		t.Fatalf("ensureTemplateStateDirs: %v", err)
	}
	if st, err := os.Stat(l.statePath("graphify")); err != nil || !st.IsDir() {
		t.Fatalf("state/graphify не создан: %v", err)
	}
}
