// Trim-aware area of B-spline and offset faces. The ordinary surface
// property integrator can miss changes at internal knots of an offset,
// even when the requested relative tolerance is very small.
#include "operations.hpp"

#include <BRepAdaptor_Curve2d.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <gp_Pnt2d.hxx>
#include <gp_Vec.hxx>
#include <gp_Vec2d.hxx>
#include <math_Function.hxx>
#include <math_KronrodSingleIntegration.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>
#include <vector>

namespace opensolid_desktop {
namespace {
double integrate(math_Function &f, double first, double last) {
    if (last == first) return 0.;
    math_KronrodSingleIntegration rule(f, first, last, 15, 1.e-10, 64);
    if (!rule.IsDone() || !std::isfinite(rule.Value()))
        throw std::runtime_error("自由曲面面积积分未收敛");
    return rule.Value();
}

std::vector<double> breaks(const BRepAdaptor_Surface &s, bool u) {
    const int n = u ? s.NbUIntervals(GeomAbs_CN) : s.NbVIntervals(GeomAbs_CN);
    TColStd_Array1OfReal knots(1, n+1);
    if (u) s.UIntervals(knots, GeomAbs_CN);
    else s.VIntervals(knots, GeomAbs_CN);
    std::vector<double> result;
    for (int i=2; i<=n; ++i) result.push_back(knots(i));
    return result;
}

class Jacobian final : public math_Function {
    const BRepAdaptor_Surface &s;
    const double u;
public:
    Jacobian(const BRepAdaptor_Surface &surface, double coordinate) : s(surface), u(coordinate) {}
    Standard_Boolean Value(double v, double &value) override {
        gp_Pnt p;
        gp_Vec du,dv;
        s.D1(u,v,p,du,dv);
        value = du.Crossed(dv).Magnitude();
        return std::isfinite(value);
    }
};

// Green's theorem: integrate -du * integral(v0..v, |Su x Sv| dv) along
// the oriented UV wires. Inner wires subtract holes. In particular a
// trimmed face must not contribute its entire parameter rectangle.
class BoundaryArea final : public math_Function {
    const BRepAdaptor_Surface &s;
    const BRepAdaptor_Curve2d &edge;
    const std::vector<double> &knots;
    const double v0;
public:
    BoundaryArea(const BRepAdaptor_Surface &surface, const BRepAdaptor_Curve2d &curve,
                 const std::vector<double> &vKnots)
        : s(surface), edge(curve), knots(vKnots), v0(s.FirstVParameter()) {}

    Standard_Boolean Value(double t, double &value) override {
        gp_Pnt2d uv;
        gp_Vec2d tangent;
        edge.D1(t,uv,tangent);
        value = 0.;
        if (tangent.X()==0. || uv.Y()==v0) return Standard_True;
        Jacobian jac(s,uv.X());
        double start = std::min(v0,uv.Y());
        const double end = std::max(v0,uv.Y());
        for (double v : knots) {
            if (v<=start) continue;
            if (v>=end) break;
            value += integrate(jac,start,v);
            start = v;
        }
        value += integrate(jac,start,end);
        value *= (uv.Y()>v0 ? -1. : 1.) * tangent.X();
        return std::isfinite(value);
    }
};

void addCuts(std::vector<double> &cuts, const std::vector<double> &knots,
             double a, double b, double t0, double t1) {
    if (a==b) return;
    for (double knot : knots) {
        const double f = (knot-a)/(b-a);
        if (f>0. && f<1.) cuts.push_back(t0+(t1-t0)*f);
    }
}
} // namespace

double patchArea(const TopoDS_Face &input) {
    const auto face=TopoDS::Face(input.Oriented(TopAbs_FORWARD));
    const BRepAdaptor_Surface s(face);
    double boundary=0.;
    if (s.GetType()==GeomAbs_BSplineSurface && trimmedPatchArea(face,boundary)) return boundary;
    const auto u=breaks(s,true), v=breaks(s,false);
    double area=0., residual=0.;
    for (TopExp_Explorer it(face,TopAbs_EDGE); it.More(); it.Next()) {
        const auto &edge=TopoDS::Edge(it.Current());
        if (edge.Orientation()!=TopAbs_FORWARD && edge.Orientation()!=TopAbs_REVERSED) continue;
        BRepAdaptor_Curve2d curve(edge,face);
        BoundaryArea integrand(s,curve,v);
        const int n=curve.NbIntervals(GeomAbs_C1);
        TColStd_Array1OfReal params(1,n+1);
        curve.Intervals(params,GeomAbs_C1);
        std::vector<double> cuts;
        for (int i=1;i<=n+1;++i) cuts.push_back(params(i));
        // In particular split long isoparametric edges at every knot,
        // including those hidden by the basis of an offset surface.
        if (curve.GetType()==GeomAbs_Line && n>0) {
            const double t0=params(1), t1=params(n+1);
            const auto a=curve.Value(t0), b=curve.Value(t1);
            addCuts(cuts,u,a.X(),b.X(),t0,t1);
            addCuts(cuts,v,a.Y(),b.Y(),t0,t1);
            std::sort(cuts.begin(),cuts.end());
        }
        const double sign=edge.Orientation()==TopAbs_FORWARD ? 1. : -1.;
        for (size_t i=1;i<cuts.size();++i) {
            if (cuts[i]<=cuts[i-1]) continue;
            const double q=sign*integrate(integrand,cuts[i-1],cuts[i])-residual;
            const double sum=area+q;
            residual=(sum-area)-q;
            area=sum;
        }
    }
    if (!std::isfinite(area) || area==0.) throw std::runtime_error("无效的自由曲面面积");
    return std::abs(area);
}
} // namespace opensolid_desktop
