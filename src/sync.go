package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// cmdSync приводит каталог к состоянию манифеста: рантаймы, инструменты,
// зависимости профиля DSH. Повторный запуск ничего не качает заново.
func cmdSync(root string, args []string) error {
	if gFlags.dryRun {
		return cmdPlan(root, args)
	}
	if id, err := snapshot(root, "sync"); err != nil {
		warn("снапшот состояния не создан: %v", err)
	} else {
		verbose("снапшот %s", id)
	}
	m, err := LoadManifest(root)
	if err != nil {
		return err
	}
	l := layoutFor(root)
	ensure := []string{l.dataPath("bin"), l.dataPath("tools"), l.dataPath("runtime"), l.cachePath(), l.home(), l.statePath()}
	if l.Legacy {
		ensure = append(ensure, l.skillsDir())
	}
	for _, d := range ensure {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := ensureHomeConfigLinks(root); err != nil {
		return err
	}

	nodeDir, err := ensureNode(root, m.Runtimes.Node)
	if err != nil {
		return err
	}
	// Линки в bin нужны не только при свежей установке: профиль
	// запускает node по имени из PATH агента.
	for _, b := range []string{"node", "npm"} {
		if err := link(root, l.dataPath("bin", b), filepath.Join(nodeDir, "bin", b)); err != nil {
			return err
		}
	}
	py, err := ensurePython(root, m.Runtimes.Python)
	if err != nil {
		return err
	}
	fmt.Printf("node:   %s\npython: %s\n", nodeDir, py)
	// python3 по имени: агент вызывает его из PATH, как и node.
	if err := link(root, l.dataPath("bin", "python3"), py); err != nil {
		return err
	}

	// Тулчейн Go нужен только если в манифесте есть go-инструменты: он
	// тянет 70 МБ, поэтому не ставится «на всякий случай».
	goDir := ""
	for _, t := range m.Tools {
		if t.Kind != "go" || t.provider() != "agent" {
			continue
		}
		if goDir, err = ensureGo(root, m.Runtimes.Go); err != nil {
			return err
		}
		for _, b := range []string{"go", "gofmt"} {
			if err := link(root, l.dataPath("bin", b), filepath.Join(goDir, "bin", b)); err != nil {
				return err
			}
		}
		fmt.Printf("go:     %s\n", goDir)
		break
	}

	for _, t := range m.Tools {
		if t.provider() != "agent" {
			continue
		}
		if err := installTool(root, nodeDir, py, goDir, t); err != nil {
			return fmt.Errorf("%s: %w", t.Name, err)
		}
	}
	if err := installProfile(root); err != nil {
		return err
	}
	if err := cmdRender(root, nil); err != nil {
		return err
	}
	info("sync: готово")
	return nil
}

// ensureNode качает официальную сборку Node в runtime/node.
func ensureNode(root, ver string) (string, error) {
	l := layoutFor(root)
	dir := l.dataPath("runtime", "node")
	bin := filepath.Join(dir, "bin", "node")
	marker := filepath.Join(dir, ".version")
	if done, _ := os.ReadFile(marker); string(done) == ver {
		if _, err := os.Stat(bin); err == nil {
			return dir, nil
		}
	}
	if ver == "" {
		return "", fmt.Errorf("в манифесте не задан runtimes.node")
	}
	archive := l.cachePath(fmt.Sprintf("node-v%s-linux-x64.tar.gz", ver))
	if _, err := os.Stat(archive); err != nil {
		url := fmt.Sprintf("https://nodejs.org/dist/v%s/node-v%s-linux-x64.tar.gz", ver, ver)
		info("качаю %s", url)
		if err := download(url, archive); err != nil {
			return "", err
		}
	}
	// Смена версии: старые файлы рантайма не должны смешиваться с новыми.
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := untarGz(archive, dir); err != nil {
		return "", err
	}
	// Архив содержит один каталог node-v<ver>-linux-x64/ — поднимаем его наверх.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "node-v") {
			inner := filepath.Join(dir, e.Name())
			if err := moveContents(inner, dir); err != nil {
				return "", err
			}
			os.Remove(inner)
			break
		}
	}
	_ = link(root, l.dataPath("bin", "node"), bin)
	_ = link(root, l.dataPath("bin", "npm"), filepath.Join(dir, "bin", "npm"))
	_ = link(root, l.dataPath("bin", "npx"), filepath.Join(dir, "bin", "npx"))
	if err := os.WriteFile(marker, []byte(ver), 0o644); err != nil {
		return "", err
	}
	return dir, nil
}

// ensurePython ставит CPython через uv в runtime/python и возвращает путь
// к интерпретатору.
func ensurePython(root, ver string) (string, error) {
	dir := layoutFor(root).dataPath("runtime", "python")
	if ver == "" {
		return "", fmt.Errorf("в манифесте не задан runtimes.python")
	}
	if py := findPython(dir, ver); py != "" {
		return py, nil
	}
	info("ставлю python %s через uv", ver)
	if err := runCmd(root, "uv", "python", "install", ver, "--install-dir", dir); err != nil {
		return "", err
	}
	if py := findPython(dir, ver); py != "" {
		return py, nil
	}
	return "", fmt.Errorf("uv поставил python, но интерпретатор не найден в %s", dir)
}

func findPython(dir, ver string) string {
	matches, _ := filepath.Glob(filepath.Join(dir, "cpython-"+ver+"*"))
	sort.Strings(matches)
	for i := len(matches) - 1; i >= 0; i-- {
		bins, _ := filepath.Glob(filepath.Join(matches[i], "bin", "python3*"))
		sort.Strings(bins)
		for _, b := range bins {
			if !strings.HasSuffix(b, "-config") {
				return b
			}
		}
	}
	return ""
}

func installTool(root, nodeDir, py, goDir string, t Tool) error {
	var err error
	switch t.Kind {
	case "uv":
		err = uvTool(root, py, t)
	case "npm":
		err = npmTool(root, nodeDir, t)
	case "binary":
		err = binaryTool(root, t)
	case "release":
		err = releaseTool(root, t)
	case "go":
		err = goTool(root, goDir, t)
	case "link":
		err = linkTool(root, t)
	default:
		return fmt.Errorf("неизвестный kind %q", t.Kind)
	}
	if err != nil {
		return err
	}
	switch t.Kind {
	case "binary", "release", "go":
		return pruneToolVersions(root, t.Name, t.Version)
	}
	return nil
}

func uvTool(root, py string, t Tool) error {
	l := layoutFor(root)
	venv := l.dataPath("tools", t.Name, "venv")
	pkgs := uvPackages(t)
	pkgSpec := strings.Join(pkgs, " ")
	marker := l.dataPath("tools", t.Name, ".installed")
	done, _ := os.ReadFile(marker)
	stale := string(done) != pkgSpec
	_, pyErr := os.Stat(filepath.Join(venv, "bin", "python"))
	if pyErr != nil || stale {
		args := []string{"venv", "--python", py}
		// Каталог мог остаться от прошлой установки с битым python — тогда
		// uv без --clear откажется работать внутри него.
		if _, dirErr := os.Stat(venv); dirErr == nil {
			args = append(args, "--clear")
		}
		info("uv venv %s", t.Name)
		if err := runCmd(root, "uv", append(args, venv)...); err != nil {
			return err
		}
	}
	// Маркер, а не наличие бинаря: у graphify bin=python, он есть в любом venv.
	// Пересозданный venv пуст, поэтому ставим пакет и при битом python.
	if stale || pyErr != nil {
		info("uv pip install %s", pkgSpec)
		args := append([]string{"pip", "install", "--python", filepath.Join(venv, "bin", "python")}, pkgs...)
		if err := runCmd(root, "uv", args...); err != nil {
			return err
		}
		if err := os.WriteFile(marker, []byte(pkgSpec), 0o644); err != nil {
			return err
		}
	}
	for _, b := range append([]string{t.Bin}, t.Bins...) {
		if b == "" || b == "python" {
			continue
		}
		if err := link(root, l.dataPath("bin", b), filepath.Join(venv, "bin", b)); err != nil {
			return err
		}
	}
	return nil
}

// uvPackages — точный набор спецификаторов, который uv ставит в venv.
// Маркер и status используют его же, чтобы extra-пакеты не выглядели дрейфом.
func uvPackages(t Tool) []string {
	pkg := t.Package
	if t.Version != "" {
		pkg += "==" + t.Version
	}
	return append([]string{pkg}, t.Extra...)
}

func npmTool(root, nodeDir string, t Tool) error {
	l := layoutFor(root)
	dir := l.dataPath("tools", t.Name)
	pkgs := []string{t.Package}
	if t.Version != "" {
		pkgs[0] += "@" + t.Version
	}
	pkgs = append(pkgs, t.Extra...)
	spec := strings.Join(pkgs, " ")
	// Маркер, а не наличие бинаря: пакет мог быть поставлен без extra-зависимостей.
	marker := filepath.Join(dir, ".installed")
	if done, _ := os.ReadFile(marker); string(done) != spec {
		info("npm install %s", spec)
		args := append([]string{"install", "--prefix", dir, "--no-audit", "--no-fund"}, pkgs...)
		if err := runCmd(root, filepath.Join(nodeDir, "bin", "npm"), args...); err != nil {
			return err
		}
		if err := os.WriteFile(marker, []byte(spec), 0o644); err != nil {
			return err
		}
	}
	if len(t.Browsers) > 0 {
		if err := installBrowsers(root, nodeDir, t); err != nil {
			return err
		}
	}
	for _, b := range append([]string{t.Bin}, t.Bins...) {
		if b == "" {
			continue
		}
		p := filepath.Join(dir, "node_modules", ".bin", b)
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("после npm install нет %s", p)
		}
		if err := link(root, l.dataPath("bin", b), p); err != nil {
			return err
		}
	}
	return nil
}

func binaryTool(root string, t Tool) error {
	l := layoutFor(root)
	dir := l.dataPath("tools", t.Name, t.Version)
	real := filepath.Join(dir, t.Bin+".real")
	dst := filepath.Join(dir, t.Bin)
	// Прежняя раскладка: бинарь лежал прямо в dst, без .real и обёртки.
	if _, err := os.Stat(real); err != nil {
		if _, err := os.Stat(dst); err == nil {
			if err := os.Rename(dst, real); err != nil {
				return err
			}
		}
	}
	if _, err := os.Stat(real); err != nil {
		url := strings.ReplaceAll(t.URL, "{version}", t.Version)
		info("качаю %s", url)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := download(url, real); err != nil {
			return err
		}
		if err := os.Chmod(real, 0o755); err != nil {
			return err
		}
	}
	if len(t.Env) > 0 {
		// Обёртка вместо симлинка: бинарник требует переменные окружения
		// (officecli — DOTNET_SYSTEM_GLOBALIZATION_INVARIANT).
		var b strings.Builder
		b.WriteString("#!/bin/sh\nself=$(readlink -f \"$0\")\n")
		for _, k := range sortedKeys(t.Env) {
			fmt.Fprintf(&b, "export %s=%q\n", k, t.Env[k])
		}
		fmt.Fprintf(&b, "exec \"$(dirname \"$self\")/%s.real\" \"$@\"\n", t.Bin)
		if err := os.WriteFile(dst, []byte(b.String()), 0o755); err != nil {
			return err
		}
	}
	return link(root, l.dataPath("bin", t.Bin), dst)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func linkTool(root string, t Tool) error {
	name := t.Bin
	if name == "" {
		name = filepath.Base(t.From)
	}
	if _, err := os.Stat(t.From); err != nil {
		fmt.Printf("  пропускаю %s: нет %s\n", name, t.From)
		return nil
	}
	return link(root, layoutFor(root).dataPath("bin", name), t.From)
}

// installProfile ставит зависимости профиля DSH.
// Шаблон agents/dsh/package.json накатывается только на пустой профиль:
// после первого запуска package.json профиля ведёт плагин-менеджер DSH,
// и перезапись его шаблоном сносит установленные плагины.
func installProfile(root string) error {
	l := layoutFor(root)
	profile := l.profile()
	if err := os.MkdirAll(profile, 0o755); err != nil {
		return err
	}
	live := filepath.Join(profile, "package.json")
	if _, err := os.Stat(live); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		src, err := os.ReadFile(l.templateManifest())
		if err != nil {
			return err
		}
		if err := writeAtomic(live, src, 0o600); err != nil {
			return err
		}
		info("профиль: package.json создан из agents/dsh/package.json")
	} else {
		info("профиль: живой package.json на месте, шаблон не накатываю")
	}
	_, lockErr := os.Stat(filepath.Join(profile, "pnpm-lock.yaml"))
	if err := pnpmInstall(root, profile, lockErr != nil); err != nil {
		if lockErr != nil {
			return err
		}
		// Замороженный lock не сошёлся с package.json: файл правили без
		// установки. Тогда пересобираем lock, иначе профиль останется старым.
		info("профиль: lock не совпадает с package.json, пересобираю")
		return pnpmInstall(root, profile, true)
	}
	return nil
}

// pnpmInstall ставит профиль на pnpm-раскладке: npm ломается на peer deps.
// unfrozen — разрешить пересборку pnpm-lock.yaml (первая установка или
// правка package.json); иначе версии держим ровно по lock.
func pnpmInstall(root, profile string, unfrozen bool) error {
	pnpm, err := exec.LookPath("pnpm")
	if err != nil {
		return fmt.Errorf("нужен pnpm в PATH: %w", err)
	}
	args := []string{"install", "--prod",
		"--config.dangerouslyAllowAllBuilds=true",
		// Профиль мог остаться от другой версии pnpm: без этого флага
		// pnpm требует TTY на удаление node_modules и падает в sync.
		"--config.confirmModulesPurge=false"}
	if unfrozen {
		args = append(args, "--no-frozen-lockfile")
	} else {
		args = append(args, "--frozen-lockfile")
	}
	info("pnpm install профиля DSH")
	c := exec.Command(pnpm, args...)
	c.Dir = profile
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.Env = append(os.Environ(),
		"PATH="+pathWithTools(root),
		"COREPACK_ENABLE_STRICT=0",
		"CI=true")
	return c.Run()
}

func runCmd(root, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Env = append(os.Environ(), "PATH="+pathWithTools(root))
	return c.Run()
}

// link ставит симлинк в дереве. Цель внутри дерева пишется относительной:
// одно и то же дерево видно и как /persist/agent на хосте сервера, и как
// ~/.agent в контейнере, абсолютный путь ломается во втором случае.
func link(root, dst, src string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	os.Remove(dst)
	target := src
	// Цель внутри дерева — относительной, снаружи (/nix/store) — абсолютной.
	l := layoutFor(root)
	if strings.HasPrefix(src, l.dataPath()+string(filepath.Separator)) ||
		strings.HasPrefix(src, l.State+string(filepath.Separator)) ||
		strings.HasPrefix(src, l.Cache+string(filepath.Separator)) {
		if rel, err := filepath.Rel(filepath.Dir(dst), src); err == nil {
			target = rel
		}
	}
	return os.Symlink(target, dst)
}

// download качает файл с повторами: обрыв на середине не должен ронять
// установку с нуля.
func download(url, dst string) error {
	const attempts = 3
	var lastErr error
	for i := 1; i <= attempts; i++ {
		if err := downloadOnce(url, dst); err != nil {
			lastErr = err
			warn("скачивание %s: попытка %d/%d: %v", url, i, attempts, err)
			time.Sleep(time.Duration(i) * time.Second)
			continue
		}
		return nil
	}
	return lastErr
}

func downloadOnce(url, dst string) error {
	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	written, err := io.Copy(f, resp.Body)
	if err != nil {
		f.Close()
		return err
	}
	if resp.ContentLength >= 0 && written != resp.ContentLength {
		f.Close()
		return fmt.Errorf("недокачано %d из %d байт", written, resp.ContentLength)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if strings.HasSuffix(dst, ".tar.gz") || strings.HasSuffix(dst, ".tgz") {
		if err := checkTarGz(tmp); err != nil {
			return fmt.Errorf("архив битый: %w", err)
		}
	}
	return os.Rename(tmp, dst)
}

// checkTarGz читает архив до конца: обрезанная загрузка ловится здесь,
// а не на распаковке.
func checkTarGz(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		_ = h
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return err
		}
	}
}

func untarGz(archive, dir string) error {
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
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.Clean(h.Name))
		if !strings.HasPrefix(target, dir+string(os.PathSeparator)) {
			return fmt.Errorf("архив содержит путь вне каталога: %s", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode))
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		case tar.TypeSymlink:
			os.MkdirAll(filepath.Dir(target), 0o755)
			os.Remove(target)
			if err := os.Symlink(h.Linkname, target); err != nil {
				return err
			}
		}
	}
}

func moveContents(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src := filepath.Join(from, e.Name())
		dst := filepath.Join(to, e.Name())
		os.RemoveAll(dst)
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	return nil
}
