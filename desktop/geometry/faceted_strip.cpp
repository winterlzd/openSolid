#include "faceted_strip.hpp"

#include <BRepAdaptor_Curve2d.hxx>
#include <BRepMesh_IncrementalMesh.hxx>
#include <BRep_Builder.hxx>
#include <BRep_Tool.hxx>
#include <Geom_BSplineSurface.hxx>
#include <Standard_Failure.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_MapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Compound.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Face.hxx>
#include <algorithm>
#include <array>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {

// A full rectangle in parameter space must have four straight pcurves,
// each spanning one entire side. Bounds alone would also accept a hole,
// a clipped corner or a skew trim. Record which pair follows the folds.
struct Boundary {
    TopoDS_Edge edge;
    bool rail = false;
};

bool fullDomain(const TopoDS_Face &face, const Geom_BSplineSurface &s, bool transpose,
                std::array<Boundary,4> &sides) {
    if (face.NbChildren() != 1) return false;
    double u0, u1, v0, v1;
    s.Bounds(u0,u1,v0,v1);
    if (!(u1 > u0 && v1 > v0)) return false;
    auto end = [](double t, double low, double high) {
        const double eps = 1.e-12*(high-low);
        return std::abs(t-low) <= eps ? 0 : std::abs(t-high) <= eps ? 1 : -1;
    };
    auto corner = [&](const gp_Pnt2d &p) {
        const int a = end(p.X(),u0,u1), b = end(p.Y(),v0,v1);
        if (a < 0 || b < 0) return -1;
        // A tiny UV inset can still span a short knot interval in 3D.
        if (!(s.Value(p.X(),p.Y()).Distance(s.Value(a ? u1 : u0,b ? v1 : v0)) <= 1.e-8))
            return -1;
        return a+2*b;
    };
    int count = 0;
    for (TopExp_Explorer it(face, TopAbs_EDGE); it.More(); it.Next()) {
        if (++count > 4) return false;
        const auto edge = TopoDS::Edge(it.Current());
        if (BRep_Tool::Degenerated(edge)) return false;
        BRepAdaptor_Curve2d c(edge, face);
        if (c.GetType() != GeomAbs_Line) return false;
        const int a = corner(c.Value(c.FirstParameter())), b = corner(c.Value(c.LastParameter()));
        if (a < 0 || b < 0 || ((a^b) != 1 && (a^b) != 2)) return false;
        const bool alongU = (a^b) == 1;
        auto &side = sides[alongU ? a/2 : 2+a%2];
        if (!side.edge.IsNull()) return false;
        side = {edge, alongU != transpose};
    }
    return count == 4;
}

// A clamped degree-one rail may have dozens of sharp knots. Generic
// Delaunay refinement can keep crossing those creases. If each column of
// the polynomial control net is a common translation of that rail along
// one straight segment, the surface consists of exact parallelograms.
// They need only two triangles each, with independent normals at folds.
Handle(Poly_Triangulation) displayStrip(const TopoDS_Face &face, double deflection,
                                       std::array<Boundary,4> &sides) {
    TopLoc_Location loc;
    const auto s = Handle(Geom_BSplineSurface)::DownCast(BRep_Tool::Surface(face,loc));
    if (s.IsNull() || s->IsUPeriodic() || s->IsVPeriodic() || s->IsURational() || s->IsVRational())
        return {};
    const bool transpose = s->VDegree() == 1 && s->NbVPoles() > 2 && s->NbUKnots() == 2;
    if (!transpose && (s->UDegree() != 1 || s->NbUPoles() <= 2 || s->NbVKnots() != 2)) return {};
    const int n = transpose ? s->NbVPoles() : s->NbUPoles();
    const int m = transpose ? s->NbUPoles() : s->NbVPoles();
    if (n > 65536 || n != (transpose ? s->NbVKnots() : s->NbUKnots()) ||
        m != 1+(transpose ? s->UDegree() : s->VDegree())) return {};
    auto pole = [&](int i, int j) -> const gp_Pnt & {
        return transpose ? s->Pole(j,i) : s->Pole(i,j);
    };
    const gp_Vec rise(pole(1,1),pole(1,m));
    const double h2 = rise.SquareMagnitude(), tol = std::min(1.e-8, deflection*1.e-4);
    if (!(h2 > 1.e-14)) return {};
    double previous = -1.;
    for (int j=1; j<=m; ++j) {
        const double t = gp_Vec(pole(1,1),pole(1,j)).Dot(rise)/h2;
        if (!(t > previous && t >= 0 && t <= 1)) return {};
        previous = t;
        for (int i=1; i<=n; ++i) {
            if (!(pole(i,1).Translated(rise*t).Distance(pole(i,j)) <= tol)) return {};
        }
    }
    if (!fullDomain(face,*s,transpose,sides)) return {};
    Handle(Poly_Triangulation) tri = new Poly_Triangulation(2*n, 2*(n-1), Standard_False);
    for (int i=1; i<=n; ++i) {
        const int a = 2*i-1;
        tri->SetNode(a, pole(i,1).Transformed(loc.Transformation()));
        tri->SetNode(a+1, pole(i,m).Transformed(loc.Transformation()));
        if (i == n) break;
        const gp_Vec step(pole(i,1),pole(i+1,1));
        if (!(step.Crossed(rise).SquareMagnitude() > 1.e-24)) return {};
        tri->SetTriangle(a,   transpose ? Poly_Triangle(a,a+3,a+2) : Poly_Triangle(a,a+2,a+3));
        tri->SetTriangle(a+1, transpose ? Poly_Triangle(a,a+1,a+3) : Poly_Triangle(a,a+3,a+1));
    }
    return tri;
}

void standardMesh(const TopoDS_Shape &shape, double deflection) {
    BRepMesh_IncrementalMesh mesher(shape,deflection,Standard_False,0.25,Standard_True);
    if (!mesher.IsDone()) throw std::runtime_error("特征网格化失败");
}

} // namespace

DisplayStrips meshForDisplay(const TopoDS_Shape &shape, double deflection) {
    DisplayStrips strips;
    TopTools_MapOfShape used, rails;
    size_t index = 0;
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next(), ++index) {
        std::array<Boundary,4> sides;
        Handle(Poly_Triangulation) tri;
        try {
            tri = displayStrip(TopoDS::Face(it.Current()),deflection,sides);
        } catch (const Standard_Failure &) {
            // An unavailable pcurve cannot establish a rectangular domain.
            continue;
        }
        if (tri.IsNull()) continue;
        for (const auto &side : sides) {
            // Only straight end seams between certified strips are safe.
            if (!used.Add(side.edge) && (side.rail || rails.Contains(side.edge))) {
                standardMesh(shape,deflection);
                return {};
            }
            if (side.rail) rails.Add(side.edge);
        }
        strips.resize(index+1);
        strips[index] = tri;
    }
    if (strips.empty()) {
        standardMesh(shape,deflection);
        return {};
    }

    // Keep edges shared with conventional faces in a single OCCT meshing
    // pass. Mixing different boundary samplings could introduce cracks.
    BRep_Builder builder;
    TopoDS_Compound rest;
    builder.MakeCompound(rest);
    index = 0;
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next(), ++index) {
        if (index < strips.size() && !strips[index].IsNull()) continue;
        for (TopExp_Explorer edge(it.Current(), TopAbs_EDGE); edge.More(); edge.Next()) {
            if (used.Contains(edge.Current())) {
                standardMesh(shape,deflection);
                return {};
            }
        }
        builder.Add(rest,it.Current());
    }
    if (rest.NbChildren()) standardMesh(rest,deflection);
    return strips;
}

} // namespace opensolid_desktop
