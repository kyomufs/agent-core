package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebLoopbackHost(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8090":  true,
		"localhost:8090":  true,
		"[::1]:8090":      true,
		"127.0.0.1":       true,
		"localhost":       true,
		"0.0.0.0:8090":    false,
		"192.168.1.10:80": false,
		"example.com":     false,
		"":                false,
	}
	for host, want := range cases {
		if got := webLoopbackHost(host); got != want {
			t.Errorf("webLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestWebHandlerRoutesAndSecurityHeaders(t *testing.T) {
	h := newWebHandler(t.TempDir(), time.Second)

	get := func(path, host string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090"+path, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	health := get("/api/health", "127.0.0.1:8090")
	if health.Code != http.StatusOK {
		t.Fatalf("health code = %d, want 200", health.Code)
	}
	csp := health.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("unexpected CSP: %q", csp)
	}
	if health.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", health.Header().Get("X-Frame-Options"))
	}
	if health.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", health.Header().Get("X-Content-Type-Options"))
	}

	if rec := get("/api/health", "evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("non-loopback Host code = %d, want 403", rec.Code)
	}

	index := get("/", "127.0.0.1:8090")
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "agent-core") {
		t.Errorf("index code=%d, body missing title", index.Code)
	}
	app := get("/assets/app.js", "127.0.0.1:8090")
	if app.Code != http.StatusOK || !strings.Contains(app.Body.String(), "/api/overview") {
		t.Errorf("app.js code=%d, missing overview endpoint", app.Code)
	}
	css := get("/assets/style.css", "127.0.0.1:8090")
	if css.Code != http.StatusOK || !strings.Contains(css.Header().Get("Content-Type"), "text/css") {
		t.Errorf("style.css code=%d type=%q", css.Code, css.Header().Get("Content-Type"))
	}
	if rec := get("/favicon.ico", "127.0.0.1:8090"); rec.Code != http.StatusNoContent {
		t.Errorf("favicon code = %d, want 204", rec.Code)
	}
}

func TestWebUIGeneralAndAgentTabs(t *testing.T) {
	h := newWebHandler(t.TempDir(), time.Second)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/", nil)
	req.Host = "127.0.0.1:8090"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("index code = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`role="tablist"`,
		`id="tab-overview"`,
		`id="tab-general"`,
		`data-tab="general"`,
		`id="panel-general"`,
		`id="tab-dsh"`,
		`data-tab="dsh"`,
		`id="panel-dsh"`,
		`id="tab-system"`,
		`data-tab="system"`,
		`id="panel-system"`,
		`id="global-tools"`,
		`id="global-lsp"`,
		`id="formatters-body"`,
		`id="dsh-profile"`,
		`id="dsh-mcp"`,
		`id="dsh-plugins"`,
		`id="dsh-bundles"`,
		`id="dsh-skills"`,
		`id="dsh-agents"`,
		`id="dsh-tool-checks"`,
		`id="dsh-home"`,
		`id="core-components"`,
		`id="core-lock"`,
		`id="core-paths"`,
		`id="overview-issues"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index missing %s", want)
		}
	}
	for _, old := range []string{
		`id="tab-global"`,
		`id="panel-global"`,
		`id="global-skills"`,
		`id="global-agents"`,
		`id="dsh-lsp"`,
		`id="dsh-tools"`,
		`id="tab-core"`,
		`id="tab-tools"`,
		`id="panel-core"`,
		`id="panel-tools"`,
	} {
		if strings.Contains(body, old) {
			t.Errorf("index still contains old tab markup %s", old)
		}
	}
	panel := func(id, next string) string {
		start := strings.Index(body, id)
		if start < 0 {
			t.Fatalf("%s missing", id)
		}
		rest := body[start:]
		if end := strings.Index(rest, next); end >= 0 {
			return rest[:end]
		}
		return rest
	}
	generalPanel := panel(`id="panel-general"`, `id="panel-dsh"`)
	dshPanel := panel(`id="panel-dsh"`, `id="panel-system"`)
	systemPanel := panel(`id="panel-system"`, `</main>`)

	for _, commonOnly := range []string{`id="global-tools"`, `id="global-lsp"`, `id="formatters-body"`, `id="sec-tools"`, `id="sec-lsp"`, `id="sec-formatters"`} {
		if !strings.Contains(generalPanel, commonOnly) {
			t.Errorf("general panel missing %s", commonOnly)
		}
		for name, p := range map[string]string{"DSH": dshPanel, "system": systemPanel} {
			if strings.Contains(p, commonOnly) {
				t.Errorf("%s panel must not contain common section %s", name, commonOnly)
			}
		}
	}
	for _, dshOnly := range []string{`id="dsh-profile"`, `id="dsh-mcp"`, `id="dsh-skills"`, `id="dsh-agents"`, `id="dsh-tool-checks"`, `id="dsh-home"`} {
		if !strings.Contains(dshPanel, dshOnly) {
			t.Errorf("DSH panel missing %s", dshOnly)
		}
		for name, p := range map[string]string{"general": generalPanel, "system": systemPanel} {
			if strings.Contains(p, dshOnly) {
				t.Errorf("%s panel must not contain DSH section %s", name, dshOnly)
			}
		}
	}
	for _, coreOnly := range []string{`id="core-components"`, `id="core-lock"`, `id="core-binary"`, `id="core-paths"`} {
		if !strings.Contains(systemPanel, coreOnly) {
			t.Errorf("system panel missing %s", coreOnly)
		}
		for name, p := range map[string]string{"general": generalPanel, "DSH": dshPanel} {
			if strings.Contains(p, coreOnly) {
				t.Errorf("%s panel must not contain agent-core section %s", name, coreOnly)
			}
		}
	}
}

func TestWebGeneralTools(t *testing.T) {
	tools := []toolInfo{
		{Name: "uv", Kind: "npm", InManifest: true},
		{Name: "playwright", Kind: "npm", InManifest: true, MCP: true},
		{Name: "gopls", Kind: "command", InTemplate: true},
		{Name: "extra", Kind: "command", InTemplate: true},
	}
	got := webGeneralTools(tools)
	if len(got) != 2 {
		t.Fatalf("general tools = %+v, want uv and playwright", got)
	}
	names := map[string]bool{}
	for _, tool := range got {
		names[tool.Name] = true
	}
	if !names["uv"] || !names["playwright"] {
		t.Errorf("general tools = %+v, want manifest tools including MCP binary", got)
	}
	if names["gopls"] || names["extra"] {
		t.Errorf("template-only commands leaked into general tools: %+v", got)
	}
}

func TestWebFormattersCatalog(t *testing.T) {
	got := webFileFormatters(t.TempDir())
	if len(got) != len(webFormatterCatalog) {
		t.Fatalf("formatters len = %d, want %d", len(got), len(webFormatterCatalog))
	}
	for _, f := range got {
		if f.ID == "" || f.Command == "" || f.Languages == "" {
			t.Errorf("incomplete formatter entry: %+v", f)
		}
		if f.Exists != (f.Path != "") {
			t.Errorf("formatter %s exists=%v path=%q inconsistent", f.ID, f.Exists, f.Path)
		}
	}
}

func TestLoadLSPPrefixedPluginID(t *testing.T) {
	patch := `- insert:
    - id: perrylink-lsp-actions
      name: dsh-lsp-actions
      config:
        servers:
          go:
            command: gopls
            args: [serve]
`
	path := filepath.Join(t.TempDir(), "cordis.patch.yml")
	if err := os.WriteFile(path, []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	servers, err := loadLSP(path)
	if err != nil {
		t.Fatalf("loadLSP: %v", err)
	}
	if len(servers) != 1 || servers[0].Name != "go" || servers[0].Command != "gopls" {
		t.Fatalf("servers = %+v, want go/gopls", servers)
	}
}

func TestLoadLSPDirectPluginEntry(t *testing.T) {
	patch := `- id: perrylink-lsp-actions
  name: dsh-lsp-actions
  config:
    servers:
      python:
        command: pyright-langserver
        args: ["--stdio"]
`
	path := filepath.Join(t.TempDir(), "cordis.patch.yml")
	if err := os.WriteFile(path, []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	servers, err := loadLSP(path)
	if err != nil {
		t.Fatalf("loadLSP: %v", err)
	}
	if len(servers) != 1 || servers[0].Name != "python" || len(servers[0].Args) != 1 {
		t.Fatalf("servers = %+v, want python with one arg", servers)
	}
}

func TestWebHandlerCheckValidation(t *testing.T) {
	h := newWebHandler(t.TempDir(), time.Second)

	post := func(body, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/api/check", strings.NewReader(body))
		req.Host = "127.0.0.1:8090"
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := post(`{"kind":"mcp"}`, "http://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin check code = %d, want 403", rec.Code)
	}
	if rec := post(`{"kind":"mcp"}`, "http://127.0.0.1:8090"); rec.Code == http.StatusForbidden {
		t.Errorf("same-origin check unexpectedly forbidden")
	}
	if rec := post(`{bad`, "http://127.0.0.1:8090"); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed JSON code = %d, want 400", rec.Code)
	}
	if rec := post(`{"kind":"unknown"}`, "http://127.0.0.1:8090"); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown kind code = %d, want 400", rec.Code)
	}
	if rec := post(`{"kind":"tool","id":"nope"}`, "http://127.0.0.1:8090"); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown tool check code = %d, want 400", rec.Code)
	}
	if rec := post(`{"kind":"agent_tool","agent":"unknown","id":"vision-lite"}`, "http://127.0.0.1:8090"); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown agent check code = %d, want 400", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/api/check", nil)
	req.Host = "127.0.0.1:8090"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/check code = %d, want 405", rec.Code)
	}
}

func TestWebOverviewJSON(t *testing.T) {
	h := newWebHandler(t.TempDir(), time.Second)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/api/overview", nil)
	req.Host = "127.0.0.1:8090"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview code = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("content-type = %q, want application/json", ct)
	}
	var ov webOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatalf("overview JSON: %v", err)
	}
	if ov.Core.Binary.Version == "" {
		t.Errorf("binary version is empty")
	}
	if ov.Core.Mode == "" {
		t.Errorf("mode is empty")
	}
	if ov.Global.Tools == nil {
		t.Errorf("tools should be an empty JSON array, not nil")
	}
	if len(ov.Agents) != 1 || ov.Agents[0].ID != "dsh" {
		t.Fatalf("agents = %+v, want single DSH tab", ov.Agents)
	}
	if ov.Global.Lsp == nil {
		t.Errorf("global LSP should be an empty JSON array, not nil")
	}
	if ov.Global.Formatters == nil {
		t.Errorf("global formatters should be an empty JSON array, not nil")
	}
	dsh := ov.Agents[0]
	if dsh.Mcp == nil || dsh.ToolChecks == nil {
		t.Errorf("agent MCP and checks should be empty JSON arrays, not nil")
	}
	if dsh.Skills.Items == nil {
		t.Errorf("DSH skills items should be an empty JSON array, not nil")
	}
}

func TestCmdWebRejectsUnsafeArguments(t *testing.T) {
	if err := cmdWeb(t.TempDir(), []string{"--host", "0.0.0.0"}); err == nil {
		t.Errorf("non-loopback host should be rejected")
	}
	if err := cmdWeb(t.TempDir(), []string{"--port", "70000"}); err == nil {
		t.Errorf("invalid port should be rejected")
	}
	if err := cmdWeb(t.TempDir(), []string{"extra"}); err == nil {
		t.Errorf("positional argument should be rejected")
	}
}

func TestWebCheckStatusAndList(t *testing.T) {
	if got := webCheckStatus(nil); got != "ok" {
		t.Errorf("nil status = %q, want ok", got)
	}
	if got := webCheckStatus(errors.New("таймаут 5s")); got != "timeout" {
		t.Errorf("timeout status = %q, want timeout", got)
	}
	if got := webCheckStatus(errors.New("boom")); got != "failed" {
		t.Errorf("failure status = %q, want failed", got)
	}
	targets := []webCheckTarget{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	results := runCheckList(targets, func(t webCheckTarget, _ time.Duration) webCheckResult {
		return webCheckResult{ID: t.ID, Status: "ok"}
	})
	if len(results) != len(targets) {
		t.Fatalf("results len = %d, want %d", len(results), len(targets))
	}
	for i, r := range results {
		if r.ID != targets[i].ID {
			t.Errorf("result[%d] = %q, want %q", i, r.ID, targets[i].ID)
		}
	}
}
