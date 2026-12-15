package exchange

import (
	"errors"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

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
