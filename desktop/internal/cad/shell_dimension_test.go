package cad

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

type expectedPlanarFace struct {
	id        TopoID
	featureID string // checked only if non-empty
	normal    Vec3
	planeW    float64 // normal · p for any point p on the face
	area      float64
}

func assertPlanarShellFaces(t *testing.T, shell *Mesh, expected []expectedPlanarFace) {
	t.Helper()

	if len(shell.FaceIDs) != len(shell.Tris) {
		t.Fatalf("FaceIDs len %d != Tris len %d", len(shell.FaceIDs), len(shell.Tris))
	}
	if len(shell.Faces) != len(expected) {
		var gotIDs []string
		for id := range shell.Faces {
			gotIDs = append(gotIDs, string(id))
		}
		t.Fatalf("shell.Faces count = %d (%v), want %d", len(shell.Faces), gotIDs, len(expected))
	}

	tess := shell.BuildTessellation("shell_check")
	if probs := TopologyProblems([]*Tessellation{tess}); len(probs) > 0 {
		t.Fatalf("TopologyProblems = %v, want empty", probs)
	}

	fgByID := make(map[TopoID]FaceGroup, len(tess.FaceGroups))
	for _, fg := range tess.FaceGroups {
		if fg.Disconnected {
			t.Fatalf("FaceGroup %s is disconnected", fg.ID)
		}
		fgByID[fg.ID] = fg
	}

	trisByID := make(map[TopoID][]int)
	for ti, fid := range shell.FaceIDs {
		trisByID[fid] = append(trisByID[fid], ti)
	}

	for _, exp := range expected {
		sf, ok := shell.Faces[exp.id]
		if !ok {
			t.Fatalf("missing FaceSurface for %s", exp.id)
		}
		if sf.ID != exp.id {
			t.Fatalf("face %s has mismatched sf.ID = %s", exp.id, sf.ID)
		}
		if exp.featureID != "" && sf.FeatureID != exp.featureID {
			t.Fatalf("face %s FeatureID = %q, want %q", exp.id, sf.FeatureID, exp.featureID)
		}
		if sf.Kind != SurfacePlane || !sf.Planar {
			t.Fatalf("face %s metadata kind=%s planar=%v, want plane/true", exp.id, sf.Kind, sf.Planar)
		}
		if sf.Normal.Dot(exp.normal) < 1-1e-5 {
			t.Fatalf("face %s sf.Normal = %+v, want %+v", exp.id, sf.Normal, exp.normal)
		}
		if gotW := exp.normal.Dot(sf.Origin); math.Abs(gotW-exp.planeW) > 1e-4 {
			t.Fatalf("face %s sf.Origin %+v plane offset = %.6f, want %.6f", exp.id, sf.Origin, gotW, exp.planeW)
		}

		fg, ok := fgByID[exp.id]
		if !ok {
			t.Fatalf("missing FaceGroup for %s", exp.id)
		}
		if fg.Normal.Dot(exp.normal) < 1-1e-5 {
			t.Fatalf("face %s fg.Normal = %+v, want %+v", exp.id, fg.Normal, exp.normal)
		}
		if gotW := exp.normal.Dot(fg.Origin); math.Abs(gotW-exp.planeW) > 1e-4 {
			t.Fatalf("face %s fg.Origin %+v plane offset = %.6f, want %.6f", exp.id, fg.Origin, gotW, exp.planeW)
		}
		if math.Abs(fg.Area-exp.area) > 1e-2 {
			t.Fatalf("face %s area = %.4f, want %.4f", exp.id, fg.Area, exp.area)
		}

		tris := trisByID[exp.id]
		if len(tris) == 0 {
			t.Fatalf("face %s has 0 triangles", exp.id)
		}
		for _, ti := range tris {
			tr := shell.Tris[ti]
			p, q, r := shell.Verts[tr[0]], shell.Verts[tr[1]], shell.Verts[tr[2]]
			n := q.Sub(p).Cross(r.Sub(p)).Unit()
			if n.Dot(exp.normal) < 1-1e-4 {
				t.Fatalf("face %s tri %d normal = %+v, want %+v", exp.id, ti, n, exp.normal)
			}
			for _, v := range []Vec3{p, q, r} {
				if d := math.Abs(exp.normal.Dot(v) - exp.planeW); d > 1e-4 {
					t.Fatalf("face %s vertex %+v off plane by %.6f (want w=%.6f)", exp.id, v, d, exp.planeW)
				}
			}
		}
	}
}

func TestShellBoxDimensionsAndTopology(t *testing.T) {
	// Arbitrary off-origin non-cubic box: 20 x 30 x 30.
	x0, y0, z0 := -5.0, 10.0, 2.0
	x1, y1, z1 := 15.0, 40.0, 32.0
	dx, dy, dz := x1-x0, y1-y0, z1-z0
	th := 2.0

	topRef := FaceRef{TopoID: "box:top", SurfaceKind: SurfacePlane, Point: V3(5, 25, z1), Normal: V3(0, 0, 1)}
	botRef := FaceRef{TopoID: "box:bot", SurfaceKind: SurfacePlane, Point: V3(5, 25, z0), Normal: V3(0, 0, -1)}

	type testCase struct {
		name      string
		outward   bool
		removed   []FaceRef
		featureID string
		wantMin   Vec3
		wantMax   Vec3
		wantVol   float64
		wantRem   float64
		wantFaces []expectedPlanarFace
	}

	inID := func(feat string, orig TopoID) TopoID {
		return TopoID(feat + ":inner:" + string(orig))
	}

	cases := []testCase{
		{
			name:      "inward_open_top",
			outward:   false,
			removed:   []FaceRef{topRef},
			featureID: "sh_in_top",
			wantMin:   V3(x0, y0, z0),
			wantMax:   V3(x1, y1, z1),
			wantVol:   dx*dy*dz - (dx-2*th)*(dy-2*th)*(dz-th),
			wantRem:   (dx - 2*th) * (dy - 2*th) * (dz - th),
			wantFaces: []expectedPlanarFace{
				{id: "box:bot", normal: V3(0, 0, -1), planeW: -z0, area: dx * dy},
				{id: "box:top", normal: V3(0, 0, 1), planeW: z1, area: dx*dy - (dx-2*th)*(dy-2*th)},
				{id: "box:front", normal: V3(0, -1, 0), planeW: -y0, area: dx * dz},
				{id: "box:back", normal: V3(0, 1, 0), planeW: y1, area: dx * dz},
				{id: "box:left", normal: V3(-1, 0, 0), planeW: -x0, area: dy * dz},
				{id: "box:right", normal: V3(1, 0, 0), planeW: x1, area: dy * dz},
				{id: inID("sh_in_top", "box:bot"), featureID: "sh_in_top", normal: V3(0, 0, 1), planeW: z0 + th, area: (dx - 2*th) * (dy - 2*th)},
				{id: inID("sh_in_top", "box:front"), featureID: "sh_in_top", normal: V3(0, 1, 0), planeW: y0 + th, area: (dx - 2*th) * (dz - th)},
				{id: inID("sh_in_top", "box:back"), featureID: "sh_in_top", normal: V3(0, -1, 0), planeW: -(y1 - th), area: (dx - 2*th) * (dz - th)},
				{id: inID("sh_in_top", "box:left"), featureID: "sh_in_top", normal: V3(1, 0, 0), planeW: x0 + th, area: (dy - 2*th) * (dz - th)},
				{id: inID("sh_in_top", "box:right"), featureID: "sh_in_top", normal: V3(-1, 0, 0), planeW: -(x1 - th), area: (dy - 2*th) * (dz - th)},
			},
		},
		{
			name:      "inward_through_open",
			outward:   false,
			removed:   []FaceRef{topRef, botRef},
			featureID: "sh_in_thru",
			wantMin:   V3(x0, y0, z0),
			wantMax:   V3(x1, y1, z1),
			wantVol:   dx*dy*dz - (dx-2*th)*(dy-2*th)*dz,
			wantRem:   (dx - 2*th) * (dy - 2*th) * dz,
			wantFaces: []expectedPlanarFace{
				{id: "box:bot", normal: V3(0, 0, -1), planeW: -z0, area: dx*dy - (dx-2*th)*(dy-2*th)},
				{id: "box:top", normal: V3(0, 0, 1), planeW: z1, area: dx*dy - (dx-2*th)*(dy-2*th)},
				{id: "box:front", normal: V3(0, -1, 0), planeW: -y0, area: dx * dz},
				{id: "box:back", normal: V3(0, 1, 0), planeW: y1, area: dx * dz},
				{id: "box:left", normal: V3(-1, 0, 0), planeW: -x0, area: dy * dz},
				{id: "box:right", normal: V3(1, 0, 0), planeW: x1, area: dy * dz},
				{id: inID("sh_in_thru", "box:front"), featureID: "sh_in_thru", normal: V3(0, 1, 0), planeW: y0 + th, area: (dx - 2*th) * dz},
				{id: inID("sh_in_thru", "box:back"), featureID: "sh_in_thru", normal: V3(0, -1, 0), planeW: -(y1 - th), area: (dx - 2*th) * dz},
				{id: inID("sh_in_thru", "box:left"), featureID: "sh_in_thru", normal: V3(1, 0, 0), planeW: x0 + th, area: (dy - 2*th) * dz},
				{id: inID("sh_in_thru", "box:right"), featureID: "sh_in_thru", normal: V3(-1, 0, 0), planeW: -(x1 - th), area: (dy - 2*th) * dz},
			},
		},
		{
			name:      "inward_closed",
			outward:   false,
			removed:   nil,
			featureID: "sh_in_closed",
			wantMin:   V3(x0, y0, z0),
			wantMax:   V3(x1, y1, z1),
			wantVol:   dx*dy*dz - (dx-2*th)*(dy-2*th)*(dz-2*th),
			wantRem:   (dx - 2*th) * (dy - 2*th) * (dz - 2*th),
			wantFaces: []expectedPlanarFace{
				{id: "box:bot", normal: V3(0, 0, -1), planeW: -z0, area: dx * dy},
				{id: "box:top", normal: V3(0, 0, 1), planeW: z1, area: dx * dy},
				{id: "box:front", normal: V3(0, -1, 0), planeW: -y0, area: dx * dz},
				{id: "box:back", normal: V3(0, 1, 0), planeW: y1, area: dx * dz},
				{id: "box:left", normal: V3(-1, 0, 0), planeW: -x0, area: dy * dz},
				{id: "box:right", normal: V3(1, 0, 0), planeW: x1, area: dy * dz},
				{id: inID("sh_in_closed", "box:bot"), featureID: "sh_in_closed", normal: V3(0, 0, 1), planeW: z0 + th, area: (dx - 2*th) * (dy - 2*th)},
				{id: inID("sh_in_closed", "box:top"), featureID: "sh_in_closed", normal: V3(0, 0, -1), planeW: -(z1 - th), area: (dx - 2*th) * (dy - 2*th)},
				{id: inID("sh_in_closed", "box:front"), featureID: "sh_in_closed", normal: V3(0, 1, 0), planeW: y0 + th, area: (dx - 2*th) * (dz - 2*th)},
				{id: inID("sh_in_closed", "box:back"), featureID: "sh_in_closed", normal: V3(0, -1, 0), planeW: -(y1 - th), area: (dx - 2*th) * (dz - 2*th)},
				{id: inID("sh_in_closed", "box:left"), featureID: "sh_in_closed", normal: V3(1, 0, 0), planeW: x0 + th, area: (dy - 2*th) * (dz - 2*th)},
				{id: inID("sh_in_closed", "box:right"), featureID: "sh_in_closed", normal: V3(-1, 0, 0), planeW: -(x1 - th), area: (dy - 2*th) * (dz - 2*th)},
			},
		},
		{
			name:      "outward_open_top",
			outward:   true,
			removed:   []FaceRef{topRef},
			featureID: "sh_out_top",
			wantMin:   V3(x0-th, y0-th, z0-th),
			wantMax:   V3(x1+th, y1+th, z1),
			wantVol:   (dx+2*th)*(dy+2*th)*(dz+th) - dx*dy*dz,
			wantFaces: []expectedPlanarFace{
				{id: "box:bot", normal: V3(0, 0, -1), planeW: -(z0 - th), area: (dx + 2*th) * (dy + 2*th)},
				{id: "box:top", normal: V3(0, 0, 1), planeW: z1, area: (dx+2*th)*(dy+2*th) - dx*dy},
				{id: "box:front", normal: V3(0, -1, 0), planeW: -(y0 - th), area: (dx + 2*th) * (dz + th)},
				{id: "box:back", normal: V3(0, 1, 0), planeW: y1 + th, area: (dx + 2*th) * (dz + th)},
				{id: "box:left", normal: V3(-1, 0, 0), planeW: -(x0 - th), area: (dy + 2*th) * (dz + th)},
				{id: "box:right", normal: V3(1, 0, 0), planeW: x1 + th, area: (dy + 2*th) * (dz + th)},
				{id: inID("sh_out_top", "box:bot"), featureID: "sh_out_top", normal: V3(0, 0, 1), planeW: z0, area: dx * dy},
				{id: inID("sh_out_top", "box:front"), featureID: "sh_out_top", normal: V3(0, 1, 0), planeW: y0, area: dx * dz},
				{id: inID("sh_out_top", "box:back"), featureID: "sh_out_top", normal: V3(0, -1, 0), planeW: -y1, area: dx * dz},
				{id: inID("sh_out_top", "box:left"), featureID: "sh_out_top", normal: V3(1, 0, 0), planeW: x0, area: dy * dz},
				{id: inID("sh_out_top", "box:right"), featureID: "sh_out_top", normal: V3(-1, 0, 0), planeW: -x1, area: dy * dz},
			},
		},
		{
			name:      "outward_through_open",
			outward:   true,
			removed:   []FaceRef{topRef, botRef},
			featureID: "sh_out_thru",
			wantMin:   V3(x0-th, y0-th, z0),
			wantMax:   V3(x1+th, y1+th, z1),
			wantVol:   (dx+2*th)*(dy+2*th)*dz - dx*dy*dz,
			wantFaces: []expectedPlanarFace{
				{id: "box:bot", normal: V3(0, 0, -1), planeW: -z0, area: (dx+2*th)*(dy+2*th) - dx*dy},
				{id: "box:top", normal: V3(0, 0, 1), planeW: z1, area: (dx+2*th)*(dy+2*th) - dx*dy},
				{id: "box:front", normal: V3(0, -1, 0), planeW: -(y0 - th), area: (dx + 2*th) * dz},
				{id: "box:back", normal: V3(0, 1, 0), planeW: y1 + th, area: (dx + 2*th) * dz},
				{id: "box:left", normal: V3(-1, 0, 0), planeW: -(x0 - th), area: (dy + 2*th) * dz},
				{id: "box:right", normal: V3(1, 0, 0), planeW: x1 + th, area: (dy + 2*th) * dz},
				{id: inID("sh_out_thru", "box:front"), featureID: "sh_out_thru", normal: V3(0, 1, 0), planeW: y0, area: dx * dz},
				{id: inID("sh_out_thru", "box:back"), featureID: "sh_out_thru", normal: V3(0, -1, 0), planeW: -y1, area: dx * dz},
				{id: inID("sh_out_thru", "box:left"), featureID: "sh_out_thru", normal: V3(1, 0, 0), planeW: x0, area: dy * dz},
				{id: inID("sh_out_thru", "box:right"), featureID: "sh_out_thru", normal: V3(-1, 0, 0), planeW: -x1, area: dy * dz},
			},
		},
		{
			name:      "outward_closed",
			outward:   true,
			removed:   nil,
			featureID: "sh_out_closed",
			wantMin:   V3(x0-th, y0-th, z0-th),
			wantMax:   V3(x1+th, y1+th, z1+th),
			wantVol:   (dx+2*th)*(dy+2*th)*(dz+2*th) - dx*dy*dz,
			wantFaces: []expectedPlanarFace{
				{id: "box:bot", normal: V3(0, 0, -1), planeW: -(z0 - th), area: (dx + 2*th) * (dy + 2*th)},
				{id: "box:top", normal: V3(0, 0, 1), planeW: z1 + th, area: (dx + 2*th) * (dy + 2*th)},
				{id: "box:front", normal: V3(0, -1, 0), planeW: -(y0 - th), area: (dx + 2*th) * (dz + 2*th)},
				{id: "box:back", normal: V3(0, 1, 0), planeW: y1 + th, area: (dx + 2*th) * (dz + 2*th)},
				{id: "box:left", normal: V3(-1, 0, 0), planeW: -(x0 - th), area: (dy + 2*th) * (dz + 2*th)},
				{id: "box:right", normal: V3(1, 0, 0), planeW: x1 + th, area: (dy + 2*th) * (dz + 2*th)},
				{id: inID("sh_out_closed", "box:bot"), featureID: "sh_out_closed", normal: V3(0, 0, 1), planeW: z0, area: dx * dy},
				{id: inID("sh_out_closed", "box:top"), featureID: "sh_out_closed", normal: V3(0, 0, -1), planeW: -z1, area: dx * dy},
				{id: inID("sh_out_closed", "box:front"), featureID: "sh_out_closed", normal: V3(0, 1, 0), planeW: y0, area: dx * dz},
				{id: inID("sh_out_closed", "box:back"), featureID: "sh_out_closed", normal: V3(0, -1, 0), planeW: -y1, area: dx * dz},
				{id: inID("sh_out_closed", "box:left"), featureID: "sh_out_closed", normal: V3(1, 0, 0), planeW: x0, area: dy * dz},
				{id: inID("sh_out_closed", "box:right"), featureID: "sh_out_closed", normal: V3(-1, 0, 0), planeW: -x1, area: dy * dz},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			box := BoxMesh(V3(x0, y0, z0), V3(x1, y1, z1))
			origVol := box.Volume()

			shell, rem, err := ShellMeshEx(box, ShellOptions{
				FeatureID:    tc.featureID,
				Thickness:    th,
				Outward:      tc.outward,
				RemovedFaces: tc.removed,
			})
			if err != nil {
				t.Fatalf("ShellMeshEx failed: %v", err)
			}

			// Source mesh must remain unmutated.
			if math.Abs(box.Volume()-origVol) > 1e-6 || len(box.Faces) != 6 {
				t.Fatalf("source box was mutated: vol=%.3f faces=%d", box.Volume(), len(box.Faces))
			}

			diag := shell.Diagnose()
			if diag.OpenEdges != 0 || diag.Inverted || shell.SignedVolume() <= 0 {
				t.Fatalf("invalid shell mesh diagnose=%+v signedVol=%.3f", diag, shell.SignedVolume())
			}

			gotMin, gotMax := shell.Bounds()
			if gotMin.Dist(tc.wantMin) > 1e-4 || gotMax.Dist(tc.wantMax) > 1e-4 {
				t.Fatalf("bounds = (%+v, %+v), want (%+v, %+v)", gotMin, gotMax, tc.wantMin, tc.wantMax)
			}

			if math.Abs(shell.Volume()-tc.wantVol) > 1e-2 {
				t.Fatalf("volume = %.4f, want %.4f", shell.Volume(), tc.wantVol)
			}
			if !tc.outward {
				if math.Abs(rem.Volume()-tc.wantRem) > 1e-1 {
					t.Fatalf("removed volume = %.4f, want %.4f", rem.Volume(), tc.wantRem)
				}
			}

			assertPlanarShellFaces(t, shell, tc.wantFaces)
		})
	}
}

func TestShellRotatedBoxDimensionsAndNormals(t *testing.T) {
	// Arbitrary 3D-oriented rectangular box (20 x 14 x 16).
	base := BoxMesh(V3(0, 0, 0), V3(20, 14, 16))
	xf := Translate4(V3(7, -3, 11)).Mul(RotateAxis4(V3(0, 0, 1), 37*math.Pi/180)).Mul(RotateAxis4(V3(1, 0, 0), 23*math.Pi/180))
	rot := base.Transform(xf)

	th := 1.5
	topSF := rot.Faces["box:top"]
	topRef := FaceRef{TopoID: "box:top", SurfaceKind: SurfacePlane, Point: topSF.Origin, Normal: topSF.Normal}

	for _, outward := range []bool{false, true} {
		name := "inward"
		wantVol := 20.0*14.0*16.0 - (20-2*th)*(14-2*th)*(16-th)
		if outward {
			name = "outward"
			wantVol = (20+2*th)*(14+2*th)*(16+th) - 20.0*14.0*16.0
		}
		t.Run(name, func(t *testing.T) {
			featID := "rot_" + name
			shell, _, err := ShellMeshEx(rot, ShellOptions{
				FeatureID:    featID,
				Thickness:    th,
				Outward:      outward,
				RemovedFaces: []FaceRef{topRef},
			})
			if err != nil {
				t.Fatalf("ShellMeshEx(%s) failed: %v", name, err)
			}
			if d := shell.Diagnose(); d.OpenEdges != 0 || d.Inverted {
				t.Fatalf("diagnose = %+v", d)
			}
			if math.Abs(shell.Volume()-wantVol) > 1e-1 {
				t.Fatalf("volume = %.4f, want %.4f", shell.Volume(), wantVol)
			}
			tess := shell.BuildTessellation("rot")
			if probs := TopologyProblems([]*Tessellation{tess}); len(probs) > 0 {
				t.Fatalf("TopologyProblems = %v", probs)
			}
			if len(shell.Faces) != 11 {
				t.Fatalf("faces count = %d, want 11", len(shell.Faces))
			}

			// Verify every kept outer/inner pair has exact wall thickness th and opposite normals.
			for _, fid := range []TopoID{"box:bot", "box:front", "box:back", "box:left", "box:right"} {
				outer, okO := shell.Faces[fid]
				innerID := TopoID(featID + ":inner:" + string(fid))
				inner, okI := shell.Faces[innerID]
				if !okO || !okI {
					t.Fatalf("missing outer %s (%v) or inner %s (%v)", fid, okO, innerID, okI)
				}
				if outer.Normal.Dot(inner.Normal) > -1+1e-5 {
					t.Fatalf("face %s outer/inner normals not opposite: %+v vs %+v", fid, outer.Normal, inner.Normal)
				}
				// Signed distance from inner.Origin to outer.Origin along outer.Normal must equal th.
				wallDist := outer.Normal.Dot(outer.Origin.Sub(inner.Origin))
				if math.Abs(wallDist-th) > 1e-4 {
					t.Fatalf("face %s wall thickness = %.6f, want %.6f", fid, wallDist, th)
				}
			}
		})
	}
}

func TestShellMultiThicknessAndDefaultFeatureID(t *testing.T) {
	box := BoxMesh(V3(0, 0, 0), V3(20, 20, 20))
	topRef := FaceRef{TopoID: "box:top", SurfaceKind: SurfacePlane}

	// Custom thickness 6 on bottom (> 3.5 * default thickness 1) tests maxStep clamping too.
	shell, _, err := ShellMeshEx(box, ShellOptions{
		Thickness:     1.0,
		RemovedFaces:  []FaceRef{topRef},
		FaceThickness: map[TopoID]float64{"box:bot": 6.0},
	})
	if err != nil {
		t.Fatalf("multi-thickness shell failed: %v", err)
	}
	if d := shell.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("diagnose = %+v", d)
	}
	wantVol := 20.0*20.0*20.0 - 18.0*18.0*14.0
	if math.Abs(shell.Volume()-wantVol) > 1e-1 {
		t.Fatalf("volume = %.4f, want %.4f", shell.Volume(), wantVol)
	}
	botIn, ok := shell.Faces["shell:inner:box:bot"]
	if !ok {
		t.Fatalf("expected default fallback inner ID shell:inner:box:bot, got %+v", shell.Faces)
	}
	if math.Abs(botIn.Origin.Z-6.0) > 1e-4 || botIn.Normal.Dot(V3(0, 0, 1)) < 1-1e-5 {
		t.Fatalf("inner bottom face = %+v, want z=6 normal=+Z", botIn)
	}
	if probs := TopologyProblems([]*Tessellation{shell.BuildTessellation("mt")}); len(probs) > 0 {
		t.Fatalf("TopologyProblems = %v", probs)
	}
}

func TestShellErrorAndOverThickRejection(t *testing.T) {
	cube := BoxMesh(V3(0, 0, 0), V3(20, 20, 20))
	tall := BoxMesh(V3(0, 0, 0), V3(20, 20, 40))
	shallow := BoxMesh(V3(0, 0, 0), V3(40, 40, 10))
	lBody := Subtract(BoxMesh(V3(0, 0, 0), V3(20, 10, 10)), BoxMesh(V3(10, 5, 0), V3(20, 10, 10)))

	topRef := FaceRef{TopoID: "box:top", SurfaceKind: SurfacePlane}
	botRef := FaceRef{TopoID: "box:bot", SurfaceKind: SurfacePlane}
	allFaces := []FaceRef{
		{TopoID: "box:top"}, {TopoID: "box:bot"},
		{TopoID: "box:front"}, {TopoID: "box:back"},
		{TopoID: "box:left"}, {TopoID: "box:right"},
	}

	errCases := []struct {
		name string
		body *Mesh
		opts ShellOptions
	}{
		{"nil_body", nil, ShellOptions{Thickness: 1}},
		{"empty_body", &Mesh{}, ShellOptions{Thickness: 1}},
		{"zero_thickness", cube, ShellOptions{Thickness: 0}},
		{"neg_thickness", cube, ShellOptions{Thickness: -2}},
		{"neg_face_thickness", cube, ShellOptions{Thickness: 1, FaceThickness: map[TopoID]float64{"box:bot": -1}}},
		{"remove_all_faces", cube, ShellOptions{Thickness: 1, RemovedFaces: allFaces}},
		{"missing_face_id", cube, ShellOptions{Thickness: 1, RemovedFaces: []FaceRef{{TopoID: "box:nope"}}}},
		{"missing_face_coord", cube, ShellOptions{Thickness: 1, RemovedFaces: []FaceRef{{Point: V3(99, 99, 99), Normal: V3(0, 0, 1)}}}},
		// Over-thick inward shelling cases (including 2-axis flip positive-volume traps and margin-bypass traps):
		{"cube_closed_exact_half", cube, ShellOptions{Thickness: 10}},
		{"cube_closed_3axis_flip", cube, ShellOptions{Thickness: 12}},
		{"tall_closed_2axis_flip", tall, ShellOptions{Thickness: 12}},
		{"cube_open_top_exact_half", cube, ShellOptions{Thickness: 10, RemovedFaces: []FaceRef{topRef}}},
		{"cube_open_top_2axis_flip", cube, ShellOptions{Thickness: 12, RemovedFaces: []FaceRef{topRef}}},
		{"shallow_open_top_exact_height", shallow, ShellOptions{Thickness: 10, RemovedFaces: []FaceRef{topRef}}},
		{"shallow_open_top_past_top_margin_trap", shallow, ShellOptions{Thickness: 10.2, RemovedFaces: []FaceRef{topRef}}},
		{"cube_through_open_exact_half", cube, ShellOptions{Thickness: 10, RemovedFaces: []FaceRef{topRef, botRef}}},
		{"cube_through_open_2axis_flip", cube, ShellOptions{Thickness: 12, RemovedFaces: []FaceRef{topRef, botRef}}},
		{"lbracket_narrow_arm_collapse", lBody, ShellOptions{Thickness: 2.5}},
		{"lbracket_narrow_arm_flip", lBody, ShellOptions{Thickness: 3.0}},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			shell, _, err := ShellMeshEx(tc.body, tc.opts)
			if err == nil {
				t.Fatalf("expected error for %s, got shell volume=%.3f diag=%+v", tc.name, shell.Volume(), shell.Diagnose())
			}
		})
	}
}

func TestShellCylinderDimensionsAndMetadata(t *testing.T) {
	radius := 10.0
	height := 20.0
	th := 2.0
	segs := 36

	topRef := FaceRef{TopoID: "cyl:top", SurfaceKind: SurfacePlane}
	botRef := FaceRef{TopoID: "cyl:bot", SurfaceKind: SurfacePlane}

	// Faceted regular N-gon area factor: 0.5 * N * sin(2*pi/N).
	polyFactor := 0.5 * float64(segs) * math.Sin(2*math.Pi/float64(segs))
	cosHalf := math.Cos(math.Pi / float64(segs))

	cases := []struct {
		name           string
		outward        bool
		removed        []FaceRef
		wantOuterR     float64
		wantInnerR     float64
		wantFaceCount  int
		wantOuterPolyR float64
		wantInnerPolyR float64
		wantOuterH     float64
		wantInnerH     float64
	}{
		{
			name:           "inward_open_top",
			outward:        false,
			removed:        []FaceRef{topRef},
			wantOuterR:     radius,
			wantInnerR:     radius - th,
			wantFaceCount:  5, // cyl:side, cyl:bot, cyl:top(rim), inner:side, inner:bot
			wantOuterPolyR: radius,
			wantInnerPolyR: radius - th/cosHalf,
			wantOuterH:     height,
			wantInnerH:     height - th,
		},
		{
			name:           "inward_through_open",
			outward:        false,
			removed:        []FaceRef{topRef, botRef},
			wantOuterR:     radius,
			wantInnerR:     radius - th,
			wantFaceCount:  4, // cyl:side, cyl:top(rim), cyl:bot(rim), inner:side
			wantOuterPolyR: radius,
			wantInnerPolyR: radius - th/cosHalf,
			wantOuterH:     height,
			wantInnerH:     height,
		},
		{
			name:           "inward_closed",
			outward:        false,
			removed:        nil,
			wantOuterR:     radius,
			wantInnerR:     radius - th,
			wantFaceCount:  6, // 3 outer + 3 inner
			wantOuterPolyR: radius,
			wantInnerPolyR: radius - th/cosHalf,
			wantOuterH:     height,
			wantInnerH:     height - 2*th,
		},
		{
			name:           "outward_open_top",
			outward:        true,
			removed:        []FaceRef{topRef},
			wantOuterR:     radius + th,
			wantInnerR:     radius,
			wantFaceCount:  5,
			wantOuterPolyR: radius + th/cosHalf,
			wantInnerPolyR: radius,
			wantOuterH:     height + th,
			wantInnerH:     height,
		},
		{
			name:           "outward_through_open",
			outward:        true,
			removed:        []FaceRef{topRef, botRef},
			wantOuterR:     radius + th,
			wantInnerR:     radius,
			wantFaceCount:  4,
			wantOuterPolyR: radius + th/cosHalf,
			wantInnerPolyR: radius,
			wantOuterH:     height,
			wantInnerH:     height,
		},
		{
			name:           "outward_closed",
			outward:        true,
			removed:        nil,
			wantOuterR:     radius + th,
			wantInnerR:     radius,
			wantFaceCount:  6,
			wantOuterPolyR: radius + th/cosHalf,
			wantInnerPolyR: radius,
			wantOuterH:     height + 2*th,
			wantInnerH:     height,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cyl := CylinderMesh(V3(0, 0, 0), V3(0, 0, 1), radius, height, segs)
			featID := "cyl_" + tc.name
			shell, _, err := ShellMeshEx(cyl, ShellOptions{
				FeatureID:    featID,
				Thickness:    th,
				Outward:      tc.outward,
				RemovedFaces: tc.removed,
			})
			if err != nil {
				t.Fatalf("ShellMeshEx failed: %v", err)
			}
			if d := shell.Diagnose(); d.OpenEdges != 0 || d.Inverted {
				t.Fatalf("diagnose = %+v", d)
			}
			wantVol := polyFactor * (tc.wantOuterPolyR*tc.wantOuterPolyR*tc.wantOuterH - tc.wantInnerPolyR*tc.wantInnerPolyR*tc.wantInnerH)
			if math.Abs(shell.Volume()-wantVol) > 1.0 {
				t.Fatalf("volume = %.3f, want %.3f", shell.Volume(), wantVol)
			}
			if len(shell.Faces) != tc.wantFaceCount {
				t.Fatalf("face count = %d, want %d (faces=%+v)", len(shell.Faces), tc.wantFaceCount, shell.Faces)
			}
			tess := shell.BuildTessellation("cyl_test")
			if probs := TopologyProblems([]*Tessellation{tess}); len(probs) > 0 {
				t.Fatalf("TopologyProblems = %v", probs)
			}

			outerSide, ok := shell.Faces["cyl:side"]
			if !ok {
				t.Fatalf("missing outer cyl:side")
			}
			if outerSide.Kind != SurfaceCylinder || outerSide.Planar || math.Abs(outerSide.Radius-tc.wantOuterR) > 1e-4 {
				t.Fatalf("outer cyl:side = %+v, want cylinder radius=%.2f", outerSide, tc.wantOuterR)
			}
			innerSideID := TopoID(featID + ":inner:cyl:side")
			innerSide, ok := shell.Faces[innerSideID]
			if !ok {
				t.Fatalf("missing inner %s", innerSideID)
			}
			if innerSide.Kind != SurfaceCylinder || innerSide.Planar || innerSide.FeatureID != featID || math.Abs(innerSide.Radius-tc.wantInnerR) > 1e-4 {
				t.Fatalf("inner %s = %+v, want cylinder feature=%s radius=%.2f", innerSideID, innerSide, featID, tc.wantInnerR)
			}
			for id := range shell.Faces {
				if strings.Contains(string(id), ":inner:") && !strings.HasPrefix(string(id), featID+":inner:") {
					t.Fatalf("unexpected inner face ID %s", id)
				}
			}
		})
	}

	// Over-thick inward cylinder must be rejected (2-axis flip positive-volume trap!).
	for _, thBad := range []float64{10.0, 12.0} {
		for _, rem := range [][]FaceRef{nil, {topRef}, {topRef, botRef}} {
			name := fmt.Sprintf("overthick_th%.0f_rem%d", thBad, len(rem))
			t.Run(name, func(t *testing.T) {
				cyl := CylinderMesh(V3(0, 0, 0), V3(0, 0, 1), radius, height, segs)
				if shell, _, err := ShellMeshEx(cyl, ShellOptions{Thickness: thBad, RemovedFaces: rem}); err == nil {
					t.Fatalf("expected over-thick cylinder rejection for %s, got vol=%.3f", name, shell.Volume())
				}
			})
		}
	}
}
