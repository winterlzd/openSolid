package exchange

import (
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// DisplayLists stores one world frame per occurrence, immediately after
// the full component path. The short form omits an identity rotation.
// Neither form authorizes scaling or reflection in an openSolid pose.
func swDisplayPose(b swRecord) (cad.Pose, bool) {
	if len(b) < 33 || b[0] > 1 {
		return cad.Pose{}, false
	}
	mat := cad.IdentityPose().ToMat4()
	off := 1
	if b[0] == 1 {
		if len(b) < 105 {
			return cad.Pose{}, false
		}
		for axis := 0; axis < 3; axis++ {
			for row := 0; row < 3; row++ {
				mat.M[4*axis+row] = b.real(off)
				off += 8
			}
		}
	}
	for i := 0; i < 4; i++ {
		mat.M[12+i] = b.real(off + 8*i)
	}
	p, err := swRigidPose(mat)
	return p, err == nil
}

func sameSWFrame(a, b cad.Pose) bool {
	m := b.ToMat4().M
	for i, x := range a.ToMat4().M {
		if !(math.Abs(x-m[i]) <= 1e-7) {
			return false
		}
	}
	return true
}

// XML defines a flexible subassembly once. Its children can have different
// poses at each use, e.g. pistons at different crank angles. Only apply a
// complete saved group anchored to the XML parent. Do not place a rigid
// occurrence by a display record alone or mix incompatible configurations.
func swFlexiblePositions(report *SolidWorksAssemblyReport, nodes []cad.ImportedNode, records []swDisplayRecord) int {
	if !report.Flexible || report.Stale {
		return 0
	}
	items := map[*cad.SolidWorksInstance]*SolidWorksOccurrence{}
	for _, item := range report.Instances {
		items[&item.Source] = item
	}
	saved := swDisplayFrames(records)
	type change struct {
		node  *cad.ImportedNode
		item  *SolidWorksOccurrence
		local cad.Pose
	}
	var batch []change
	var collect func(*cad.ImportedNode, cad.Pose, bool) bool
	collect = func(parent *cad.ImportedNode, world cad.Pose, flexible bool) bool {
		for i := range parent.Children {
			node := &parent.Children[i]
			child := items[node.SolidWorks]
			if child == nil {
				return false
			}
			if child.Status == "suppressed" {
				continue
			}
			frame := saved[child]
			if child.World == nil || frame == nil {
				return false
			}
			local := world.Inverse().Mul(*frame)
			if !flexible && !sameSWFrame(local, node.Pose) {
				return false
			}
			batch = append(batch, change{node, child, local})
			if !collect(node, *frame, child.Flexible) {
				return false
			}
		}
		return true
	}
	var visit func([]cad.ImportedNode) int
	visit = func(group []cad.ImportedNode) int {
		count := 0
		for i := range group {
			node := &group[i]
			item := items[node.SolidWorks]
			if item == nil || !item.Flexible {
				count += visit(node.Children)
				continue
			}
			frame := saved[item]
			if item.Kind != "assembly" || frame == nil || item.World == nil || !sameSWFrame(*frame, *item.World) {
				continue
			}
			batch = batch[:0]
			if !collect(node, *item.World, true) {
				continue
			}
			for _, v := range batch {
				v.node.Pose = v.local
				v.item.World = saved[v.item]
				if v.item.Kind == "part" {
					count++
				}
			}
		}
		return count
	}
	return visit(nodes)
}

func swDisplayFrames(records []swDisplayRecord) map[*SolidWorksOccurrence]*cad.Pose {
	saved := map[*SolidWorksOccurrence]*cad.Pose{}
	for _, r := range records {
		if r.item == nil {
			continue
		}
		p, valid := swDisplayPose(r.data)
		if _, duplicate := saved[r.item]; duplicate || !valid {
			saved[r.item] = nil
		} else {
			saved[r.item] = &p
		}
	}
	return saved
}
