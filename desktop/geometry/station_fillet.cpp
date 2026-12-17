#include "operations.hpp"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAlgoAPI_Fuse.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeSolid.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepBuilderAPI_Sewing.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepClass3d_SolidClassifier.hxx>
#include <BRepGProp.hxx>
#include <BRepLib.hxx>
#include <BRep_Tool.hxx>
#include <GProp_GProps.hxx>
#include <Geom_BSplineSurface.hxx>
#include <Geom_Curve.hxx>
#include <TColStd_Array1OfInteger.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TColStd_Array2OfReal.hxx>
#include <TColgp_Array2OfPnt.hxx>
#include <TopExp.hxx>
#include <TopTools_IndexedDataMapOfShapeListOfShape.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Solid.hxx>
#include <gp_Pnt.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>
#include <string>

namespace opensolid_desktop {
namespace {
constexpr double tol = 1.e-7;

void need(bool ok, const char *reason) {
    if (!ok) throw std::invalid_argument(reason);
}

gp_Pnt point(const double *p) {
    return gp_Pnt(p[0], p[1], p[2]);
}

// Side or end bounded by C, then two or three straight segments.
TopoDS_Face planarSide(const Handle(Geom_Curve) &c, const gp_Pnt &corner1,
                       const gp_Pnt &corner2) {
    BRepBuilderAPI_MakeWire wire;
    const auto from = c->Value(c->FirstParameter());
    const auto to = c->Value(c->LastParameter());
    wire.Add(BRepBuilderAPI_MakeEdge(c).Edge());
    wire.Add(BRepBuilderAPI_MakeEdge(to, corner2).Edge());
    if (corner2.Distance(corner1) > tol)
        wire.Add(BRepBuilderAPI_MakeEdge(corner2, corner1).Edge());
    wire.Add(BRepBuilderAPI_MakeEdge(corner1, from).Edge());
    need(wire.IsDone(), "多点圆角的切削体边界不能闭合");
    BRepBuilderAPI_MakeFace face(wire.Wire(), Standard_True);
    need(face.IsDone(), "多点圆角的端面或接触面不能成面");
    return face.Face();
}

// Tensor product of the cubic radius law and a circular arc.
// u and v are the tangent points relative to the edge for unit radius.
// The two tangent lines intersect on the original edge at every station.
TopoDS_Solid cutter(const gp_Pnt &a, const gp_Pnt &b, const gp_Vec &u,
                    const gp_Vec &v, double weight, int n, const double *radii) {
    TColStd_Array1OfReal knots(1, n);
    TColStd_Array1OfInteger mult(1, n);
    std::vector<double> flatKnots;
    for (int i=1; i<=n; ++i) {
        knots(i) = static_cast<double>(i-1)/(n-1);
        mult(i) = (i == 1 || i == n) ? 4 : 2;
        flatKnots.insert(flatKnots.end(), mult(i), knots(i));
    }
    TColStd_Array1OfReal arcKnots(1, 2);
    arcKnots(1) = 0;
    arcKnots(2) = 1;
    TColStd_Array1OfInteger arcMult(1, 2);
    arcMult.Init(3);
    TColgp_Array2OfPnt poles(1, 2*n, 1, 3);
    TColStd_Array2OfReal weights(1, 2*n, 1, 3);
    const gp_Vec ab(a, b);
    for (int i=1; i<=2*n; ++i) {
        // Greville abscissae reproduce the straight linear axis in the
        // same knot basis as the radius field.
        const double t = (flatKnots[i]+flatKnots[i+1]+flatKnots[i+2])/3;
        const auto center = a.Translated(ab*t);
        poles(i, 1) = center.Translated(v*radii[i-1]);
        poles(i, 2) = center;
        poles(i, 3) = center.Translated(u*radii[i-1]);
        weights(i, 1) = weights(i, 3) = 1;
        weights(i, 2) = weight;
    }
    Handle(Geom_BSplineSurface) ribbon = new Geom_BSplineSurface(
        poles, weights, knots, arcKnots, mult, arcMult, 3, 2);
    BRepBuilderAPI_MakeFace curved(ribbon, tol);
    need(curved.IsDone(), "多点圆角的有理曲面不能成面");

    BRepBuilderAPI_Sewing sewn(tol);
    sewn.Add(curved.Face());
    sewn.Add(planarSide(ribbon->UIso(0), a, a));
    sewn.Add(planarSide(ribbon->UIso(1), b, b));
    sewn.Add(planarSide(ribbon->VIso(0), a, b));
    sewn.Add(planarSide(ribbon->VIso(1), a, b));
    sewn.Perform();
    const auto shape = sewn.SewedShape();
    need(!shape.IsNull() && shape.ShapeType() == TopAbs_SHELL && sewn.NbFreeEdges() == 0,
         "多点圆角的切削体未闭合");
    auto solid = BRepBuilderAPI_MakeSolid(TopoDS::Shell(shape)).Solid();
    need(BRepLib::OrientClosedSolid(solid) && BRepCheck_Analyzer(solid, Standard_True).IsValid(),
         "多点圆角的切削体无效");
    return solid;
}

// Integrate the square of each cubic segment with four-point Gauss
// quadrature (exact through degree seven). Subtract the circular sector
// from the kite bounded by the normals and the two tangent lines.
double filletVolume(const double *r, int n, double length, double angle) {
    constexpr double x[] = {0.069431844202974, 0.330009478207572, 0.669990521792428, 0.930568155797026};
    constexpr double w[] = {0.173927422568727, 0.326072577431273, 0.326072577431273, 0.173927422568727};
    const double cutFraction = std::tan(angle*.5)-angle*.5;
    double sum = 0;
    for (int j=0; j<n-1; ++j) {
        const double b = r[2*j+1], c = r[2*j+2];
        const double a = j == 0 ? r[0] : (r[2*j]+r[2*j+1])*0.5;
        const double d = j == n-2 ? r[2*n-1] : (r[2*j+2]+r[2*j+3])*0.5;
        for (int i=0; i<4; ++i) {
            const double t = x[i], q = 1-t;
            const double rad = q*q*(a*q+3*b*t)+t*t*(3*c*q+d*t);
            sum += w[i]*rad*rad;
        }
    }
    return sum*length*cutFraction/(n-1);
}

double volume(const TopoDS_Shape &shape) {
    GProp_GProps props;
    BRepGProp::VolumeProperties(shape, props, 1.e-9, Standard_True);
    return props.Mass();
}

template<typename Builder>
TopoDS_Shape applyTools(const TopoDS_Shape &body, const TopTools_ListOfShape &tools, double change) {
    if (tools.IsEmpty()) return body;
    Builder op;
    TopTools_ListOfShape args;
    args.Append(body);
    op.SetArguments(args);
    op.SetTools(tools);
    op.SetNonDestructive(Standard_True);
    op.Build();
    need(op.IsDone() && !op.HasErrors(), "精确变量圆角的布尔运算失败");
    const auto out = op.Shape();
    TopTools_IndexedMapOfShape solids;
    TopExp::MapShapes(out, TopAbs_SOLID, solids);
    const double actual = volume(out)-volume(body);
    if (solids.Extent() != 1 || actual*change <= 0 ||
        std::abs(actual-change) > std::max(1.e-6, std::abs(change)*2.e-5))
        throw std::invalid_argument("变量圆角相交、受到干涉或使实体分裂，期望体积变化 " +
            std::to_string(change) + " mm³，实际变化 " + std::to_string(actual) + " mm³");
    return out;
}

bool matchesLine(const TopoDS_Edge &edge, const gp_Pnt &a, const gp_Pnt &b) {
    if (BRep_Tool::Degenerated(edge)) return false;
    const BRepAdaptor_Curve curve(edge);
    if (curve.GetType() != GeomAbs_Line) return false;
    const auto p = curve.Value(curve.FirstParameter()), q = curve.Value(curve.LastParameter());
    return (p.Distance(a) <= 10*tol && q.Distance(b) <= 10*tol) ||
           (q.Distance(a) <= 10*tol && p.Distance(b) <= 10*tol);
}
} // namespace

TopoDS_Shape stationFillet(const TopoDS_Shape &base, const std::vector<double> &p) {
    need(!p.empty() && p[0] >= 2 && p[0] <= 16 && p[0] == std::trunc(p[0]),
         "精确变量圆角需要 2 至 16 个半径控制点");
    const int n = static_cast<int>(p[0]);
    const size_t firstEdge = 1+2*n;
    need(p.size() >= firstEdge+6 && (p.size()-firstEdge)%6 == 0 &&
         (p.size()-firstEdge)/6 <= 2048 &&
         std::all_of(p.begin(), p.end(), [](double v){return std::isfinite(v);}),
         "精确变量圆角参数无效");
    const auto radii = p.data()+1;
    const double minR = *std::min_element(radii, radii+2*n);
    need(minR > 10*tol, "精确变量圆角的半径低于几何精度");
    TopTools_IndexedMapOfShape solids;
    TopExp::MapShapes(base, TopAbs_SOLID, solids);
    need(solids.Extent() == 1, "精确变量圆角只支持单个实体");
    const auto body = TopoDS::Solid(solids(1));
    TopTools_IndexedDataMapOfShapeListOfShape edges;
    TopExp::MapShapesAndUniqueAncestors(body, TopAbs_EDGE, TopAbs_FACE, edges);

    BRepClass3d_SolidClassifier inside(body);
    TopTools_IndexedMapOfShape used;
    TopTools_ListOfShape cutters, fills;
    double removal = 0, addition = 0;
    for (size_t i=firstEdge; i<p.size(); i+=6) {
        const auto a = point(p.data()+i), b = point(p.data()+i+3);
        need(a.Distance(b) > 10*tol, "变量圆角所选直边过短");
        int match = 0;
        for (int e=1; e<=edges.Extent(); ++e) {
            if (!matchesLine(TopoDS::Edge(edges.FindKey(e)), a, b)) continue;
            need(match == 0, "精确变量圆角的直边不唯一");
            match = e;
        }
        need(match > 0 && !used.Contains(edges.FindKey(match)) &&
             edges.FindFromIndex(match).Extent() == 2, "精确变量圆角找不到唯一未使用的双邻面直边");
        used.Add(edges.FindKey(match));
        gp_Vec inward[2];
        int side = 0;
        for (const auto &s : edges.FindFromIndex(match)) {
            const auto &face = TopoDS::Face(s);
            const BRepAdaptor_Surface f(face);
            need(f.GetType() == GeomAbs_Plane, "精确变量圆角需要两个平面邻面");
            inward[side++] = gp_Vec(planeNormal(f.Plane(), face)).Reversed();
        }
        const auto &u = inward[0], &v = inward[1];
        const double c = u.Dot(v);
        need(std::abs(c) < .999, "精确变量圆角的两侧平面夹角退化");
        const auto mid = a.Translated(gp_Vec(a,b)*.5);
        const double probe = std::max(100*tol, std::min(a.Distance(b),minR)*1.e-3);
        auto classify = [&](const gp_Vec &d) {
            inside.Perform(mid.Translated(d.Normalized()*probe), tol);
            return inside.State();
        };
        need(classify(u+v)==TopAbs_IN && classify(-(u+v))==TopAbs_OUT,
             "精确变量圆角的材料侧无法识别");
        const auto side1 = classify(u-v), side2 = classify(v-u);
        need(side1==side2 && (side1==TopAbs_IN || side1==TopAbs_OUT),
             "精确变量圆角两侧的材料不连续");
        const bool convex = side1==TopAbs_OUT;
        // Unit-radius centre is on the bisector, at signed distance
        // +/-1 from either plane. Project it onto each supporting plane.
        const auto center = (u+v)/(1+c);
        const double sign = convex ? 1. : -1.;
        const auto tool = cutter(a,b,(center-u)*sign,(center-v)*sign,
                                 std::sqrt((1+c)*.5),n,radii);
        const double amount = filletVolume(radii,n,a.Distance(b),std::acos(c));
        if (convex) {
            removal += amount;
            cutters.Append(tool);
        } else {
            addition += amount;
            fills.Append(tool);
        }
    }
    // Check the two signs independently. A clipped cut must never be
    // hidden by a missing fill of the same size.
    const auto cut = applyTools<BRepAlgoAPI_Cut>(body,cutters,-removal);
    return applyTools<BRepAlgoAPI_Fuse>(cut,fills,addition);
}
} // namespace opensolid_desktop
