package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// cmdImport распаковывает архив, собранный `agent-core export`, в чистые
// каталоги конфига/данных/состояния. Пакеты и рантаймы едут только если были
// в архиве (--with-tools); по умолчанию архив — только конфиг и DSH_HOME.
func cmdImport(root string, args []string) error {
	if len(args) != 1 {
		return errors.New("использование: agent-core import <архив.tar.gz>")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	l := layoutFor(root)
	files := 0
	var skipped []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.ToSlash(filepath.Clean(hdr.Name))
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("небезопасный путь в архиве: %s", hdr.Name)
		}
		dst, ok := importTarget(l, name)
		if !ok {
			skipped = append(skipped, name)
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) || strings.Contains(hdr.Linkname, "..") {
				return fmt.Errorf("небезопасная ссылка в архиве: %s -> %s", name, hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			_ = os.Remove(dst)
			if err := os.Symlink(hdr.Linkname, dst); err != nil {
				return err
			}
			files++
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			tmp := dst + ".new"
			out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				os.Remove(tmp)
				return err
			}
			if err := out.Close(); err != nil {
				os.Remove(tmp)
				return err
			}
			if err := os.Rename(tmp, dst); err != nil {
				return err
			}
			files++
		}
	}
	fmt.Printf("import: файлов %d -> %s\n", files, l.Config)
	if len(skipped) > 0 {
		fmt.Printf("import: пропущено неизвестных записей: %d\n", len(skipped))
	}
	fmt.Println("import: дальше — agent-core sync (доставит пакеты) и agent-core render")
	return nil
}

func importTarget(l layout, name string) (string, bool) {
	first := name
	rest := ""
	if i := strings.IndexByte(name, '/'); i >= 0 {
		first, rest = name[:i], name[i+1:]
	}
	switch first {
	case "dsh-home":
		if rest == "" {
			return l.home(), true
		}
		if !l.Legacy {
			if rest == "AGENTS.md" {
				return l.cfgPath("AGENTS.md"), true
			}
			if rest == "skills" {
				return l.cfgPath("skills"), true
			}
			if strings.HasPrefix(rest, "skills/") {
				return l.cfgPath("skills", filepath.FromSlash(strings.TrimPrefix(rest, "skills/"))), true
			}
		}
		return filepath.Join(l.home(), filepath.FromSlash(rest)), true
	case "state":
		if rest == "" {
			return l.statePath(), true
		}
		return l.statePath(filepath.FromSlash(rest)), true
	case "tools", "runtime":
		return filepath.Join(l.Data, filepath.FromSlash(name)), true
	default:
		return filepath.Join(l.Config, filepath.FromSlash(name)), true
	}
}
