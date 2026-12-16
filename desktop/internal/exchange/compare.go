package exchange

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// PartDifference is measured on the two B-Reps in the same world frame.
// Missing = reference minus candidate. Extra = candidate minus reference.
type PartDifference struct {
	Candidate cad.ExactMetrics   `json:"candidate"`
	Reference cad.ExactMetrics   `json:"reference"`
	Missing   DifferenceMaterial `json:"missing"`
	Extra     DifferenceMaterial `json:"extra"`
	Tolerance float64            `json:"toleranceMM"`
	Match     bool               `json:"match"`
}

type DifferenceMaterial struct {
	Solids uint32    `json:"solids"`
	Volume float64   `json:"volume"`
	Center *cad.Vec3 `json:"center,omitempty"`
}

func CompareParts(candidate, reference *cad.ExactPlan) (PartDifference, error) {
	if candidate == nil || reference == nil {
		return PartDifference{}, fmt.Errorf("零件比较需要两个精确模型")
	}
	var report PartDifference
	err := run("compare", prepareHistory(func(w io.Writer) error {
		if err := writeRequest(w, candidate); err != nil {
			return err
		}
		return writeRequest(w, reference)
	}), func(_ string, data []byte) error {
		var err error
		report, err = readDifference(data)
		return err
	})
	return report, err
}

func readDifference(data []byte) (PartDifference, error) {
	invalid := fmt.Errorf("无效的零件差集结果")
	var d PartDifference
	if len(data) < 4 || string(data[:4]) != "OSM1" {
		return d, invalid
	}
	r := bytes.NewReader(data[4:])
	for _, m := range []*cad.ExactMetrics{&d.Candidate, &d.Reference} {
		v, err := cad.ReadExactMetrics(r)
		if err != nil || v.Solids != 1 || v.Shells == 0 {
			return d, invalid
		}
		*m = v
	}
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil || string(header[:]) != "ODF1" {
		return d, invalid
	}
	for _, material := range []*DifferenceMaterial{&d.Missing, &d.Extra} {
		if err := binary.Read(r, binary.LittleEndian, &material.Solids); err != nil || material.Solids > 200000 {
			return d, invalid
		}
		if material.Solids == 0 {
			continue
		}
		var v [4]float64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil || !(v[0] > 0) {
			return d, invalid
		}
		for _, x := range v {
			if !isFiniteFloat64(x) {
				return d, invalid
			}
		}
		material.Volume = v[0]
		p := cad.V3(v[1], v[2], v[3])
		material.Center = &p
	}
	if r.Len() != 0 {
		return d, invalid
	}
	d.Tolerance = 1e-6
	vTol := math.Max(1e-6, 1e-8*math.Max(d.Candidate.Volume, d.Reference.Volume))
	aTol := math.Max(1e-6, 1e-8*math.Max(d.Candidate.Area, d.Reference.Area))
	// A cut that failed silently in either direction must not certify a
	// replacement history. Independent mass and area checks are mandatory.
	d.Match = d.Missing.Solids == 0 && d.Extra.Solids == 0 && d.Candidate.Shells == d.Reference.Shells &&
		math.Abs(d.Candidate.Volume-d.Reference.Volume) <= vTol && math.Abs(d.Candidate.Area-d.Reference.Area) <= aTol
	return d, nil
}
