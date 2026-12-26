package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Keep the previous file intact until the complete replacement has been
// flushed and closed. Same-directory staging avoids cross-device renames.
func replaceFile(path string, write func(*os.File) error) error {
	return stageFile(path, write, os.Rename)
}

// A long-running export checks document identity under the same lock as
// publication, after flushing the staging file outside the workspace lock.
func stageFile(path string, write func(*os.File) error, publish func(temp, dst string) error) error {
	mode := os.FileMode(0600)
	info, err := os.Lstat(path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if exchange.IsSolidWorksFormat(extensionOf(path)) {
				return fmt.Errorf("SOLIDWORKS 目标不能是符号链接：%s", path)
			}
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			if exchange.IsSolidWorksFormat(extensionOf(path)) {
				return fmt.Errorf("不能通过符号链接覆盖 SOLIDWORKS 文件：%s", path)
			}
			info, err = os.Stat(path)
			if err != nil {
				return err
			}
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
			return fmt.Errorf("无法覆盖非普通文件或只读文件：%s", path)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".opensolid-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	err = write(f)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return publish(name, path)
}
