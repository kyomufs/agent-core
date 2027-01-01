package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// lspServer — запись из config.servers плагина dsh-lsp-actions.
type lspServer struct {
	Name    string
	Command string
	Args    []string
}

func loadLSP(path string) ([]lspServer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ops []map[string]any
	if err := yaml.Unmarshal(raw, &ops); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, op := range ops {
		if servers, ok := lspServersFromEntry(op); ok {
			return servers, nil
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
			if servers, ok := lspServersFromEntry(entry); ok {
				return servers, nil
			}
		}
	}
	return nil, nil
}

func lspServersFromEntry(entry map[string]any) ([]lspServer, bool) {
	name := fmt.Sprint(entry["name"])
	id := fmt.Sprint(entry["id"])
	if name != "dsh-lsp-actions" && !strings.HasSuffix(id, "-lsp-actions") {
		return nil, false
	}
	cfg, ok := entry["config"].(map[string]any)
	if !ok {
		return nil, false
	}
	servers, ok := cfg["servers"].(map[string]any)
	if !ok {
		return nil, false
	}
	out := make([]lspServer, 0, len(servers))
	for name, raw := range servers {
		spec, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		command, _ := spec["command"].(string)
		if command == "" {
			continue
		}
		s := lspServer{Name: name, Command: command}
		if list, ok := spec["args"].([]any); ok {
			for _, a := range list {
				s.Args = append(s.Args, fmt.Sprint(a))
			}
		}
		out = append(out, s)
	}
	return out, true
}

// checkLSP поднимает сервер и ждёт InitializeResult: этого достаточно, чтобы
// отличить рабочий бинарь от обёртки, которая падает на старте.
func checkLSP(root string, s lspServer, timeout time.Duration) (string, time.Duration, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, s.Command, s.Args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+pathWithTools(root))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", 0, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", 0, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", 0, err
	}

	var info string
	var runErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		br := bufio.NewReader(stdout)
		init := map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "initialize",
			"params": map[string]any{
				"processId":    nil,
				"rootUri":      nil,
				"capabilities": map[string]any{},
			},
		}
		if err := writeLSP(stdin, init); err != nil {
			runErr = err
			return
		}
		msg, err := readLSPID(br, 1)
		if err != nil {
			runErr = err
			return
		}
		var res struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		}
		_ = json.Unmarshal(msg, &res)
		info = res.ServerInfo.Name
		_ = writeLSP(stdin, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "shutdown", "params": nil})
		_ = writeLSP(stdin, map[string]any{"jsonrpc": "2.0", "method": "exit"})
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
	return info, time.Since(start), runErr
}

func writeLSP(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

func readLSPID(r *bufio.Reader, id int) (json.RawMessage, error) {
	for {
		length := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
				n, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil {
					return nil, err
				}
				length = n
			}
		}
		if length < 0 {
			return nil, fmt.Errorf("ответ без Content-Length")
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(buf, &m); err != nil {
			return nil, err
		}
		if len(m.ID) == 0 || string(m.ID) == "null" || string(m.ID) != strconv.Itoa(id) {
			continue
		}
		if m.Error != nil {
			return nil, fmt.Errorf("%d %s", m.Error.Code, m.Error.Message)
		}
		return m.Result, nil
	}
}
