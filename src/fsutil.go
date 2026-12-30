package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// writeAtomic пишет файл целиком через временный файл рядом: читатель
// никогда не увидит половину, а сбой посреди записи не испортит старый файл.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-core-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// backupFile копирует файл в <path>.bak-<unix> и возвращает путь копии.
func backupFile(path string) (string, error) {
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return "", err
	}
	dstPath := fmt.Sprintf("%s.bak-%d", path, time.Now().Unix())
	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, st.Mode().Perm())
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return "", err
	}
	if err := dst.Close(); err != nil {
		return "", err
	}
	return dstPath, nil
}

// writeOwned пишет файл с бэкапом. owned=false — файл принадлежит другому
// инструменту (живой профиль DSH): существующий файл не трогаем без --force,
// иначе снова затрём чужие плагины.
func writeOwned(path string, data []byte, mode os.FileMode, owned, force bool) error {
	_, statErr := os.Stat(path)
	exists := statErr == nil
	if !owned && exists && !force {
		return fmt.Errorf("%s принадлежит DSH; перезапись только с --force", path)
	}
	if gFlags.dryRun {
		return nil
	}
	if exists {
		if _, err := backupFile(path); err != nil {
			return err
		}
	}
	return writeAtomic(path, data, mode)
}
