package exchange

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func init() { cad.SampleTrimEdges = sampleTrimEdges }

func sampleTrimEdges(m *cad.MeasurementModel, edges []cad.TrimEdge) ([][]cad.TrimJet, error) {
	if err := m.Prepare(RebuildPart); err != nil {
		return nil, err
	}
	refs, err := m.TrimReferences(edges)
	if err != nil {
		return nil, err
	}
	// OMT3 accepts 2..512 references. Resolve the B-Rep only once and
	// avoid leaving a single reference in the final request.
	result := make([][]cad.TrimJet, len(refs))
	for start := 0; start < len(refs); {
		end := min(start+512, len(refs))
		if len(refs)-end == 1 {
			end--
		}
		if err := sampleTrimBatch(m, refs[start:end], result[start:end]); err != nil {
			return nil, fmt.Errorf("剪裁边 %d–%d: %w", start+1, end, err)
		}
		start = end
	}
	return result, nil
}

func sampleTrimBatch(m *cad.MeasurementModel, refs []cad.TrimmedReference, result [][]cad.TrimJet) error {
	magic := uint32(0x33544d4f) // OMT3, witnesses and full second form
	for _, ref := range refs {
		if ref.Winding {
			magic = 0x38544d4f // OMT8 appends the maximum sampled 3D edge residual.
			break
		}
		if ref.MultiSpan {
			magic = max(magic, 0x34544d4f)
			if len(ref.Witness) >= 3 {
				magic = 0x35544d4f // OMT5 reports native periodic fragments per logical edge.
			}
		}
	}
	return run("measure", prepareHistory(func(w io.Writer) error {
		write := func(v any) error { return binary.Write(w, binary.LittleEndian, v) }
		if err := write([4]uint32{magic, 1, uint32(len(refs)), m.Faces}); err != nil {
			return err
		}
		if err := writeRequest(w, &cad.ExactPlan{BRep: m.BRep}); err != nil {
			return err
		}
		for _, r := range refs {
			for _, v := range []any{r.Face, r.Mate, r.Area} {
				if err := write(v); err != nil {
					return err
				}
			}
			if err := writeWitness(w, r); err != nil {
				return err
			}
		}
		return nil
	}), func(_ string, data []byte) error {
		bad := fmt.Errorf("OCCT 剪裁边采样响应无效")
		if len(data) < 8 || binary.LittleEndian.Uint32(data[4:]) != magic {
			return bad
		}
		r := bytes.NewReader(data[8:])
		read := func(v any) error { return binary.Read(r, binary.LittleEndian, v) }
		for i := range result {
			var n uint32
			if read(&n) != nil || n < 1 || n > 2 {
				return bad
			}
			parts := uint32(1)
			var fragments uint32
			if magic >= 0x35544d4f && (read(&fragments) != nil || fragments > 64 || fragments > 0 && n != 1) {
				return bad
			}
			if magic >= 0x34544d4f && (read(&parts) != nil || parts < 1 || parts > 64 || n > 1 && parts > 1) {
				return bad
			}
			var turns, axial uint32
			var cuts []float64
			if magic == 0x38544d4f {
				cuts = make([]float64, parts+1)
				if read(&turns) != nil || turns >= parts || read(&axial) != nil || axial >= parts || read(cuts) != nil || cuts[0] != 0 || cuts[parts] != 1 {
					return bad
				}
				for k := range parts {
					if !(cuts[k+1] > cuts[k]) {
						return bad
					}
				}
			}
			for j := uint32(0); j < n*parts; j++ {
				var samples [257][12]float64
				if read(&samples) != nil {
					return bad
				}
				for k, a := range samples {
					for _, x := range a {
						if !isFiniteFloat64(x) {
							return bad
						}
					}
					p := cad.V3(a[0], a[1], a[2])
					if j > 0 && k == 0 {
						if result[i][len(result[i])-1].P.Dist(p) > 1e-6 {
							return bad
						}
						if parts > 1 {
							result[i][len(result[i])-1].SupportKnot = true
						}
						continue
					}
					result[i] = append(result[i], cad.TrimJet{P: p, Across: cad.V3(a[3], a[4], a[5]), Normal: cad.V3(a[6], a[7], a[8]), K: a[9], Mixed: a[10], Along: a[11], FullForm: true})
					if refs[i].Winding && k == 256 {
						result[i][len(result[i])-1].Station = cuts[j+1]
					}
				}
			}
			result[i][0].PeriodicFragments = int(fragments)
			result[i][0].PhaseTurns = int(turns)
			result[i][0].AxialTurns = int(axial)
			if magic == 0x38544d4f {
				var gap float64
				if read(&gap) != nil || !(gap >= 0 && gap <= 1e-6) {
					return bad
				}
				result[i][0].NativeGap = gap
			}
		}
		if r.Len() != 0 {
			return bad
		}
		return nil
	})
}
