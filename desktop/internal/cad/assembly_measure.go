package cad

import (
	"fmt"
	"strings"
)

// ResolveMeasurement resolves a component-scoped measurement target into
// assembly world coordinates using the solved, unexploded pose of the leaf
// component identified by componentID.
//
// componentID may refer to a direct part instance, a linear or circular pattern
// instance, or a full nested sub-assembly leaf path (such as "c2/c1").
// Empty componentID is handled separately by the service layer and rejected here.
func (b *AssemblyBuildResult) ResolveMeasurement(componentID string, target MeasureTarget) (MeasureTarget, error) {
	rc, err := b.measurementLeaf(componentID)
	if err != nil {
		return MeasureTarget{}, err
	}
	switch target.Kind {
	case "edge":
		if strings.TrimSpace(string(target.Edge.TopoID)) == "" {
			return MeasureTarget{}, fmt.Errorf("装配测量边线缺少拓扑标识")
		}
	case "face":
		if strings.TrimSpace(string(target.Face.TopoID)) == "" {
			return MeasureTarget{}, fmt.Errorf("装配测量面缺少拓扑标识")
		}
	}

	target.curve = nil
	target.nonplanar = false

	build := rc.PartBuild
	if (len(build.BodyTess) == 0 || rc.Comp.Mirrored || len(rc.assemblyOps) > 0) && len(rc.LocalTess) > 0 {
		build = &BuildResult{BodyTess: rc.LocalTess}
	}
	return target.Resolve(build, rc.Comp.Pose.ToMat4())
}

func (b *AssemblyBuildResult) measurementLeaf(componentID string) (*ResolvedComponent, error) {
	if b == nil {
		return nil, fmt.Errorf("装配体尚未重建")
	}
	if b.TreeError != "" {
		return nil, fmt.Errorf("装配体树无效：%s", b.TreeError)
	}
	if strings.TrimSpace(componentID) == "" {
		return nil, fmt.Errorf("测量目标缺少零部件引用")
	}
	rc := b.ByID[componentID]
	if rc == nil || rc.Comp == nil {
		return nil, fmt.Errorf("未找到测量零部件 %s", componentID)
	}
	if rc.Comp.EmbeddedAssembly != nil || rc.SubBuild != nil {
		return nil, fmt.Errorf("测量目标 %s 是子装配节点，请指定具体零件路径", componentID)
	}
	if rc.Comp.Suppressed {
		return nil, fmt.Errorf("测量零部件 %s 已压缩", componentID)
	}
	if rc.Comp.Hidden {
		return nil, fmt.Errorf("测量零部件 %s 已隐藏", componentID)
	}
	if rc.ConfigurationError != "" {
		return nil, fmt.Errorf("测量零部件 %s 不可用：%s", componentID, rc.ConfigurationError)
	}
	if rc.OwnerID != "" {
		if owner := b.ByID[rc.OwnerID]; owner != nil && owner.Comp != nil {
			if owner.Comp.Suppressed {
				return nil, fmt.Errorf("测量零部件 %s 所属子装配已压缩", componentID)
			}
			if owner.Comp.Hidden {
				return nil, fmt.Errorf("测量零部件 %s 所属子装配已隐藏", componentID)
			}
			if owner.ConfigurationError != "" {
				return nil, fmt.Errorf("测量零部件 %s 所属子装配不可用：%s", componentID, owner.ConfigurationError)
			}
		}
	}
	if rc.PartBuild == nil {
		return nil, fmt.Errorf("测量零部件 %s 缺少有效的零件几何", componentID)
	}
	if rc.PartBuild.Error != "" {
		return nil, fmt.Errorf("测量零部件 %s 重建失败：%s", componentID, rc.PartBuild.Error)
	}
	return rc, nil
}
