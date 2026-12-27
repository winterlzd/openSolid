package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func extensionOf(path string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}

// SetDefaultSolidWorks only changes suggestions in first-save and Save As panels.
func (s *Solid) SetDefaultSolidWorks(enabled bool) {
	s.mu.Lock()
	s.defaultSolidWorks = enabled
	s.mu.Unlock()
}

// Some system pickers return the user's bare name. They have not asked for
// permission to replace an existing file with the completed extension.
func completeDialogPath(path, ext string) (string, error) {
	if path == "" || filepath.Ext(path) != "" {
		return path, nil
	}
	path += "." + ext
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("文件 %s 已存在，请选择完整文件名以确认替换", filepath.Base(path))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return path, nil
}

func solidWorksFormat(kind DocKind) string {
	switch kind {
	case DocKindPart:
		return "sldprt"
	case DocKindAssembly:
		return "sldasm"
	case DocKindDrawing:
		return "slddrw"
	}
	return ""
}

// Keep source links, backups and recovery on editable documents. A paired
// save also remembers its exchange target for subsequent Save commands.
func (t *docTab) saveTarget() string {
	if t.solidWorksPath != "" {
		return t.solidWorksPath
	}
	return t.path
}

func (s *Solid) checkSWDestinationLocked(path string, saving *docTab) error {
	if !exchange.IsSolidWorksFormat(extensionOf(path)) {
		return nil
	}
	st, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if st != nil && !st.Mode().IsRegular() {
		return fmt.Errorf("请为 SOLIDWORKS 选择普通文件路径")
	}
	aliases := func(other string) bool {
		if other == "" {
			return false
		}
		if sameFilePath(path, other) {
			return true
		}
		fi, err := os.Stat(other)
		return st != nil && err == nil && os.SameFile(st, fi)
	}
	for _, t := range s.ws.tabs {
		if aliases(t.importSource) {
			return fmt.Errorf("请另选文件名，不能覆盖已导入的 SOLIDWORKS 源文件")
		}
		if t != saving && aliases(t.solidWorksPath) {
			return fmt.Errorf("目标文件已与打开的文档关联，请另选文件名")
		}
	}
	if saving != nil {
		companion := path + editableExtension(saving.kind)
		if info, err := os.Lstat(companion); err == nil {
			if !info.Mode().IsRegular() || !sameFilePath(companion, saving.path) {
				return fmt.Errorf("可编辑副本 %s 已存在，请另选文件名", filepath.Base(companion))
			}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func editableExtension(kind DocKind) string {
	switch kind {
	case DocKindAssembly:
		return ".osa"
	case DocKindDrawing:
		return ".osdrw"
	default:
		return ".osd"
	}
}

func (s *Solid) writeSolidWorks(w io.Writer, format string, target exportTarget, native []byte) error {
	if format != "slddrw" {
		target.displayAssembly = format == "sldasm"
		target.displayPart = format == "sldprt"
		job, err := s.exactPlan(target)
		if err != nil {
			return err
		}
		_, err = job.evaluate(context.Background(), format, w)
		return err
	}
	// Hold the workspace lock only for source resolution on each page. Bitmap
	// generation, host conversion and readback can run without blocking input.
	s.mu.Lock()
	t, _, err := s.requireDrawingTab()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err = target.validate(t); err != nil {
		s.mu.Unlock()
		return err
	}
	if native == nil {
		native, err = t.marshalDoc()
	}
	active := t.activeSheetID
	s.mu.Unlock()
	if err != nil {
		return err
	}
	doc, err := cad.UnmarshalDrawing(native)
	if err != nil {
		return err
	}
	doc.ActiveSheetID = active
	return exchange.WriteSolidWorksDrawing(w, doc, func(id string) (*cad.DrawingBuildResult, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := target.validate(s.ws.activeTab()); err != nil {
			return nil, err
		}
		return doc.Rebuild(id, s.ws), nil
	})
}

// Both temporary files are already closed, flushed and verified. A new
// companion never replaces a pre-existing file. Restore the previous one
// if publishing the exchange file fails after replacing the companion.
func (s *Solid) publishSavedFilesLocked(t *docTab, temp, dst, swTemp, swDst string) error {
	if swTemp == "" {
		return os.Rename(temp, dst)
	}
	if err := s.checkSWDestinationLocked(swDst, t); err != nil {
		return err
	}
	if extensionOf(swDst) != solidWorksFormat(t.kind) || !sameFilePath(dst, swDst+editableExtension(t.kind)) || t.editID != "" || t.edit3DID != "" || t.dragSession != nil || t.asmDrag != nil {
		return fmt.Errorf("保存目标或编辑状态已更改，请重新保存")
	}
	previous := temp + ".previous"
	replace := false
	if _, err := os.Lstat(dst); err == nil {
		if !sameFilePath(dst, t.path) {
			return fmt.Errorf("可编辑副本 %s 已存在，请另选文件名", filepath.Base(dst))
		}
		if err := os.Link(dst, previous); err != nil {
			return err
		}
		replace = true
	} else if !os.IsNotExist(err) {
		return err
	}
	if replace {
		if err := os.Rename(temp, dst); err != nil {
			os.Remove(previous)
			return err
		}
	} else if err := os.Link(temp, dst); err != nil {
		return err
	}
	if err := os.Rename(swTemp, swDst); err != nil {
		if replace {
			if restore := os.Rename(previous, dst); restore != nil {
				return fmt.Errorf("保存失败：%v。原副本保留在 %s：%w", err, previous, restore)
			}
		} else {
			os.Remove(dst)
		}
		return err
	}
	if replace {
		os.Remove(previous)
	}
	return nil
}
