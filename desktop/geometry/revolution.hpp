#pragma once

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepTools.hxx>
#include <Geom_BezierCurve.hxx>
#include <Precision.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Face.hxx>
#include <TopoDS_Vertex.hxx>
#include <TopoDS_Edge.hxx>
#include <gp_Vec.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Circ.hxx>
#include <gp_Elips.hxx>
#include <gp_Pln.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
// A meridian may close along a segment of the axis (e.g. the diameter
// of a sphere). An isolated point of contact gives a pinched solid. Use
// actual trimmed edges, including interior extrema between sketch points.
// Report a quadratic at a pole so a full turn can avoid a periodic seam.
inline bool validateMeridian(const TopoDS_Face &face, const gp_Ax1 &axis) {
    const auto plane = BRepAdaptor_Surface(face).Plane();
    const gp_Dir radial = plane.Axis().Direction().Crossed(axis.Direction());
    const auto project = [&](const gp_Pnt &p) {
        return gp_Vec(axis.Location(),p).Dot(gp_Vec(radial));
    };
    const double tol = Precision::Confusion();
    int side = 0;
    bool quadraticPole = false;
    const auto observe = [&](double r) {
        if (!std::isfinite(r)) throw std::invalid_argument("旋转轮廓与轴线的间距无效");
        if (std::abs(r) <= tol) return;
        const int sign = r > 0 ? 1 : -1;
        if (side && side != sign) throw std::invalid_argument("旋转轮廓不能穿过旋转轴");
        side = sign;
    };
    TopTools_IndexedMapOfShape poles, onAxis;
    const auto outer = BRepTools::OuterWire(face);
    for (TopExp_Explorer w(face, TopAbs_WIRE); w.More(); w.Next()) {
        for (TopExp_Explorer it(w.Current(), TopAbs_EDGE); it.More(); it.Next()) {
            const auto &edge = TopoDS::Edge(it.Current());
            const BRepAdaptor_Curve curve(edge);
            const double a = curve.FirstParameter(), b = curve.LastParameter();
            const double first = project(curve.Value(a)), last = project(curve.Value(b));
            observe(first);
            observe(last);
            const bool startOn = std::abs(first) <= tol, endOn = std::abs(last) <= tol;
            if (startOn || endOn) {
                if (!outer.IsSame(w.Current())) throw std::invalid_argument("旋转内环不能接触旋转轴");
                if (startOn) poles.Add(TopExp::FirstVertex(edge));
                if (endOn) poles.Add(TopExp::LastVertex(edge));
            }
            auto extremum = [&](double t) {
                if (!(t > a+1.e-12 && t < b-1.e-12)) return;
                const double r = project(curve.Value(t));
                if (std::abs(r) <= tol) throw std::invalid_argument("旋转曲线内部不能与旋转轴相切");
                observe(r);
            };
            auto conic = [&](const gp_Ax2 &axes, double rx, double ry) {
                const double x = rx * radial.Dot(axes.XDirection());
                const double y = ry * radial.Dot(axes.YDirection());
                const double pi = std::acos(-1.);
                const double t0 = std::atan2(y,x);
                const double t = t0 + std::ceil((a-t0)/pi)*pi;
                extremum(t);
                extremum(t+pi);
            };
            switch (curve.GetType()) {
            case GeomAbs_Line:
                if (startOn && endOn) {
                    onAxis.Add(TopExp::FirstVertex(edge));
                    onAxis.Add(TopExp::LastVertex(edge));
                }
                break;
            case GeomAbs_Circle: {
                const auto c = curve.Circle();
                conic(c.Position(),c.Radius(),c.Radius());
                break;
            }
            case GeomAbs_Ellipse: {
                const auto c = curve.Ellipse();
                conic(c.Position(),c.MajorRadius(),c.MinorRadius());
                break;
            }
            case GeomAbs_BezierCurve: {
                const auto c = curve.Bezier();
                // Both derivatives have a quadratic numerator. Project
                // differences directly to retain precision far from the axis.
                auto delta = [&](int i, int j) {
                    return gp_Vec(c->Pole(i), c->Pole(j)).Dot(gp_Vec(radial));
                };
                double A, B, C;
                if (c->Degree() == 2) {
                    quadraticPole |= startOn || endOn;
                    // For positive weights, D(t)^2 r'(t) / 2 equals
                    // d01 (1-t)^2 + d02 t (1-t) + d12 t^2.
                    const double w0 = c->Weight(1), w1 = c->Weight(2), w2 = c->Weight(3);
                    if (!(w0 > 0 && w1 > 0 && w2 > 0))
                        throw std::invalid_argument("二次曲线旋转需要正权重");
                    const double d01 = w0*w1*delta(1,2);
                    const double d02 = w0*w2*delta(1,3);
                    const double d12 = w1*w2*delta(2,3);
                    A = d01-d02+d12;
                    B = d02-2*d01;
                    C = d01;
                } else if (c->Degree() == 3 && !c->IsRational()) {
                    // Bernstein differences give r'(t)/3 = A t² + B t + C.
                    const double d0 = delta(1,2), d1 = delta(2,3), d2 = delta(3,4);
                    A = d0-2*d1+d2;
                    B = 2*(d1-d0);
                    C = d0;
                } else {
                    throw std::invalid_argument("旋转样条需要二次有理或三次多项式曲线段");
                }
                if (!std::isfinite(A) || !std::isfinite(B) || !std::isfinite(C))
                    throw std::invalid_argument("旋转轮廓极值参数无效");
                const double scale = std::max({std::abs(A), std::abs(B), std::abs(C)});
                if (scale == 0) break;
                A /= scale;
                B /= scale;
                C /= scale;
                const double det = B*B-4*A*C;
                if (A == 0) {
                    if (B != 0) extremum(-C/B);
                } else if (det >= 0) {
                    const double q = -.5*(B+std::copysign(std::sqrt(det),B));
                    extremum(q/A);
                    if (q != 0) extremum(C/q);
                }
                break;
            }
            default:
                throw std::invalid_argument("无法核实旋转轮廓与轴线的间距");
            }
        }
    }
    if (!side || onAxis.Extent() != poles.Extent())
        throw std::invalid_argument("旋转轮廓仅允许以外环直线沿轴闭合");
    return quadraticPole;
}
} // namespace opensolid_desktop
