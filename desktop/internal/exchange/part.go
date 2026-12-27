package exchange

import (
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const partLimit = 128 << 20

// A document contains many small independent streams. Reusing the DEFLATE
// tables avoids allocating hundreds of KiB for every property or feature.
// Pools are per level because Writer.Reset keeps the compression parameters.
var swDeflaters, freeCADDeflaters sync.Pool

// Both offline archive formats need a compressed size before writing each
// entry. Bound the time between cancellation checks even for a single large
// B-Rep or cached assembly display stream.
func deflateEntry(ctx context.Context, dst io.Writer, data []byte, level int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var pool *sync.Pool
	switch level {
	case flate.BestCompression:
		pool = &swDeflaters
	case flate.DefaultCompression:
		pool = &freeCADDeflaters
	}
	var z *flate.Writer
	if pool != nil {
		z, _ = pool.Get().(*flate.Writer)
	}
	if z == nil {
		var err error
		z, err = flate.NewWriter(dst, level)
		if err != nil {
			return err
		}
	} else {
		z.Reset(dst)
	}
	if pool != nil {
		defer func() {
			// Release the caller's buffer even after cancellation or a write error.
			z.Reset(io.Discard)
			pool.Put(z)
		}()
	}
	for len(data) > 0 {
		n := min(len(data), 256<<10)
		if _, err := z.Write(data[:n]); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		data = data[n:]
	}
	if err := z.Close(); err != nil {
		return err
	}
	return ctx.Err()
}

func IsPartFormat(format string) bool {
	return format == "brep" || format == "fcstd" || format == "sldprt" || format == "f3d"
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

func importForeignPart(ctx context.Context, path, format string) (*cad.ImportedBody, error) {
	dir, err := os.MkdirTemp("", "opensolid-import-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := CheckPartHost(format); err != nil {
		return nil, err
	}
	step := filepath.Join(dir, "model.step")
	if format == "fcstd" || format == "brep" {
		var raw []byte
		if format == "brep" {
			var buf bytes.Buffer
			err = copyPartFile(&buf, path)
			raw = buf.Bytes()
		} else {
			raw, err = freeCADShape(path)
		}
		if err != nil {
			return nil, err
		}
		// Keep the native shape and its topology through the worker boundary.
		body, e := rebuildPartContext(ctx, &cad.ExactPlan{BRep: raw})
		if e != nil {
			return nil, e
		}
		body.Name, body.Format = filepath.Base(path), format
		return body, nil
	}
	err = convertVendor(ctx, format, path, step)
	if err != nil {
		return nil, err
	}
	body, _, err := importWithContext(ctx, step, "step", nil)
	if err != nil {
		return nil, err
	}
	body.Name, body.Format = filepath.Base(path), format
	return body, nil
}

// Stage native output independently of the destination. Reopen the actual
// generated file through the same import path before allowing publication.
func exportForeignPart(ctx context.Context, plan *cad.ExactPlan, format string, w io.Writer, style cad.ProductStyle, onVerified func(*cad.ImportedBody) error) (Report, error) {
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
	var retained, pending string
	if format == "sldprt" {
		retained = plan.SolidWorksGeometry()
		pending = plan.PendingSolidWorksGeometry()
	}
	prepareStep := func() error {
		return createPartFile(step, func(out io.Writer) error {
			var e error
			report, e = EvaluateContext(ctx, plan, "step", out)
			return e
		})
	}
	if retained != "" || pending != "" || format == "brep" || format == "fcstd" {
		// Always inspect the current OCCT model, even for a pristine base.
		report, err = EvaluateContext(ctx, plan, "", nil)
	} else {
		err = prepareStep()
	}
	if err != nil {
		return Report{}, err
	}
	if format == "sldprt" && report.Model.Solids == 0 && report.Model.SurfaceFaces == 0 {
		return Report{}, fmt.Errorf("SLDPRT 需要实体或独立曲面")
	}
	dst := filepath.Join(dir, "part."+format)
	solidWorks := format == "sldprt"
	var check *cad.ImportedBody
	if format == "fcstd" || format == "brep" {
		body, e := rebuildPartContext(ctx, plan)
		if e != nil {
			return Report{}, e
		}
		_, raw, e := body.ExchangeData()
		if e != nil {
			return Report{}, e
		}
		err = createPartFile(dst, func(out io.Writer) error {
			if format == "brep" {
				_, e := out.Write(raw)
				return e
			}
			return writeFreeCAD(ctx, out, raw)
		})
	} else if solidWorks {
		style.Material = strings.TrimSpace(style.Material)
		if style.Density == 0 {
			style.Density = 7850 // the CAD default for unspecified densities
		}
		if style.Material == "" && style.Density != 7850 {
			style.Material = fmt.Sprintf("%g kg/m³", style.Density)
		}
		if pending != "" {
			trial := filepath.Join(dir, "trial.sldprt")
			check = checkSavedSWGeometry(ctx, plan, pending, trial, style, report)
			if check != nil {
				dst = trial
				report.RevalidatedDefinitions = 1
			} else if err = ctx.Err(); err == nil {
				// A modified packet, incompatible reader or differently
				// parameterized B-Rep cannot serve as the exact source.
				err = prepareStep()
			}
		}
		if check == nil && err == nil {
			if retained != "" {
				err = writeSWBodies(ctx, strings.NewReader(retained), dst, style, report, plan.HiddenSolids)
			} else {
				err = writeSWPart(ctx, step, dst, style, report, plan)
			}
		}
	} else {
		err = convertVendor(ctx, format, step, dst)
	}
	if err != nil {
		return Report{}, err
	}
	if check == nil {
		check, _, err = importWithContext(ctx, dst, format, nil)
		if err != nil {
			return Report{}, fmt.Errorf("零件回读失败：%w", err)
		}
	}
	if solidWorks {
		hidden, e := plan.SolidWorksHidden(check)
		if e != nil {
			return Report{}, e
		}
		if check.Parasolid == nil || !slices.Equal(hidden, check.Parasolid.HiddenSolids) {
			return Report{}, fmt.Errorf("SLDPRT 回读的隐藏实体不符")
		}
		report.HiddenSolidCount = len(hidden)
	}
	if solidWorks && style.Material != "" && (check.Parasolid == nil || check.Parasolid.Material != style.Material || check.Parasolid.MaterialDensity != style.Density) {
		return Report{}, fmt.Errorf("SLDPRT 回读材料或密度不符")
	}
	after, brep, err := check.ExchangeData()
	if err != nil {
		return Report{}, err
	}
	before := report.Model
	if solidWorks && before.SurfaceFaces != after.SurfaceFaces {
		return Report{}, fmt.Errorf("SLDPRT 回读的独立曲面数不符，预期 %d，实际 %d", before.SurfaceFaces, after.SurfaceFaces)
	}
	if !sameExchangeGeometry(before, after) {
		return Report{}, fmt.Errorf("零件回读的实体数、体积或面积发生变化，已中止导出")
	}
	// Byte-identical OCCT solids after an independent re-import are an
	// exact match. Avoid a costly boolean operation on coincident faces.
	identical := len(plan.Steps) == 0 && len(brep) > 0 && bytes.Equal(brep, plan.BRep)
	if solidWorks && before.Solids == 1 && before.SurfaceFaces == 0 && !identical {
		diff, err := comparePartsContext(ctx, &cad.ExactPlan{BRep: brep}, plan)
		if err != nil {
			return Report{}, fmt.Errorf("SLDPRT 双向差集检查失败：%w", err)
		}
		if !diff.Match {
			return Report{}, fmt.Errorf("SLDPRT 回读几何不符，缺失 %.6g mm³，多出 %.6g mm³", diff.Missing.Volume, diff.Extra.Volume)
		}
	} else if solidWorks && before.Solids > 0 && !identical {
		// A translation of one disconnected solid can preserve volume and area.
		if err := checkSolidWorksMoments(ctx, plan, &cad.ExactPlan{BRep: brep}); err != nil {
			return Report{}, err
		}
	}
	if onVerified != nil {
		if err := onVerified(check); err != nil {
			return Report{}, err
		}
	}
	report.Readback = &after
	return report, copyPartFile(contextWriter{ctx, w}, dst)
}

// The trial stays private. The offline reader must reconstruct the same
// B-Rep byte for byte and regenerate exactly the same standalone topology
// from the reachable records, without source attributes or external links.
// Require both properties before permitting normal publication checks.
func checkSavedSWGeometry(ctx context.Context, plan *cad.ExactPlan, packet, path string, style cad.ProductStyle, report Report) *cad.ImportedBody {
	if err := writeSWBodies(ctx, strings.NewReader(packet), path, style, report, plan.HiddenSolids); err != nil {
		return nil
	}
	body, _, err := importWithContext(ctx, path, "sldprt", nil)
	if err != nil || !plan.ConfirmsSolidWorksGeometry(body) {
		return nil
	}
	return body
}

// Use a uniform density, independent of the document's material assignments.
func checkSolidWorksMoments(ctx context.Context, want, got *cad.ExactPlan) error {
	a, err := evaluatePartContext(ctx, want, "", nil, 1000)
	if err != nil {
		return err
	}
	b, err := evaluatePartContext(ctx, got, "", nil, 1000)
	if err != nil {
		return err
	}
	if !sameSolidWorksMoments(a, b) {
		return fmt.Errorf("SOLIDWORKS 回读的实体、体积、面积、重心或惯量不符")
	}
	return nil
}

func sameSolidWorksMoments(a, b Report) bool {
	if !sameExchangeGeometry(a.Model, b.Model) || a.MassProperties == nil || b.MassProperties == nil || a.MassProperties.CenterOfMass.Sub(b.MassProperties.CenterOfMass).Len() > 1e-5 {
		return false
	}
	u, v := a.MassProperties.InertiaCOM, b.MassProperties.InertiaCOM
	tol := math.Max(1e-8, 1e-5*max(u.Ixx, u.Iyy, u.Izz))
	return max(math.Abs(u.Ixx-v.Ixx), math.Abs(u.Iyy-v.Iyy), math.Abs(u.Izz-v.Izz), math.Abs(u.Ixy-v.Ixy), math.Abs(u.Ixz-v.Ixz), math.Abs(u.Iyz-v.Iyz)) <= tol
}

func sameExchangeGeometry(before, after cad.ExactMetrics) bool {
	closeEnough := func(a, b float64) bool { return math.Abs(a-b) <= math.Max(1e-5, a*1e-5) }
	return before.Solids == after.Solids && (before.SurfaceFaces == 0) == (after.SurfaceFaces == 0) &&
		closeEnough(before.Volume, after.Volume) && closeEnough(before.Area, after.Area) && closeEnough(before.SurfaceArea, after.SurfaceArea)
}
