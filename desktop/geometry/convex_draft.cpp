#include "operations.hpp"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepLib_CheckCurveOnSurface.hxx>
#include <BRep_Tool.hxx>
#include <BRepPrimAPI_MakeCone.hxx>
#include <BRepPrimAPI_MakeCylinder.hxx>
#include <BRepPrimAPI_MakeHalfSpace.hxx>
#include <Precision.hxx>
#include <TColStd_Array1OfReal.hxx>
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
    double height = 0; // Signed stock height of this disk or bore.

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
    check(!a.IsNull() && !b.IsNull(), "圆弧拔模的支撑体缺失");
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

// A left fold keeps re-intersecting an increasingly complex operand.
// Pair supports from opposite halves of the cyclic list. Each layer
// keeps an odd unpaired item and halves the number of remaining tools.
// Every intermediate common must already contain a solid. The final
// volume, exact supports and trim validation are independent of order.
TopoDS_Shape diskIntersection(std::vector<TopoDS_Shape> &disks) {
    check(!disks.empty(), "圆弧拔模缺少圆弧支撑体");
    // Small ring sets are faster or comparable with one growing tool.
    // Reserve the layered intersection for larger support tables.
    if (disks.size() < 16) {
        auto tool = disks.front();
        for (size_t i=1; i<disks.size(); ++i) tool = intersect(tool, disks[i]);
        return tool;
    }
    while (disks.size() > 1) {
        const size_t half = (disks.size()+1)/2;
        for (size_t i=half; i<disks.size(); ++i)
            disks[i-half] = intersect(disks[i-half], disks[i]);
        disks.resize(half);
    }
    return disks.front();
}

// A crescent keeps the part of the first disk outside the second.
// Their radii R+t, r-t have constant sum and affine difference. The
// smallest intersection chord occurs at one of the extreme offsets.
// The normal cross product can also have a minimum at equal radii.
void checkCrescent(const Boundary &outer, const Boundary &notch, double projectedTaper) {
    const gp_Vec separation(outer.point, notch.point);
    const double d = separation.Magnitude();
    check(d > 1.e-5 && outer.radius > 0 && notch.radius > 0,
          "月牙拔模需要两个不同圆心的圆弧");
    const gp_Dir seam(separation);
    check(seam.IsEqual(outer.direction, 1.e-8) && seam.IsEqual(notch.direction, 1.e-8),
          "月牙拔模的锥面接缝方向无效");
    const double delta = outer.height * outer.slope;
    const double equal = (notch.radius - outer.radius) / 2;
    const double sum = outer.radius + notch.radius;
    for (double t : {0., delta, std::clamp(equal, std::min(0., delta), std::max(0., delta))}) {
        const double a = outer.radius + t, b = notch.radius - t;
        const double diff = std::abs(a - b);
        check(a > 1.e-5 && b > 1.e-5 && sum - d > 1.e-5 && d - diff > 1.e-5,
              "月牙拔模两圆退化、相切、分离或相互包含");
        const double chord = std::sqrt((sum-d)*(sum+d)) * (std::sqrt((d-diff)*(d+diff))/d);
        // Root uncertainty grows as confusion/sin(turn). Match the Go
        // section's 1e-4 mm endpoint budget, including thin crescents.
        check(chord > 1.e-4 && chord*d/(2*a*b) > Precision::Confusion()/1.e-4,
              "月牙拔模两交点或交角过近");
        // Along both signed junctions the distance to the stopping
        // plane must increase strictly. The denominator of the corner
        // speed is cos(turn/2), minimized at an extreme offset.
        if (projectedTaper > 0)
            check(std::sqrt((d-diff)*(d+diff)/(4*a*b)) > projectedTaper + 1.e-8,
                  "倾斜终止面与月牙拔模转角过近或无法确认唯一交点");
    }
}

// The two intersections of the signed cones are analytic even when
// OCCT represents a shallow trim as a B-spline. Check both branches
// against their closed form and the stored pcurves, without trusting a
// potentially enlarged edge tolerance to survive a STEP transfer.
void checkCrescentJoints(const TopoDS_Face &first, const TopoDS_Face &second,
                         const Boundary &outer, const Boundary &notch, const gp_Dir &axis) {
    const double d = outer.point.Distance(notch.point);
    const double sum = outer.radius + notch.radius;
    const double minor = .5 * std::sqrt((sum-d)*(sum+d));
    const gp_Vec z(axis), x(outer.direction), y = z.Crossed(x);
    int found = 0;
    for (TopExp_Explorer a(first, TopAbs_EDGE); a.More(); a.Next()) {
        for (TopExp_Explorer b(second, TopAbs_EDGE); b.More(); b.Next()) {
            if (!a.Current().IsSame(b.Current())) continue;
            const auto &edge = TopoDS::Edge(a.Current());
            check(BRep_Tool::SameParameter(edge) && BRep_Tool::SameRange(edge) &&
                  !BRep_Tool::Degenerated(edge), "月牙拔模的交线参数不一致");
            const BRepAdaptor_Curve curve(edge);
            const bool spline = curve.GetType() == GeomAbs_BSplineCurve;
            check(outer.slope == 0 ? curve.GetType() == GeomAbs_Line :
                  (curve.GetType() == GeomAbs_Ellipse || spline), "月牙拔模的交线类型无效");
            if (spline) {
                // Analytic ellipses get independently refined pcurves in
                // prepareSTEPShape. A spline must meet the transfer budget
                // as built, including on its second supporting cone.
                for (const auto *face : {&first, &second}) {
                    BRepLib_CheckCurveOnSurface gap(edge, *face);
                    gap.Perform();
                    check(gap.IsDone() && gap.MaxDistance() <= .5 * Precision::Confusion(),
                          "月牙拔模的交线超出两侧曲面参数精度");
                }
            }
            const int spans = curve.NbIntervals(GeomAbs_CN);
            check(spans > 0 && spans <= 4096, "月牙拔模的交线分段无效");
            TColStd_Array1OfReal limits(1, spans+1);
            curve.Intervals(limits, GeomAbs_CN);
            int sign = 0;
            for (int j = 1; j <= spans; ++j) {
                for (int i = 0; i <= 32; ++i) {
                    const double t = limits(j) + (limits(j+1)-limits(j)) * i / 32.;
                    const gp_Vec p(outer.point, curve.Value(t));
                    const double w = (outer.radius-notch.radius+2*outer.slope*p.Dot(z))/d;
                    if (!sign) sign = p.Dot(y) > 0 ? 1 : -1;
                    check(std::abs(w) < 1 && p.Dot(y)*sign > 1.e-6 &&
                          std::hypot(p.Dot(x)-.5*(d+sum*w),
                                     p.Dot(y)-sign*minor*std::sqrt((1-w)*(1+w))) <= Precision::Confusion(),
                          "月牙拔模的交线偏离解析交点分支");
                }
            }
            const int bit = sign > 0 ? 1 : 2;
            check(!(found & bit), "月牙拔模的交点分支不唯一");
            found |= bit;
        }
    }
    check(found == 3, "月牙拔模未保留两个交点分支");
}

// Each outward offset decreases a bore's radius by the same amount.
// The worst clearance is at its largest radius. Two cutters only coexist
// up to the shorter span. Reject tangency before any Boolean operation.
void checkDraftBores(const std::vector<Boundary> &sides, size_t walls, bool crescent) {
    for (size_t i=walls; i<sides.size(); ++i) {
        const auto &hole = sides[i];
        const double growth = std::max(0., hole.height*hole.slope);
        check(hole.radius+std::min(0., hole.height*hole.slope) > 1.e-5,
              "圆弧拔模的圆孔半径无效");
        for (size_t j=0; j<i; ++j) {
            const auto &other = sides[j];
            if (j < walls) {
                double gap = other.radius ? other.radius-hole.point.Distance(other.point)
                    : gp_Vec(hole.point, other.point).Dot(gp_Vec(other.direction))*std::hypot(1., other.slope);
                if (crescent && j == 1) gap = -gap; // Stay outside the notch.
                check(gap > hole.radius+2*growth+1.e-6, "圆弧拔模使圆孔与外壁相交或相切");
            } else {
                const double both = std::min(growth, std::max(0., other.height*other.slope));
                check(hole.point.Distance(other.point) > hole.radius+other.radius+2*both+1.e-6,
                      "圆弧拔模使圆孔重叠或相切");
            }
        }
    }
}

// Both halves start on the same exact circle. A negative height reverses
// the cone axis, while all support slopes remain signed in sketch Z.
TopoDS_Shape draftBand(const std::vector<Boundary> &sides, size_t walls,
                       const gp_Dir &axis, const Boundary *stop) {
    std::vector<TopoDS_Shape> disks;
    disks.reserve(walls);
    TopTools_ListOfShape holes;
    for (size_t i=0; i<sides.size(); ++i) {
        const auto &s = sides[i];
        if (!s.radius) continue;
        const double height = s.height;
        const gp_Ax2 frame(s.point, height < 0 ? axis.Reversed() : axis, s.direction);
        TopoDS_Shape disk;
        if (s.slope == 0) disk = BRepPrimAPI_MakeCylinder(frame, s.radius, std::abs(height)).Shape();
        else disk = BRepPrimAPI_MakeCone(frame, s.radius, s.radius+height*s.slope, std::abs(height)).Shape();
        check(!disk.IsNull(), "圆弧拔模的支撑体缺失");
        if (i < walls) disks.push_back(disk);
        else holes.Append(disk);
    }
    auto tool = diskIntersection(disks);
    for (const auto &s : sides) {
        if (s.radius) continue;
        BRepBuilderAPI_MakeFace plane{gp_Pln(s.point, s.direction)};
        check(plane.IsDone(), "圆弧拔模无法构建直边支撑面");
        BRepPrimAPI_MakeHalfSpace half(plane.Face(), s.point.Translated(-gp_Vec(s.direction)));
        check(half.IsDone(), "圆弧拔模无法构建裁剪半空间");
        tool = intersect(tool, half.Solid());
    }
    if (stop) {
        // Trim before cutting the holes. Their auxiliary end faces can
        // lie inside the untrimmed stock but must miss the retained solid.
        BRepBuilderAPI_MakeFace plane{gp_Pln(stop->point, stop->direction)};
        check(plane.IsDone(), "圆弧拔模无法构建倾斜终止面");
        BRepPrimAPI_MakeHalfSpace half(plane.Face(), stop->point.Translated(-gp_Vec(stop->direction)));
        check(half.IsDone(), "圆弧拔模无法构建倾斜终止半空间");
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

bool sharesInclinedTrim(const TopoDS_Face &side, const TopoDS_Face &cap,
                        const Boundary &source, bool bore) {
    const auto rim = sharedTrim(side, cap);
    if (rim.IsNull()) return false;
    const BRepAdaptor_Curve curve(rim);
    if (source.radius == 0) return curve.GetType() == GeomAbs_Line;
    if (curve.GetType() != GeomAbs_Ellipse) return false;
    const double sweep = curve.LastParameter()-curve.FirstParameter();
    return (std::abs(sweep-2*std::acos(-1.)) <= 1.e-8) == bore;
}
} // namespace

// OSG1 14/15 starts at the bottom of one continuous taper.
// OSG1 14/16 starts at the sketch and adds a negative-Z height and
// slope after the frame. Both sides share the same neutral wall table.
// OSG1 14/17 carries a signed stock height and an inclined stopping
// plane (point and outward unit normal) before the neutral wall table.
// OSG1 14/18 uses the 19-value split header for either one band
// (both lower fields zero) or two. Its first two wall records are
// the outer and subtracted arcs, followed by optional circular bores.
// OSG1 14/19 uses these two arcs with the inclined header of 14/17.
TopoDS_Shape convexDraftTool(const std::vector<double> &p) {
    const bool crescent = !p.empty() && (p[0] == 18 || p[0] == 19);
    const bool split = (!p.empty() && p[0] == 16) || (p.size() > 17 && p[0] == 18 && p[17] > 0);
    const bool inclined = !p.empty() && (p[0] == 17 || p[0] == 19);
    const size_t header = inclined ? 23 : (split || crescent) ? 19 : 17;
    check(p.size() >= header && p[1] >= 2 && p[1] <= (split || inclined ? 33 : 32) && p[1] == std::trunc(p[1]) &&
          p[2] >= .5 && p[2] < 1 && (p[3] == 0 || p[3] == 1 || p[3] == 2) &&
          p[4] >= -30 && p[4] <= 102 && p[4] == std::trunc(p[4]) &&
          p[5] >= 0 && p[5] <= 256 && p[5] == std::trunc(p[5]),
          "圆弧拔模截面数、模式或期望体积无效");
    const size_t walls = static_cast<size_t>(p[1]), count = walls + static_cast<size_t>(p[5]);
    check(!crescent || (walls == 2 && (inclined || split || (p[17] == 0 && p[18] == 0))),
          "月牙拔模的外壁数或第二段无效");
    const size_t positive = crescent ? 1 : walls;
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
    const Boundary top{endPoint, endNormal, 0, 0};
    const double axial = endNormal.Dot(forward);
    const double radial = gp_Vec(endNormal).Crossed(gp_Vec(forward)).Magnitude();
    auto boundaries = [&](double h, double taper) {
        size_t arcs = 0;
        std::vector<Boundary> bounds;
        bounds.reserve(count);
        for (size_t i=0; i<count; ++i) {
            const auto *q = p.data()+header+5*i;
            const auto point = origin.Translated(x*q[0]+y*q[1]);
            const auto direction = x*q[2]+y*q[3];
            const double r = q[4], k = i < positive ? taper : -taper;
            double span = h;
            if (inclined && i >= walls) {
                // Along a generator at radial projection t the directed
                // height is (gap-r*t)/(axial+kForward*t). For a complete
                // elliptic rim it is maximal at t=-radial.
                const double gap = gp_Vec(point, endPoint).Dot(gp_Vec(endNormal));
                const double reach = (gap+r*radial)/(axial-(h < 0 ? -k : k)*radial);
                check(gap-r*radial > 1.e-6 && reach+1.e-7 < std::abs(h),
                      "倾斜终止未覆盖完整圆孔或圆孔超出拔模范围");
                const double extra = std::max(1.e-4/axial, reach*1.e-6);
                span = std::copysign(std::min(std::abs(h), reach+extra), h);
            }
            check(std::abs(direction.Magnitude()-1) < 1.e-9 &&
                  ((i < walls && r == 0) || (r > 1.e-6 && r+span*k > 1.e-6)),
                  "圆弧拔模的侧壁方向或半径无效");
            if (r && i < walls) ++arcs;
            bounds.push_back({point, gp_Dir(r ? direction : direction-z*k), r, k, span});
        }
        check((arcs >= 2 && walls <= 32) || ((split || inclined) && arcs == 1),
              "圆弧拔模的弧面数或直边数无效");
        if (crescent) checkCrescent(bounds[0], bounds[1], inclined ? std::abs(taper)*radial/axial : 0);
        checkDraftBores(bounds, walls, crescent);
        return bounds;
    };
    // Validate both bands before building any solid. A tiny breakout at
    // a far cap can pass both the volume and face-count checks.
    auto sides = boundaries(height, slope);
    const auto below = split ? boundaries(-lower, p[18]) : std::vector<Boundary>{};
    TopoDS_Shape tool = draftBand(sides, positive, axis, inclined ? &top : nullptr);
    if (split) {
        tool = combine(tool, draftBand(below, positive, axis, nullptr), 1);
        sides.insert(sides.end(), below.begin(), below.end());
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
    sides.push_back(top);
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
            check(sharesRim(foundFaces[i], foundFaces[count], sides[i], axis, i >= walls) &&
                  sharesInclinedTrim(foundFaces[i], foundFaces[count+1], sides[i], i >= walls),
                  "倾斜圆弧拔模未保留完整的两端解析边界");
        }
    }
    if (crescent && !inclined) {
        // Each cap must have exactly one open arc per support. Neither
        // seam may split a wall or turn the notch into a closed hole.
        const size_t lowerStart = split ? count : 0, bottom = sides.size() - 2;
        auto end = [&](Boundary s, double h) {
            s.point.Translate(z * h);
            s.radius += h * s.slope;
            return s;
        };
        for (size_t i = 0; i < count; ++i) {
            check(sharesRim(foundFaces[lowerStart+i], foundFaces[bottom],
                            end(sides[lowerStart+i], -lower), axis, i >= walls) &&
                  sharesRim(foundFaces[i], foundFaces[bottom+1],
                            end(sides[i], height), axis, i >= walls),
                  "月牙拔模未保留完整的两端圆弧和圆孔");
        }
    }
    if (crescent) {
        checkCrescentJoints(foundFaces[0], foundFaces[1], sides[0], sides[1], axis);
        if (split)
            checkCrescentJoints(foundFaces[count], foundFaces[count+1], sides[count], sides[count+1], axis);
        // A stopping plane crossing the sketch or leaving an auxiliary
        // stock rim would add an edge to an otherwise complete cap.
        for (size_t i = foundFaces.size() - 2; i < foundFaces.size(); ++i) {
            size_t rims = 0;
            for (TopExp_Explorer e(foundFaces[i], TopAbs_EDGE); e.More(); e.Next()) ++rims;
            check(rims == count, "月牙拔模存在多余的端面边界");
        }
    }
    return tool;
}
} // namespace opensolid_desktop
