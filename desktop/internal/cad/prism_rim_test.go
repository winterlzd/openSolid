package cad

import (
	"math"
	"testing"
)

func TestCylinderRimSeamOnClippedChord(t *testing.T) {
	cap := FaceSurface{Planar: true, Kind: SurfacePlane, Normal: V3(0, 1, 0), Origin: V3(0, 8, 0)}
	wall := FaceSurface{Kind: SurfaceCylinder, Normal: V3(0, -1, 0), Origin: V3(7, 4, 2), Radius: 4}
	center := V3(7, 8, 2)
	var ring []Vec3
	for i := range 48 {
		y, x := math.Sincos(2 * math.Pi * float64(i) / 48)
		ring = append(ring, center.Add(V3(x, 0, y).Scale(wall.Radius)))
	}
	seam := ring[0].Add(ring[47]).Scale(.5)
	pts := append(append([]Vec3{seam}, ring...), seam)
	kind, c, _, r, ok := cylinderRim(pts, wall, cap)
	if !ok || kind != "circle" || c != center || r != 4 {
		t.Fatal(kind, c, r, ok)
	}
	if _, _, _, _, ok := cylinderRim(pts[:20], cap, wall); ok {
		t.Fatal("open arc starts off its circle")
	}
	pts[9] = pts[9].Add(V3(0, 1e-3, 0))
	if _, _, _, _, ok := cylinderRim(pts, wall, cap); ok {
		t.Fatal("non-planar rim")
	}
}
