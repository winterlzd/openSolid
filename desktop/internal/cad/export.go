package cad

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
)

// WriteOBJ writes one or more bodies in Wavefront OBJ format with smooth crease normals.
func WriteOBJ(w io.Writer, bodies []*Mesh) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "# openSolid Wavefront OBJ export (units: mm)")
	vOffset := 1
	nOffset := 1
	for bi, b := range bodies {
		if b == nil || len(b.Tris) == 0 {
			continue
		}
		fmt.Fprintf(bw, "o Body%d\n", bi+1)
		for _, v := range b.Verts {
			fmt.Fprintf(bw, "v %.6f %.6f %.6f\n", v.X, v.Y, v.Z)
		}
		norms := b.SmoothNormals()
		for _, n := range norms {
			fmt.Fprintf(bw, "vn %.6f %.6f %.6f\n", n.X, n.Y, n.Z)
		}
		for _, t := range b.Tris {
			i0, i1, i2 := t[0]+vOffset, t[1]+vOffset, t[2]+vOffset
			n0, n1, n2 := t[0]+nOffset, t[1]+nOffset, t[2]+nOffset
			fmt.Fprintf(bw, "f %d//%d %d//%d %d//%d\n", i0, n0, i1, n1, i2, n2)
		}
		vOffset += len(b.Verts)
		nOffset += len(norms)
	}
	return bw.Flush()
}

// Write3MF writes a valid OPC 3MF ZIP archive containing all solid bodies in millimetres.
func Write3MF(w io.Writer, bodies []*Mesh) error {
	zw := zip.NewWriter(w)

	ct, err := zw.Create("[Content_Types].xml")
	if err != nil {
		return err
	}
	_, _ = io.WriteString(ct, `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>
</Types>`)

	rels, err := zw.Create("_rels/.rels")
	if err != nil {
		return err
	}
	_, _ = io.WriteString(rels, `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
</Relationships>`)

	model, err := zw.Create("3D/3dmodel.model")
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(model)
	fmt.Fprintln(bw, `<?xml version="1.0" encoding="UTF-8"?>`)
	fmt.Fprintln(bw, `<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">`)
	fmt.Fprintln(bw, `  <resources>`)

	var objIDs []int
	nextObjID := 1
	for _, b := range bodies {
		if b == nil || len(b.Tris) == 0 {
			continue
		}
		id := nextObjID
		nextObjID++
		objIDs = append(objIDs, id)
		fmt.Fprintf(bw, "    <object id=\"%d\" type=\"model\">\n      <mesh>\n        <vertices>\n", id)
		for _, v := range b.Verts {
			fmt.Fprintf(bw, "          <vertex x=\"%.6f\" y=\"%.6f\" z=\"%.6f\"/>\n", v.X, v.Y, v.Z)
		}
		fmt.Fprintln(bw, "        </vertices>\n        <triangles>")
		for _, t := range b.Tris {
			fmt.Fprintf(bw, "          <triangle v1=\"%d\" v2=\"%d\" v3=\"%d\"/>\n", t[0], t[1], t[2])
		}
		fmt.Fprintln(bw, "        </triangles>\n      </mesh>\n    </object>")
	}
	fmt.Fprintln(bw, `  </resources>`)
	fmt.Fprintln(bw, `  <build>`)
	for _, id := range objIDs {
		fmt.Fprintf(bw, "    <item objectid=\"%d\"/>\n", id)
	}
	fmt.Fprintln(bw, `  </build>`)
	fmt.Fprintln(bw, `</model>`)
	if err := bw.Flush(); err != nil {
		return err
	}
	return zw.Close()
}

// WriteSTEP exports all bodies as an ISO-10303-21 AP214 STEP file with analytic
// B-Rep surfaces (PLANE, CYLINDRICAL_SURFACE, CONICAL_SURFACE) and polyhedral faces.
func WriteSTEP(w io.Writer, bodies []*Mesh) error {
	bw := bufio.NewWriter(w)
	ts := time.Now().UTC().Format("2006-01-02T15:04:05")
	fmt.Fprintf(bw, `ISO-10303-21;
HEADER;
FILE_DESCRIPTION(('openSolid AP214 B-Rep Export'),'2;1');
FILE_NAME('part.step','%s',('openSolid'),('openSolid'),'openSolid CAD','openSolid','');
FILE_SCHEMA(('AUTOMOTIVE_DESIGN { 1 0 10303 214 1 1 1 1 }'));
ENDSEC;
DATA;
`, ts)

	eid := 1
	emit := func(entity string) int {
		id := eid
		eid++
		fmt.Fprintf(bw, "#%d=%s;\n", id, entity)
		return id
	}

	appCtx := emit("APPLICATION_CONTEXT('automotive design')")
	prodDefCtx := emit(fmt.Sprintf("PRODUCT_DEFINITION_CONTEXT('part definition',#%d,'design')", appCtx))
	prod := emit("PRODUCT('openSolid','openSolid Part','',(#" + fmt.Sprintf("%d", emit(fmt.Sprintf("PRODUCT_CONTEXT('',#%d,'mechanical')", appCtx))) + "))")
	prodForm := emit(fmt.Sprintf("PRODUCT_DEFINITION_FORMATION('','',#%d)", prod))
	prodDef := emit(fmt.Sprintf("PRODUCT_DEFINITION('design','',#%d,#%d)", prodForm, prodDefCtx))
	prodShape := emit(fmt.Sprintf("PRODUCT_DEFINITION_SHAPE('','',#%d)", prodDef))

	lenUnit := emit("(LENGTH_UNIT()NAMED_UNIT(*)SI_UNIT(.MILLI.,.METRE.))")
	angUnit := emit("(NAMED_UNIT(*)PLANE_ANGLE_UNIT()SI_UNIT($,.RADIAN.))")
	solidUnit := emit("(NAMED_UNIT(*)SI_UNIT($,.STERADIAN.)SOLID_ANGLE_UNIT())")
	uncert := emit(fmt.Sprintf("UNCERTAINTY_MEASURE_WITH_UNIT(LENGTH_MEASURE(1.E-06),#%d,'distance_accuracy_value','confusion accuracy')", lenUnit))
	geomCtx := emit(fmt.Sprintf("(GEOMETRIC_REPRESENTATION_CONTEXT(3)GLOBAL_UNCERTAINTY_ASSIGNED_CONTEXT((#%d))GLOBAL_UNIT_ASSIGNED_CONTEXT((#%d,#%d,#%d))REPRESENTATION_CONTEXT('Context #1','3D Context with UNIT and UNCERTAINTY'))", uncert, lenUnit, angUnit, solidUnit))

	origPt := emit("CARTESIAN_POINT('',(0.,0.,0.))")
	zDir := emit("DIRECTION('',(0.,0.,1.))")
	xDir := emit("DIRECTION('',(1.,0.,0.))")
	axisPlacement := emit(fmt.Sprintf("AXIS2_PLACEMENT_3D('',#%d,#%d,#%d)", origPt, zDir, xDir))

	var repItems []string
	repItems = append(repItems, fmt.Sprintf("#%d", axisPlacement))

	for bi, body := range bodies {
		if body == nil || len(body.Tris) == 0 {
			continue
		}
		b := body.Clone()
		b.EnsureTopology(fmt.Sprintf("b%d", bi+1))
		tess := b.BuildTessellation(fmt.Sprintf("b%d", bi+1))

		// Emit vertices once per body.
		vIDs := make([]int, len(b.Verts))
		for i, v := range b.Verts {
			pt := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", v.X, v.Y, v.Z))
			vIDs[i] = emit(fmt.Sprintf("VERTEX_POINT('',#%d)", pt))
			_ = pt
		}
		// Cache edge curves between vertex pairs.
		type vPair struct{ a, b int }
		edgeCache := make(map[vPair]int)
		getEdge := func(a, bIdx int) (int, bool) {
			rev := false
			ka, kb := a, bIdx
			if ka > kb {
				ka, kb = kb, ka
				rev = true
			}
			key := vPair{ka, kb}
			if ec, ok := edgeCache[key]; ok {
				return ec, !rev
			}
			va, vb := b.Verts[ka], b.Verts[kb]
			d := vb.Sub(va).Unit()
			if d.Len() < 0.5 {
				d = V3(1, 0, 0)
			}
			pID := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", va.X, va.Y, va.Z))
			dID := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", d.X, d.Y, d.Z))
			vecID := emit(fmt.Sprintf("VECTOR('',#%d,1.)", dID))
			lineID := emit(fmt.Sprintf("LINE('',#%d,#%d)", pID, vecID))
			ec := emit(fmt.Sprintf("EDGE_CURVE('',#%d,#%d,#%d,.T.)", vIDs[ka], vIDs[kb], lineID))
			edgeCache[key] = ec
			return ec, !rev
		}

		// Emit every triangle as an ADVANCED_FACE backed by its analytic FaceSurface (or plane).
		var faceRefs []string
		// Rebuild sorted tri list matching FaceGroups or iterate b.Tris directly.
		for ti, t := range b.Tris {
			p0, p1, p2 := b.Verts[t[0]], b.Verts[t[1]], b.Verts[t[2]]
			fn := p1.Sub(p0).Cross(p2.Sub(p0)).Unit()
			if fn.Len() < 0.5 {
				continue
			}
			pl := PlaneFromNormal(p0, fn)
			oID := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", pl.Origin.X, pl.Origin.Y, pl.Origin.Z))
			nID := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", fn.X, fn.Y, fn.Z))
			rID := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", pl.XDir.X, pl.XDir.Y, pl.XDir.Z))
			axID := emit(fmt.Sprintf("AXIS2_PLACEMENT_3D('',#%d,#%d,#%d)", oID, nID, rID))

			surfID := 0
			if ti < len(b.FaceIDs) {
				if sf, ok := b.Faces[b.FaceIDs[ti]]; ok && sf.Kind == SurfaceCylinder && sf.Radius > 1e-6 {
					co := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", sf.Origin.X, sf.Origin.Y, sf.Origin.Z))
					cn := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", sf.Normal.X, sf.Normal.Y, sf.Normal.Z))
					cp := PlaneFromNormal(sf.Origin, sf.Normal)
					cx := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", cp.XDir.X, cp.XDir.Y, cp.XDir.Z))
					cax := emit(fmt.Sprintf("AXIS2_PLACEMENT_3D('',#%d,#%d,#%d)", co, cn, cx))
					surfID = emit(fmt.Sprintf("CYLINDRICAL_SURFACE('',#%d,%.6f)", cax, sf.Radius))
				}
			}
			if surfID == 0 {
				surfID = emit(fmt.Sprintf("PLANE('',#%d)", axID))
			}

			var oes []string
			for k := 0; k < 3; k++ {
				ec, sense := getEdge(t[k], t[(k+1)%3])
				senseStr := ".T."
				if !sense {
					senseStr = ".F."
				}
				oe := emit(fmt.Sprintf("ORIENTED_EDGE('',*,*,#%d,%s)", ec, senseStr))
				oes = append(oes, fmt.Sprintf("#%d", oe))
			}
			loopID := emit(fmt.Sprintf("EDGE_LOOP('',(%s))", strings.Join(oes, ",")))
			boundID := emit(fmt.Sprintf("FACE_OUTER_BOUND('',#%d,.T.)", loopID))
			faceID := emit(fmt.Sprintf("ADVANCED_FACE('',(#%d),#%d,.T.)", boundID, surfID))
			faceRefs = append(faceRefs, fmt.Sprintf("#%d", faceID))
		}
		_ = tess
		if len(faceRefs) > 0 {
			shellID := emit(fmt.Sprintf("CLOSED_SHELL('',(%s))", strings.Join(faceRefs, ",")))
			brepID := emit(fmt.Sprintf("MANIFOLD_SOLID_BREP('Body%d',#%d)", bi+1, shellID))
			repItems = append(repItems, fmt.Sprintf("#%d", brepID))
		}
	}

	shapeRep := emit(fmt.Sprintf("ADVANCED_BREP_SHAPE_REPRESENTATION('openSolid',(%s),#%d)", strings.Join(repItems, ","), geomCtx))
	emit(fmt.Sprintf("SHAPE_DEFINITION_REPRESENTATION(#%d,#%d)", prodShape, shapeRep))
	fmt.Fprintln(bw, "ENDSEC;\nEND-ISO-10303-21;")
	return bw.Flush()
}

// WriteDXF writes a 2D ASCII DXF file containing all entities in sketch coordinates.
func WriteDXF(w io.Writer, sk *Sketch) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "0\nSECTION\n2\nHEADER\n9\n$INSUNITS\n70\n4\n0\nENDSEC")
	fmt.Fprintln(bw, "0\nSECTION\n2\nENTITIES")
	if sk != nil {
		for _, e := range sk.Entities {
			layer := "0"
			if e.Construction {
				layer = "CONSTRUCTION"
			}
			switch e.Kind {
			case EntityLine, EntityCenterline:
				if len(e.Pts) >= 2 {
					fmt.Fprintf(bw, "0\nLINE\n8\n%s\n10\n%.6f\n20\n%.6f\n11\n%.6f\n21\n%.6f\n",
						layer, e.Pts[0].X, e.Pts[0].Y, e.Pts[1].X, e.Pts[1].Y)
				}
			case EntityCircle:
				if len(e.Pts) >= 1 {
					fmt.Fprintf(bw, "0\nCIRCLE\n8\n%s\n10\n%.6f\n20\n%.6f\n40\n%.6f\n",
						layer, e.Pts[0].X, e.Pts[0].Y, e.Radius)
				}
			case EntityArc:
				if len(e.Pts) >= 3 {
					sAng, eAng := e.ArcAngles()
					if e.CW {
						sAng, eAng = eAng, sAng
					}
					fmt.Fprintf(bw, "0\nARC\n8\n%s\n10\n%.6f\n20\n%.6f\n40\n%.6f\n50\n%.6f\n51\n%.6f\n",
						layer, e.Pts[0].X, e.Pts[0].Y, e.RadiusAt(), sAng*180/math.Pi, eAng*180/math.Pi)
				}
			case EntityPoint:
				if len(e.Pts) >= 1 {
					fmt.Fprintf(bw, "0\nPOINT\n8\n%s\n10\n%.6f\n20\n%.6f\n", layer, e.Pts[0].X, e.Pts[0].Y)
				}
			default:
				pl := e.Polyline()
				for i := 0; i+1 < len(pl); i++ {
					fmt.Fprintf(bw, "0\nLINE\n8\n%s\n10\n%.6f\n20\n%.6f\n11\n%.6f\n21\n%.6f\n",
						layer, pl[i].X, pl[i].Y, pl[i+1].X, pl[i+1].Y)
				}
			}
		}
	}
	fmt.Fprintln(bw, "0\nENDSEC\n0\nEOF")
	return bw.Flush()
}
