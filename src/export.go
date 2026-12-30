package main

import (
	"archive/tar"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// exportConfig — чистый конфиг agent-core, который едет всегда: манифест,
// шаблоны DSH и документация. Код и бинарь в конфиг больше не входят.
var exportConfig = []string{
	"manifest", "agents/dsh/package.json", "agents/dsh/cordis.patch.yml.tmpl",
	"README.md", ".gitignore",
}

// legacyConfig — исходники в старом едином корне: едут, только если лежат там.
var legacyConfig = []string{
	"adapters", "src", "bin", "go.mod", "go.sum",
}

// homeConfig — конфиг DSH, который едет всегда: правила, скиллы, стеки.
var homeConfig = []string{
	"AGENTS.md", "skills", ".gitignore",
}

// homeState — состояние DSH: история сессий, вложения, креды.
var homeState = []string{
	"sessions", "storages", "attachments",
	".credentials.yaml", ".anonymous-user-id",
}

// homeVisuals — картинки скилла m3-expressive: 494 МБ из 496 МБ скиллов.
var homeVisuals = []string{
	"skills/design/m3-expressive/visuals",
	"skills/web/m3-expressive/visuals",
}

func isHomeVisual(full string) bool {
	for _, v := range homeVisuals {
		if full == v || strings.HasPrefix(full, v+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// cmdExport пакует конфиг в tar.gz. По умолчанию — только конфиг и данные
// DSH (без tools/, runtime/, сессий и кредов); --with-state и --with-tools
// добавляют состояние и бинарный кэш.
func cmdExport(root string, args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	withTools := fs.Bool("with-tools", false, "включить tools/ и runtime/ (кэш, для офлайна)")
	withState := fs.Bool("with-state", false, "включить state/ и состояние DSH (сессии, вложения, креды)")
	withVisuals := fs.Bool("with-visuals", false, "включить картинки скилла m3-expressive (494 МБ)")
	withPackage := fs.Bool("with-package", false, "включить исходники agent-core, если они лежат в конфиге")
	out := fs.String("out", "", "куда писать (по умолчанию ~/agent-core-<дата>.tar.gz)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	l := layoutFor(root)

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dst := *out
	if dst == "" {
		dst = filepath.Join(home, "agent-core-"+time.Now().Format("2006-01-02")+".tar.gz")
	}

	skip := func(prefix, rel string) bool {
		full := rel
		if prefix != "" {
			full = filepath.Join(prefix, rel)
		}
		return !*withVisuals && isHomeVisual(full)
	}

	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	addPath := func(base, path, prefix string) error {
		if _, err := os.Lstat(path); err != nil {
			return nil
		}
		return writeTree(tw, base, path, prefix, func(rel string) bool { return skip(prefix, rel) })
	}

	for _, e := range exportConfig {
		if err := addPath(l.Config, l.cfgPath(e), ""); err != nil {
			return err
		}
	}
	if *withPackage {
		for _, e := range legacyConfig {
			if err := addPath(l.Config, l.cfgPath(e), ""); err != nil {
				return err
			}
		}
	}
	homePrefix := "dsh-home"
	if !l.Legacy {
		for _, e := range []string{"AGENTS.md", "skills"} {
			if err := addPath(l.Config, l.cfgPath(e), ""); err != nil {
				return err
			}
		}
	}
	for _, e := range homeConfig {
		if !l.Legacy && (e == "AGENTS.md" || e == "skills") {
			continue
		}
		if err := addPath(l.home(), filepath.Join(l.home(), e), homePrefix); err != nil {
			return err
		}
	}
	if *withTools {
		for _, e := range []string{"tools", "runtime"} {
			if err := addPath(l.Data, l.dataPath(e), ""); err != nil {
				return err
			}
		}
	}
	if *withState {
		if err := addPath(l.State, l.State, "state"); err != nil {
			return err
		}
		for _, e := range homeState {
			if err := addPath(l.home(), filepath.Join(l.home(), e), homePrefix); err != nil {
				return err
			}
		}
	}

	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	fmt.Printf("export: %s (%.1f МБ)\n", dst, float64(fi.Size())/(1<<20))
	return nil
}

// writeTree добавляет в архив файл или каталог со всем содержимым. rel
// считается от base, к имени в архиве добавляется prefix. Симлинки
// сохраняются как симлинки: на новой машине их пересоздаст sync.
func writeTree(tw *tar.Writer, base, path, prefix string, skip func(string) bool) error {
	return filepath.Walk(path, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		if skip != nil && skip(rel) {
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := rel
		if rel == "." {
			if prefix == "" {
				name = "."
			} else {
				name = prefix
			}
		} else if prefix != "" {
			name = filepath.Join(prefix, rel)
		}
		hdr, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(name)
		if fi.IsDir() {
			hdr.Name += "/"
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			hdr.Linkname = target
			hdr.Typeflag = tar.TypeSymlink
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(tw, src)
		return err
	})
}
