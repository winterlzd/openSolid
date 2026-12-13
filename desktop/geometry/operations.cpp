#include "operations.hpp"

#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAlgoAPI_Fuse.hxx>
#include <BRepGProp.hxx>
#include <GProp_GProps.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakePolygon.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepBuilderAPI_Transform.hxx>
#include <gp_Trsf.hxx>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS_Face.hxx>
#include <gp_Ax1.hxx>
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
} // namespace

TopoDS_Shape apply(const TopoDS_Shape &base, int kind, const std::vector<double> &p) {
    check(!base.IsNull() || kind==ruledBody || kind==pipeBody || kind==splineBody, "特征缺少基体");
    TopoDS_Shape result;
    switch (kind) {
    case splineBody: result = combine(base,splineSolid(base,p),p.at(1)); break;
    case pipeBody: result = combine(base,pipeSolid(p),p.at(0)); break;
    case ruledBody: result = combine(base,ruledSolid(p),p.at(3)); break;
    case blindHoles: result = drill(base, p); break;
    case filletEdges:
    case chamferEdges: result = detail(base, kind, p); break;
    case hollowSolid: result = hollow(base, p); break;
    case outputFrame: result = inFrame(base, p); break;
    default: throw std::invalid_argument("未知的桌面几何特征");
    }
    check(!result.IsNull() && (kind == outputFrame || TopExp_Explorer(result, TopAbs_SOLID).More()) &&
          BRepCheck_Analyzer(result, Standard_True).IsValid(), "精确特征产生了无效的实体");
    return result;
}
} // namespace opensolid_desktop
