package cad

import (
	"fmt"
	"math"
)

// OSG1 14/18 describes one disk minus a second, intersecting disk.
// The wire must carry exactly one convex and one concave authored arc.
// General non-convex outlines cannot use this two-support certificate.
const (
	ruledCrescentDraft    = 18
	ruledInclinedCrescent = 19 // same two signed supports and the 14/17 plane header
)

func crescentProfile(ring []exactSeg) bool {
	return len(ring) == 2 && ring[0].kind == 1 && ring[1].kind == 1 &&
		(ring[0].sweep > 0 && ring[1].sweep < 0 || ring[1].sweep > 0 && ring[0].sweep < 0)
}

func (d *Document) usesCrescentDraft(f *Feature) bool {
	if f.Kind != FeatExtrude || f.Thin || f.Draft == 0 && f.Draft2 == 0 || d.Sketch(f.SketchID) == nil {
		return false
	}
	op, sk, err := d.solidProfileInput(f)
	if err != nil || sk == nil {
		return false
	}
	sk, err = prepareSolidProfile(&op, sk)
	if err != nil {
		return false
	}
	regions, err := sk.profileRegions()
	return err == nil && hasCrescentRegion(regions)
}

func hasCrescentRegion(regions []profileRegion) bool {
	for _, r := range regions {
		if len(r) > 0 && crescentProfile(r[0]) {
			return true
		}
	}
	return false
}

// The two radii are R+t and r-t. Their sum is constant, their difference
// affine, and the squared intersection chord is proportional to
// d²-(R-r+2t)². Strict endpoint bounds certify two roots at every height.
// The sine of the corner turn may also attain a minimum at equal radii.
func (d convexDraft) checkCrescent() error {
	a, b := d.edges[0], d.edges[1]
	if a.sweep < 0 {
		a, b = b, a
	}
	dist, sum := a.center.Dist(b.center), a.radius+b.radius
	if !(dist > exactGeomTol && sum-dist > exactGeomTol) {
		return fmt.Errorf("月牙拔模需要两个不同圆心且严格相交的圆")
	}
	equal := (b.radius - a.radius) / 2
	for _, t := range []float64{d.lo, d.hi, min(d.hi, max(d.lo, equal))} {
		ra, rb := a.radius+t, b.radius-t
		if !(ra > exactGeomTol && rb > exactGeomTol && dist-math.Abs(ra-rb) > exactGeomTol) {
			return fmt.Errorf("月牙拔模使两圆退化、相切或相互包含")
		}
		_, half, ok := circleCircleRoots(a.center, ra, b.center, rb)
		// A support error of 1e-7 mm (OCCT confusion) is amplified
		// by 1/sin(turn) at a root. Keep it below the endpoint budget.
		if !ok || !(2*half > exactEndpointTol && half*dist/(ra*rb) > 1e-7/exactEndpointTol) {
			return fmt.Errorf("月牙拔模两交点或交角过近")
		}
	}
	return nil
}

// Both seams point from the retained disk to the cutter. At every
// station that generator lies inside the cut on the first disk and
// outside the stock on the second. No analytical wall is split.
func (d convexDraft) encodeCrescent(values []float64, base extrusionStation) []float64 {
	if values[0] == ruledInclinedDraft {
		values[0] = ruledInclinedCrescent
	} else {
		values[0] = ruledCrescentDraft
		if len(d.slopes) == 1 {
			values = append(values, 0, 0)
		}
	}
	a, b := d.edges[0], d.edges[1]
	if a.sweep < 0 {
		a, b = b, a
	}
	u := b.center.Sub(a.center).Unit()
	return append(values, a.center.X, a.center.Y, u.X, u.Y, a.radius+base.offset,
		b.center.X, b.center.Y, u.X, u.Y, b.radius-base.offset)
}

// Nearly coincident arcs must have corresponding samples and diagonals.
// Otherwise their different facet errors can exceed the local wall
// thickness. The notch traverses those samples backwards, so return
// the half-open range of quads where its diagonal must be reversed.
func (d convexDraft) pairCrescentStrips(counts []int) (int, int) {
	if !crescentProfile(d.edges) {
		return 0, 0
	}
	n := max(counts[0], counts[1])
	counts[0], counts[1] = n, n
	if d.edges[0].sweep < 0 {
		return 0, n
	}
	return n, 2 * n
}
