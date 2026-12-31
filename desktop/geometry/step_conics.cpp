#include "step_writer.hpp"

#include <AdvApprox_ApproxAFunction.hxx>
#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepBuilderAPI_Copy.hxx>
#include <BRep_Builder.hxx>
#include <BRep_Tool.hxx>
#include <ElSLib.hxx>
#include <Geom2d_BSplineCurve.hxx>
#include <Precision.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Face.hxx>
#include <gp_Cone.hxx>
#include <gp_Elips.hxx>
#include <gp_Lin.hxx>
#include <gp_Pnt.hxx>
#include <gp_Pnt2d.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
// OCCT's Boolean section has an analytic 3D ellipse but an approximate
// pcurve. STEP does not carry the individual B-Rep edge tolerances. A
// reader can therefore reject a valid conic at the default 1e-7 mm.
// Fit in millimetres and recheck the transmitted curve at each span.
constexpr double maxGap = 1.e-9;

class ConeSection final : public AdvApprox_EvaluatorFunction {
public:
    ConeSection(const BRepAdaptor_Curve &curve, const BRepAdaptor_Surface &surface,
                const Handle(Geom2d_Curve) &original)
        : curve(curve), surface(surface), original(original), cone(surface.Cone()),
          origin(original->Value(curve.FirstParameter())) {
        const auto ellipse = curve.Ellipse();
        // |dS/du| is the distance to the axis. Bound it over the whole
        // ellipse, so the angular coordinate cannot dominate the 3D error.
        scale = gp_Lin(cone.Axis()).Distance(ellipse.Location()) + ellipse.MajorRadius();
    }

    gp_Pnt2d project(const gp_Pnt &point, double t) const {
        double u, v;
        ElSLib::Parameters(cone, point, u, v);
        // Keep the original sheet of the periodic surface, including a
        // full-turn bore whose coincident endpoints have different U.
        const double period = surface.UPeriod();
        u += period * std::round((original->Value(t).X() - u) / period);
        return {u, v};
    }

    void Evaluate(int *dimension, double[2], double *t, int *order, double *result,
                  int *error) override {
        *error = 1;
        if (*dimension != 2 || (*order != 0 && *order != 1)) return;
        gp_Pnt p;
        gp_Vec tangent;
        curve.D1(*t, p, tangent);
        const auto uv = project(p, *t);
        if (*order == 0) {
            result[0] = (uv.X() - origin.X()) * scale;
            result[1] = uv.Y() - origin.Y();
        } else {
            // The two conical isoparametric tangents are orthogonal.
            gp_Vec du, dv;
            surface.D1(uv.X(), uv.Y(), p, du, dv);
            if (du.SquareMagnitude() <= Precision::SquareConfusion()) return;
            result[0] = scale * tangent.Dot(du) / du.SquareMagnitude();
            result[1] = tangent.Dot(dv) / dv.SquareMagnitude();
        }
        *error = 0;
    }

    Handle(Geom2d_Curve) refine(double first, double last) {
        double gap = 0;
        for (int i = 0; i <= 32; ++i) {
            const double t = first + (last - first) * i / 32.;
            const auto p = curve.Value(t);
            const auto uv = project(p, t);
            // Leave unrelated, inexact imported sections and singular
            // charts alone. Never move a 3D edge onto a different support.
            if (!(p.Distance(surface.Value(uv.X(), uv.Y())) <= maxGap) ||
                std::abs(cone.RefRadius() + uv.Y() * std::sin(cone.SemiAngle())) <= Precision::Confusion())
                return {};
            const auto old = original->Value(t);
            gap = std::max(gap, p.Distance(surface.Value(old.X(), old.Y())));
        }
        if (gap <= maxGap) return {};

        Handle(TColStd_HArray1OfReal) tol = new TColStd_HArray1OfReal(1, 1);
        tol->Init(maxGap / 10);
        AdvApprox_ApproxAFunction fit(0, 1, 0, {}, tol, {}, first, last, GeomAbs_C1, 12, 128, *this);
        if (!fit.IsDone() || !fit.HasResult())
            throw std::runtime_error("STEP conical section approximation failed");
        TColgp_Array1OfPnt2d poles(1, fit.NbPoles());
        fit.Poles2d(1, poles);
        for (int i = 1; i <= poles.Length(); ++i) {
            auto &p = poles(i);
            p.SetCoord(origin.X() + p.X() / scale, origin.Y() + p.Y());
        }
        Handle(Geom2d_BSplineCurve) pc = new Geom2d_BSplineCurve(
            poles, fit.Knots()->Array1(), fit.Multiplicities()->Array1(), fit.Degree());
        for (int j = 2; j <= pc->NbKnots(); ++j) {
            const double a = pc->Knot(j - 1), b = pc->Knot(j);
            for (int i = 0; i <= 32; ++i) {
                const double t = a + (b - a) * i / 32.;
                const auto uv = pc->Value(t);
                if (!(curve.Value(t).Distance(surface.Value(uv.X(), uv.Y())) <= maxGap))
                    throw std::runtime_error("STEP conical section exceeds the 3D error bound");
            }
        }
        return pc;
    }

private:
    const BRepAdaptor_Curve &curve;
    const BRepAdaptor_Surface &surface;
    const Handle(Geom2d_Curve) &original;
    const gp_Cone cone;
    const gp_Pnt2d origin;
    double scale;
};
} // namespace

TopoDS_Shape prepareSTEPShape(const TopoDS_Shape &shape) {
    BRepBuilderAPI_Copy copy;
    TopoDS_Shape result;
    for (TopExp_Explorer faces(shape, TopAbs_FACE); faces.More(); faces.Next()) {
        const auto &face = TopoDS::Face(faces.Current());
        if (!BRep_Tool::IsGeometric(face)) continue;
        BRepAdaptor_Surface surface(face, false);
        if (surface.GetType() != GeomAbs_Cone) continue;
        for (TopExp_Explorer edges(face, TopAbs_EDGE); edges.More(); edges.Next()) {
            const auto &edge = TopoDS::Edge(edges.Current());
            if (!BRep_Tool::IsGeometric(edge) || BRep_Tool::Degenerated(edge) ||
                BRep_Tool::IsClosed(edge, face) || !BRep_Tool::SameParameter(edge) ||
                !BRep_Tool::SameRange(edge)) continue;
            BRepAdaptor_Curve curve(edge);
            if (!curve.Is3DCurve() || curve.GetType() != GeomAbs_Ellipse) continue;
            double first, last;
            const auto original = BRep_Tool::CurveOnSurface(edge, face, first, last);
            if (original.IsNull() || !(first < last) || first != curve.FirstParameter() ||
                last != curve.LastParameter()) continue;
            const auto pc = ConeSection(curve, surface, original).refine(first, last);
            if (pc.IsNull()) continue;

            // Copy only the topology, lazily. Keep the original analytic
            // curves, faces, vertex parameters, tolerances and part history.
            if (result.IsNull()) {
                copy.Perform(shape, false, false);
                result = copy.Shape();
            }
            BRep_Builder().UpdateEdge(TopoDS::Edge(copy.ModifiedShape(edge)), pc,
                                      TopoDS::Face(copy.ModifiedShape(face)), BRep_Tool::Tolerance(edge));
        }
    }
    return result.IsNull() ? shape : result;
}
} // namespace opensolid_desktop
