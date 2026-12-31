#include "operations.hpp"

#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <TopoDS.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <gp_Ax2.hxx>
#include <BRepAlgoAPI_Fuse.hxx>
#include <BRepGProp.hxx>
#include <GProp_GProps.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakePolygon.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepBuilderAPI_Transform.hxx>
#include <gp_Trsf.hxx>
#include <gp_GTrsf.hxx>
#include <gp_Mat.hxx>
#include <algorithm>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <BRepPrimAPI_MakeHalfSpace.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS_Face.hxx>
#include <TopoDS_Solid.hxx>
#include <gp_Ax1.hxx>
#include <gp_Cone.hxx>
#include <gp_Dir.hxx>
#include <gp_Pnt.hxx>
#include <gp_Vec.hxx>

#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *message) {
    if (!ok) throw std::invalid_argument(message);
}

} // namespace

// Modes shared by feature-generated bodies: independent, merged and cut.
// The independent case keeps contacting shells in a compound without fusion.
TopoDS_Shape combine(const TopoDS_Shape &base, const TopoDS_Shape &body, double mode) {
    check(mode==0 || mode==1 || mode==2, "实体布尔选项无效");
    if (base.IsNull()) {
        check(mode!=2, "切除缺少基体");
        return body;
    }
    if (mode==0) return group({base,body});
    TopTools_ListOfShape args,tools;
    args.Append(base);
    tools.Append(body);
    BRepAlgoAPI_Cut cut;
    BRepAlgoAPI_Fuse fuse;
    BRepAlgoAPI_BooleanOperation &op=mode==2 ? static_cast<BRepAlgoAPI_BooleanOperation&>(cut) :
                                              static_cast<BRepAlgoAPI_BooleanOperation&>(fuse);
    op.SetArguments(args);
    op.SetTools(tools);
    op.SetNonDestructive(Standard_True);
    op.Build();
    check(op.IsDone() && !op.HasErrors(), "精确布尔运算失败");
    auto result=op.Shape();
    if (mode==2) {
        GProp_GProps before,after;
        BRepGProp::VolumeProperties(base,before,1e-9,Standard_True);
        BRepGProp::VolumeProperties(result,after,1e-9,Standard_True);
        check(before.Mass()-after.Mass()>1e-8, "切除未去除实体材料");
    }
    return result;
}

// Each row is a ring of analytic lines and arcs. Cut the inner rings
// out of the tool itself, before merging it into or cutting the workpiece.
// Subtracting holes after a fuse would drill through pre-existing stock.
TopoDS_Shape ruledTool(const std::vector<double> &p) {
    check(p.size() >= 4, "实体截面参数不完整");
    if (p[0] == 12) return frameSweepTool(p);
    if (p[0] == 15 || p[0] == 16 || p[0] == 17 || p[0] == 18 || p[0] == 19) return convexDraftTool(p);
    // A structural member may have two independent mitres. Build the
    // uncut section once, then clip it with outward-facing end planes.
    const bool member = p[0] == 11;
    if (member)
        check(p[1] >= 0 && p[1] <= 2 && p[1] == std::trunc(p[1]) && p[2] > 0 && p[3] == 0,
              "构件端面数或截面参数无效");
    // OSG1 14/14: a full tapered disk, optional circular bores and a
    // bounded list of side planes. The exponent follows the standard
    // mode slot, so large volumes obey the per-parameter transport limit.
    const bool clipped = p[0] == 14;
    if (clipped)
        check(p.size() >= 5 && p[1] >= 2 && p[1] <= 32 && p[1] == std::trunc(p[1]) &&
              p[2] >= .5 && p[2] < 1 && (p[3] == 0 || p[3] == 1 || p[3] == 2) &&
              p[4] >= -30 && p[4] <= 102 && p[4] == std::trunc(p[4]),
              "单弧凸轮廓拔模的截面数、模式或期望体积无效");
    const int trims = member || clipped ? static_cast<int>(p[1]) : (p[0] == 8 ? 1 : 0);
    const size_t planes = clipped ? 5 : 4;
    size_t at = member || trims ? planes + 6 * trims : 0;
    check(at+4 <= p.size(), "缺少平面终止截面");
    int disks = 1;
    if (clipped) {
        size_t start = at;
        if (p[at] == 7) {
            check(p[at+1] >= 2 && p[at+1] <= 257 && p[at+1] == std::trunc(p[at+1]) &&
                  p[at+2] == 0 && p[at+3] == 0, "单弧拔模的内孔数或截面标记无效");
            disks = static_cast<int>(p[at+1]);
            start += 4;
        }
        check(p.size() == start + 44 * disks, "单弧拔模的圆截面参数长度无效");
        for (int i=0; i<disks; ++i) {
            const auto *disk = p.data()+start+44*i;
            check(disk[0] == 3 && disk[1] == 2 && disk[2] == 2 && disk[3] == 0 &&
                  disk[4] == 1 && disk[14] == 1 && disk[24] == 1 && disk[34] == 1,
                  "单弧拔模需要两组完整的圆弧截面");
        }
        for (int i=0; i<trims; ++i) {
            const auto *n = p.data()+planes+6*i+3;
            check(std::abs(gp_Vec(n[0],n[1],n[2]).Magnitude()-1) < 1.e-7,
                  "单弧拔模的裁剪面法向无效");
        }
    }
    TopoDS_Shape tool;
    // OSG1 14/8/0. The inner operation is a finite, one-directional
    // analytic prism with its holes already formed. Only the outer wrapper
    // can perform a boolean against existing work. The volume check uses
    // an independently integrated section and the affine stopping height.
    const bool curved = !member && trims == 1 && p[at] == 0;
    if (curved) {
        const std::vector<double> inner(p.begin()+at,p.end());
        check(p[1] >= .5 && p[1] < 1 && p[2] >= -30 && p[2] <= 102 && p[2] == std::trunc(p[2]) &&
              inner.size() > 34 && inner[1] == 0 && inner[2] == 9 &&
              inner[8] > 0 && inner[9] == 0 && inner[12] == 0 && inner[18] == 0,
              "倾斜终止需要完整的单向曲线拉伸截面");
        const gp_Vec axis(inner[30],inner[31],inner[32]), normal(p[7],p[8],p[9]);
        check(axis.Dot(normal)*(inner[11] == 0 ? 1 : -1) > 1.e-9,
              "倾斜平面与拉伸方向不一致");
        tool = splineSolid(TopoDS_Shape{},inner);
    } else if (p[at] == 7) {
        const double count = p[at+1];
        check(count >= 2 && count <= 257 && count == std::trunc(count), "拔模轮廓数无效");
        at += 4;
        TopTools_ListOfShape args, holes;
        double volume = 0;
        for (size_t i=0; i<static_cast<size_t>(count); ++i) {
            check(at+4 <= p.size() && p[at] == 3, "内外拔模截面不完整");
            const double rows = p[at+1], cols = p[at+2];
            check((rows == 2 || rows == 3) && cols >= 2 && cols <= 2048 &&
                  cols == std::trunc(cols), "内外拔模截面数无效");
            const size_t end = at + 4 + static_cast<size_t>(rows * cols) * 10;
            check(end <= p.size(), "拔模轮廓数据过短");
            auto ring = ruledSolid(std::vector<double>(p.begin()+at, p.begin()+end));
            if (i == 0) {
                args.Append(ring);
                volume = solidVolume(ring);
            } else {
                holes.Append(ring);
                volume -= solidVolume(ring);
            }
            at = end;
        }
        check(at == p.size() && volume > 1e-8, "拔模导致有效体积消失");
        BRepAlgoAPI_Cut cut;
        cut.SetArguments(args);
        cut.SetTools(holes);
        cut.SetNonDestructive(Standard_True);
        cut.Build();
        check(cut.IsDone() && !cut.HasErrors() && !cut.Shape().IsNull(), "拔模内孔布尔运算失败");
        tool = cut.Shape();
        check(std::abs(solidVolume(tool)-volume) <= std::max(1e-6, volume*1e-6),
              "拔模内孔与外壁或其他孔相交");
    } else if (member || trims) {
        check(p[at] == 3, "平面终止需要解析截面");
        tool = ruledSolid(std::vector<double>(p.begin()+at, p.end()));
    } else {
        return ruledSolid(p);
    }
    for (int i=0; i<trims; ++i) {
        const double *planeData = p.data()+planes+6*i;
        const gp_Pnt origin(planeData[0],planeData[1],planeData[2]);
        const gp_Vec normal(planeData[3],planeData[4],planeData[5]);
        check(std::abs(normal.Magnitude()-1) < 1e-7, "终止面法向无效");
        BRepBuilderAPI_MakeFace plane{gp_Pln(origin, gp_Dir(normal))};
        check(plane.IsDone(), "无法构建终止平面");
        BRepPrimAPI_MakeHalfSpace limit(plane.Face(), origin.Translated(-normal));
        check(limit.IsDone(), "无法构建终止半空间");
        TopTools_ListOfShape args, tools;
        args.Append(tool);
        tools.Append(limit.Solid());
        BRepAlgoAPI_Common trimOp;
        trimOp.SetArguments(args);
        trimOp.SetTools(tools);
        trimOp.SetNonDestructive(Standard_True);
        trimOp.Build();
        check(trimOp.IsDone() && !trimOp.HasErrors(), "倾斜平面截断失败");
        tool = trimOp.Shape();
    }
    check(!tool.IsNull() && TopExp_Explorer(tool, TopAbs_SOLID).More() &&
          BRepCheck_Analyzer(tool, Standard_True).IsValid(), "拔模或终止后实体无效");
    if (curved) {
        const double expected = std::ldexp(p[1],static_cast<int>(p[2]));
        TopExp_Explorer solids(tool,TopAbs_SOLID);
        solids.Next();
        check(!solids.More() && std::abs(solidVolume(tool)-expected) <= std::max(1.e-7,expected*1.e-7),
              "曲线拉伸终止后实体个数或体积不符");
        const gp_Pnt point(p[4],p[5],p[6]);
        const gp_Dir normal(p[7],p[8],p[9]);
        bool found = false;
        for (TopExp_Explorer it(tool,TopAbs_FACE); it.More(); it.Next()) {
            const BRepAdaptor_Surface surface(TopoDS::Face(it.Current()));
            if (surface.GetType() != GeomAbs_Plane) continue;
            const auto plane = surface.Plane();
            if (plane.Distance(point) <= 1.e-7 && normal.IsParallel(plane.Axis().Direction(),1.e-10)) {
                found = true;
                break;
            }
        }
        check(found, "曲线拉伸未在目标平面生成端面");
    }
    if (clipped) {
        TopExp_Explorer solids(tool,TopAbs_SOLID);
        solids.Next();
        const double expected = std::ldexp(p[2],static_cast<int>(p[4]));
        check(!solids.More() && std::abs(solidVolume(tool)-expected) <= std::max(1.e-7,expected*1.e-7),
              "单弧拔模裁剪后实体个数或体积不符");
        // No untrimmed auxiliary seam, fitted wall, duplicate cutter or
        // vanished side can silently acquire the original sketch name.
        int flatCount = 0, coneCount = 0;
        std::vector<bool> found(trims,false);
        gp_Dir axis;
        double angle = 0;
        for (TopExp_Explorer it(tool,TopAbs_FACE); it.More(); it.Next()) {
            const BRepAdaptor_Surface surface(TopoDS::Face(it.Current()));
            if (surface.GetType() == GeomAbs_Cone) {
                const auto cone = surface.Cone();
                if (coneCount++ == 0) {
                    axis = cone.Axis().Direction();
                    angle = std::abs(cone.SemiAngle());
                }
                check(axis.IsParallel(cone.Axis().Direction(),1.e-8) &&
                      std::abs(angle-std::abs(cone.SemiAngle())) <= 1.e-8,
                      "单弧拔模的孔壁与外圆锥不一致");
                continue;
            }
            check(surface.GetType() == GeomAbs_Plane, "单弧拔模未得到解析侧壁");
            const auto plane = surface.Plane();
            ++flatCount;
            for (int i=0; i<trims; ++i) {
                const auto *q = p.data()+planes+6*i;
                if (plane.Distance(gp_Pnt(q[0],q[1],q[2])) > 1.e-7 ||
                    !plane.Axis().Direction().IsParallel(gp_Dir(q[3],q[4],q[5]),1.e-9)) continue;
                check(!found[i], "单弧拔模产生了分裂的直边侧壁");
                found[i] = true;
            }
        }
        check(flatCount == trims+2 && coneCount >= disks && coneCount <= 2*disks-1,
              "单弧拔模侧壁数与轮廓不一致");
        for (int i=0; i<trims; ++i) {
            const auto *n = p.data()+planes+6*i+3;
            check(found[i] && std::abs(std::abs(axis.Dot(gp_Dir(n[0],n[1],n[2])))-std::sin(angle)) <= 1.e-8,
                  "单弧拔模裁剪面缺失或斜率不一致");
        }
    }
    if (member) {
        TopExp_Explorer solids(tool,TopAbs_SOLID);
        solids.Next();
        check(!solids.More() && std::abs(solidVolume(tool)-p[2])<=std::max(1.e-6,p[2]*1.e-7),
              "构件端部与截面相交异常或体积不符");
    }
    return tool;
}

// OSG1 14/10. A display ray only nominates the next support. Verify
// coverage against the actual trimmed B-Rep faces, then check the entire
// swept interval. A tiny ray passing through a gap cannot prove either.
TopoDS_Shape nextPlaneTool(const TopoDS_Shape &base, const std::vector<double> &p) {
    // Only a single band may be trimmed to the next face. A crescent
    // uses 14/18 for a parallel cap and 14/19 for an inclined one.
    const bool crescent = p.size() >= 39 && p[10] == 18 && p[27] == 0 && p[28] == 0;
    check(!base.IsNull() && p.size()>=14 &&
          (p[10]==3 || p[10]==7 || p[10]==8 || p[10]==14 || p[10]==15 || p[10]==17 || crescent || p[10]==19),
          "成形到下一面需要先前实体和解析截面");
    const gp_Pnt point(p[4],p[5],p[6]);
    const gp_Vec axis(p[7],p[8],p[9]);
    check(std::abs(axis.Magnitude()-1.)<1.e-8, "下一面法向无效");
    const gp_Dir normal(axis);
    const auto tool=ruledTool(std::vector<double>(p.begin()+10,p.end()));
    auto capFaces=[&](const TopoDS_Shape &shape) {
        TopTools_ListOfShape faces;
        for (TopExp_Explorer it(shape,TopAbs_FACE); it.More(); it.Next()) {
            const auto face=TopoDS::Face(it.Current());
            const BRepAdaptor_Surface surface(face);
            if (surface.GetType()!=GeomAbs_Plane) continue;
            const auto plane=surface.Plane();
            if (plane.Distance(point)<=1.e-7 && normal.IsParallel(plane.Axis().Direction(),1.e-10)) {
                faces.Append(face);
            }
        }
        return faces;
    };
    const auto caps=capFaces(tool), targets=capFaces(base);
    check(!caps.IsEmpty() && !targets.IsEmpty(), "下一平面与精确实体不符");
    BRepAlgoAPI_Cut uncovered;
    uncovered.SetArguments(caps);
    uncovered.SetTools(targets);
    uncovered.SetNonDestructive(Standard_True);
    uncovered.Build();
    check(uncovered.IsDone() && !uncovered.HasErrors() && !uncovered.Shape().IsNull(),
          "无法检查下一面的完整边界");
    check(!TopExp_Explorer(uncovered.Shape(),TopAbs_FACE).More(),
          "拉伸端面超出下一面的边界或跨过孔洞");
    TopTools_ListOfShape args,tools;
    args.Append(tool);
    tools.Append(base);
    BRepAlgoAPI_Cut outside;
    BRepAlgoAPI_Common inside;
    const bool cut=p[3]==2;
    BRepAlgoAPI_BooleanOperation &residual=cut ? static_cast<BRepAlgoAPI_BooleanOperation&>(outside)
                                              : static_cast<BRepAlgoAPI_BooleanOperation&>(inside);
    residual.SetArguments(args);
    residual.SetTools(tools);
    residual.SetNonDestructive(Standard_True);
    residual.Build();
    check(residual.IsDone() && !residual.HasErrors() && !residual.Shape().IsNull(),
          "无法检查成形到下一面的扫掠区间");
    check(!TopExp_Explorer(residual.Shape(),TopAbs_SOLID).More(),
          cut ? "到下一面的切除途中存在空隙" : "到下一面的凸台途中有其他实体");
    return tool;
}

namespace {
// An assembly tool can miss individual occurrences or go through a void.
// Its input is one extrusion vector and exact sketch corners in part space.
TopoDS_Shape cutPrism(const TopoDS_Shape &base, const std::vector<double> &p) {
    check(p.size() >= 12 && p.size() <= 3 + 3 * 2048 && p.size() % 3 == 0,
          "装配切除轮廓数据无效");
    const gp_Vec delta(p[0],p[1],p[2]);
    check(delta.Magnitude() > 1e-7, "装配切除深度无效");
    BRepBuilderAPI_MakePolygon wire;
    for (size_t i=3; i<p.size(); i+=3) wire.Add(gp_Pnt(p[i],p[i+1],p[i+2]));
    wire.Close();
    check(wire.IsDone(), "装配切除轮廓无法闭合");
    BRepBuilderAPI_MakeFace face(wire.Wire(), Standard_True);
    check(face.IsDone() && BRepCheck_Analyzer(face.Face()).IsValid(), "装配切除轮廓无效");
    BRepPrimAPI_MakePrism prism(face.Face(), delta, Standard_True);
    check(prism.IsDone(), "装配切除拉伸失败");
    TopTools_ListOfShape args, tools;
    args.Append(base);
    tools.Append(prism.Shape());
    BRepAlgoAPI_Cut cut;
    cut.SetArguments(args);
    cut.SetTools(tools);
    cut.SetNonDestructive(Standard_True);
    cut.Build();
    check(cut.IsDone() && !cut.HasErrors(), "装配切除失败");
    return cut.Shape();
}

// Section coordinates are axial depth from the sketch plane and radius.
// Unlike general sketch revolutions, a bore intentionally touches the axis.
TopoDS_Shape drill(const TopoDS_Shape &base, const std::vector<double> &p) {
    check(p.size() >= 40 && p[20] == 1 && p[33] >= 2 && p[33] <= 5 &&
          p[33] == std::trunc(p[33]), "盲孔截面参数无效");
    const auto n = static_cast<size_t>(p[33]);
    const size_t site = 34 + n * 2;
    check(site + 2 <= p.size() && (p.size()-site) % 2 == 0 && p.size()-site <= 4096,
          "盲孔孔位参数无效");
    const gp_Pnt origin(p[21], p[22], p[23]);
    const gp_Vec u(p[24], p[25], p[26]), v(p[27], p[28], p[29]);
    const gp_Vec inward(-p[30], -p[31], -p[32]);
    check(std::abs(u.Magnitude()-1) < 1e-7 && std::abs(v.Magnitude()-1) < 1e-7 &&
          std::abs(inward.Magnitude()-1) < 1e-7 && (u.Crossed(v)+inward).Magnitude() < 1e-7 &&
          std::abs(u.Dot(v)) < 1e-7, "盲孔支撑坐标系无效");
    check(p[34] == 0 && p[35] > 0, "盲孔入口必须位于支撑面");
    for (size_t j=1; j<n; ++j) {
        const auto k = 34 + j*2;
        check(p[k] >= p[k-2] && p[k+1] <= p[k-1] && p[k+1] >= 0 &&
              (p[k+1] > 0 || j == n-1) && (p[k] > p[k-2] || p[k+1] < p[k-1]),
              "盲孔截面应沿深度单调收缩");
    }
    TopTools_ListOfShape tools, arguments;
    arguments.Append(base);
    for (size_t i=site; i<p.size(); i+=2) {
        const gp_Pnt c = origin.Translated(u*p[i] + v*p[i+1]);
        BRepBuilderAPI_MakePolygon wire;
        wire.Add(c);
        for (size_t j=34; j<site; j+=2)
            wire.Add(c.Translated(inward*p[j] + u*p[j+1]));
        if (p[site-1] > 0) wire.Add(c.Translated(inward*p[site-2]));
        wire.Close();
        check(wire.IsDone(), "盲孔截面无法闭合");
        BRepBuilderAPI_MakeFace face(wire.Wire(), Standard_True);
        check(face.IsDone(), "盲孔截面构面失败");
        BRepPrimAPI_MakeRevol turn(face.Face(), gp_Ax1(c, gp_Dir(inward)));
        check(turn.IsDone(), "创建盲孔旋转切割体失败");
        tools.Append(turn.Shape());
    }
    BRepAlgoAPI_Cut cut;
    cut.SetArguments(arguments);
    cut.SetTools(tools);
    cut.SetNonDestructive(Standard_True);
    cut.Build();
    check(cut.IsDone() && !cut.HasErrors(), "盲孔切除失败");
    return cut.Shape();
}

// Model-to-fixture matrix, row-major 3 × 4. Do not let gp_Trsf normalize
// a scaled, sheared or reflected transform into a different placement.
TopoDS_Shape inFrame(const TopoDS_Shape &base, const std::vector<double> &p) {
    check(p.size() == 12, "输出坐标系参数不完整");
    for (double x : p) check(std::isfinite(x), "输出坐标系包含非有限数");
    const gp_Vec x(p[0], p[1], p[2]), y(p[4], p[5], p[6]), z(p[8], p[9], p[10]);
    check(std::abs(x.Magnitude()-1) < 1e-9 && std::abs(y.Magnitude()-1) < 1e-9 &&
          std::abs(x.Dot(y)) < 1e-9 && (x.Crossed(y)-z).Magnitude() < 1e-9,
          "输出坐标系必须为右手正交坐标系");
    gp_Trsf placement;
    placement.SetValues(p[0], p[1], p[2], p[3], p[4], p[5], p[6], p[7],
                        p[8], p[9], p[10], p[11]);
    BRepBuilderAPI_Transform mapped(base, placement, Standard_True);
    check(mapped.IsDone(), "变换输出坐标系失败");
    return mapped.Shape();
}

// Preserve solids as separate B-Reps until a merge is explicitly requested.
// No display body index is used to choose an operand.
TopoDS_Shape transformBodies(const TopoDS_Shape &base, int kind, const std::vector<double> &p) {
    std::vector<TopoDS_Shape> solids;
    for (TopExp_Explorer it(base, TopAbs_SOLID); it.More(); it.Next()) solids.push_back(it.Current());
    check(!solids.empty(), "实体操作缺少输入");
    if (kind == mirrorAll) {
        check(p.size() == 7 && (p[0] == 0 || p[0] == 1 || p[0] == 2), "镜像参数无效");
        gp_Trsf reflect;
        reflect.SetMirror(gp_Ax2(gp_Pnt(p[1], p[2], p[3]), gp_Dir(p[4], p[5], p[6])));
        BRepBuilderAPI_Transform mapped(base, reflect, Standard_True);
        check(mapped.IsDone(), "实体镜像失败");
        // Opposite-hand components replace their local geometry. The
        // occurrence placement remains a proper rigid rotation in XDE.
        if (p[0] == 2) return mapped.Shape();
        return combine(base, mapped.Shape(), p[0]);
    }
    if (kind == moveCopyAll) {
        check(p.size() >= 13 && p.size() <= 6001 && (p.size()-1)%12 == 0 &&
              ((p[0] == 0 && p.size() == 13) || p[0] == 1), "移动或复制参数无效");
        check(solids.size() * ((p.size()-1)/12 + (p[0] == 1 ? 1 : 0)) <= 4096,
              "移动或复制的实体数量超出限制");
        std::vector<TopoDS_Shape> result;
        if (p[0] == 1) result.push_back(base);
        for (size_t i=1; i<p.size(); i+=12) {
            const std::vector<double> matrix(p.begin()+i, p.begin()+i+12);
            result.push_back(inFrame(base, matrix));
        }
        return group(result);
    }
    // A single logical body includes all its disconnected solids.
    // Scaling them independently would move their supports relative
    // to each other and invalidate downstream faces and sketches.
    if (kind == scaleAll && !p.empty() && p[0] == 1 && solids.size() > 1)
        solids = {group(solids)};
    check((p.size() == 2 || (kind == scaleAll && p.size() == 4)) &&
          p[0] == static_cast<double>(solids.size()), "精确实体分组与特征历史不一致");
    if (kind == scaleAll && p.size() == 4) {
        const double sx = p[1], sy = p[2], sz = p[3], determinant = sx * sy * sz;
        check(sx > 0 && sy > 0 && sz > 0 && std::isfinite(determinant) && determinant > 0,
              "各轴缩放比例必须为有限正数");
        const gp_Mat linear(sx,0,0, 0,sy,0, 0,0,sz);
        for (auto &solid : solids) {
            const gp_XYZ center = exactCenter(solid).XYZ();
            const gp_GTrsf stretch(linear, gp_XYZ((1-sx)*center.X(), (1-sy)*center.Y(), (1-sz)*center.Z()));
            const auto result = stretchBody(solid, stretch);
            const double expected = solidVolume(solid) * determinant;
            check(std::abs(solidVolume(result) - expected) <= std::max(1e-7, expected * 1e-5),
                  "非等比缩放体积与变换行列式不符");
            solid = result;
        }
        return group(solids);
    }
    if (kind == scaleAll) {
        check(p[1] > 0, "缩放比例无效");
        for (auto &solid : solids) {
            gp_Trsf scale;
            scale.SetScale(exactCenter(solid), p[1]);
            BRepBuilderAPI_Transform mapped(solid, scale, Standard_True);
            check(mapped.IsDone(), "实体缩放失败");
            solid = mapped.Shape();
        }
        return group(solids);
    }
    check(kind == combineAll && solids.size() >= 2 && (p[1] == 0 || p[1] == 1), "实体组合参数无效");
    auto result = solids.front();
    for (size_t i=1; i<solids.size(); ++i) {
        if (p[1] == 0) {
            result = combine(result, solids[i], 1);
        } else {
            TopTools_ListOfShape arguments, tools;
            arguments.Append(result);
            tools.Append(solids[i]);
            BRepAlgoAPI_Common common;
            common.SetNonDestructive(Standard_True);
            common.SetArguments(arguments);
            common.SetTools(tools);
            common.Build();
            check(common.IsDone() && !common.HasErrors() && !common.Shape().IsNull(), "求实体公共部分失败");
            result = common.Shape();
        }
    }
    return result;
}
} // namespace

TopoDS_Shape apply(const TopoDS_Shape &base, int kind, const std::vector<double> &p) {
    check(!base.IsNull() || kind==ruledBody || kind==pipeBody || kind==splineBody || kind==circularLoftBody || kind==knitSolidBody || kind==normalWallBody, "特征缺少基体");
    TopoDS_Shape result;
    switch (kind) {
    case scopedBodies: result = editBodies(base, p); break;
    case threadBody: result = threadSolid(base,p); break;
    case faceImprint: result = imprint(base,p); break;
    case ribBody: result = ribSolid(base,p); break;
    case domeFace: result = domeFaces(base,p); break;
    case directFaceEdit: result = directFaces(base,p); break;
    case faceDraft: result = draftFaces(base,p); break;
    case assemblyPrism: result = cutPrism(base, p); break;
    case scaleAll:
    case mirrorAll:
    case moveCopyAll:
    case combineAll: result = transformBodies(base, kind, p); break;
    case circularLoftBody: result = combine(base,circularLoft(p),p.at(0)); break;
    case splineBody: result = combine(base,splineSolid(base,p),p.at(1)); break;
    case pipeBody: result = combine(base,pipeSolid(p),p.at(0)); break;
    case ruledBody:
        result = combine(base,p.at(0)==10 ? nextPlaneTool(base,p) : ruledTool(p),p.at(3));
        break;
    case normalWallBody: result = combine(base,normalWall(p),p.at(0)); break;
    case knitSolidBody: result = combine(base,knitSolid(p),0); break;
    case blindHoles: result = drill(base, p); break;
    case stationFilletEdges: result = stationFillet(base, p); break;
    case filletEdges:
    case chamferEdges: result = detail(base, kind, p); break;
    case hollowSolid:
    case multiHollowSolid:
    case radialHollowSolid: result = hollow(base, kind, p); break;
    case outputFrame: result = inFrame(base, p); break;
    default: throw std::invalid_argument("未知的桌面几何特征");
    }
    check(!result.IsNull() && (kind == outputFrame || TopExp_Explorer(result, TopAbs_SOLID).More()) &&
          BRepCheck_Analyzer(result, Standard_True).IsValid(), "精确特征产生了无效的实体");
    return result;
}
} // namespace opensolid_desktop
