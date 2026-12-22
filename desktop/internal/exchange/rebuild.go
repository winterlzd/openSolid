package exchange

import (
	"bytes"
	"errors"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// ActivateFreshImport is only for a verified STEP/IGES worker archive, including
// translated SLDPRT bases. The worker checked the B-Rep and produced the mesh.
// Saved documents still go through ActivatePart, even for zero-step history.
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

// Keep external process management out of the portable Go CAD package.
func ActivatePart(d *cad.Document, b, previous *cad.BuildResult) error {
	return b.ActivateNative(d, previous, func(plan *cad.ExactPlan) (*cad.ImportedBody, *cad.ExactMetrics, error) {
		body, err := RebuildPart(plan)
		if errors.Is(err, ErrLegacyWorker) && !d.RequireExact {
			report, err := InspectPart(plan, 0)
			return nil, &report.Model, err
		}
		return body, nil, err
	})
}
