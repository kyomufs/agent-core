package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

func TestWebUISeparateTabs(t *testing.T) {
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
		`id="tab-core"`,
		`data-tab="core"`,
		`id="tab-dsh"`,
		`data-tab="dsh"`,
		`id="panel-core"`,
		`id="panel-dsh"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index missing %s", want)
		}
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
	if ov.Agent.Skills.Items == nil {
		t.Errorf("skills items should be an empty JSON array, not nil")
	}
	if ov.Core.Tools == nil {
		t.Errorf("tools should be an empty JSON array, not nil")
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
