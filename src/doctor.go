package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// mcpServer — запись из cordis.patch.yml, у которой есть command.
type mcpServer struct {
	ID      string
	Name    string
	Command string
	Args    []string
}

// cmdDoctor поднимает каждый MCP-сервер, делает initialize и tools/list.
func cmdDoctor(root string, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	timeout := fs.Duration("timeout", 60*time.Second, "таймаут на один сервер")
	only := fs.String("only", "", "проверить только этот id")
	fix := fs.Bool("fix", false, "починить права и каталоги профиля")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *fix {
		if err := doctorFix(root); err != nil {
			return err
		}
	}
	type doctorRow struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		Tools  int    `json:"tools,omitempty"`
		Time   string `json:"time"`
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
		Detail string `json:"detail,omitempty"`
	}
	rows := []doctorRow{}
	if *only == "tesseract" || *only == "vision-lite" {
		start := time.Now()
		detail, err := checkToolDoctor(root, *only, *timeout)
		row := doctorRow{ID: *only, Kind: "tool", Time: time.Since(start).Round(time.Millisecond).String(), Status: "ok", Detail: detail}
		if err != nil {
			row.Status, row.Error = "FAIL", err.Error()
			rows = append(rows, row)
			if gFlags.json {
				_ = emitJSON(rows)
			} else {
				fmt.Printf("%-16s FAIL: %v\n", *only, err)
			}
			return fmt.Errorf("%s: %w", *only, err)
		}
		rows = append(rows, row)
		if gFlags.json {
			return emitJSON(rows)
		}
		fmt.Printf("%-16s ok %s\n", *only, detail)
		return nil
	}
	l := layoutFor(root)
	patch := l.livePatch()
	servers, err := loadMCP(patch)
	if err != nil {
		return err
	}
	if len(servers) == 0 {
		return fmt.Errorf("в %s нет ни одного MCP-сервера — сначала render", patch)
	}

	if !gFlags.json {
		fmt.Printf("%-16s %-6s %-8s %s\n", "ID", "TOOLS", "TIME", "STATUS")
	}
	failed := 0
	for _, s := range servers {
		if *only != "" && s.ID != *only {
			continue
		}
		tools, d, err := checkMCP(root, s, *timeout)
		row := doctorRow{ID: s.ID, Kind: "mcp", Tools: tools, Time: d.Round(time.Millisecond).String(), Status: "ok"}
		if err != nil {
			failed++
			row.Status, row.Error = "FAIL", err.Error()
			rows = append(rows, row)
			if !gFlags.json {
				fmt.Printf("%-16s %-6s %-8s FAIL: %v\n", s.ID, "-", d.Round(time.Millisecond), err)
			}
			continue
		}
		rows = append(rows, row)
		if !gFlags.json {
			fmt.Printf("%-16s %-6d %-8s ok\n", s.ID, tools, d.Round(time.Millisecond))
		}
	}
	if failed > 0 {
		if gFlags.json {
			_ = emitJSON(rows)
		}
		return fmt.Errorf("не ответили %d из %d", failed, len(servers))
	}

	if *only != "" {
		if gFlags.json {
			return emitJSON(rows)
		}
		return nil
	}
	lspServers, err := loadLSP(patch)
	if err != nil {
		return err
	}
	if len(lspServers) == 0 {
		return nil
	}
	sort.Slice(lspServers, func(i, j int) bool { return lspServers[i].Name < lspServers[j].Name })

	if !gFlags.json {
		fmt.Printf("\n%-16s %-6s %-8s %s\n", "LSP", "SERVER", "TIME", "STATUS")
	}
	lspFailed := 0
	for _, s := range lspServers {
		info, d, err := checkLSP(root, s, *timeout)
		row := doctorRow{ID: s.Name, Kind: "lsp", Time: d.Round(time.Millisecond).String(), Status: "ok"}
		if err != nil {
			lspFailed++
			row.Status, row.Error = "FAIL", err.Error()
			rows = append(rows, row)
			if !gFlags.json {
				fmt.Printf("%-16s %-6s %-8s FAIL: %v\n", s.Name, "-", d.Round(time.Millisecond), err)
			}
			continue
		}
		_ = info
		rows = append(rows, row)
		if !gFlags.json {
			fmt.Printf("%-16s %-6s %-8s ok\n", s.Name, info, d.Round(time.Millisecond))
		}
	}
	if gFlags.json {
		if err := emitJSON(rows); err != nil {
			return err
		}
	}
	if lspFailed > 0 {
		return fmt.Errorf("LSP: не ответили %d из %d", lspFailed, len(lspServers))
	}
	return nil
}

// checkToolDoctor проверяет инструменты вне MCP: OCR-бинарь и установленный
// плагин vision-lite в живом профиле.
func checkToolDoctor(root, id string, timeout time.Duration) (string, error) {
	if id == "vision-lite" {
		profile := layoutFor(root).profile()
		raw, err := os.ReadFile(filepath.Join(profile, "package.json"))
		if err != nil {
			return "", err
		}
		var pkg struct {
			Dependencies map[string]string `json:"dependencies"`
			Dsh          struct {
				Profile struct {
					Bundles []string `json:"bundles"`
				} `json:"profile"`
			} `json:"dsh"`
		}
		if err := json.Unmarshal(raw, &pkg); err != nil {
			return "", fmt.Errorf("package.json: %w", err)
		}
		if pkg.Dependencies["dsh-vision-lite"] == "" {
			return "", fmt.Errorf("в профиле нет зависимости dsh-vision-lite")
		}
		found := false
		for _, b := range pkg.Dsh.Profile.Bundles {
			if b == "dsh-vision-lite" {
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("dsh-vision-lite не включён в dsh.profile.bundles")
		}
		if _, err := os.Stat(filepath.Join(profile, "node_modules", "dsh-vision-lite", "index.js")); err != nil {
			return "", fmt.Errorf("плагин не установлен: %w", err)
		}
		ocr, err := checkTesseract(timeout)
		if err != nil {
			return "", err
		}
		return "плагин установлен; " + ocr, nil
	}
	return checkTesseract(timeout)
}

func checkTesseract(timeout time.Duration) (string, error) {
	bin, err := exec.LookPath("tesseract")
	if err != nil {
		return "", fmt.Errorf("tesseract не установлен или не найден в PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ver := exec.CommandContext(ctx, bin, "--version")
	out, err := ver.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("tesseract --version: %w: %s", err, strings.TrimSpace(string(out)))
	}
	version := strings.Split(strings.TrimSpace(string(out)), "\n")[0]
	langs := exec.CommandContext(ctx, bin, "--list-langs")
	list, err := langs.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("tesseract --list-langs: %w: %s", err, strings.TrimSpace(string(list)))
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(list), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{"eng", "rus"} {
		if !have[want] {
			return "", fmt.Errorf("tesseract: нет языка %s", want)
		}
	}
	return version + "; языки eng, rus", nil
}

func loadMCP(path string) ([]mcpServer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ops []map[string]any
	if err := yaml.Unmarshal(raw, &ops); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []mcpServer
	for _, op := range ops {
		inserts, ok := op["insert"].([]any)
		if !ok {
			continue
		}
		for _, item := range inserts {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			cfg, ok := entry["config"].(map[string]any)
			if !ok {
				continue
			}
			command, _ := cfg["command"].(string)
			if command == "" {
				continue
			}
			s := mcpServer{ID: fmt.Sprint(entry["id"]), Command: command}
			s.Name, _ = cfg["serverName"].(string)
			if list, ok := cfg["args"].([]any); ok {
				for _, a := range list {
					s.Args = append(s.Args, fmt.Sprint(a))
				}
			}
			out = append(out, s)
		}
	}
	return out, nil
}

type rpcMsg struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func checkMCP(root string, s mcpServer, timeout time.Duration) (int, time.Duration, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, s.Command, s.Args...)
	cmd.Env = append(os.Environ(), "PATH="+pathWithTools(root))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 0, 0, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, 0, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, 0, err
	}

	var tools int
	var runErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		enc := json.NewEncoder(stdin)
		dec := json.NewDecoder(stdout)
		init := map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "initialize",
			"params": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "agent-core", "version": version},
			},
		}
		if err := enc.Encode(init); err != nil {
			runErr = err
			return
		}
		if _, err := readResponse(dec, 1); err != nil {
			runErr = err
			return
		}
		enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
		if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}}); err != nil {
			runErr = err
			return
		}
		res, err := readResponse(dec, 2)
		if err != nil {
			runErr = err
			return
		}
		var out struct {
			Tools []json.RawMessage `json:"tools"`
		}
		if err := json.Unmarshal(res.Result, &out); err != nil {
			runErr = err
			return
		}
		tools = len(out.Tools)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		runErr = fmt.Errorf("таймаут %s", timeout)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	if runErr != nil && stderr.Len() > 0 {
		tail := strings.TrimSpace(stderr.String())
		if len(tail) > 300 {
			tail = tail[len(tail)-300:]
		}
		runErr = fmt.Errorf("%w: %s", runErr, tail)
	}
	return tools, time.Since(start), runErr
}

func readResponse(dec *json.Decoder, id int) (*rpcMsg, error) {
	for {
		var m rpcMsg
		if err := dec.Decode(&m); err != nil {
			return nil, err
		}
		if len(m.ID) == 0 || string(m.ID) == "null" {
			continue // уведомление
		}
		if string(m.ID) != fmt.Sprint(id) {
			continue
		}
		if m.Error != nil {
			return nil, fmt.Errorf("%d %s", m.Error.Code, m.Error.Message)
		}
		return &m, nil
	}
}

// doctorFix чинит права и каталоги профиля: env 0600, package.json 0600,
// недостающие подкаталоги home.
func doctorFix(root string) error {
	l := layoutFor(root)
	if err := ensureHomeConfigLinks(root); err != nil {
		return err
	}
	home := l.home()
	dirs := []string{"profiles", "sessions", "storages", "attachments", "dsh-market"}
	if l.Legacy {
		dirs = append(dirs, "skills")
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			return err
		}
	}
	for _, f := range []string{
		filepath.Join(home, "profile.env"),
		filepath.Join(home, "profiles", "web", "package.json"),
	} {
		if _, err := os.Stat(f); err == nil {
			if err := os.Chmod(f, 0o600); err != nil {
				return err
			}
		}
	}
	fmt.Println("doctor --fix: права и каталоги профиля в порядке")
	return nil
}
