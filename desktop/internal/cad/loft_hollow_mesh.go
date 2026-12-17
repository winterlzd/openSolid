package cad

import (
	"fmt"
	"math"
)

// Only the two common end planes are triangulated. Inner skins share
// every rim vertex with the cap and carry inward-facing material normals.
func (d *Document) hollowLoftMesh(f *Feature) (*Mesh, error) {
	lofts, err := d.hollowLofts(f)
	if err != nil {
		return nil, err
	}
	stock := NewMesh()
	var rims []loftRims
	var offsets [2][]int
	var walls []*Mesh
	var indexes []*facetTree
	for i, l := range lofts {
		id := f.ID
		if i > 0 {
			id = fmt.Sprintf("%s:port:%d", id, i)
		}
		var r loftRims
		w, err := l.wallMesh(id, &r)
		if err != nil {
			return nil, fmt.Errorf("放样轮廓 %d，%w", i, err)
		}
		if len(stock.Tris)+len(w.Tris) > 500000 || len(stock.Verts)+len(w.Verts) > 300000 {
			return nil, fmt.Errorf("多环放样过于复杂，请减少轮廓数或截面数")
		}
		if i > 0 {
			if r.reverse != rims[0].reverse {
				return nil, fmt.Errorf("第 %d 个内孔与外壁的前进方向不一致", i)
			}
			// Closed rings are already strictly nested at the stations.
			// A change of nesting between stations must pierce a side.
			for j, v := range walls {
				if indexes[j] == nil {
					indexes[j] = newFacetTree(v)
				}
				if gap, _, _ := indexes[j].distance(w, v, 1e-6); gap == 0 {
					return nil, fmt.Errorf("第 %d 个内孔在截面间与轮廓 %d 相交或相切，请检查孔的对应顺序和间距", i, j)
				}
			}
			for _, capID := range r.caps {
				delete(w.Faces, capID)
			}
			for k, t := range w.Tris {
				w.Tris[k] = Tri{t[0], t[2], t[1]}
			}
			for k, sf := range w.Faces {
				sf.FeatureID = f.ID
				if sf.Planar {
					sf.Normal = sf.Normal.Scale(-1)
				}
				w.Faces[k] = sf
			}
		}
		walls = append(walls, w)
		indexes = append(indexes, nil)
		offsets[0] = append(offsets[0], len(stock.Verts))
		offsets[1] = append(offsets[1], len(stock.Verts)+len(w.Verts)-r.cols)
		stock.Append(w)
		rims = append(rims, r)
	}
	for end, capID := range rims[0].caps {
		loops := make([][]Vec2, len(rims))
		for i, r := range rims {
			loops[i] = r.start2D
			if end == 1 {
				loops[i] = r.end2D
			}
		}
		ts, err := portCap(loops, offsets[end], rims[0].reverse != (end == 1))
		if err != nil {
			return nil, fmt.Errorf("第 %d 个放样端盖，%w", end+1, err)
		}
		stock.Tris = append(stock.Tris, ts...)
		for range ts {
			stock.FaceIDs = append(stock.FaceIDs, capID)
		}
	}
	return checkLoftMesh(stock)
}

// The two copies of each temporary bridge have identical coordinates.
// Collapse those indices back to the wall vertices after triangulation.
func portCap(loops [][]Vec2, offsets []int, ccw bool) ([]Tri, error) {
	indices := map[Vec2]int{}
	want := 0.
	for i, loop := range loops {
		if i == 0 {
			want = math.Abs(SignedArea(loop))
		} else {
			want -= math.Abs(SignedArea(loop))
		}
		for j, p := range loop {
			if _, ok := indices[p]; ok {
				return nil, fmt.Errorf("轮廓存在重合点")
			}
			indices[p] = offsets[i] + j
		}
	}
	if want <= exactAreaTol || len(indices) > 8192 {
		return nil, fmt.Errorf("有效端面面积不足或端点超过 8192 个")
	}
	poly := bridgeHoles(normalized(loops[0], true), normalizedHoles(loops))
	if len(poly) != len(indices)+2*(len(loops)-1) || math.Abs(SignedArea(poly)-want) > max(exactAreaTol, want*1e-8) {
		return nil, fmt.Errorf("无法连接所有内孔")
	}
	ts, err := triangulateCapRing(poly, 0, ccw)
	if err != nil {
		return nil, err
	}
	for i, t := range ts {
		for j, k := range t {
			ts[i][j] = indices[poly[k]]
		}
	}
	return ts, nil
}
