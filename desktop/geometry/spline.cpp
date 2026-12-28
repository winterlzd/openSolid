#include "operations.hpp"
#include "revolution.hpp"

#include <BRepBndLib.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeVertex.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <Bnd_Box.hxx>
#include <Geom_BezierCurve.hxx>
#include <Geom_BSplineCurve.hxx>
#include <GeomConvert.hxx>
#include <Geom_Circle.hxx>
#include <Precision.hxx>
#include <ShapeUpgrade_ShapeDivideClosed.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TColgp_Array1OfPnt.hxx>
#include <TopLoc_Location.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Vertex.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Ax1.hxx>
#include <gp_Ax2.hxx>
#include <gp_Elips.hxx>
#include <gp_Trsf.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr double pi = 3.14159265358979323846;

void check(bool ok, const char *message) {
    if (!ok) throw std::invalid_argument(message);
}

size_t count(double value) {
    check(value >= 1 && value <= 2048 && value == std::trunc(value), "样条轮廓数量超限");
    return static_cast<size_t>(value);
}

TopoDS_Wire ellipseWire(const gp_Pnt &c, const gp_Vec &u, const gp_Vec &v) {
    const double a=u.Magnitude(), b=v.Magnitude();
    check(std::min(a,b)>Precision::Confusion() && u.Crossed(v).Z()>0 &&
          std::abs(u.Dot(v))<1.e-8*a*b, "椭圆半轴需非零且正交");
    const gp_Ax2 frame(c, gp_Dir(0,0,1), gp_Dir(a>=b ? u : v));
    BRepBuilderAPI_MakeEdge edge(gp_Elips(frame, std::max(a,b), std::min(a,b)));
    check(edge.IsDone(), "无法生成椭圆边界");
    BRepBuilderAPI_MakeWire wire(edge.Edge());
    check(wire.IsDone() && wire.Wire().Closed(), "椭圆边界未闭合");
    return wire.Wire();
}

enum class ProfileUse { Planar, Extrude, Revolve };

// Mixed-loop format 9. One exact edge per line, arc, cubic or rational quadratic.
// The same vertex object closes adjacent spans, including the loop seam.
TopoDS_Wire loopWire(const double *data, size_t n, bool &hasSpecial, ProfileUse use) {
    BRepBuilderAPI_MakeWire wire;
    const gp_Pnt start(data[1], data[2], 0);
    const TopoDS_Vertex first = BRepBuilderAPI_MakeVertex(start);
    TopoDS_Vertex previous = first;
    gp_Pnt from = start;
    for (size_t i = 0; i < n; ++i, data += 9) {
        check(from.Distance(gp_Pnt(data[1], data[2], 0)) <= Precision::Confusion(),
              "样条轮廓相邻端点未重合");
        gp_Pnt to(data[3], data[4], 0);
        const bool last = i + 1 == n;
        if (last) {
            check(to.Distance(start) <= Precision::Confusion(), "样条轮廓未闭合");
            to = start;
        }
        const double chord = from.Distance(to);
        check(chord > Precision::Confusion(), "样条轮廓存在退化边");
        const TopoDS_Vertex next = last ? first : BRepBuilderAPI_MakeVertex(to).Vertex();
        BRepBuilderAPI_MakeEdge edge;
        if (data[0] == 2) {
            TColgp_Array1OfPnt poles(1, 4);
            poles(1) = from;
            poles(2) = gp_Pnt(data[5], data[6], 0);
            poles(3) = gp_Pnt(data[7], data[8], 0);
            poles(4) = to;
            Handle(Geom_Curve) curve = new Geom_BezierCurve(poles);
            // OCCT can abort the face/face self-intersection test on
            // adjacent Bezier extrusions. A single clamped B-spline span
            // has the same four poles, degree and [0,1] parameterization.
            // Keep Bezier edges for the revolution axis extrema check.
            if (use == ProfileUse::Extrude) curve = GeomConvert::CurveToBSplineCurve(curve);
            edge.Init(curve, previous, next, 0, 1);
            hasSpecial = true;
        } else if (data[0] == 4) {
            // Start/end, the tangent intersection and its positive weight.
            // Preserve Bezier parameters for exact meridian extrema. Keep
            // the existing clamped B-spline representation for prisms.
            check(use != ProfileUse::Planar && std::isfinite(data[5]) && std::isfinite(data[6]) &&
                  data[7] >= .01 && data[7] <= 100 && data[8] == 0,
                  "二次曲线截面参数无效");
            TColgp_Array1OfPnt poles(1, 3);
            poles(1) = from;
            poles(2) = gp_Pnt(data[5], data[6], 0);
            poles(3) = to;
            TColStd_Array1OfReal weights(1, 3);
            weights(1) = weights(3) = 1;
            weights(2) = data[7];
            Handle(Geom_Curve) conic = new Geom_BezierCurve(poles, weights);
            if (use == ProfileUse::Extrude) conic = GeomConvert::CurveToBSplineCurve(conic);
            edge.Init(conic, previous, next, 0, 1);
            hasSpecial = true;
        } else if (data[0] == 1) {
            const double radius = data[5], sweep = data[6];
            check(radius > 0 && std::abs(sweep) > 1e-10 && std::abs(sweep) < 2*pi &&
                  std::abs(2*radius*std::sin(std::abs(sweep)/2)-chord) <= Precision::Confusion() &&
                  data[7] == 0 && data[8] == 0, "样条轮廓的圆弧参数无效");
            const gp_Vec d(from, to), left(-d.Y(), d.X(), 0);
            const gp_Pnt center = from.Translated(d*0.5 + left*(0.5/std::tan(sweep/2)));
            const gp_Ax2 axes(center, gp_Dir(0, 0, sweep > 0 ? 1 : -1), gp_Dir(gp_Vec(center, from)));
            Handle(Geom_Circle) circle = new Geom_Circle(axes, radius);
            edge.Init(circle, previous, next, 0, std::abs(sweep));
        } else {
            check(data[0] == 0 && data[5] == 0 && data[6] == 0 && data[7] == 0 && data[8] == 0,
                  "样条轮廓边界类型无效");
            edge = BRepBuilderAPI_MakeEdge(previous, next);
        }
        check(edge.IsDone(), "样条轮廓构边失败");
        wire.Add(edge.Edge());
        check(wire.IsDone(), "样条轮廓连接失败");
        previous = next;
        from = to;
    }
    check(wire.Wire().Closed(), "样条轮廓未形成闭合边界");
    return wire.Wire();
}

TopoDS_Face profile(const std::vector<double> &p, ProfileUse use) {
    const size_t loops = count(p[33]);
    size_t at = 34, total = 0;
    BRepBuilderAPI_MakeFace face;
    bool hasSpecial = false;
    for (size_t i = 0; i < loops; ++i) {
        check(at < p.size(), "解析环数据不完整");
        const size_t n = count(p[at++]);
        total += n;
        check(total <= 2048 && n*9 <= p.size()-at, "解析环段数无效");
        TopoDS_Wire wire;
        if (n==1) {
            const auto *e=p.data()+at;
            check(e[0]==3 && e[7]==(i==0 ? 1 : -1) && e[8]==0, "椭圆环边界方向无效");
            wire=ellipseWire(gp_Pnt(e[1],e[2],0),gp_Vec(e[3],e[4],0),gp_Vec(e[5],e[6],0));
            if (i>0) wire.Reverse();
            hasSpecial=true;
        } else {
            wire=loopWire(p.data()+at,n,hasSpecial,use);
        }
        if (!i) face = BRepBuilderAPI_MakeFace(gp_Pln(gp_Pnt(0, 0, 0), gp_Dir(0, 0, 1)), wire, Standard_True);
        else face.Add(wire);
        check(face.IsDone(), "样条轮廓构面失败");
        at += 9*n;
    }
    check(at == p.size() && (use == ProfileUse::Planar || hasSpecial), "解析轮廓数据不匹配");
    check(BRepCheck_Analyzer(face.Face(), Standard_True).IsValid(), "解析轮廓或内环拓扑无效");
    return face.Face();
}

gp_Trsf profilePlacement(const std::vector<double> &p) {
    const gp_Vec u(p[24], p[25], p[26]), v(p[27], p[28], p[29]), normal(p[30], p[31], p[32]);
    check(std::abs(u.Magnitude()-1) < 1e-8 && std::abs(v.Magnitude()-1) < 1e-8 &&
          std::abs(u.Dot(v)) < 1e-8 && (u.Crossed(v)-normal).Magnitude() < 1e-8,
          "样条轮廓支撑坐标系无效");
    gp_Trsf placement;
    placement.SetValues(p[24], p[27], p[30], p[21], p[25], p[28], p[31], p[22],
                        p[26], p[29], p[32], p[23]);
    return placement;
}

TopoDS_Face ellipseFace(const std::vector<double> &p) {
    check(p.size() == 37 && p[35] > Precision::Confusion() && p[36] > Precision::Confusion(),
          "椭圆参数无效");
    const gp_Pnt c(p[4], p[5], 0);
    const gp_Vec u(c, gp_Pnt(p[6], p[7], 0)), v(c, gp_Pnt(p[33], p[34], 0));
    check(std::abs(u.Magnitude()-p[35]) < Precision::Confusion() &&
          std::abs(v.Magnitude()-p[36]) < Precision::Confusion() &&
          std::abs(u.Dot(v)) < 1.e-8*p[35]*p[36], "椭圆轴线无效");
    BRepBuilderAPI_MakeFace face(ellipseWire(c,u,v), Standard_True);
    check(face.IsDone(), "无法生成椭圆填充面");
    return face.Face();
}

double throughDistance(const TopoDS_Shape &base, const gp_Pnt &origin, const gp_Vec &direction) {
    check(!base.IsNull(), "贯穿切除缺少基体");
    Bnd_Box bounds;
    BRepBndLib::AddOptimal(base, bounds, Standard_False, Standard_False);
    check(!bounds.IsVoid() && !bounds.IsOpen(), "贯穿切除基体范围无效");
    double x0, y0, z0, x1, y1, z1;
    bounds.Get(x0, y0, z0, x1, y1, z1);
    double depth = 0;
    for (double x : {x0, x1}) for (double y : {y0, y1}) for (double z : {z0, z1}) {
        depth = std::max(depth, gp_Vec(origin, gp_Pnt(x, y, z)).Dot(direction));
    }
    check(depth > 0, "贯穿方向未与实体相交，请反向");
    return depth + 1e-5;
}
} // namespace

// Share the wire builder and placement with exact extrusions. A planar
// fill may have no cubic spans, but it always carries the full loop list.
TopoDS_Face planarProfileFace(const std::vector<double> &p) {
    check(p.size() > 34 && p[20] == 1 && (p[2] == 9 || p[2] == 7),
          "平面填充的轮廓或坐标系无效");
    const auto placement = profilePlacement(p);
    const auto face = p[2] == 7 ? ellipseFace(p) : profile(p, ProfileUse::Planar);
    return TopoDS::Face(face.Moved(TopLoc_Location(placement)));
}

// Build in a right-handed, sketch-local frame. Translate the start face for
// two-direction sweeps, then place the completed solid once in world space.
TopoDS_Shape splineSolid(const TopoDS_Shape &base, const std::vector<double> &p) {
    check(p.size() > 34 && p[2] == 9 && p[20] == 1 && (p[0] == 0 || p[0] == 1) &&
          (p[11] == 0 || p[11] == 1) && p[4] < p[6] && p[5] < p[7], "样条特征参数无效");
    const gp_Pnt origin(p[21], p[22], p[23]);
    const auto placement = profilePlacement(p);
    const gp_Vec normal(p[30], p[31], p[32]);
    const auto face = profile(p, p[0] == 0 ? ProfileUse::Extrude : ProfileUse::Revolve);
    const double sign = p[11] == 0 ? 1 : -1;
    TopoDS_Shape result;
    gp_Trsf shift;
    if (p[0] == 0) {
        check(p[8] > 0 && p[9] >= 0 && (p[12] == 0 || p[12] == 1) && (p[18] == 0 || p[18] == 1),
              "样条轮廓拉伸深度无效");
        double start = p[12] == 0 ? -p[9] : -p[8]/2;
        double end = p[12] == 0 ? p[8] : p[8]/2;
        if (p[18] != 0) {
            check(p[1] == 2 && start == 0, "完全贯穿仅支持单向切除");
            start = -1e-5;
            end = throughDistance(base, origin, normal*sign);
        }
        shift.SetTranslation(gp_Vec(0, 0, start*sign));
        BRepPrimAPI_MakePrism prism(face.Moved(TopLoc_Location(shift)),
                                    gp_Vec(0, 0, (end-start)*sign), Standard_True);
        check(prism.IsDone(), "样条轮廓拉伸失败");
        result = prism.Shape();
    } else {
        check((p[13] == 0 || p[13] == 1) && p[14] > 0 && p[15] >= 0 && p[14]+p[15] <= 360,
              "样条轮廓旋转参数无效");
        const bool vertical = p[13] == 1;
        const gp_Ax1 axis(gp_Pnt(0, 0, 0), vertical ? gp_Dir(0, 1, 0) : gp_Dir(1, 0, 0));
        const bool quadraticPole = validateMeridian(face, axis);
        shift.SetRotation(axis, -sign*p[15]*pi/180);
        BRepPrimAPI_MakeRevol revol(face.Moved(TopLoc_Location(shift)), axis,
                                    sign*(p[14]+p[15])*pi/180, Standard_True);
        check(revol.IsDone(), "样条轮廓旋转失败");
        result = revol.Shape();
        if (quadraticPole && p[14]+p[15] == 360) {
            // A periodic seam ending at a pole can acquire a reversed
            // boundary on STEP readback, especially on slender conics.
            // Trim the same revolution surface into two angular patches.
            ShapeUpgrade_ShapeDivideClosed divide(result);
            divide.SetNbSplitPoints(1);
            check(divide.Perform(), "无法分割二次曲线旋转面的闭合接缝");
            result = divide.Result();
        }
    }
    check(!result.IsNull() && BRepCheck_Analyzer(result, Standard_True).IsValid(), "样条特征未能形成有效实体");
    return result.Moved(TopLoc_Location(placement));
}

// The meridian uses the exact same smoothstep as controlledLoftRings.
// A cubic with radii [a,a,b,b] has zero radial slope at both ends.
// [a,a,a,b,b,b] also has zero second derivative. Equally spaced axial
// poles keep height linear in t. No sampled ring becomes a B-Rep edge.
TopoDS_Shape circularLoft(const std::vector<double> &p) {
    check(p.size()==10 && (p[1]==3 || p[1]==5) && p[8]>Precision::Confusion() &&
          p[9]>Precision::Confusion(), "圆截面放样参数无效");
    const gp_Pnt a(p[2],p[3],p[4]), b(p[5],p[6],p[7]);
    const gp_Vec span(a,b);
    check(span.Magnitude()>Precision::Confusion(), "圆截面放样的两个中心重合");
    const gp_Ax2 frame(a,gp_Dir(span));
    const gp_Vec radial(frame.XDirection());
    const int degree = static_cast<int>(p[1]);
    TColgp_Array1OfPnt poles(1,degree+1);
    for (int i=0; i<=degree; ++i) {
        const auto center = i==degree ? b : a.Translated(span*(double(i)/degree));
        poles(i+1) = center.Translated(radial*(i<=degree/2 ? p[8] : p[9]));
    }
    Handle(Geom_BezierCurve) curve = new Geom_BezierCurve(poles);
    BRepBuilderAPI_MakeWire wire;
    wire.Add(BRepBuilderAPI_MakeEdge(a,poles.First()));
    wire.Add(BRepBuilderAPI_MakeEdge(curve));
    wire.Add(BRepBuilderAPI_MakeEdge(poles.Last(),b));
    wire.Add(BRepBuilderAPI_MakeEdge(b,a));
    check(wire.IsDone(), "圆截面放样母线未闭合");
    BRepBuilderAPI_MakeFace section(wire.Wire(),Standard_True);
    check(section.IsDone(), "圆截面放样轴截面无效");
    BRepPrimAPI_MakeRevol revol(section.Face(),frame.Axis(),Standard_True);
    check(revol.IsDone(), "圆截面放样旋转失败");
    return revol.Shape();
}
} // namespace opensolid_desktop
