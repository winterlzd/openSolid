#pragma once

#include <BRepAdaptor_Surface.hxx>
#include <gp_Cone.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Lin.hxx>
#include <gp_Pln.hxx>
#include <gp_Sphere.hxx>
#include <gp_Torus.hxx>
#include <gp_Vec.hxx>
#include <cmath>

namespace opensolid_desktop {
// Shared identifiers in OAF1 and the scoped body selector. All parameters
// refer to the located surface. Only the orientation of a plane depends on
// the containing face and is supplied by the display writer.
struct AnalyticSupport {
    int kind = 0;
    gp_Pnt origin;
    gp_Dir axis{0, 0, 1};
    double radius = 0;
    double detail = 0; // cone signed half angle, or torus major radius

    bool matches(const AnalyticSupport &other) const {
        if (kind != other.kind || !kind) return false;
        const bool sameRadius = std::abs(radius - other.radius) <= 1.e-6;
        if (kind == 3) return sameRadius && origin.Distance(other.origin) <= 1.e-6;
        if (!axis.IsParallel(other.axis, 1.e-7)) return false;
        switch (kind) {
        case 1:
            return gp_Pln(origin, axis).Distance(other.origin) <= 1.e-6;
        case 2:
            return sameRadius && gp_Lin(origin, axis).Distance(other.origin) <= 1.e-6;
        case 4: {
            const double z = gp_Vec(origin, other.origin).Dot(gp_Vec(axis));
            const double angle = axis.Dot(other.axis) < 0 ? -other.detail : other.detail;
            return std::abs(detail - angle) <= 1.e-7 &&
                   gp_Lin(origin, axis).Distance(other.origin) <= 1.e-6 &&
                   std::abs(radius - z * std::tan(detail) - other.radius) <= 1.e-6;
        }
        case 5:
            return sameRadius && origin.Distance(other.origin) <= 1.e-6 &&
                   std::abs(detail - other.detail) <= 1.e-6;
        }
        return false;
    }
};

inline AnalyticSupport analyticSupport(const BRepAdaptor_Surface &surface) {
    switch (surface.GetType()) {
    case GeomAbs_Plane: {
        const auto p = surface.Plane();
        return {1, p.Location(), p.Axis().Direction()};
    }
    case GeomAbs_Cylinder: {
        const auto c = surface.Cylinder();
        return {2, c.Location(), c.Axis().Direction(), c.Radius()};
    }
    case GeomAbs_Sphere: {
        const auto s = surface.Sphere();
        return {3, s.Location(), s.Position().Direction(), s.Radius()};
    }
    case GeomAbs_Cone: {
        const auto c = surface.Cone();
        // Authoring convention r(z) = r(0) - z*tan(halfAngle).
        return {4, c.Location(), c.Axis().Direction(), c.RefRadius(), -c.SemiAngle()};
    }
    case GeomAbs_Torus: {
        const auto t = surface.Torus();
        return {5, t.Location(), t.Axis().Direction(), t.MinorRadius(), t.MajorRadius()};
    }
    default:
        return {};
    }
}
} // namespace opensolid_desktop
