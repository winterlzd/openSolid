package exchange

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const partLimit = 128 << 20

func IsPartFormat(format string) bool {
	return format == "fcstd" || format == "sldprt" || format == "f3d"
}

func createPartFile(path string, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func copyPartFile(w io.Writer, path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > partLimit {
		return fmt.Errorf("零件交换文件须为 128 MiB 以内的非空普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(w, io.LimitReader(f, st.Size()+1))
	if err == nil && n != st.Size() {
		return fmt.Errorf("交换文件在读取时发生变化")
	}
	return err
}

func importForeignPart(path, format string) (*cad.ImportedBody, error) {
	if format == "sldprt" {
		doc, err := ImportSolidWorks(path, "skip")
		if err != nil {
			return nil, err
		}
		return doc.Imported, nil
	}
	dir, err := os.MkdirTemp("", "opensolid-import-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := CheckPartHost(format); err != nil {
		return nil, err
	}
	step := filepath.Join(dir, "model.step")
	if format == "fcstd" {
		raw, e := freeCADShape(path)
		if e != nil {
			return nil, e
		}
		// Reuse the isolated worker's analytic B-Rep reader and STEP
		// validation. The normal STEP import supplies the display cache.
		err = createPartFile(step, func(w io.Writer) error {
			_, e := Evaluate(&cad.ExactPlan{BRep: raw}, "step", w)
			return e
		})
	} else {
		err = convertVendor(format, path, step)
	}
	if err != nil {
		return nil, err
	}
	body, err := Import(step, "step")
	if err != nil {
		return nil, err
	}
	body.Name, body.Format = filepath.Base(path), format
	return body, nil
}

// Stage native output independently of the destination. Reopen the actual
// generated file through the same import path before allowing publication.
func exportForeignPart(plan *cad.ExactPlan, format string, w io.Writer) (Report, error) {
	var report Report
	if err := CheckPartHost(format); err != nil {
		return report, err
	}
	dir, err := os.MkdirTemp("", "opensolid-export-*")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(dir)
	step := filepath.Join(dir, "model.step")
	err = createPartFile(step, func(out io.Writer) error {
		var e error
		report, e = Evaluate(plan, "step", out)
		return e
	})
	if err != nil {
		return Report{}, err
	}
	dst := filepath.Join(dir, "part."+format)
	if format == "fcstd" {
		body, e := Import(step, "step")
		if e != nil {
			return Report{}, e
		}
		_, raw, e := body.ExchangeData()
		if e != nil {
			return Report{}, e
		}
		err = createPartFile(dst, func(out io.Writer) error { return writeFreeCAD(out, raw) })
	} else {
		err = convertVendor(format, step, dst)
	}
	if err != nil {
		return Report{}, err
	}
	check, err := importForeignPart(dst, format)
	if err != nil {
		return Report{}, fmt.Errorf("零件回读失败：%w", err)
	}
	after, _, err := check.ExchangeData()
	if err != nil {
		return Report{}, err
	}
	before := report.Model
	closeEnough := func(a, b float64) bool { return math.Abs(a-b) <= math.Max(1e-5, a*1e-5) }
	if before.Solids != after.Solids || (before.SurfaceFaces == 0) != (after.SurfaceFaces == 0) ||
		!closeEnough(before.Volume, after.Volume) || !closeEnough(before.Area, after.Area) || !closeEnough(before.SurfaceArea, after.SurfaceArea) {
		return Report{}, fmt.Errorf("零件回读的实体数、体积或面积发生变化，已中止导出")
	}
	report.Readback = &after
	return report, copyPartFile(w, dst)
}
