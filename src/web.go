package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// web — встроенная локальная панель. Она только читает состояние; тяжёлые
// проверки (MCP/LSP/инструменты) запускаются по кнопке и не меняют файлы.
//
//go:embed webui/index.html webui/style.css webui/app.js
var webUI embed.FS

const (
	defaultWebHost      = "127.0.0.1"
	defaultWebPort      = 8090
	defaultWebTimeout   = 20 * time.Second
	maxWebRequestBytes  = 1 << 20
	maxConcurrentChecks = 4
	webMaxCheckTimeout  = 2 * time.Minute
	webMinCheckTimeout  = 500 * time.Millisecond
)

type webOverview struct {
	GeneratedAt string        `json:"generated_at"`
	Root        string        `json:"root"`
	Core        webCore       `json:"core"`
	Global      webGlobal     `json:"global"`
	Agents      []webAgentTab `json:"agents"`
	Warnings    []string      `json:"warnings,omitempty"`
}

type webCore struct {
	Binary     webBinary  `json:"binary"`
	Mode       string     `json:"mode"`
	Paths      webPaths   `json:"paths"`
	Components []planItem `json:"components"`
	Summary    webSummary `json:"summary"`
	Lock       webLock    `json:"lock"`
}

type webGlobal struct {
	Tools      []toolInfo       `json:"tools"`
	Lsp        []webCheckTarget `json:"lsp"`
	Formatters []webFormatter   `json:"formatters"`
	Services   []webService     `json:"services"`
	Skills     webSkills        `json:"skills"`
	AgentsFile webAgentsFile    `json:"agents_file"`
}

type webSummary struct {
	OK      int `json:"ok"`
	Drift   int `json:"drift"`
	Missing int `json:"missing"`
	Changes int `json:"changes"`
}

type webBinary struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
	Go      string `json:"go"`
	Path    string `json:"path"`
}

type webPaths struct {
	Config           string `json:"config"`
	Data             string `json:"data"`
	State            string `json:"state"`
	Cache            string `json:"cache"`
	DSHHome          string `json:"dsh_home"`
	Manifest         string `json:"manifest"`
	Lock             string `json:"lock"`
	Profile          string `json:"profile"`
	TemplateManifest string `json:"template_manifest"`
	TemplatePatch    string `json:"template_patch"`
	LiveManifest     string `json:"live_manifest"`
	LivePatch        string `json:"live_patch"`
	EnvFile          string `json:"env_file"`
	SkillsDir        string `json:"skills_dir"`
	LiveSkills       string `json:"live_skills"`
	AgentsFile       string `json:"agents_file"`
	LiveAgents       string `json:"live_agents"`
}

type webLock struct {
	Present      bool       `json:"present"`
	Generated    string     `json:"generated,omitempty"`
	Tools        int        `json:"tools"`
	ProfileFiles int        `json:"profile_files"`
	Audit        []auditRow `json:"audit"`
	Drift        int        `json:"drift"`
	Error        string     `json:"error,omitempty"`
}

type webAgentTab struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Profile     webProfile       `json:"profile"`
	Mcp         []webCheckTarget `json:"mcp"`
	ToolChecks  []webCheckTarget `json:"tool_checks"`
	Home        webHome          `json:"home"`
}

type webProfile struct {
	Deployed     bool            `json:"deployed"`
	TemplatePath string          `json:"template_path"`
	LivePath     string          `json:"live_path"`
	PatchState   string          `json:"patch_state"`
	PatchCode    string          `json:"patch_code"`
	InSync       bool            `json:"in_sync"`
	Dependencies []webDependency `json:"dependencies"`
	Bundles      []webBundle     `json:"bundles"`
}

type webDependency struct {
	Name     string `json:"name"`
	Live     string `json:"live"`
	Template string `json:"template"`
	Status   string `json:"status"`
}

type webBundle struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type webCheckTarget struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Command   string `json:"command,omitempty"`
	ArgsCount int    `json:"args_count,omitempty"`
	Path      string `json:"path,omitempty"`
	Manager   string `json:"manager,omitempty"`
	Available bool   `json:"available,omitempty"`
}

type webFormatter struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Languages string `json:"languages"`
	Command   string `json:"command"`
	Path      string `json:"path,omitempty"`
	Manager   string `json:"manager,omitempty"`
	Exists    bool   `json:"exists"`
}

// webService — общий внешний сервис, не привязанный к агенту. Сейчас это
// SearXNG и Crawl4AI из связки web-stack; адреса берутся из живого патча.
type webService struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url"`
	Source      string `json:"source,omitempty"`
}

type webSkills struct {
	Count    int        `json:"count"`
	Path     string     `json:"path"`
	LivePath string     `json:"live_path"`
	State    string     `json:"state"`
	Items    []webSkill `json:"items"`
	Error    string     `json:"error,omitempty"`
}

type webSkill struct {
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	Path  string `json:"path"`
}

type webAgentsFile struct {
	Path     string `json:"path"`
	LivePath string `json:"live_path"`
	State    string `json:"state"`
	Exists   bool   `json:"exists"`
	Size     int64  `json:"size"`
}

type webHome struct {
	Path        string `json:"path"`
	Exists      bool   `json:"exists"`
	Sessions    int    `json:"sessions"`
	Storages    int    `json:"storages"`
	Attachments int    `json:"attachments"`
}

type webCheckRequest struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Agent     string `json:"agent,omitempty"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

type webCheckResult struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Status     string `json:"status"`
	Tools      int    `json:"tools,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Detail     string `json:"detail,omitempty"`
	Error      string `json:"error,omitempty"`
}

type webCheckResponse struct {
	GeneratedAt string           `json:"generated_at"`
	Results     []webCheckResult `json:"results"`
	OK          int              `json:"ok"`
	Failed      int              `json:"failed"`
}

// cmdWeb запускает локальную веб-панель. Слушаем только loopback: панель
// показывает пути и ошибки проверок, выставлять её в сеть нельзя.
func cmdWeb(root string, args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	host := fs.String("host", defaultWebHost, "loopback-адрес для прослушивания")
	port := fs.Int("port", defaultWebPort, "порт (0 — выбрать свободный)")
	timeout := fs.Duration("check-timeout", defaultWebTimeout, "таймаут одной активной проверки")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("web не принимает позиционных аргументов")
	}
	if !webLoopbackHost(*host) {
		return fmt.Errorf("web слушает только loopback-адрес (127.0.0.1, ::1 или localhost), получено %q", *host)
	}
	if *port < 0 || *port > 65535 {
		return fmt.Errorf("некорректный порт: %d", *port)
	}
	if *timeout < webMinCheckTimeout {
		*timeout = webMinCheckTimeout
	}
	if *timeout > webMaxCheckTimeout {
		*timeout = webMaxCheckTimeout
	}

	addr := net.JoinHostPort(*host, strconv.Itoa(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("не удалось занять %s: %w", addr, err)
	}
	defer ln.Close()

	handler := newWebHandler(root, *timeout)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	info("веб-панель: http://%s", webURL(ln.Addr().String()))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		err := <-errCh
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func webURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + port
}

type webServer struct {
	root       string
	timeout    time.Duration
	overviewMu sync.Mutex
}

func newWebHandler(root string, timeout time.Duration) http.Handler {
	if timeout <= 0 {
		timeout = defaultWebTimeout
	}
	s := &webServer{root: root, timeout: timeout}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleFile("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /assets/style.css", s.handleFile("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /assets/app.js", s.handleFile("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/overview", s.handleOverview)
	mux.HandleFunc("POST /api/check", s.handleCheck)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "root": s.root})
	})
	return s.localOnly(mux)
}

func (s *webServer) localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !webLoopbackHost(r.Host) {
			writeJSONError(w, http.StatusForbidden, "доступ разрешён только с loopback-адреса")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *webServer) handleFile(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := webUI.ReadFile("webui/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	}
}

func (s *webServer) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "только GET")
		return
	}
	s.overviewMu.Lock()
	ov := buildWebOverview(s.root)
	s.overviewMu.Unlock()
	writeJSON(w, http.StatusOK, ov)
}

func (s *webServer) handleCheck(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host != r.Host {
			writeJSONError(w, http.StatusForbidden, "запрос с чужого Origin")
			return
		}
	}
	body := http.MaxBytesReader(w, r.Body, maxWebRequestBytes)
	var req webCheckRequest
	dec := json.NewDecoder(body)
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "некорректный JSON: "+err.Error())
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSONError(w, http.StatusBadRequest, "ожидался один JSON-объект")
		return
	}
	resp, code, err := runWebChecks(s.root, req, s.timeout)
	if err != nil {
		writeJSONError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func webLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	} else {
		host = strings.Trim(hostport, "[]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func buildWebOverview(root string) webOverview {
	ov := webOverview{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Root:        root,
	}
	ov.Core.Binary = webBinaryInfo()
	l := layoutFor(root)
	ov.Core.Mode = "XDG"
	if l.Legacy {
		ov.Core.Mode = "legacy (--root/AGENT_HOME)"
	}
	ov.Core.Paths = webPaths{
		Config:           l.Config,
		Data:             l.Data,
		State:            l.State,
		Cache:            l.Cache,
		DSHHome:          l.home(),
		Manifest:         l.manifest(),
		Lock:             l.lock(),
		Profile:          l.profile(),
		TemplateManifest: l.templateManifest(),
		TemplatePatch:    l.templatePatch(),
		LiveManifest:     l.liveManifest(),
		LivePatch:        l.livePatch(),
		EnvFile:          l.envFile(),
		SkillsDir:        l.skillsDir(),
		LiveSkills:       l.liveSkills(),
		AgentsFile:       l.agentsFile(),
		LiveAgents:       l.liveAgents(),
	}

	warn := func(format string, args ...any) {
		ov.Warnings = append(ov.Warnings, fmt.Sprintf(format, args...))
	}

	ov.Core.Components = statusItems(root)
	if ov.Core.Components == nil {
		ov.Core.Components = []planItem{}
	}
	for _, it := range ov.Core.Components {
		switch it.State {
		case "ok":
			ov.Core.Summary.OK++
		case "DRIFT":
			ov.Core.Summary.Drift++
		case "MISSING":
			ov.Core.Summary.Missing++
		}
		if it.Action != "" {
			ov.Core.Summary.Changes++
		}
	}

	tools, err := inspectTools(root)
	if err != nil {
		warn("инструменты: %v", err)
		ov.Global.Tools = []toolInfo{}
	} else {
		ov.Global.Tools = webGeneralTools(tools)
	}

	lsp, err := webLspTargets(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			warn("LSP: %v", err)
		}
	}
	if lsp == nil {
		lsp = []webCheckTarget{}
	}
	ov.Global.Lsp = lsp
	ov.Global.Formatters = webFileFormatters(root)
	services, err := webSharedServices(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			warn("общие сервисы: %v", err)
		}
	}
	if services == nil {
		services = []webService{}
	}
	ov.Global.Services = services
	ov.Global.Skills = webSkillsData(root)
	ov.Global.AgentsFile = webAgentsData(root)

	lock, lockErr := loadLock(root)
	ov.Core.Lock.Audit = []auditRow{}
	if lockErr != nil {
		if !errors.Is(lockErr, os.ErrNotExist) {
			ov.Core.Lock.Error = lockErr.Error()
		}
	} else {
		ov.Core.Lock.Present = true
		ov.Core.Lock.Generated = lock.Generated
		ov.Core.Lock.Tools = len(lock.Tools)
		ov.Core.Lock.ProfileFiles = len(lock.Profile)
		rows, drift := auditRowsFor(root, lock)
		if rows == nil {
			rows = []auditRow{}
		}
		ov.Core.Lock.Audit = rows
		ov.Core.Lock.Drift = drift
	}

	ov.Agents = buildWebAgentTabs(root, &ov, warn)
	if ov.Warnings == nil {
		ov.Warnings = []string{}
	}
	return ov
}

// buildWebAgentTabs собирает вкладки агентов. Сейчас настроен только DSH;
// новые агенты добавляются сюда, а UI строит вкладки по этому массиву.
func buildWebAgentTabs(root string, ov *webOverview, warn func(string, ...any)) []webAgentTab {
	profile, err := webProfileData(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		warn("профиль DSH: %v", err)
	}
	if profile.PatchCode != "" && profile.PatchCode != "same" && profile.PatchCode != "missing" {
		ov.Core.Summary.Changes++
	}

	mcp, err := webMcpTargets(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			warn("DSH MCP: %v", err)
		}
	}
	if mcp == nil {
		mcp = []webCheckTarget{}
	}

	return []webAgentTab{{
		ID:          "dsh",
		Name:        "DSH",
		Description: "Только DeepSeek Harness: профиль, плагины, MCP-подключения и его дом",
		Profile:     profile,
		Mcp:         mcp,
		ToolChecks:  webAgentToolChecks("dsh"),
		Home:        webHomeData(root),
	}}
}

// webGeneralTools — инвентарь установленных программ из манифеста. MCP-флаг
// означает способ подключения в DSH, а не отдельный склад: сам бинарник
// остаётся общим инструментом и должен быть виден вместе с путём. Команды из
// шаблона вне манифеста (LSP и прочие зависимости конфигурации DSH) сюда не
// попадают — для LSP есть отдельная секция.
func webGeneralTools(tools []toolInfo) []toolInfo {
	out := make([]toolInfo, 0, len(tools))
	for _, t := range tools {
		if !t.InManifest {
			continue
		}
		out = append(out, t)
	}
	return out
}

// webFormatterCatalog — известные форматтеры, которые не привязаны к DSH.
// Наличие проверяется по тому же PATH, что и у инструментов agent-core.
var webFormatterCatalog = []webFormatter{
	{ID: "gofmt", Name: "gofmt", Languages: "Go", Command: "gofmt"},
	{ID: "ruff", Name: "Ruff", Languages: "Python", Command: "ruff"},
	{ID: "prettier", Name: "Prettier", Languages: "JS/TS, JSON, CSS, HTML, Markdown", Command: "prettier"},
	{ID: "shfmt", Name: "shfmt", Languages: "Shell", Command: "shfmt"},
	{ID: "clang-format", Name: "clang-format", Languages: "C / C++", Command: "clang-format"},
	{ID: "rustfmt", Name: "rustfmt", Languages: "Rust", Command: "rustfmt"},
	{ID: "stylua", Name: "StyLua", Languages: "Lua", Command: "stylua"},
}

// webSharedServices читает общие внешние сервисы из связки web-stack в живом
// патче DSH. Это именно сервисы, а не MCP-подключения: тот же SearXNG или
// Crawl4AI можно использовать из любого агента.
func webSharedServices(root string) ([]webService, error) {
	raw, err := os.ReadFile(layoutFor(root).livePatch())
	if err != nil {
		return nil, err
	}
	return parseSharedServices(raw)
}

func parseSharedServices(raw []byte) ([]webService, error) {
	var ops []map[string]any
	if err := yaml.Unmarshal(raw, &ops); err != nil {
		return nil, err
	}
	var config map[string]any
	for _, op := range ops {
		if cfg, ok := webStackConfigFromEntry(op); ok {
			config = cfg
			break
		}
		inserts, ok := op["insert"].([]any)
		if !ok {
			continue
		}
		for _, item := range inserts {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if cfg, ok := webStackConfigFromEntry(entry); ok {
				config = cfg
				break
			}
		}
		if config != nil {
			break
		}
	}
	if config == nil {
		return []webService{}, nil
	}
	out := []webService{}
	if v := configURL(config, "searxngURL"); v != "" {
		out = append(out, webService{
			ID:          "searxng",
			Name:        "SearXNG",
			Description: "Поиск ссылок через локальный метапоиск",
			URL:         v,
			Source:      "web-stack",
		})
	}
	if v := configURL(config, "crawl4aiURL"); v != "" {
		out = append(out, webService{
			ID:          "crawl4ai",
			Name:        "Crawl4AI",
			Description: "Чтение веб-страниц в Markdown, включая JS",
			URL:         v,
			Source:      "web-stack",
		})
	}
	return out, nil
}

func webStackConfigFromEntry(entry map[string]any) (map[string]any, bool) {
	if entry == nil {
		return nil, false
	}
	id, _ := entry["id"].(string)
	name, _ := entry["name"].(string)
	if strings.TrimSpace(id) != "web-stack" && strings.TrimSpace(name) != "dsh-web-stack" {
		return nil, false
	}
	cfg, ok := entry["config"].(map[string]any)
	return cfg, ok
}

func configURL(config map[string]any, key string) string {
	v, _ := config[key].(string)
	return strings.TrimSpace(v)
}

// webFileFormatters возвращает каталог с фактическим наличием команды.
func webFileFormatters(root string) []webFormatter {
	out := make([]webFormatter, 0, len(webFormatterCatalog))
	for _, f := range webFormatterCatalog {
		if p, ok := findInPath(root, f.Command); ok {
			f.Path = p
			f.Manager = managerForPath(root, p)
			f.Exists = true
		}
		out = append(out, f)
	}
	return out
}

func webAgentToolChecks(agentID string) []webCheckTarget {
	switch strings.ToLower(strings.TrimSpace(agentID)) {
	case "", "dsh":
		return []webCheckTarget{{ID: "vision-lite", Name: "vision-lite"}}
	default:
		return []webCheckTarget{}
	}
}

func webAgentPatchPath(root, agentID string) (string, error) {
	if strings.TrimSpace(agentID) == "" {
		agentID = "dsh"
	}
	switch strings.ToLower(strings.TrimSpace(agentID)) {
	case "dsh":
		return layoutFor(root).livePatch(), nil
	default:
		return "", fmt.Errorf("агент %q не настроен", agentID)
	}
}

func webBinaryInfo() webBinary {
	path, _ := os.Executable()
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return webBinary{
		Version: version,
		Commit:  buildCommit,
		Date:    buildDate,
		Go:      runtime.Version(),
		Path:    path,
	}
}

func webProfileData(root string) (webProfile, error) {
	l := layoutFor(root)
	p := webProfile{
		TemplatePath: l.templateManifest(),
		LivePath:     l.liveManifest(),
		Dependencies: []webDependency{},
		Bundles:      []webBundle{},
	}
	tpl, err := loadJSON(p.TemplatePath)
	if err != nil {
		return p, err
	}
	live, liveErr := loadJSON(p.LivePath)
	if liveErr != nil && !errors.Is(liveErr, os.ErrNotExist) {
		return p, liveErr
	}
	p.Deployed = liveErr == nil

	td := depsOf(tpl)
	ld := depsOf(live)
	names := map[string]bool{}
	for n := range td {
		names[n] = true
	}
	for n := range ld {
		names[n] = true
	}
	sortedNames := make([]string, 0, len(names))
	for n := range names {
		sortedNames = append(sortedNames, n)
	}
	sort.Strings(sortedNames)
	for _, n := range sortedNames {
		tv, tok := td[n]
		lv, lok := ld[n]
		status := "ok"
		switch {
		case !p.Deployed || !lok:
			status = "missing_in_live"
		case !tok:
			status = "extra_in_live"
		case lv != tv:
			status = "version_drift"
		}
		p.Dependencies = append(p.Dependencies, webDependency{
			Name: n, Live: lv, Template: tv, Status: status,
		})
	}

	tb := bundlesOf(tpl)
	lb := bundlesOf(live)
	tbSet := map[string]bool{}
	lbSet := map[string]bool{}
	for _, b := range tb {
		tbSet[b] = true
	}
	for _, b := range lb {
		lbSet[b] = true
	}
	bNames := map[string]bool{}
	for b := range tbSet {
		bNames[b] = true
	}
	for b := range lbSet {
		bNames[b] = true
	}
	sortedBundles := make([]string, 0, len(bNames))
	for b := range bNames {
		sortedBundles = append(sortedBundles, b)
	}
	sort.Strings(sortedBundles)
	for _, b := range sortedBundles {
		status := "ok"
		switch {
		case !p.Deployed || !lbSet[b]:
			status = "missing_in_live"
		case !tbSet[b]:
			status = "extra_in_live"
		}
		p.Bundles = append(p.Bundles, webBundle{Name: b, Status: status})
	}

	state, err := classifyPatch(root)
	if err != nil {
		return p, err
	}
	p.PatchState = patchStateName(state)
	switch state {
	case patchMissing:
		p.PatchCode = "missing"
	case patchSame:
		p.PatchCode = "same"
	case patchStale:
		p.PatchCode = "stale"
	default:
		p.PatchCode = "foreign"
	}
	p.InSync = p.Deployed && state == patchSame
	for _, d := range p.Dependencies {
		if d.Status != "ok" {
			p.InSync = false
		}
	}
	for _, b := range p.Bundles {
		if b.Status != "ok" {
			p.InSync = false
		}
	}
	return p, nil
}

func webMcpTargets(root string) ([]webCheckTarget, error) {
	servers, err := loadMCP(layoutFor(root).livePatch())
	if err != nil {
		return nil, err
	}
	out := make([]webCheckTarget, 0, len(servers))
	for _, s := range servers {
		out = append(out, webCheckTarget{
			ID:        s.ID,
			Name:      s.Name,
			Command:   s.Command,
			ArgsCount: len(s.Args),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func webLspTargets(root string) ([]webCheckTarget, error) {
	servers, err := loadLSP(layoutFor(root).livePatch())
	if err != nil {
		return nil, err
	}
	out := make([]webCheckTarget, 0, len(servers))
	for _, s := range servers {
		target := webCheckTarget{
			ID:        s.Name,
			Name:      s.Name,
			Command:   s.Command,
			ArgsCount: len(s.Args),
		}
		if p, ok := findInPath(root, s.Command); ok {
			target.Path = p
			target.Manager = managerForPath(root, p)
			target.Available = true
		}
		out = append(out, target)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func webSkillsData(root string) webSkills {
	l := layoutFor(root)
	dir := l.skillsDir()
	out := webSkills{
		Path:     dir,
		LivePath: l.liveSkills(),
		State:    webLinkState(dir, l.liveSkills()),
		Items:    []webSkill{},
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			out.Error = err.Error()
		}
		return out
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
			continue
		}
		item := webSkill{Name: e.Name(), Path: p}
		if e.Type()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(p); err == nil {
				group := filepath.Base(filepath.Dir(target))
				if group != "." && group != string(filepath.Separator) {
					item.Group = group
				}
			}
		}
		out.Items = append(out.Items, item)
	}
	sort.Slice(out.Items, func(i, j int) bool {
		if out.Items[i].Group != out.Items[j].Group {
			return out.Items[i].Group < out.Items[j].Group
		}
		return out.Items[i].Name < out.Items[j].Name
	})
	out.Count = len(out.Items)
	return out
}

func webAgentsData(root string) webAgentsFile {
	l := layoutFor(root)
	p := l.agentsFile()
	live := l.liveAgents()
	out := webAgentsFile{
		Path:     p,
		LivePath: live,
		State:    webLinkState(p, live),
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		out.Exists = true
		out.Size = st.Size()
	}
	return out
}

func webHomeData(root string) webHome {
	l := layoutFor(root)
	home := l.home()
	_, err := os.Stat(home)
	return webHome{
		Path:        home,
		Exists:      err == nil,
		Sessions:    webCountDir(filepath.Join(home, "sessions")),
		Storages:    webCountDir(filepath.Join(home, "storages")),
		Attachments: webCountDir(filepath.Join(home, "attachments")),
	}
}

func webCountDir(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	return len(entries)
}

func webLinkState(target, link string) string {
	targetClean := filepath.Clean(target)
	linkClean := filepath.Clean(link)
	if targetClean == linkClean {
		if _, err := os.Stat(targetClean); err == nil {
			return "inline"
		}
		return "missing"
	}
	st, err := os.Lstat(linkClean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "missing"
		}
		return "unreadable"
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return "not-a-link"
	}
	dest, err := os.Readlink(linkClean)
	if err != nil || dest == "" {
		return "broken"
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(linkClean), dest)
	}
	destAbs, _ := filepath.Abs(dest)
	targetAbs, _ := filepath.Abs(targetClean)
	want, wantErr := filepath.EvalSymlinks(targetAbs)
	got, gotErr := filepath.EvalSymlinks(destAbs)
	if wantErr == nil && gotErr == nil && want == got {
		return "linked"
	}
	if filepath.Clean(destAbs) == filepath.Clean(targetAbs) {
		return "linked"
	}
	return "broken"
}

func runWebChecks(root string, req webCheckRequest, defaultTimeout time.Duration) (webCheckResponse, int, error) {
	if defaultTimeout <= 0 {
		defaultTimeout = defaultWebTimeout
	}
	timeout := defaultTimeout
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	if timeout < webMinCheckTimeout {
		timeout = webMinCheckTimeout
	}
	if timeout > webMaxCheckTimeout {
		timeout = webMaxCheckTimeout
	}
	resp := webCheckResponse{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Results:     []webCheckResult{},
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	id := strings.TrimSpace(req.ID)
	agentID := strings.TrimSpace(req.Agent)
	switch kind {
	case "mcp":
		patchPath, err := webAgentPatchPath(root, agentID)
		if err != nil {
			return resp, http.StatusBadRequest, err
		}
		servers, err := loadMCP(patchPath)
		if err != nil {
			return resp, http.StatusInternalServerError, fmt.Errorf("не удалось прочитать MCP: %w", err)
		}
		if id != "" {
			filtered := servers[:0]
			for _, s := range servers {
				if s.ID == id {
					filtered = append(filtered, s)
				}
			}
			servers = filtered
		}
		if len(servers) == 0 {
			if id != "" {
				return resp, http.StatusBadRequest, fmt.Errorf("MCP-сервер %q не найден", id)
			}
			return resp, http.StatusBadRequest, fmt.Errorf("MCP-серверы не настроены")
		}
		targets := make([]webCheckTarget, 0, len(servers))
		for _, s := range servers {
			targets = append(targets, webCheckTarget{ID: s.ID, Name: s.Name, Command: s.Command})
		}
		resp.Results = runCheckList(targets, func(t webCheckTarget, _ time.Duration) webCheckResult {
			var s mcpServer
			for _, candidate := range servers {
				if candidate.ID == t.ID {
					s = candidate
					break
				}
			}
			start := time.Now()
			tools, _, err := checkMCP(root, s, timeout)
			res := webCheckResult{Kind: "mcp", ID: s.ID, Name: s.Name, Tools: tools}
			if err != nil {
				res.Status = webCheckStatus(err)
				res.Error = err.Error()
			} else {
				res.Status = "ok"
			}
			res.DurationMS = time.Since(start).Milliseconds()
			return res
		})
	case "lsp":
		patchPath, err := webAgentPatchPath(root, agentID)
		if err != nil {
			return resp, http.StatusBadRequest, err
		}
		servers, err := loadLSP(patchPath)
		if err != nil {
			return resp, http.StatusInternalServerError, fmt.Errorf("не удалось прочитать LSP: %w", err)
		}
		if id != "" {
			filtered := servers[:0]
			for _, s := range servers {
				if s.Name == id {
					filtered = append(filtered, s)
				}
			}
			servers = filtered
		}
		if len(servers) == 0 {
			if id != "" {
				return resp, http.StatusBadRequest, fmt.Errorf("LSP-сервер %q не найден", id)
			}
			return resp, http.StatusBadRequest, fmt.Errorf("LSP-серверы не настроены")
		}
		targets := make([]webCheckTarget, 0, len(servers))
		for _, s := range servers {
			targets = append(targets, webCheckTarget{ID: s.Name, Name: s.Name, Command: s.Command})
		}
		resp.Results = runCheckList(targets, func(t webCheckTarget, _ time.Duration) webCheckResult {
			var s lspServer
			for _, candidate := range servers {
				if candidate.Name == t.ID {
					s = candidate
					break
				}
			}
			start := time.Now()
			detail, _, err := checkLSP(root, s, timeout)
			res := webCheckResult{Kind: "lsp", ID: s.Name, Name: s.Name, Detail: detail}
			if err != nil {
				res.Status = webCheckStatus(err)
				res.Error = err.Error()
			} else {
				res.Status = "ok"
			}
			res.DurationMS = time.Since(start).Milliseconds()
			return res
		})
	case "tool":
		all := []webCheckTarget{
			{ID: "tesseract", Name: "tesseract"},
		}
		targets := all
		if id != "" {
			targets = nil
			for _, t := range all {
				if t.ID == id {
					targets = append(targets, t)
				}
			}
			if len(targets) == 0 {
				return resp, http.StatusBadRequest, fmt.Errorf("неизвестная проверка инструмента %q", id)
			}
		}
		resp.Results = runCheckList(targets, func(t webCheckTarget, _ time.Duration) webCheckResult {
			start := time.Now()
			detail, err := checkToolDoctor(root, t.ID, timeout)
			res := webCheckResult{Kind: "tool", ID: t.ID, Name: t.Name, Detail: detail}
			if err != nil {
				res.Status = webCheckStatus(err)
				res.Error = err.Error()
			} else {
				res.Status = "ok"
			}
			res.DurationMS = time.Since(start).Milliseconds()
			return res
		})
	case "agent_tool":
		if _, err := webAgentPatchPath(root, agentID); err != nil {
			return resp, http.StatusBadRequest, err
		}
		all := webAgentToolChecks(agentID)
		targets := all
		if id != "" {
			targets = nil
			for _, t := range all {
				if t.ID == id {
					targets = append(targets, t)
				}
			}
			if len(targets) == 0 {
				return resp, http.StatusBadRequest, fmt.Errorf("неизвестная проверка инструмента %q", id)
			}
		}
		if len(targets) == 0 {
			return resp, http.StatusBadRequest, fmt.Errorf("у агента %q нет проверок инструментов", agentID)
		}
		resp.Results = runCheckList(targets, func(t webCheckTarget, _ time.Duration) webCheckResult {
			start := time.Now()
			detail, err := checkToolDoctor(root, t.ID, timeout)
			res := webCheckResult{Kind: "agent_tool", ID: t.ID, Name: t.Name, Detail: detail}
			if err != nil {
				res.Status = webCheckStatus(err)
				res.Error = err.Error()
			} else {
				res.Status = "ok"
			}
			res.DurationMS = time.Since(start).Milliseconds()
			return res
		})
	case "service":
		services, err := webSharedServices(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return resp, http.StatusBadRequest, fmt.Errorf("общие сервисы не настроены")
			}
			return resp, http.StatusInternalServerError, fmt.Errorf("не удалось прочитать общие сервисы: %w", err)
		}
		if id != "" {
			filtered := services[:0]
			for _, svc := range services {
				if svc.ID == id {
					filtered = append(filtered, svc)
				}
			}
			services = filtered
		}
		if len(services) == 0 {
			if id != "" {
				return resp, http.StatusBadRequest, fmt.Errorf("общий сервис %q не найден", id)
			}
			return resp, http.StatusBadRequest, fmt.Errorf("общие сервисы не настроены")
		}
		targets := make([]webCheckTarget, 0, len(services))
		for _, svc := range services {
			targets = append(targets, webCheckTarget{ID: svc.ID, Name: svc.Name})
		}
		resp.Results = runCheckList(targets, func(t webCheckTarget, _ time.Duration) webCheckResult {
			var svc webService
			for _, candidate := range services {
				if candidate.ID == t.ID {
					svc = candidate
					break
				}
			}
			start := time.Now()
			detail, err := checkWebService(svc, timeout)
			res := webCheckResult{Kind: "service", ID: svc.ID, Name: svc.Name, Detail: detail}
			if err != nil {
				res.Status = webCheckStatus(err)
				res.Error = err.Error()
			} else {
				res.Status = "ok"
			}
			res.DurationMS = time.Since(start).Milliseconds()
			return res
		})
	default:
		return resp, http.StatusBadRequest, fmt.Errorf("неизвестный kind %q (mcp, lsp, tool, agent_tool, service)", req.Kind)
	}

	sort.SliceStable(resp.Results, func(i, j int) bool {
		if resp.Results[i].Kind != resp.Results[j].Kind {
			return resp.Results[i].Kind < resp.Results[j].Kind
		}
		return resp.Results[i].ID < resp.Results[j].ID
	})
	for _, r := range resp.Results {
		if r.Status == "ok" {
			resp.OK++
		} else {
			resp.Failed++
		}
	}
	return resp, http.StatusOK, nil
}

func webCheckStatus(err error) string {
	if err == nil {
		return "ok"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "таймаут") || strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded") {
		return "timeout"
	}
	return "failed"
}

func checkWebService(svc webService, timeout time.Duration) (string, error) {
	endpoint := svc.URL
	if svc.ID == "crawl4ai" {
		if u, err := url.Parse(endpoint); err == nil {
			u.Path = "/health"
			u.RawQuery = ""
			endpoint = u.String()
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("некорректный адрес: %w", err)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	detail := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if resp.StatusCode >= 500 {
		return detail, fmt.Errorf("%s", detail)
	}
	return detail, nil
}

func runCheckList(targets []webCheckTarget, fn func(webCheckTarget, time.Duration) webCheckResult) []webCheckResult {
	results := make([]webCheckResult, len(targets))
	sem := make(chan struct{}, maxConcurrentChecks)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t webCheckTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = fn(t, 0)
		}(i, t)
	}
	wg.Wait()
	return results
}
