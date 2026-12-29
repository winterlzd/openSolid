#include "operations.hpp"

#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepPrimAPI_MakeCone.hxx>
#include <BRepPrimAPI_MakeHalfSpace.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Solid.hxx>
#include <gp_Ax2.hxx>
#include <gp_Cone.hxx>
#include <gp_Lin.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *why) {
    if (!ok) throw std::invalid_argument(why);
}

struct Boundary {
    gp_Pnt point;     // On the bottom plane, centre for a conical wall.
    gp_Dir direction; // Outward normal for a plane, seam direction for a cone.
    double radius;
    double slope;

    bool matches(const TopoDS_Face &face, const gp_Dir &axis) const {
        const BRepAdaptor_Surface surface(face);
        if (!radius) {
            if (surface.GetType() != GeomAbs_Plane) return false;
            const auto plane = surface.Plane();
            return plane.Distance(point) <= 1.e-6 && planeNormal(plane, face).IsEqual(direction, 1.e-8);
        }
        if (surface.GetType() != GeomAbs_Cone) return false;
        const auto cone = surface.Cone();
        const auto z = cone.Axis().Direction();
        const double k = std::tan(cone.SemiAngle());
        const double r = cone.RefRadius() + gp_Vec(cone.Location(), point).Dot(gp_Vec(z))*k;
        return z.IsParallel(axis, 1.e-8) && gp_Lin(cone.Axis()).Distance(point) <= 1.e-6 &&
               std::abs(k*z.Dot(axis)-slope) <= 1.e-8 && std::abs(r-radius) <= 1.e-6;
    }
};

TopoDS_Shape intersect(const TopoDS_Shape &a, const TopoDS_Shape &b) {
    if (a.IsNull()) return b;
    TopTools_ListOfShape args, tools;
    args.Append(a);
    tools.Append(b);
    BRepAlgoAPI_Common op;
    op.SetArguments(args);
    op.SetTools(tools);
    op.SetNonDestructive(Standard_True);
    op.Build();
    check(op.IsDone() && !op.HasErrors() && !op.Shape().IsNull() &&
          TopExp_Explorer(op.Shape(), TopAbs_SOLID).More(), "多弧拔模的支撑面交集无效");
    return op.Shape();
}
} // namespace

// OSG1 14/15. Intersect the tapered disks and half-spaces, then subtract
// the bores from the tool, before applying its mode to the workpiece.
// A chord loft cannot reproduce the intersection of two tapered disks.
TopoDS_Shape convexDraftTool(const std::vector<double> &p) {
    check(p.size() >= 17 && p[1] >= 2 && p[1] <= 32 && p[1] == std::trunc(p[1]) &&
          p[2] >= .5 && p[2] < 1 && (p[3] == 0 || p[3] == 1 || p[3] == 2) &&
          p[4] >= -30 && p[4] <= 102 && p[4] == std::trunc(p[4]) &&
          p[5] >= 0 && p[5] <= 256 && p[5] == std::trunc(p[5]),
          "多弧拔模截面数、模式或期望体积无效");
    const size_t walls = static_cast<size_t>(p[1]), count = walls + static_cast<size_t>(p[5]);
    const double height = p[6], slope = p[7];
    const gp_Pnt origin(p[8],p[9],p[10]);
    const gp_Vec z(p[11],p[12],p[13]), x(p[14],p[15],p[16]), y = z.Crossed(x);
    check(p.size() == 17 + 5*count && height > 1.e-6 && std::abs(slope) > 1.e-10 &&
          std::abs(slope) < 1 && std::abs(slope*height) > 1.e-7 &&
          std::abs(z.Magnitude()-1) < 1.e-9 && std::abs(x.Magnitude()-1) < 1.e-9 &&
          std::abs(x.Dot(z)) < 1.e-9, "多弧拔模的高度、斜率或坐标系无效");
    const gp_Dir axis(z);
    std::vector<Boundary> sides;
    size_t cones = 0;
    for (size_t i=0; i<count; ++i) {
        const auto *q = p.data()+17+5*i;
        const auto point = origin.Translated(x*q[0]+y*q[1]);
        const auto direction = x*q[2]+y*q[3];
        const double r = q[4], k = i < walls ? slope : -slope;
        check(std::abs(direction.Magnitude()-1) < 1.e-9 &&
              ((i < walls && r == 0) || (r > 1.e-6 && r+height*k > 1.e-6)),
              "多弧拔模的侧壁方向或半径无效");
        if (r && i < walls) ++cones;
        sides.push_back({point, gp_Dir(r ? direction : direction-z*k), r, k});
    }
    check(cones >= 2, "多弧拔模至少需要两张圆锥面");
    TopoDS_Shape tool;
    TopTools_ListOfShape holes;
    for (size_t i=0; i<count; ++i) {
        const auto &s = sides[i];
        if (!s.radius) continue;
        const gp_Ax2 frame(s.point, axis, s.direction);
        auto disk = BRepPrimAPI_MakeCone(frame, s.radius, s.radius+height*s.slope, height).Shape();
        if (i < walls) tool = intersect(tool, disk);
        else holes.Append(disk);
    }
    for (const auto &s : sides) {
        if (s.radius) continue;
        BRepBuilderAPI_MakeFace plane{gp_Pln(s.point, s.direction)};
        check(plane.IsDone(), "多弧拔模无法构建直边支撑面");
        BRepPrimAPI_MakeHalfSpace half(plane.Face(), s.point.Translated(-gp_Vec(s.direction)));
        check(half.IsDone(), "多弧拔模无法构建裁剪半空间");
        tool = intersect(tool, half.Solid());
    }
    if (!holes.IsEmpty()) {
        TopTools_ListOfShape args;
        args.Append(tool);
        BRepAlgoAPI_Cut cut;
        cut.SetArguments(args);
        cut.SetTools(holes);
        cut.SetNonDestructive(Standard_True);
        cut.Build();
        check(cut.IsDone() && !cut.HasErrors() && !cut.Shape().IsNull(), "多弧拔模内孔布尔运算失败");
        tool = cut.Shape();
    }
    TopExp_Explorer solids(tool, TopAbs_SOLID);
    check(solids.More() && BRepCheck_Analyzer(tool, Standard_True).IsValid(), "多弧拔模实体无效");
    solids.Next();
    const double volume = std::ldexp(p[2], static_cast<int>(p[4]));
    check(!solids.More() && std::abs(solidVolume(tool)-volume) <= std::max(1.e-7, volume*1.e-7),
          "多弧拔模的实体数或体积与解析截面不符");

    // Require a bijection with the authored supports. A split by a seam,
    // a vanished side or a second face on an old support must fail closed.
    sides.push_back({origin, axis.Reversed(), 0, 0});
    sides.push_back({origin.Translated(z*height), axis, 0, 0});
    std::vector<bool> used(sides.size(), false);
    for (TopExp_Explorer it(tool, TopAbs_FACE); it.More(); it.Next()) {
        const auto &face = TopoDS::Face(it.Current());
        size_t found = sides.size();
        for (size_t i=0; i<sides.size(); ++i) {
            if (!sides[i].matches(face, axis)) continue;
            check(!used[i] && found == sides.size(), "多弧拔模支撑面分裂或匹配不唯一");
            found = i;
        }
        check(found != sides.size(), "多弧拔模未保留原解析支撑面");
        used[found] = true;
    }
    check(std::find(used.begin(), used.end(), false) == used.end(), "多弧拔模侧壁或端面消失");
    return tool;
}
} // namespace opensolid_desktop
