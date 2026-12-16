#include "operations.hpp"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAlgoAPI_Fuse.hxx>
#include <BRepBndLib.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepGProp.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <Bnd_Box.hxx>
#include <GC_MakeArcOfCircle.hxx>
#include <GProp_GProps.hxx>
#include <Geom_TrimmedCurve.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Lin.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr double tol = 1.e-6;
void require(bool ok, const char *why) {
    if (!ok) throw std::invalid_argument(why);
}
int count(const TopoDS_Shape &s, TopAbs_ShapeEnum kind) {
    int n = 0;
    for (TopExp_Explorer it(s,kind); it.More(); it.Next()) ++n;
    return n;
}
template<class Op>
TopoDS_Shape booleanOp(const TopoDS_Shape &a, const TopoDS_Shape &b) {
    TopTools_ListOfShape args, tools;
    args.Append(a);
    tools.Append(b);
    Op op;
    op.SetNonDestructive(Standard_True);
    op.SetArguments(args);
    op.SetTools(tools);
    op.Build();
    require(op.IsDone() && !op.HasErrors(), "柱根圆角求交失败，请检查邻面和端部");
    return op.Shape();
}
double volume(const TopoDS_Shape &s) {
    GProp_GProps p;
    BRepGProp::VolumeProperties(s, p, 1.e-9, Standard_True);
    return p.Mass();
}
TopoDS_Shape sweep(const TopoDS_Shape &s, const gp_Vec &v) {
    BRepPrimAPI_MakePrism p(s, v, Standard_True);
    require(p.IsDone(), "无法构造柱根圆角的裁剪体");
    return p.Shape();
}
TopoDS_Edge arc(gp_Pnt a, gp_Pnt mid, gp_Pnt b) {
    GC_MakeArcOfCircle curve(a, mid, b);
    require(curve.IsDone(), "柱根圆角接触弧退化");
    return BRepBuilderAPI_MakeEdge(curve.Value()).Edge();
}
} // namespace

// A concave generator of a convex cylinder meeting a parallel plane. The
// rolling centre follows the intersection of the two offset surfaces. A
// plate end may turn (e.g. into an arc) before the rolling circle touches
// the plane. Extrapolating the end plane would silently lose material.
TopoDS_Shape rootFillet(const TopoDS_Shape &base, const TopoDS_Edge &edge,
                        const TopoDS_Face &flat, const TopoDS_Face &wall, double r) {
    const BRepAdaptor_Curve line(edge);
    const gp_Pnt a = line.Value(line.FirstParameter()), b = line.Value(line.LastParameter());
    const gp_Dir axis(gp_Vec(a,b));
    const gp_Dir normal = planeNormal(BRepAdaptor_Surface(flat).Plane(), flat);
    const auto cylinder = BRepAdaptor_Surface(wall).Cylinder();
    require(axis.IsParallel(cylinder.Axis().Direction(), 1.e-8)
            && std::abs(axis.Dot(normal)) < 1.e-8
            && (cylinder.Direct() != (wall.Orientation() == TopAbs_REVERSED)),
            "柱根圆角需要与圆柱轴线平行的平面和外圆柱面");
    const double R = cylinder.Radius();
    const gp_Vec fromAxis(cylinder.Location(),a);
    const gp_Vec radial = fromAxis - gp_Vec(axis)*fromAxis.Dot(gp_Vec(axis));
    const double d = radial.Dot(gp_Vec(normal));
    const gp_Vec transverse = radial - gp_Vec(normal) * d;
    const double x = transverse.Magnitude();
    require(std::abs(radial.Magnitude()-R) < tol && d > tol && R-d > tol && x > tol,
            "柱根圆角的平面与圆柱截距无效");
    const gp_Dir side(transverse);
    const double cx = std::sqrt((R-d)*(R+d+2*r)), cz = d+r;
    const double tx = cx*R/(R+r), tz = cz*R/(R+r);
    require(x-tx > tol && cx-x > tol && tz-d > tol, "柱根圆角过小或已退化");

    Bnd_Box box;
    BRepBndLib::AddOptimal(flat, box, Standard_False, Standard_False);
    const double span = std::sqrt(box.SquareExtent()) + a.Distance(b);
    const gp_Pnt start = a.Translated(gp_Vec(axis) * -span);
    auto point = [&](double u, double v) {
        return start.Translated(gp_Vec(side)*(u-x) + gp_Vec(normal)*(v-d));
    };
    // This cross section contains exactly the added material. The other
    // two surfaces coincide with the selected cylinder and plane.
    const gp_Pnt p = point(tx,tz), q = point(cx,d);
    const double alpha = std::atan2(tz,tx);
    const double midRoll = (alpha + std::acos(0.0))/2;
    const double midWall = (alpha + std::atan2(d,x))/2;
    BRepBuilderAPI_MakeWire wire;
    wire.Add(arc(p,point(cx-r*std::cos(midRoll),cz-r*std::sin(midRoll)),q));
    wire.Add(BRepBuilderAPI_MakeEdge(q,start).Edge());
    wire.Add(arc(start,point(R*std::cos(midWall),R*std::sin(midWall)),p));
    require(wire.IsDone(), "柱根圆角截面不闭合");
    BRepBuilderAPI_MakeFace section(wire.Wire(), Standard_True);
    require(section.IsDone(), "无法创建柱根圆角截面");
    const auto wedge = sweep(section.Face(), gp_Vec(axis)*(2*span));

    // On the cylinder side the strip stops at the two original endpoints.
    // On the plate side the actual trimmed face sets both ends of the arc.
    const auto strip = sweep(edge, gp_Vec(side)*(2*(tx-x)));
    const gp_Vec up = gp_Vec(normal)*(2*(tz-d));
    const auto limit = booleanOp<BRepAlgoAPI_Fuse>(sweep(flat,up), sweep(strip,up));
    const auto addition = booleanOp<BRepAlgoAPI_Common>(wedge,limit);
    require(count(addition, TopAbs_SOLID) == 1 && BRepCheck_Analyzer(addition).IsValid(),
            "柱根圆角越过边界或被分割");

    // Both tangencies have to land on the specified trimmed supports.
    // Reject holes through a contact band and contact with third faces.
    double contact = 0;
    int planes = 0, cylinders = 0;
    for (TopExp_Explorer it(addition,TopAbs_FACE); it.More(); it.Next()) {
        const auto &face = TopoDS::Face(it.Current());
        const BRepAdaptor_Surface surface(face);
        const TopoDS_Face *support = nullptr;
        if (surface.GetType() == GeomAbs_Plane && surface.Plane().Axis().Direction().IsParallel(normal,1.e-8)
                && surface.Plane().Distance(a) < tol) {
            ++planes;
            support = &flat;
        } else if (surface.GetType() == GeomAbs_Cylinder
                   && surface.Cylinder().Axis().Direction().IsParallel(axis,1.e-8)
                   && std::abs(surface.Cylinder().Radius()-R) < tol
                   && gp_Vec(cylinder.Location(),surface.Cylinder().Location()).Crossed(gp_Vec(axis)).Magnitude() < tol) {
            ++cylinders;
            support = &wall;
        }
        if (support) {
            require(count(face,TopAbs_WIRE)==1 && !TopExp_Explorer(booleanOp<BRepAlgoAPI_Cut>(face,*support),TopAbs_FACE).More(),
                    "柱根圆角接触带越过邻面或穿过孔");
            contact += sheetArea(face);
        }
    }
    require(planes == 1 && cylinders == 1, "柱根圆角的接触面不唯一");
    bool touchesPlate = false, touchesWall = false;
    for (TopExp_Explorer it(addition,TopAbs_EDGE); it.More(); it.Next()) {
        BRepAdaptor_Curve c(TopoDS::Edge(it.Current()));
        if (c.GetType() != GeomAbs_Line || !c.Line().Direction().IsParallel(axis,1.e-8)) continue;
        if (c.Line().Distance(q) < tol) touchesPlate = true;
        if (c.Line().Distance(p) < tol && std::abs(c.LastParameter()-c.FirstParameter()-a.Distance(b)) < tol)
            touchesWall = true;
    }
    require(touchesPlate && touchesWall, "柱根圆角未达到两侧切点，请减小半径");
    const auto result = booleanOp<BRepAlgoAPI_Fuse>(base,addition);
    const double added = volume(addition);
    require(added > 1.e-9 && count(result,TopAbs_SOLID)==count(base,TopAbs_SOLID)
            && std::abs(volume(result)-volume(base)-added) <= std::max(1.e-6, added*1.e-6)
            && std::abs(sheetArea(result)-sheetArea(base)-sheetArea(addition)+2*contact) <= std::max(1.e-6, contact*1.e-6),
            "柱根圆角与其他几何相交，请减小半径");
    BRepAlgoAPI_Check check(result,Standard_False,Standard_True);
    require(!check.HasErrors() && check.IsValid() && BRepCheck_Analyzer(result).IsValid(), "柱根圆角发生自交或拓扑无效");
    return result;
}
} // namespace opensolid_desktop
