package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// ensureHomeConfigLinks держит личные файлы DSH (skills и AGENTS.md) в
// конфиге, а в доме DSH — только симлинки на них. Старую раскладку, где
// они лежали прямо в dsh-home, переносит без потери файлов.
func ensureHomeConfigLinks(root string) error {
	l := layoutFor(root)
	if l.Legacy {
		return nil
	}
	if err := os.MkdirAll(l.home(), 0o755); err != nil {
		return err
	}
	if err := ensureLinkedTree(l.skillsDir(), l.liveSkills(), true); err != nil {
		return err
	}
	if err := ensureLinkedTree(l.agentsFile(), l.liveAgents(), false); err != nil {
		return err
	}
	return nil
}

// ensureLinkedTree переносит реальный путь из dsh-home в config (если он
// там есть, а в config ещё нет) и оставляет в dsh-home симлинк. Если файл
// есть с обеих сторон, одинаковые копии схлопываются, разные — ошибка:
// молча выбирать одну из них нельзя.
func ensureLinkedTree(cfg, live string, wantDir bool) error {
	liveInfo, liveErr := os.Lstat(live)
	cfgInfo, cfgErr := os.Lstat(cfg)
	if cfgErr != nil && !os.IsNotExist(cfgErr) {
		return cfgErr
	}
	cfgExists := cfgErr == nil

	if os.IsNotExist(liveErr) {
		if !cfgExists {
			if !wantDir {
				return nil
			}
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				return err
			}
		}
		return replaceSymlink(cfg, live)
	}
	if liveErr != nil {
		return liveErr
	}

	if liveInfo.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(live)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(live), target)
		}
		if filepath.Clean(target) == filepath.Clean(cfg) {
			if wantDir && !cfgExists {
				return os.MkdirAll(cfg, 0o755)
			}
			return nil
		}
		if wantDir && !cfgExists {
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				return err
			}
		}
		if !wantDir && !cfgExists {
			return fmt.Errorf("AGENTS.md в dsh-home — симлинк не на конфиг (%s); переведи его вручную", target)
		}
		return replaceSymlink(cfg, live)
	}

	if !cfgExists {
		if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
			return err
		}
		if err := os.Rename(live, cfg); err != nil {
			return fmt.Errorf("перенос %s в %s: %w", live, cfg, err)
		}
		return replaceSymlink(cfg, live)
	}

	if !wantDir && cfgInfo.Mode().IsRegular() && liveInfo.Mode().IsRegular() {
		same, err := sameFileContents(cfg, live)
		if err != nil {
			return err
		}
		if same {
			if err := os.Remove(live); err != nil {
				return err
			}
			return replaceSymlink(cfg, live)
		}
	}
	return fmt.Errorf("%s уже есть и в конфиге, и в dsh-home (%s); объедини их вручную", filepath.Base(cfg), live)
}

func sameFileContents(a, b string) (bool, error) {
	ab, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	bb, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(ab, bb), nil
}

func replaceSymlink(target, link string) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	tmp := link + ".agent-core-link"
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, link); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
