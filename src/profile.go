package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// profile — сверка и перенос состава плагинов DSH между репозиторием и
// живым профилем. Файлы профиля пишет ещё и плагин-менеджер DSH, поэтому
// копировать package.json целиком нельзя: status показывает разницу,
// sync доставляет недостающее, import возвращает правки UI в репозиторий.

func profileDir(root string) string {
	return layoutFor(root).profile()
}

func templateManifest(root string) string {
	return layoutFor(root).templateManifest()
}
func liveManifest(root string) string { return filepath.Join(profileDir(root), "package.json") }
func livePatch(root string) string    { return filepath.Join(profileDir(root), "cordis.patch.yml") }

// snapshot — копия cordis.patch.yml, которую agent-core записал последней.
// По ней видно, правил ли файл кто-то ещё после нашего рендера.
func patchSnapshot(root string) string {
	return filepath.Join(profileDir(root), ".agent-core-render.yml")
}

func cmdProfile(root string, args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "status":
		return profileStatus(root)
	case "sync":
		return profileSync(root, args)
	case "import":
		return profileImport(root)
	default:
		return fmt.Errorf("profile: неизвестная подкоманда %q (status, sync, import)", sub)
	}
}

// diffManifests сравнивает состав профилей: чего не хватает в живом, что
// живёт только в нём и где версии разошлись.
type versionDrift struct {
	name, live, tpl string
}

type manifestDiff struct {
	missingDeps    []string
	extraDeps      []string
	versionDiff    []versionDrift
	missingBundles []string
	extraBundles   []string
}

func diffManifests(tpl, live map[string]any) manifestDiff {
	var d manifestDiff
	td, ld := depsOf(tpl), depsOf(live)
	for name, spec := range td {
		got, ok := ld[name]
		switch {
		case !ok:
			d.missingDeps = append(d.missingDeps, name)
		case got != spec:
			d.versionDiff = append(d.versionDiff, versionDrift{name: name, live: got, tpl: spec})
		}
	}
	for name := range ld {
		if _, ok := td[name]; !ok {
			d.extraDeps = append(d.extraDeps, name)
		}
	}
	tb, lb := bundlesOf(tpl), bundlesOf(live)
	liveSet := map[string]bool{}
	for _, b := range lb {
		liveSet[b] = true
	}
	tplSet := map[string]bool{}
	for _, b := range tb {
		tplSet[b] = true
		if !liveSet[b] {
			d.missingBundles = append(d.missingBundles, b)
		}
	}
	for _, b := range lb {
		if !tplSet[b] {
			d.extraBundles = append(d.extraBundles, b)
		}
	}
	sort.Strings(d.missingDeps)
	sort.Strings(d.extraDeps)
	sort.Slice(d.versionDiff, func(i, j int) bool { return d.versionDiff[i].name < d.versionDiff[j].name })
	sort.Strings(d.missingBundles)
	sort.Strings(d.extraBundles)
	return d
}

func (d manifestDiff) empty() bool {
	return len(d.missingDeps)+len(d.extraDeps)+len(d.versionDiff)+len(d.missingBundles)+len(d.extraBundles) == 0
}

func profileStatus(root string) error {
	tpl, err := loadJSON(templateManifest(root))
	if err != nil {
		return err
	}
	live, err := loadJSON(liveManifest(root))
	if err != nil {
		if os.IsNotExist(err) {
			if gFlags.json {
				return emitJSON(map[string]any{"deployed": false})
			}
			info("профиль: не развёрнут — запусти agent-core sync")
			return fmt.Errorf("живой package.json отсутствует")
		}
		return err
	}
	d := diffManifests(tpl, live)
	state, err := classifyPatch(root)
	if err != nil {
		return err
	}
	if gFlags.json {
		if err := emitJSON(profileJSON(d, state)); err != nil {
			return err
		}
	} else {
		fmt.Printf("зависимости: только в шаблоне %d, только в профиле %d, версии расходятся %d\n",
			len(d.missingDeps), len(d.extraDeps), len(d.versionDiff))
		for _, n := range d.missingDeps {
			fmt.Println("  нет в профиле:", n)
		}
		for _, n := range d.extraDeps {
			fmt.Println("  нет в шаблоне:", n)
		}
		for _, v := range d.versionDiff {
			fmt.Printf("  версия: %s (в профиле %s, в шаблоне %s)\n", v.name, v.live, v.tpl)
		}
		fmt.Printf("бандлы: только в шаблоне %d, только в профиле %d\n", len(d.missingBundles), len(d.extraBundles))
		for _, n := range d.missingBundles {
			fmt.Println("  нет в профиле:", n)
		}
		for _, n := range d.extraBundles {
			fmt.Println("  нет в шаблоне:", n)
		}
		fmt.Println("cordis.patch.yml:", patchStateName(state))
	}
	if d.empty() && state == patchSame {
		info("профиль и шаблон совпадают")
		return nil
	}
	return driftErr("профиль расходится с шаблоном — profile sync накатит шаблон, profile import вернёт правки в репозиторий")
}

type patchState int

const (
	patchMissing patchState = iota // файла нет: писать нечего
	patchSame                      // живой файл совпадает с рендером шаблона
	patchStale                     // живой файл — наш прошлый рендер, шаблон новее
	patchForeign                   // живой файл правили не мы
)

func patchStateName(s patchState) string {
	switch s {
	case patchMissing:
		return "отсутствует"
	case patchSame:
		return "совпадает с шаблоном"
	case patchStale:
		return "устарел (шаблон новее)"
	default:
		return "изменён вручную или плагинами"
	}
}

func classifyPatch(root string) (patchState, error) {
	rendered, err := renderBytes(root)
	if err != nil {
		return 0, err
	}
	cur, err := os.ReadFile(livePatch(root))
	if err != nil {
		if os.IsNotExist(err) {
			return patchMissing, nil
		}
		return 0, err
	}
	if bytes.Equal(cur, rendered) {
		return patchSame, nil
	}
	snap, err := os.ReadFile(patchSnapshot(root))
	if err == nil && bytes.Equal(cur, snap) {
		return patchStale, nil
	}
	return patchForeign, nil
}

func profileSync(root string, args []string) error {
	if gFlags.dryRun {
		return cmdPlan(root, args)
	}
	check, force := false, false
	for _, a := range args {
		switch a {
		case "--check":
			check = true
		case "--force":
			force = true
		default:
			return fmt.Errorf("profile sync: неизвестный аргумент %q", a)
		}
	}
	tplPath := templateManifest(root)
	tpl, err := loadJSON(tplPath)
	if err != nil {
		return err
	}
	livePath := liveManifest(root)
	live, err := loadJSON(livePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("профиль не развёрнут — запусти agent-core sync")
		}
		return err
	}
	d := diffManifests(tpl, live)
	state, err := classifyPatch(root)
	if err != nil {
		return err
	}
	fmt.Printf("profile: зависимостей не хватает %d, версии расходятся %d, бандлов не хватает %d, patch: %s\n",
		len(d.missingDeps), len(d.versionDiff), len(d.missingBundles), patchStateName(state))
	if check {
		if d.empty() && state == patchSame {
			return nil
		}
		return fmt.Errorf("профиль расходится с шаблоном (--check: ничего не менял)")
	}

	// Зависимости доставляем через pnpm add: файл правит pnpm, лишнее в
	// профиле остаётся (его могли поставить из UI).
	if len(d.missingDeps) > 0 {
		specs := make([]string, 0, len(d.missingDeps))
		td := depsOf(tpl)
		for _, name := range d.missingDeps {
			specs = append(specs, name+"@"+td[name])
		}
		info("profile: ставлю %s", strings.Join(specs, " "))
		if err := pnpmAdd(root, profileDir(root), specs); err != nil {
			return err
		}
	}
	if len(d.missingBundles) > 0 {
		live, err = loadJSON(livePath)
		if err != nil {
			return err
		}
		union := append(bundlesOf(live), d.missingBundles...)
		setBundles(live, union)
		if err := saveJSON(livePath, live); err != nil {
			return err
		}
		info("profile: добавлены бандлы %s", strings.Join(d.missingBundles, ", "))
	}
	if force && len(d.versionDiff) > 0 {
		specs := make([]string, 0, len(d.versionDiff))
		for _, v := range d.versionDiff {
			specs = append(specs, v.name+"@"+v.tpl)
		}
		info("profile: выравниваю версии %s", strings.Join(specs, " "))
		if err := pnpmAdd(root, profileDir(root), specs); err != nil {
			return err
		}
	}
	if err := applyPatch(root, state, force); err != nil {
		return err
	}
	if !force && len(d.versionDiff) > 0 {
		info("profile: версии в профиле отличаются от шаблона — выровнять через profile sync --force")
	}
	info("profile: готово")
	return nil
}

// applyPatch накатывает рендер шаблона на живой cordis.patch.yml.
// Файл, изменённый после нашего рендера, без --force не трогаем.
func applyPatch(root string, state patchState, force bool) error {
	rendered, err := renderBytes(root)
	if err != nil {
		return err
	}
	dst := livePatch(root)
	switch state {
	case patchSame:
		return writeSnapshot(root, rendered)
	case patchForeign:
		if !force {
			info("profile: cordis.patch.yml меняли после последнего рендера — оставляю как есть (--force перезапишет с бэкапом)")
			return fmt.Errorf("patch изменён вручную или плагинами")
		}
	}
	if _, err := os.Stat(dst); err == nil {
		bak, err := backupFile(dst)
		if err != nil {
			return err
		}
		info("profile: прежний cordis.patch.yml сохранён в %s", bak)
	}
	if err := writeAtomic(dst, rendered, 0o644); err != nil {
		return err
	}
	return writeSnapshot(root, rendered)
}

func writeSnapshot(root string, data []byte) error {
	sum := sha256.Sum256(data)
	return writeAtomic(patchSnapshot(root), []byte(hex.EncodeToString(sum[:])+"\n"), 0o644)
}

// profileImport переносит живой профиль в репозиторий: состав зависимостей,
// бандлы и шаблон конфига (абсолютные пути заменяются на {{bin}}/{{venv}}).
func profileImport(root string) error {
	live, err := loadJSON(liveManifest(root))
	if err != nil {
		return err
	}
	tpl, err := loadJSON(templateManifest(root))
	if err != nil {
		return err
	}
	setDeps(tpl, depsOf(live))
	setBundles(tpl, bundlesOf(live))
	if err := saveJSON(templateManifest(root), tpl); err != nil {
		return err
	}
	info("import: зависимости и бандлы профиля перенесены в agents/dsh/package.json")

	cur, err := os.ReadFile(livePatch(root))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	text, err := detemplatePatch(root, string(cur))
	if err != nil {
		return err
	}
	back, err := renderText(root, text)
	if err != nil {
		info("import: живой конфиг не сводится к шаблону — %v", err)
		return nil
	}
	if !bytes.Equal(back, cur) {
		info("import: в живом конфиге есть правки, не выразимые шаблоном — шаблон не трогаю")
		return nil
	}
	tplPath := layoutFor(root).templatePatch()
	if err := os.WriteFile(tplPath, []byte(text), 0o644); err != nil {
		return err
	}
	info("import: cordis.patch.yml.tmpl пересобран из живого конфига")
	return nil
}

// detemplatePatch заменяет абсолютные пути дерева на функции шаблона.
func detemplatePatch(root, text string) (string, error) {
	repl := func(re *regexp.Regexp, tpl string) {
		text = re.ReplaceAllString(text, tpl)
	}
	l := layoutFor(root)
	repl(regexp.MustCompile(regexp.QuoteMeta(l.dataPath("tools"))+`/([A-Za-z0-9_.-]+)/venv`), `{{venv "$1"}}`)
	repl(regexp.MustCompile(regexp.QuoteMeta(l.statePath())+`/([A-Za-z0-9_.-]+)`), `{{state "$1"}}`)
	repl(regexp.MustCompile(regexp.QuoteMeta(l.dataPath("bin"))+`/([A-Za-z0-9_.-]+)`), `{{bin "$1"}}`)
	text = strings.ReplaceAll(text, workspaceDir(), `{{workspace}}`)
	// Секрет из agents/dsh/env обратно в шаблон не пишем.
	if tok, err := envValue(root, "PROVIDERMUX_TOKEN"); err == nil && tok != "" {
		text = strings.ReplaceAll(text, tok, `{{env "PROVIDERMUX_TOKEN"}}`)
	}
	return text, nil
}

func pnpmAdd(root, dir string, specs []string) error {
	pnpm, err := exec.LookPath("pnpm")
	if err != nil {
		return fmt.Errorf("нужен pnpm в PATH: %w", err)
	}
	args := append([]string{"add", "--save-prod",
		"--config.dangerouslyAllowAllBuilds=true",
		"--config.confirmModulesPurge=false"}, specs...)
	c := exec.Command(pnpm, args...)
	c.Dir = dir
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.Env = append(os.Environ(),
		"PATH="+pathWithTools(root),
		"COREPACK_ENABLE_STRICT=0",
		"CI=true")
	return c.Run()
}

// loadJSON читает package.json как дерево: чужие ключи профиля не теряем.
func loadJSON(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

func depsOf(m map[string]any) map[string]string {
	out := map[string]string{}
	if d, ok := m["dependencies"].(map[string]any); ok {
		for k, v := range d {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
	}
	return out
}

func bundlesOf(m map[string]any) []string {
	dsh, _ := m["dsh"].(map[string]any)
	prof, _ := dsh["profile"].(map[string]any)
	arr, _ := prof["bundles"].([]any)
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func setDeps(m map[string]any, d map[string]string) {
	obj := make(map[string]any, len(d))
	for k, v := range d {
		obj[k] = v
	}
	m["dependencies"] = obj
}

func setBundles(m map[string]any, b []string) {
	dsh, _ := m["dsh"].(map[string]any)
	if dsh == nil {
		dsh = map[string]any{}
		m["dsh"] = dsh
	}
	prof, _ := dsh["profile"].(map[string]any)
	if prof == nil {
		prof = map[string]any{}
		dsh["profile"] = prof
	}
	arr := make([]any, len(b))
	for i, s := range b {
		arr[i] = s
	}
	prof["bundles"] = arr
}

// saveJSON пишет package.json, сохраняя права исходного файла (у профиля 0600).
func saveJSON(path string, m map[string]any) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	return os.WriteFile(path, b, mode)
}
