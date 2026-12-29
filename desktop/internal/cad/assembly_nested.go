package cad

import "fmt"

func (b *AssemblyBuildResult) failTree(err error) {
	b.TreeError = err.Error()
	b.Warnings = append(b.Warnings, b.TreeError)
}

// A subassembly contributes only its solved leaves to geometry consumers. Reuse
// meshes and tessellations in part coordinates and compose the poses once.
func (b *AssemblyBuildResult) addRigidLeaves(root *ResolvedComponent) {
	owner := root.Comp
	start := len(b.Components)
	for _, child := range root.SubBuild.Components {
		if child == nil || child.Comp == nil || child.Comp.Suppressed {
			continue
		}
		c := *child.Comp
		c.ID = owner.ID + "/" + c.ID
		if b.ByID[c.ID] != nil {
			b.failTree(fmt.Errorf("重复的子装配路径 %s", c.ID))
			return
		}
		c.Name = owner.Name + " / " + c.Name
		c.Pose = owner.Pose.Mul(child.Comp.Pose)
		c.Hidden = c.Hidden || owner.Hidden
		c.ExcludeFromBOM = c.ExcludeFromBOM || owner.ExcludeFromBOM
		c.Transparent = c.Transparent || owner.Transparent
		c.Fixed = owner.Fixed
		if owner.Flexible && !root.IsPattern {
			c.Fixed = owner.Fixed && child.Comp.Fixed
		}
		c.PatternID = owner.PatternID
		if owner.Color != "" {
			c.Color = owner.Color
		}
		if owner.DisplayStyle != "" {
			c.DisplayStyle = owner.DisplayStyle
		}
		leaf := *child
		leaf.Comp = &c
		leaf.OwnerID = owner.ID
		leaf.RelativePose = child.Comp.Pose
		leaf.IsPattern = root.IsPattern || child.IsPattern
		leaf.SourceID = root.SourceID
		populateWorldGeometry(&leaf, child)
		b.Components = append(b.Components, &leaf)
		b.ByID[c.ID] = &leaf
		root.Volume += leaf.Volume
	}
	root.refreshLeafBounds(b.Components[start:])
}

func (root *ResolvedComponent) refreshLeafBounds(leaves []*ResolvedComponent) {
	bounded := false
	for _, leaf := range leaves {
		if leaf.OwnerID != root.Comp.ID || len(leaf.WorldMeshes) == 0 {
			continue
		}
		if !bounded {
			root.BoundsMin, root.BoundsMax = leaf.BoundsMin, leaf.BoundsMax
			bounded = true
		} else {
			a, z := root.BoundsMin, root.BoundsMax
			u, v := leaf.BoundsMin, leaf.BoundsMax
			root.BoundsMin = V3(min(a.X, u.X), min(a.Y, u.Y), min(a.Z, u.Z))
			root.BoundsMax = V3(max(z.X, v.X), max(z.Y, v.Y), max(z.Z, v.Z))
		}
	}
}

// resolveMateLeaf returns the part and its pose in the solver body's frame.
// A path is mandatory for a topological pick in an assembly. Never search
// sibling leaves for a coincident TopoID when that path no longer resolves.
func resolveMateLeaf(root *ResolvedComponent, ref *MateRef) (*ResolvedComponent, Pose, error) {
	if root == nil || root.Comp == nil || root.Comp.Suppressed || root.ConfigurationError != "" {
		return nil, Pose{}, fmt.Errorf("配合的零部件不可用")
	}
	if ref.SubPath == "" {
		if root.Comp.EmbeddedAssembly != nil && ref.TopoID != "" {
			return nil, Pose{}, fmt.Errorf("请在子装配中指定配合零件的路径")
		}
		return root, IdentityPose(), nil
	}
	if root.SubBuild == nil || ref.TopoID == "" {
		return nil, Pose{}, fmt.Errorf("请指定子装配零件路径及其面或边")
	}
	part := root.SubBuild.ByID[ref.SubPath]
	if part == nil || part.Comp == nil || part.Comp.Suppressed || part.PartBuild == nil || part.Comp.EmbeddedAssembly != nil || part.ConfigurationError != "" {
		return nil, Pose{}, fmt.Errorf("子装配未找到可用的零件 %s", ref.SubPath)
	}
	return part, part.Comp.Pose, nil
}

func inRigidFrame(r MateRef, rootID, path string, pose Pose) MateRef {
	r.ComponentID, r.SubPath = rootID, path
	if path != "" {
		r.LocalPoint = pose.TransformPoint(r.LocalPoint)
		r.LocalNormal = pose.TransformDir(r.LocalNormal)
		r.LocalAxis = pose.TransformDir(r.LocalAxis)
	}
	return r
}
