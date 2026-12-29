package cad

const (
	SheetBatchSize      = 128
	SheetPatchLimit     = 16384
	SheetParameterLimit = 1 << 24
)

// Stream only independent tensor-product sheets. Nested tools and solids
// still use the original history ABI and share its parameter allowance.
func (s ExactStep) StreamSheet() bool {
	return s.Kind == exactSurface && len(s.Values) >= 4 && s.Values[0] == 6 && (s.Values[1] > SheetBatchSize || len(s.Values) > 1<<16)
}

type HistoryBudget struct{ ordinary, sheets int }

func (b *HistoryBudget) Add(s ExactStep) bool {
	if s.StreamSheet() {
		b.sheets += len(s.Values)
		return b.sheets <= SheetParameterLimit
	}
	b.ordinary += len(s.Values)
	return b.ordinary <= 1<<20
}
