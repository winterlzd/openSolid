package exchange

import (
	"bytes"
	"context"
	"errors"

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
	return b.ActivateNative(d, previous, func(plan *cad.ExactPlan) (*cad.ImportedBody, *cad.ExactMetrics, error) {
		body, err := rebuildPartContext(ctx, plan)
		if errors.Is(err, ErrLegacyWorker) && !d.RequireExact {
			report, err := evaluatePartContext(ctx, plan, "", nil, 0)
			return nil, &report.Model, err
		}
		return body, nil, err
	})
}
