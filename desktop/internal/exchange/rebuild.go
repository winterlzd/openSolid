package exchange

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// ActivateFreshImport is only for a verified STEP/IGES worker archive, including
// translated SLDPRT bases. The worker checked the B-Rep and produced the mesh.
// Saved documents must never create an OCCT checkpoint from file data.
func ActivateFreshImport(d *cad.Document, b, previous *cad.BuildResult) error {
	if d.Imported == nil || len(d.Features) != 0 || previous != nil {
		return ActivatePart(d, b, previous)
	}
	return b.ActivateNative(d, nil, func(plan *cad.ExactPlan) (*cad.ImportedBody, *cad.ExactMetrics, error) {
		_, raw, err := d.Imported.ExchangeData()
		if err == nil && len(plan.Steps) == 0 && bytes.Equal(raw, plan.BRep) {
			return d.Imported, nil, nil
		}
		body, err := RebuildPart(plan)
		return body, nil, err
	})
}

// ActivateOpenedPart only runs on initial load. A large, unedited import
// already has a checked display mesh. Re-tessellating it can exhaust the
// worker timeout before the first frame. Keep the original B-Rep for exact
// requests, without claiming native validation or seeding a checkpoint.
func ActivateOpenedPart(d *cad.Document, b, previous *cad.BuildResult) error {
	const largeArchive = 8 << 20
	if previous == nil && !d.RequireExact && d.Imported != nil && len(d.Imported.Archive) >= largeArchive &&
		len(d.Features) == 0 && b.Error == "" && b.ImportedMetrics != nil && b.ImportedMetrics.SurfaceFaces == 0 &&
		len(b.Bodies) > 0 && len(b.BodyTess) == len(b.Bodies) {
		b.Kernel = cad.KernelStatus{Source: "archive", Reason: "使用文件内的显示网格，尚未重新验证 B-Rep。精确检查或重建时调用 OCCT。"}
		return nil
	}
	return ActivatePart(d, b, previous)
}

// Keep external process management out of the portable Go CAD package.
func ActivatePart(d *cad.Document, b, previous *cad.BuildResult) error {
	return ActivatePartContext(context.Background(), d, b, previous)
}

func ActivatePartContext(ctx context.Context, d *cad.Document, b, previous *cad.BuildResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := resolveScaleCenters(ctx, d, b, previous); err != nil {
		return err
	}
	err := b.ActivateNative(d, previous, func(plan *cad.ExactPlan) (*cad.ImportedBody, *cad.ExactMetrics, error) {
		body, err := rebuildPartContext(ctx, plan)
		if errors.Is(err, ErrLegacyWorker) && !d.RequireExact {
			report, err := evaluatePartContext(ctx, plan, "", nil, 0)
			return nil, &report.Model, err
		}
		return body, nil, err
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// ResolveScaleCenters completes provisional edit frames before native
// evaluation. The same operation is available to cold CLI exporters.
func ResolveScaleCenters(ctx context.Context, d *cad.Document, b *cad.BuildResult) error {
	return resolveScaleCenters(ctx, d, b, nil)
}

func resolveScaleCenters(ctx context.Context, d *cad.Document, b, previous *cad.BuildResult) error {
	if !b.NeedsScaleCenters() {
		return ctx.Err()
	}
	return b.ResolveScaleCenters(ctx, d, previous, ScaleProbe(ctx))
}

// ScaleProbe supplies a cancellable evaluator for a private edit trial.
// Pure-Go builds keep provisional previews when the worker is absent.
func ScaleProbe(ctx context.Context) cad.ScaleProbe {
	if !Available() {
		return nil
	}
	return func(p *cad.ExactPlan, table []float64) ([]cad.Vec3, int, error) {
		return scaleCenters(ctx, p, table)
	}
}

// Integrate the entire prefix in a single worker call. Use unit-density
// moments regardless of material overrides or component visibility.
func scaleCenters(ctx context.Context, plan *cad.ExactPlan, table []float64) ([]cad.Vec3, int, error) {
	count := 1
	if len(table) > 0 {
		count = int(table[0])
	}
	var out []cad.Vec3
	var solids int
	err := runContext(ctx, "inspect", prepareHistoryContext(ctx, partRequest(plan, table)), func(_ string, data []byte) error {
		r := bytes.NewReader(data[4:])
		model, err := cad.ReadShapeMetrics(r, string(data[:4]) == "OSM2")
		if err != nil {
			return err
		}
		solids = int(model.Solids)
		if solids < count {
			return fmt.Errorf("精确缩放输入缺少实体")
		}
		parts, err := decodeMoments(data[len(data)-r.Len():], count, model.Volume)
		if err != nil {
			return err
		}
		var sum float64
		for _, part := range parts {
			sum += part.Volume
			out = append(out, part.Center)
		}
		if math.Abs(model.Volume-sum) > math.Max(1e-5, 1e-6*model.Volume) {
			return fmt.Errorf("精确缩放输入分组的总体积不一致")
		}
		return nil
	})
	return out, solids, err
}
