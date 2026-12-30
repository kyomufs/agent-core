package main

import (
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// expand подставляет {root} в строках манифеста (url, env).
func expand(root, s string) string {
	return strings.ReplaceAll(s, "{root}", root)
}

func sha256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// releaseTool ставит архив релиза в tools/<name>/<version>.
// strip срезает верхние компоненты пути (clangd-linux-23.1.0/bin/clangd → bin/clangd),
// member задаёт файл внутри дерева, на который ведёт bin/<bin>.
func releaseTool(root string, t Tool) error {
	if t.Version == "" {
		return fmt.Errorf("release требует version")
	}
	l := layoutFor(root)
	dir := l.dataPath("tools", t.Name, t.Version)
	if _, err := os.Stat(filepath.Join(dir, ".unpacked")); err != nil {
		url := strings.ReplaceAll(expand(root, t.URL), "{version}", t.Version)
		if url == "" {
			return fmt.Errorf("release требует url")
		}
		cache := l.cachePath(filepath.Base(url))
		if _, err := os.Stat(cache); err != nil {
			fmt.Println("качаю", url)
			if err := download(url, cache); err != nil {
				return err
			}
		}
		if t.SHA256 != "" {
			got, err := sha256File(cache)
			if err != nil {
				return err
			}
			if got != t.SHA256 {
				return fmt.Errorf("%s: sha256 %s, ожидался %s", filepath.Base(cache), got, t.SHA256)
			}
		}
		tmp := dir + ".unpack"
		os.RemoveAll(tmp)
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return err
		}
		fmt.Println("распаковываю", filepath.Base(cache))
		var err error
		switch t.Archive {
		case "tar.gz":
			err = untarGz(cache, tmp)
		case "zip":
			err = unzip(cache, tmp)
		case "gz":
			err = gunzipFile(cache, filepath.Join(tmp, t.Bin))
		default:
			err = fmt.Errorf("неизвестный archive %q", t.Archive)
		}
		if err == nil {
			err = stripTop(tmp, t.Strip)
		}
		if err != nil {
			os.RemoveAll(tmp)
			return err
		}
		os.RemoveAll(dir)
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return err
		}
		if err := os.Rename(tmp, dir); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, ".unpacked"), []byte(t.Version), 0o644); err != nil {
			return err
		}
	}
	member := t.Member
	if member == "" {
		member = t.Bin
	}
	target := filepath.Join(dir, member)
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("после распаковки нет %s", target)
	}
	if len(t.Env) > 0 {
		wrap := filepath.Join(dir, "wrap")
		if err := os.MkdirAll(wrap, 0o755); err != nil {
			return err
		}
		var b strings.Builder
		b.WriteString("#!/bin/sh\n")
		for _, k := range sortedKeys(t.Env) {
			v := expand(root, t.Env[k])
			// PATH дополняется, а не заменяется: обёртке нужен и системный PATH.
			if k == "PATH" {
				fmt.Fprintf(&b, "export PATH=\"%s:$PATH\"\n", v)
				continue
			}
			fmt.Fprintf(&b, "export %s=%q\n", k, v)
		}
		fmt.Fprintf(&b, "exec %q \"$@\"\n", target)
		w := filepath.Join(wrap, t.Bin)
		if err := os.WriteFile(w, []byte(b.String()), 0o755); err != nil {
			return err
		}
		target = w
	}
	return link(root, l.dataPath("bin", t.Bin), target)
}

// goTool ставит пакет через go install в tools/<name>/<version>/bin.
func goTool(root, goDir string, t Tool) error {
	if goDir == "" {
		return fmt.Errorf("go-инструмент требует runtimes.go")
	}
	spec := t.Package
	if t.Version != "" {
		spec += "@" + t.Version
	}
	l := layoutFor(root)
	marker := l.dataPath("tools", t.Name, ".installed")
	dir := l.dataPath("tools", t.Name, t.Version)
	if done, _ := os.ReadFile(marker); string(done) != spec {
		binDir := filepath.Join(dir, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			return err
		}
		fmt.Println("go install", spec)
		cmd := exec.Command(filepath.Join(goDir, "bin", "go"), "install", spec)
		cmd.Dir = l.dataPath()
		cmd.Env = append(os.Environ(),
			"GOBIN="+binDir,
			"GOTOOLCHAIN=local",
			"PATH="+filepath.Join(goDir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
		if err := os.WriteFile(marker, []byte(spec), 0o644); err != nil {
			return err
		}
	}
	target := filepath.Join(dir, "bin", t.Bin)
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("после go install нет %s", target)
	}
	return link(root, l.dataPath("bin", t.Bin), target)
}

// ensureGo ставит официальный тулчейн Go в runtime/go (нужен для go install).
// goChecksum берёт sha256 архива из индекса загрузок go.dev:
// отдельного файла .sha256 сайт больше не отдаёт.
func goChecksum(ver string) (string, error) {
	resp, err := http.Get("https://go.dev/dl/?mode=json&include=all")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("go.dev/dl: %s", resp.Status)
	}
	var index []struct {
		Files []struct {
			Filename string `json:"filename"`
			SHA256   string `json:"sha256"`
		} `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&index); err != nil {
		return "", err
	}
	name := fmt.Sprintf("go%s.linux-amd64.tar.gz", ver)
	for _, rel := range index {
		for _, f := range rel.Files {
			if f.Filename == name {
				return f.SHA256, nil
			}
		}
	}
	return "", fmt.Errorf("в индексе go.dev нет %s", name)
}

func ensureGo(root, ver string) (string, error) {
	if ver == "" {
		return "", fmt.Errorf("в манифесте не задан runtimes.go")
	}
	l := layoutFor(root)
	dir := l.dataPath("runtime", "go")
	bin := filepath.Join(dir, "bin", "go")
	marker := filepath.Join(dir, ".version")
	if done, _ := os.ReadFile(marker); string(done) == ver {
		if _, err := os.Stat(bin); err == nil {
			return dir, nil
		}
	}
	archive := l.cachePath(fmt.Sprintf("go%s.linux-amd64.tar.gz", ver))
	url := fmt.Sprintf("https://go.dev/dl/go%s.linux-amd64.tar.gz", ver)
	if _, err := os.Stat(archive); err != nil {
		fmt.Println("качаю", url)
		if err := download(url, archive); err != nil {
			return "", err
		}
	}
	want, err := goChecksum(ver)
	if err != nil {
		return "", err
	}
	got, err := sha256File(archive)
	if err != nil {
		return "", err
	}
	if got != want {
		os.Remove(archive)
		return "", fmt.Errorf("go%s: sha256 %s, ожидался %q", ver, got, want)
	}
	tmp := dir + ".unpack"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", err
	}
	if err := untarGz(archive, tmp); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	if err := stripTop(tmp, 1); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := moveContents(tmp, dir); err != nil {
		return "", err
	}
	os.RemoveAll(tmp)
	if err := os.WriteFile(marker, []byte(ver), 0o644); err != nil {
		return "", err
	}
	return dir, nil
}

func unzip(archive, dir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		target := filepath.Join(dir, filepath.Clean(f.Name))
		if !strings.HasPrefix(target, dir+string(os.PathSeparator)) {
			return fmt.Errorf("архив содержит путь вне каталога: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			return err
		}
		out.Close()
		rc.Close()
	}
	return nil
}

func gunzipFile(archive, dst string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, gz); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, 0o755)
}

// stripTop срезает n верхних каталогов: распаковка обычно даёт <name>-<ver>/.
func stripTop(dir string, n int) error {
	for i := 0; i < n; i++ {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(entries) != 1 || !entries[0].IsDir() {
			return fmt.Errorf("strip %d: ожидался единственный каталог, найдено %d", i+1, len(entries))
		}
		sub := filepath.Join(dir, entries[0].Name())
		tmp := dir + ".strip"
		os.RemoveAll(tmp)
		if err := os.Rename(sub, tmp); err != nil {
			return err
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.Rename(tmp, dir); err != nil {
			return err
		}
	}
	return nil
}

// playwrightDir — каталог браузеров внутри дерева agent-core, чтобы они
// не разъезжались с ~/.cache и переживали переустановку.
func playwrightDir(root string) string {
	return layoutFor(root).cachePath("ms-playwright")
}

// installBrowsers докачивает браузеры playwright и вешает на них bin/<browser>.
func installBrowsers(root, nodeDir string, t Tool) error {
	l := layoutFor(root)
	dir := l.dataPath("tools", t.Name)
	cli := filepath.Join(dir, "node_modules", "playwright", "cli.js")
	if _, err := os.Stat(cli); err != nil {
		return fmt.Errorf("нет playwright cli: %s", cli)
	}
	spec := strings.Join(t.Browsers, ",")
	marker := filepath.Join(dir, ".browsers")
	if done, _ := os.ReadFile(marker); string(done) != spec {
		fmt.Println("playwright install", spec)
		args := append([]string{cli, "install"}, t.Browsers...)
		cmd := exec.Command(filepath.Join(nodeDir, "bin", "node"), args...)
		cmd.Dir = l.dataPath()
		cmd.Env = append(os.Environ(), "PLAYWRIGHT_BROWSERS_PATH="+playwrightDir(root))
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
		if err := os.WriteFile(marker, []byte(spec), 0o644); err != nil {
			return err
		}
	}
	for _, b := range t.Browsers {
		p, err := findBrowser(root, b)
		if err != nil {
			return err
		}
		if err := link(root, l.dataPath("bin", b), p); err != nil {
			return err
		}
	}
	return nil
}

func findBrowser(root, name string) (string, error) {
	// Раскладка зависит от версии playwright: старые сборки кладут
	// chrome-linux/, новые — chrome-linux64/.
	var patterns []string
	switch name {
	case "chromium":
		patterns = []string{"chromium-*/chrome-linux64/chrome", "chromium-*/chrome-linux/chrome"}
	case "chromium-headless-shell":
		patterns = []string{
			"chromium_headless_shell-*/chrome-linux64/headless_shell",
			"chromium_headless_shell-*/chrome-linux/headless_shell",
		}
	default:
		return "", fmt.Errorf("не знаю, где искать браузер %q", name)
	}
	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(playwrightDir(root), pattern))
		if err != nil {
			return "", err
		}
		if len(matches) > 0 {
			sortStringsDesc(matches)
			return matches[0], nil
		}
	}
	return "", fmt.Errorf("после playwright install нет %s", strings.Join(patterns, " или "))
}

// sortStringsDesc — свежая сборка браузера в конце списка.
func sortStringsDesc(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] > s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// pruneToolVersions оставляет у versioned-инструмента только текущую и
// предыдущую версии: старые каталоги tools/<name>/<version> больше не нужны.
func pruneToolVersions(root, name, current string) error {
	if current == "" {
		return nil
	}
	base := layoutFor(root).dataPath("tools", name)
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var versions []string
	foundCurrent := false
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		versions = append(versions, e.Name())
		if e.Name() == current {
			foundCurrent = true
		}
	}
	if !foundCurrent {
		return nil
	}
	sort.Slice(versions, func(i, j int) bool {
		if c := compareVersions(versions[i], versions[j]); c != 0 {
			return c > 0
		}
		return versions[i] > versions[j]
	})
	keep := map[string]bool{current: true}
	for i, v := range versions {
		if v == current {
			if i+1 < len(versions) {
				keep[versions[i+1]] = true
			}
			break
		}
	}
	for _, v := range versions {
		if keep[v] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(base, v)); err != nil {
			return fmt.Errorf("удаление старой версии %s: %w", v, err)
		}
	}
	return nil
}

// compareVersions сравнивает версии естественным порядком: числовые
// сегменты по значению, остальные — лексически; ведущая v не учитывается.
func compareVersions(a, b string) int {
	a = strings.TrimPrefix(a, "v")
	b = strings.TrimPrefix(b, "v")
	for a != "" && b != "" {
		ar, aRest := nextVersionRun(a)
		br, bRest := nextVersionRun(b)
		a, b = aRest, bRest
		switch {
		case isDigits(ar) && isDigits(br):
			an := strings.TrimLeft(ar, "0")
			bn := strings.TrimLeft(br, "0")
			if len(an) != len(bn) {
				if len(an) < len(bn) {
					return -1
				}
				return 1
			}
			if an != bn {
				if an < bn {
					return -1
				}
				return 1
			}
		default:
			if ar != br {
				if ar < br {
					return -1
				}
				return 1
			}
		}
	}
	switch {
	case a == "" && b == "":
		return 0
	case a == "":
		return -1
	default:
		return 1
	}
}

func nextVersionRun(s string) (string, string) {
	digit := s[0] >= '0' && s[0] <= '9'
	i := 1
	for i < len(s) {
		d := s[i] >= '0' && s[i] <= '9'
		if d != digit {
			break
		}
		i++
	}
	return s[:i], s[i:]
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
