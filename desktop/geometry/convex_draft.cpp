#include "operations.hpp"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepPrimAPI_MakeCone.hxx>
#include <BRepPrimAPI_MakeCylinder.hxx>
#include <BRepPrimAPI_MakeHalfSpace.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Solid.hxx>
#include <gp_Ax2.hxx>
#include <gp_Circ.hxx>
#include <gp_Cone.hxx>
#include <gp_Cylinder.hxx>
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
    gp_Pnt point;     // On the frame plane, centre for a curved wall.
    gp_Dir direction; // Outward normal for a plane, seam direction for a curved wall.
    double radius;
    double slope;

    bool matches(const TopoDS_Face &face, const BRepAdaptor_Surface &surface, const gp_Dir &axis) const {
        if (!radius) {
            if (surface.GetType() != GeomAbs_Plane) return false;
            const auto plane = surface.Plane();
            return plane.Distance(point) <= 1.e-6 && planeNormal(plane, face).IsEqual(direction, 1.e-8);
        }
        if (!slope) {
            if (surface.GetType() != GeomAbs_Cylinder) return false;
            const auto cylinder = surface.Cylinder();
            return cylinder.Axis().Direction().IsParallel(axis, 1.e-8) &&
                   gp_Lin(cylinder.Axis()).Distance(point) <= 1.e-6 &&
                   std::abs(cylinder.Radius()-radius) <= 1.e-6;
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
          TopExp_Explorer(op.Shape(), TopAbs_SOLID).More(), "圆弧拔模的支撑面交集无效");
    return op.Shape();
}

// Both halves start on the same exact circle. A negative height reverses
// the cone axis, while all support slopes remain signed in sketch Z.
TopoDS_Shape draftBand(const std::vector<Boundary> &sides, size_t walls,
                       const gp_Dir &axis, double height) {
    TopoDS_Shape tool;
    TopTools_ListOfShape holes;
    for (size_t i=0; i<sides.size(); ++i) {
        const auto &s = sides[i];
        if (!s.radius) continue;
        const gp_Ax2 frame(s.point, height < 0 ? axis.Reversed() : axis, s.direction);
        TopoDS_Shape disk;
        if (s.slope == 0) disk = BRepPrimAPI_MakeCylinder(frame, s.radius, std::abs(height)).Shape();
        else disk = BRepPrimAPI_MakeCone(frame, s.radius, s.radius+height*s.slope, std::abs(height)).Shape();
        if (i < walls) tool = intersect(tool, disk);
        else holes.Append(disk);
    }
    for (const auto &s : sides) {
        if (s.radius) continue;
        BRepBuilderAPI_MakeFace plane{gp_Pln(s.point, s.direction)};
        check(plane.IsDone(), "圆弧拔模无法构建直边支撑面");
        BRepPrimAPI_MakeHalfSpace half(plane.Face(), s.point.Translated(-gp_Vec(s.direction)));
        check(half.IsDone(), "圆弧拔模无法构建裁剪半空间");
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
        check(cut.IsDone() && !cut.HasErrors() && !cut.Shape().IsNull(), "圆弧拔模内孔布尔运算失败");
        tool = cut.Shape();
    }
    return tool;
}

TopoDS_Edge sharedTrim(const TopoDS_Face &upper, const TopoDS_Face &lower) {
    TopoDS_Edge rim;
    for (TopExp_Explorer a(upper, TopAbs_EDGE); a.More(); a.Next()) {
        for (TopExp_Explorer b(lower, TopAbs_EDGE); b.More(); b.Next()) {
            if (!a.Current().IsSame(b.Current())) continue;
            if (!rim.IsNull()) return {};
            rim = TopoDS::Edge(a.Current());
        }
    }
    return rim;
}

// A successful fuse must remove the internal cap and leave exactly one
// analytic neutral edge between each pair of walls. Check its identity
// and geometry before letting the tool modify any existing material.
bool sharesRim(const TopoDS_Face &upper, const TopoDS_Face &lower,
               const Boundary &source, const gp_Dir &axis, bool bore) {
    const auto rim = sharedTrim(upper, lower);
    if (rim.IsNull()) return false;
    const BRepAdaptor_Curve curve(rim);
    if (source.radius == 0) {
        return curve.GetType() == GeomAbs_Line && curve.Line().Distance(source.point) <= 1.e-6 &&
               std::abs(curve.Line().Direction().Dot(axis)) <= 1.e-8;
    }
    if (curve.GetType() != GeomAbs_Circle) return false;
    const auto circle = curve.Circle();
    const double sweep = curve.LastParameter()-curve.FirstParameter();
    const bool full = std::abs(sweep-2*std::acos(-1.)) <= 1.e-8;
    return full == bore && circle.Location().Distance(source.point) <= 1.e-6 &&
           circle.Axis().Direction().IsParallel(axis, 1.e-8) && std::abs(circle.Radius()-source.radius) <= 1.e-6;
}
} // namespace

// OSG1 14/15 starts at the bottom of one continuous taper.
// OSG1 14/16 starts at the sketch and adds a negative-Z height and
// slope after the frame. Both sides share the same neutral wall table.
// OSG1 14/17 carries a signed stock height and an inclined stopping
// plane (point and outward unit normal) before the neutral wall table.
TopoDS_Shape convexDraftTool(const std::vector<double> &p) {
    const bool split = !p.empty() && p[0] == 16;
    const bool inclined = !p.empty() && p[0] == 17;
    const size_t header = inclined ? 23 : split ? 19 : 17;
    check(p.size() >= header && p[1] >= 2 && p[1] <= (split || inclined ? 33 : 32) && p[1] == std::trunc(p[1]) &&
          p[2] >= .5 && p[2] < 1 && (p[3] == 0 || p[3] == 1 || p[3] == 2) &&
          p[4] >= -30 && p[4] <= 102 && p[4] == std::trunc(p[4]) &&
          p[5] >= 0 && p[5] <= 256 && p[5] == std::trunc(p[5]),
          "圆弧拔模截面数、模式或期望体积无效");
    const size_t walls = static_cast<size_t>(p[1]), count = walls + static_cast<size_t>(p[5]);
    const gp_Pnt origin(p[8],p[9],p[10]);
    const gp_Vec z(p[11],p[12],p[13]), x(p[14],p[15],p[16]), y = z.Crossed(x);
    check(p.size() == header + 5*count && std::abs(z.Magnitude()-1) < 1.e-9 &&
          std::abs(x.Magnitude()-1) < 1.e-9 && std::abs(x.Dot(z)) < 1.e-9,
          "圆弧拔模的参数长度或坐标系无效");
    const double height = p[6], slope = p[7], lower = split ? p[17] : 0;
    const auto valid = [split](double h, double k) {
        return h > 1.e-6 && ((split && k == 0) ||
               (std::abs(k) > 1.e-10 && std::abs(k) < 1 && std::abs(k*h) > 1.e-7));
    };
    check(valid(inclined ? std::abs(height) : height, slope), "圆弧拔模的高度或斜率无效");
    if (split) {
        check(valid(lower,p[18]) && std::abs(std::atan(slope)-std::atan(p[18])) > 1.e-7 &&
              std::abs(slope-p[18])*std::min(height,lower) > 1.e-7, "双向圆弧拔模需要两段可区分的侧壁");
    }
    const gp_Dir axis(z), forward = height < 0 ? axis.Reversed() : axis;
    gp_Dir endNormal = forward;
    gp_Pnt endPoint = origin.Translated(z*height);
    if (inclined) {
        endPoint = gp_Pnt(p[17],p[18],p[19]);
        const gp_Vec normal(p[20],p[21],p[22]);
        const double transverse = normal.Crossed(z).Magnitude();
        check(std::abs(normal.Magnitude()-1) < 1.e-9 && transverse > 1.e-9 &&
              normal.Dot(gp_Vec(forward)) > std::abs(slope)*transverse + 1.e-9,
              "圆弧拔模终止面的方向无效或与锥面不成椭圆");
        endNormal = gp_Dir(normal);
    }
    std::vector<Boundary> sides;
    auto band = [&](double h, double taper) {
        size_t arcs = 0;
        std::vector<Boundary> bounds;
        bounds.reserve(count);
        for (size_t i=0; i<count; ++i) {
            const auto *q = p.data()+header+5*i;
            const auto point = origin.Translated(x*q[0]+y*q[1]);
            const auto direction = x*q[2]+y*q[3];
            const double r = q[4], k = i < walls ? taper : -taper;
            check(std::abs(direction.Magnitude()-1) < 1.e-9 &&
                  ((i < walls && r == 0) || (r > 1.e-6 && r+h*k > 1.e-6)),
                  "圆弧拔模的侧壁方向或半径无效");
            if (r && i < walls) ++arcs;
            bounds.push_back({point, gp_Dir(r ? direction : direction-z*k), r, k});
        }
        check((arcs >= 2 && walls <= 32) || ((split || inclined) && arcs == 1),
              "圆弧拔模的弧面数或直边数无效");
        sides.insert(sides.end(), bounds.begin(), bounds.end());
        return draftBand(bounds, walls, axis, h);
    };
    TopoDS_Shape tool = band(height, slope);
    if (split) {
        const auto other = band(-lower, p[18]);
        tool = combine(tool, other, 1);
    } else if (inclined) {
        BRepBuilderAPI_MakeFace plane{gp_Pln(endPoint, endNormal)};
        check(plane.IsDone(), "圆弧拔模无法构建倾斜终止面");
        BRepPrimAPI_MakeHalfSpace half(plane.Face(), endPoint.Translated(-gp_Vec(endNormal)));
        check(half.IsDone(), "圆弧拔模无法构建倾斜终止半空间");
        tool = intersect(tool, half.Solid());
    }
    TopExp_Explorer solids(tool, TopAbs_SOLID);
    check(solids.More() && BRepCheck_Analyzer(tool, Standard_True).IsValid(), "圆弧拔模实体无效");
    solids.Next();
    const double volume = std::ldexp(p[2], static_cast<int>(p[4]));
    check(!solids.More() && std::abs(solidVolume(tool)-volume) <= std::max(1.e-7, volume*1.e-7),
          "圆弧拔模的实体数或体积与解析截面不符");

    // Require a bijection with the authored supports. A split by a seam,
    // a vanished side or a second face on an old support must fail closed.
    sides.push_back({origin.Translated(z*(-lower)), forward.Reversed(), 0, 0});
    sides.push_back({endPoint, endNormal, 0, 0});
    std::vector<TopoDS_Face> foundFaces(sides.size());
    for (TopExp_Explorer it(tool, TopAbs_FACE); it.More(); it.Next()) {
        const auto &face = TopoDS::Face(it.Current());
        const BRepAdaptor_Surface surface(face);
        size_t found = sides.size();
        for (size_t i=0; i<sides.size(); ++i) {
            if (!sides[i].matches(face, surface, axis)) continue;
            check(foundFaces[i].IsNull() && found == sides.size(), "圆弧拔模支撑面分裂或匹配不唯一");
            found = i;
        }
        check(found != sides.size(), "圆弧拔模未保留原解析支撑面");
        foundFaces[found] = face;
    }
    for (const auto &face : foundFaces) check(!face.IsNull(), "圆弧拔模侧壁或端面消失");
    if (split) {
        for (size_t i=0; i<count; ++i)
            check(sharesRim(foundFaces[i], foundFaces[count+i], sides[i], axis, i >= walls),
                  "双向圆弧拔模未保留准确的中性面腰线");
    } else if (inclined) {
        // No vanishing wall, missed hole or auxiliary end of the stock may
        // remain. Check both its original trim and its new conic section.
        for (size_t i=0; i<count; ++i) {
            const auto rim = sharedTrim(foundFaces[i], foundFaces[count+1]);
            check(sharesRim(foundFaces[i], foundFaces[count], sides[i], axis, i >= walls) &&
                  !rim.IsNull() && BRepAdaptor_Curve(rim).GetType() ==
                  (sides[i].radius ? GeomAbs_Ellipse : GeomAbs_Line),
                  "倾斜圆弧拔模未保留完整的两端解析边界");
        }
    }
    return tool;
}
} // namespace opensolid_desktop
