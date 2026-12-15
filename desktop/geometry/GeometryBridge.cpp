#include "opensolid_geometry.h"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAlgoAPI_Fuse.hxx>
#include <BRepBndLib.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakePolygon.hxx>
#include <BRepBuilderAPI_MakeVertex.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepBuilderAPI_Transform.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepGProp.hxx>
#include <BRepLib.hxx>
#include <BRepLib_FindSurface.hxx>
#include <BRepMesh_IncrementalMesh.hxx>
#include <BRepPrimAPI_MakeCone.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <BRepTools.hxx>
#include <BRep_Builder.hxx>
#include <BRep_Tool.hxx>
#include <Bnd_Box.hxx>
#include <GCPnts_QuasiUniformDeflection.hxx>
#include <GProp_GProps.hxx>
#include <Geom_Plane.hxx>
#include <NCollection_DataMap.hxx>
#include <Poly_Triangulation.hxx>
#include <ShapeFix_Face.hxx>
#include <ShapeFix_Shape.hxx>
#include <ShapeFix_Wire.hxx>
#include <Standard_Failure.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopTools_ListIteratorOfListOfShape.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopTools_ShapeMapHasher.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Compound.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Face.hxx>
#include <TopoDS_Shape.hxx>
#include <TopoDS_Solid.hxx>
#include <TopoDS_Vertex.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Ax1.hxx>
#include <gp_Ax2.hxx>
#include <gp_Circ.hxx>
#include <gp_Dir.hxx>
#include <gp_Elips.hxx>
#include <gp_Pln.hxx>
#include <gp_Pnt.hxx>
#include <gp_Trsf.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <exception>
#include <functional>
#include <limits>
#include <map>
#include <sstream>
#include <stdexcept>
#include <string>
#include <tuple>
#include <vector>

namespace {

constexpr double kPi = 3.1415926535897932384626433832795;

struct PlaneFrame {
    gp_Dir normal;
    gp_Dir xDirection;
    gp_Vec extrusion;
};

PlaneFrame frameFor(int32_t plane) {
    switch (plane) {
        case OS_GEOMETRY_FRONT:
            return {gp_Dir(0, -1, 0), gp_Dir(1, 0, 0), gp_Vec(0, 1, 0)};
        case OS_GEOMETRY_TOP:
            return {gp_Dir(0, 0, 1), gp_Dir(1, 0, 0), gp_Vec(0, 0, 1)};
        case OS_GEOMETRY_RIGHT:
            return {gp_Dir(1, 0, 0), gp_Dir(0, 1, 0), gp_Vec(1, 0, 0)};
        default:
            throw std::invalid_argument("未知基准面");
    }
}

gp_Pnt planePoint(int32_t plane, double u, double v) {
    switch (plane) {
        case OS_GEOMETRY_FRONT: return gp_Pnt(u, 0, v);
        case OS_GEOMETRY_TOP: return gp_Pnt(u, v, 0);
        case OS_GEOMETRY_RIGHT: return gp_Pnt(0, u, v);
        default: throw std::invalid_argument("未知基准面");
    }
}

gp_Dir planeVDirection(int32_t plane) {
    switch (plane) {
        case OS_GEOMETRY_FRONT: return gp_Dir(0, 0, 1);
        case OS_GEOMETRY_TOP: return gp_Dir(0, 1, 0);
        case OS_GEOMETRY_RIGHT: return gp_Dir(0, 0, 1);
        default: throw std::invalid_argument("未知基准面");
    }
}

void setError(char *buffer, size_t capacity, const char *message) {
    if (buffer == nullptr || capacity == 0) return;
    std::snprintf(buffer, capacity, "%s", message == nullptr ? "未知几何错误" : message);
}

struct CompositeSegment2D {
    int32_t kind; // 0=line, 1=arc
    double x0;
    double y0;
    double x1;
    double y1;
    double radius;
    double sweep;
};

double loopSignedArea2D(const std::vector<CompositeSegment2D> &segments) {
    double area = 0.0;
    for (const auto &seg : segments) {
        area += 0.5 * (seg.x0 * seg.y1 - seg.x1 * seg.y0);
        if (seg.kind == 1) {
            area += 0.5 * seg.radius * seg.radius * (seg.sweep - std::sin(seg.sweep));
        }
    }
    return area;
}

std::vector<CompositeSegment2D> orientCompositeLoop(std::vector<CompositeSegment2D> segments, bool positiveArea) {
    const double area = loopSignedArea2D(segments);
    if ((positiveArea && area >= 0.0) || (!positiveArea && area <= 0.0)) {
        return segments;
    }
    std::reverse(segments.begin(), segments.end());
    for (auto &seg : segments) {
        std::swap(seg.x0, seg.x1);
        std::swap(seg.y0, seg.y1);
        if (seg.kind == 1) {
            seg.sweep = -seg.sweep;
        }
    }
    return segments;
}

TopoDS_Edge buildArcEdge2D(int32_t plane, const PlaneFrame &frame,
                           double x0, double y0, double x1, double y1,
                           double radius, double sweep) {
    if (!std::isfinite(radius) || radius <= 1e-8 ||
        !std::isfinite(sweep) || std::abs(sweep) <= 1e-8 || std::abs(sweep) >= 2.0 * kPi - 1e-12) {
        throw std::invalid_argument("闭合轮廓圆弧半径或角度无效");
    }
    const double dx = x1 - x0;
    const double dy = y1 - y0;
    const double chord = std::hypot(dx, dy);
    if (chord <= 1e-10) {
        throw std::invalid_argument("闭合轮廓包含退化圆弧");
    }
    if (chord > 2.0 * radius + 1e-4) {
        throw std::invalid_argument("圆弧半径过小，无法连接端点");
    }
    const double mx = 0.5 * (x0 + x1);
    const double my = 0.5 * (y0 + y1);
    const double h = radius * std::cos(sweep * 0.5) * (sweep > 0.0 ? 1.0 : -1.0);
    const double cx = mx + h * (-dy / chord);
    const double cy = my + h * (dx / chord);

    const gp_Ax2 ax2(planePoint(plane, cx, cy), frame.normal, frame.xDirection);
    const gp_Circ circ(ax2, radius);
    const double theta0 = std::atan2(y0 - cy, x0 - cx);
    const double theta1 = theta0 + sweep;
    if (sweep > 0.0) {
        BRepBuilderAPI_MakeEdge builder(circ, theta0, theta1);
        if (!builder.IsDone()) throw std::runtime_error("无法建立轮廓圆弧边");
        return builder.Edge();
    } else {
        BRepBuilderAPI_MakeEdge builder(circ, theta1, theta0);
        if (!builder.IsDone()) throw std::runtime_error("无法建立轮廓圆弧边");
        TopoDS_Edge edge = builder.Edge();
        edge.Reverse();
        return edge;
    }
}

TopoDS_Wire buildWireFromSegments2D(int32_t plane, const PlaneFrame &frame,
                                    const std::vector<CompositeSegment2D> &segments) {
    const size_t n = segments.size();
    if (n < 2) {
        throw std::invalid_argument("闭合轮廓至少需要两段边界");
    }

    std::vector<TopoDS_Edge> builtEdges(n);
    std::vector<bool> isArc(n, false);
    for (size_t i = 0; i < n; ++i) {
        const auto &seg = segments[i];
        if (seg.kind == 1) {
            isArc[i] = true;
            builtEdges[i] = buildArcEdge2D(plane, frame, seg.x0, seg.y0, seg.x1, seg.y1, seg.radius, seg.sweep);
        } else if (seg.kind != 0) {
            throw std::invalid_argument("未知复合轮廓线段类型");
        }
    }

    std::vector<TopoDS_Vertex> junctionVertices(n);
    for (size_t i = 0; i < n; ++i) {
        const size_t prev = (i + n - 1) % n;
        if (isArc[i]) {
            junctionVertices[i] = TopExp::FirstVertex(builtEdges[i], Standard_True);
        } else if (isArc[prev]) {
            junctionVertices[i] = TopExp::LastVertex(builtEdges[prev], Standard_True);
        } else {
            junctionVertices[i] = BRepBuilderAPI_MakeVertex(planePoint(plane, segments[i].x0, segments[i].y0)).Vertex();
        }
    }

    for (size_t i = 0; i < n; ++i) {
        if (!isArc[i]) {
            const size_t next = (i + 1) % n;
            const gp_Pnt p0 = BRep_Tool::Pnt(junctionVertices[i]);
            const gp_Pnt p1 = BRep_Tool::Pnt(junctionVertices[next]);
            if (p0.Distance(p1) <= 1e-8) {
                throw std::invalid_argument("轮廓包含零长度退化线段，无法生成实体");
            }
            BRepBuilderAPI_MakeEdge lineBuilder(junctionVertices[i], junctionVertices[next]);
            if (!lineBuilder.IsDone()) throw std::runtime_error("无法建立轮廓直线边");
            builtEdges[i] = lineBuilder.Edge();
        }
    }

    BRepBuilderAPI_MakeWire wireBuilder;
    for (const auto &edge : builtEdges) {
        wireBuilder.Add(edge);
    }
    TopoDS_Wire wire;
    if (wireBuilder.IsDone()) {
        wire = wireBuilder.Wire();
    } else {
        BRep_Builder compoundBuilder;
        TopoDS_Wire rawWire;
        compoundBuilder.MakeWire(rawWire);
        for (const auto &edge : builtEdges) {
            compoundBuilder.Add(rawWire, edge);
        }
        wire = rawWire;
    }

    ShapeFix_Wire wireFixer;
    wireFixer.Load(wire);
    wireFixer.SetPrecision(1e-4);
    wireFixer.FixReorder();
    wireFixer.FixConnected();
    wireFixer.FixClosed();
    wire = wireFixer.Wire();

    if (wire.IsNull() || !wire.Closed()) {
        throw std::invalid_argument("复合轮廓未闭合，无法构建平面");
    }
    return wire;
}

TopoDS_Face buildProfileFace(int32_t plane, int32_t profile, int32_t polygonSides,
                             double startU, double startV, double endU, double endV) {
    const auto frame = frameFor(plane);
    TopoDS_Face face;

    if (profile == OS_GEOMETRY_RECTANGLE || profile == OS_GEOMETRY_POLYGON) {
        const double left = std::min(startU, endU);
        const double right = std::max(startU, endU);
        const double bottom = std::min(startV, endV);
        const double top = std::max(startV, endV);
        if (right - left <= 1e-8 || top - bottom <= 1e-8) {
            throw std::invalid_argument("闭合轮廓尺寸必须大于零");
        }

        BRepBuilderAPI_MakePolygon polygon;
        if (profile == OS_GEOMETRY_RECTANGLE) {
            polygon.Add(planePoint(plane, left, bottom));
            polygon.Add(planePoint(plane, right, bottom));
            polygon.Add(planePoint(plane, right, top));
            polygon.Add(planePoint(plane, left, top));
        } else {
            if (polygonSides < 3 || polygonSides > 12) throw std::invalid_argument("多边形边数必须在 3 到 12 之间");
            const double centerU = (left + right) * 0.5;
            const double centerV = (bottom + top) * 0.5;
            const double radiusU = (right - left) * 0.5;
            const double radiusV = (top - bottom) * 0.5;
            for (int32_t index = 0; index < polygonSides; ++index) {
                const double angle = -kPi * 0.5 +
                    static_cast<double>(index) * 2.0 * kPi / polygonSides;
                polygon.Add(planePoint(plane, centerU + radiusU * std::cos(angle),
                                       centerV + radiusV * std::sin(angle)));
            }
        }
        polygon.Close();
        if (!polygon.IsDone()) throw std::runtime_error("无法建立多边形轮廓");

        BRepBuilderAPI_MakeFace faceBuilder(polygon.Wire());
        if (!faceBuilder.IsDone()) throw std::runtime_error("无法建立多边形平面轮廓");
        face = faceBuilder.Face();
    } else if (profile == OS_GEOMETRY_REGULAR_POLYGON || profile == OS_GEOMETRY_INSCRIBED_POLYGON) {
        if (polygonSides < 3 || polygonSides > 40) throw std::invalid_argument("多边形边数必须在 3 到 40 之间");
        double radius = std::hypot(endU - startU, endV - startV);
        double angle = std::atan2(endV - startV, endU - startU);
        if (radius <= 1e-8) throw std::invalid_argument("多边形定义圆半径必须大于零");
        if (profile == OS_GEOMETRY_INSCRIBED_POLYGON) {
            radius /= std::cos(kPi / polygonSides);
            angle += kPi / polygonSides;
        }
        BRepBuilderAPI_MakePolygon polygon;
        for (int32_t index = 0; index < polygonSides; ++index) {
            const double theta = angle + index * 2.0 * kPi / polygonSides;
            polygon.Add(planePoint(plane, startU + radius * std::cos(theta), startV + radius * std::sin(theta)));
        }
        polygon.Close();
        if (!polygon.IsDone()) throw std::runtime_error("无法建立正多边形轮廓");
        BRepBuilderAPI_MakeFace builder(polygon.Wire());
        if (!builder.IsDone()) throw std::runtime_error("无法建立正多边形面");
        face = builder.Face();
    } else if (profile == OS_GEOMETRY_CIRCLE) {
        const double radius = std::hypot(endU - startU, endV - startV);
        if (radius <= 1e-8) throw std::invalid_argument("圆形轮廓半径必须大于零");

        const gp_Ax2 axis(planePoint(plane, startU, startV), frame.normal, frame.xDirection);
        const gp_Circ circle(axis, radius);
        BRepBuilderAPI_MakeEdge edgeBuilder(circle);
        if (!edgeBuilder.IsDone()) throw std::runtime_error("无法建立圆形轮廓边");
        BRepBuilderAPI_MakeWire wireBuilder(edgeBuilder.Edge());
        if (!wireBuilder.IsDone()) throw std::runtime_error("无法建立圆形闭合轮廓");
        BRepBuilderAPI_MakeFace faceBuilder(wireBuilder.Wire());
        if (!faceBuilder.IsDone()) throw std::runtime_error("无法建立圆形平面轮廓");
        face = faceBuilder.Face();
    } else {
        throw std::invalid_argument("当前只支持矩形、圆形、多边形、槽口、椭圆和闭合复合轮廓");
    }

    return face;
}

TopoDS_Face buildExactSlotFace(const double *p, int32_t plane) {
    const auto frame = frameFor(plane);
    const double ax = p[4], ay = p[5], bx = p[6], by = p[7];
    const double half = p[3] * 0.5;
    const double sweep = p[35];
    if (!std::isfinite(half) || half <= 1e-8 ||
        !std::isfinite(sweep) || !std::isfinite(p[33]) || !std::isfinite(p[34])) {
        throw std::invalid_argument("槽口宽度或圆弧无效");
    }

    TopoDS_Wire wire;
    if (std::abs(sweep) < 1e-8) {
        const double dx = bx - ax, dy = by - ay, length = std::hypot(dx, dy);
        if (length <= 1e-8) throw std::invalid_argument("槽口两端点不能重合");
        const double angle = std::atan2(dy, dx);

        const gp_Ax2 axB(planePoint(plane, bx, by), frame.normal, frame.xDirection);
        const gp_Ax2 axA(planePoint(plane, ax, ay), frame.normal, frame.xDirection);
        const gp_Circ circB(axB, half);
        const gp_Circ circA(axA, half);

        BRepBuilderAPI_MakeEdge arcBBuilder(circB, angle - kPi * 0.5, angle + kPi * 0.5);
        BRepBuilderAPI_MakeEdge arcABuilder(circA, angle + kPi * 0.5, angle + 1.5 * kPi);
        if (!arcBBuilder.IsDone() || !arcABuilder.IsDone()) {
            throw std::runtime_error("槽口圆弧边构建失败");
        }
        const TopoDS_Edge arcB = arcBBuilder.Edge();
        const TopoDS_Edge arcA = arcABuilder.Edge();

        const TopoDS_Vertex vB0 = TopExp::FirstVertex(arcB, Standard_True);
        const TopoDS_Vertex vB1 = TopExp::LastVertex(arcB, Standard_True);
        const TopoDS_Vertex vA0 = TopExp::FirstVertex(arcA, Standard_True);
        const TopoDS_Vertex vA1 = TopExp::LastVertex(arcA, Standard_True);

        BRepBuilderAPI_MakeEdge line01Builder(vA1, vB0);
        BRepBuilderAPI_MakeEdge line23Builder(vB1, vA0);
        if (!line01Builder.IsDone() || !line23Builder.IsDone()) {
            throw std::runtime_error("槽口直线边构建失败");
        }
        BRepBuilderAPI_MakeWire wireBuilder(line01Builder.Edge(), arcB, line23Builder.Edge(), arcA);
        if (!wireBuilder.IsDone()) throw std::runtime_error("槽口闭合轮廓构建失败");
        wire = wireBuilder.Wire();
    } else {
        const double cx = p[33], cy = p[34];
        const double pathRadius = std::hypot(ax - cx, ay - cy);
        if (pathRadius <= half + 1e-8 || std::abs(sweep) >= 2.0 * kPi - 1e-12) {
            throw std::invalid_argument("圆弧槽口半径或角度无效");
        }
        const double rawStart = std::atan2(ay - cy, ax - cx);
        const double effStart = sweep > 0.0 ? rawStart : rawStart + sweep;
        const double effSweep = std::abs(sweep);
        const double effEnd = effStart + effSweep;

        const double startCenterX = cx + pathRadius * std::cos(effStart);
        const double startCenterY = cy + pathRadius * std::sin(effStart);
        const double endCenterX = cx + pathRadius * std::cos(effEnd);
        const double endCenterY = cy + pathRadius * std::sin(effEnd);

        const gp_Circ outerCirc(gp_Ax2(planePoint(plane, cx, cy), frame.normal, frame.xDirection), pathRadius + half);
        const gp_Circ innerCirc(gp_Ax2(planePoint(plane, cx, cy), frame.normal, frame.xDirection), pathRadius - half);
        const gp_Circ endCapCirc(gp_Ax2(planePoint(plane, endCenterX, endCenterY), frame.normal, frame.xDirection), half);
        const gp_Circ startCapCirc(gp_Ax2(planePoint(plane, startCenterX, startCenterY), frame.normal, frame.xDirection), half);

        BRepBuilderAPI_MakeEdge outerArc(outerCirc, effStart, effEnd);
        BRepBuilderAPI_MakeEdge endCap(endCapCirc, effEnd, effEnd + kPi);
        BRepBuilderAPI_MakeEdge innerArcBuilder(innerCirc, effStart, effEnd);
        BRepBuilderAPI_MakeEdge startCap(startCapCirc, effStart + kPi, effStart + 2.0 * kPi);
        if (!outerArc.IsDone() || !endCap.IsDone() || !innerArcBuilder.IsDone() || !startCap.IsDone()) {
            throw std::runtime_error("圆弧槽口边构建失败");
        }
        TopoDS_Edge innerArc = innerArcBuilder.Edge();
        innerArc.Reverse();

        BRepBuilderAPI_MakeWire wireBuilder(outerArc.Edge(), endCap.Edge(), innerArc, startCap.Edge());
        if (wireBuilder.IsDone()) {
            wire = wireBuilder.Wire();
        } else {
            BRep_Builder builder;
            TopoDS_Wire raw;
            builder.MakeWire(raw);
            builder.Add(raw, outerArc.Edge());
            builder.Add(raw, endCap.Edge());
            builder.Add(raw, innerArc);
            builder.Add(raw, startCap.Edge());
            wire = raw;
        }
        ShapeFix_Wire fixer;
        fixer.Load(wire);
        fixer.SetPrecision(1e-5);
        fixer.FixReorder();
        fixer.FixConnected();
        fixer.FixClosed();
        wire = fixer.Wire();
    }

    const gp_Pln pln(planePoint(plane, 0, 0), frame.normal);
    BRepBuilderAPI_MakeFace faceBuilder(pln, wire, Standard_True);
    if (!faceBuilder.IsDone()) throw std::runtime_error("槽口平面构建失败");
    ShapeFix_Face faceFixer(faceBuilder.Face());
    faceFixer.Perform();
    return faceFixer.Face();
}

TopoDS_Face buildRotatedRectangleFace(const double *p, size_t count, int32_t plane) {
    if (count != 41) throw std::invalid_argument("旋转矩形参数长度无效");
    for (size_t i = 33; i < 41; ++i) {
        if (!std::isfinite(p[i])) throw std::invalid_argument("旋转矩形顶点必须为有限数值");
    }
    std::array<std::pair<double, double>, 4> pts{{
        {p[33], p[34]},
        {p[35], p[36]},
        {p[37], p[38]},
        {p[39], p[40]}
    }};
    double area = 0.0;
    for (int i = 0; i < 4; ++i) {
        const auto &a = pts[i];
        const auto &b = pts[(i + 1) % 4];
        if (std::hypot(b.first - a.first, b.second - a.second) <= 1e-8) {
            throw std::invalid_argument("旋转矩形边长必须大于零");
        }
        area += 0.5 * (a.first * b.second - b.first * a.second);
    }
    if (std::abs(area) <= 1e-8) {
        throw std::invalid_argument("旋转矩形面积必须大于零");
    }
    if (area < 0.0) {
        std::reverse(pts.begin(), pts.end());
    }
    BRepBuilderAPI_MakePolygon polygon;
    for (const auto &pt : pts) {
        polygon.Add(planePoint(plane, pt.first, pt.second));
    }
    polygon.Close();
    if (!polygon.IsDone()) throw std::runtime_error("无法建立旋转矩形轮廓");
    BRepBuilderAPI_MakeFace faceBuilder(polygon.Wire());
    if (!faceBuilder.IsDone()) throw std::runtime_error("无法建立旋转矩形平面轮廓");
    return faceBuilder.Face();
}

TopoDS_Face buildEllipseFace(const double *p, size_t count, int32_t plane) {
    if (count != 37) throw std::invalid_argument("椭圆参数长度无效");
    for (size_t i = 33; i < 37; ++i) {
        if (!std::isfinite(p[i])) throw std::invalid_argument("椭圆参数必须为有限数值");
    }
    const auto frame = frameFor(plane);
    const auto vDir3D = planeVDirection(plane);
    const double cx = p[4], cy = p[5];
    const double mx = p[6], my = p[7];
    const double nx = p[33], ny = p[34];

    const double ux = mx - cx, uy = my - cy;
    const double uLen = std::hypot(ux, uy);
    const double vx = nx - cx, vy = ny - cy;
    const double vLen = std::hypot(vx, vy);

    const double majorR = p[35] > 0.0 ? p[35] : uLen;
    const double minorR = p[36] > 0.0 ? p[36] : vLen;
    if (!std::isfinite(majorR) || !std::isfinite(minorR) || majorR <= 1e-8 || minorR <= 1e-8) {
        throw std::invalid_argument("椭圆主轴和次轴半径必须大于零");
    }
    if (uLen <= 1e-8) {
        throw std::invalid_argument("椭圆主轴方向无效");
    }

    const double uDirX = ux / uLen;
    const double uDirY = uy / uLen;
    double vDirX = -uDirY;
    double vDirY = uDirX;
    if (vLen > 1e-8) {
        const double perpX = vx - (vx * uDirX + vy * uDirY) * uDirX;
        const double perpY = vy - (vx * uDirX + vy * uDirY) * uDirY;
        const double perpLen = std::hypot(perpX, perpY);
        if (perpLen > 1e-8) {
            vDirX = perpX / perpLen;
            vDirY = perpY / perpLen;
        }
    }

    auto dirInPlane = [&](double dx, double dy) -> gp_Dir {
        const gp_Vec vec = gp_Vec(frame.xDirection) * dx + gp_Vec(vDir3D) * dy;
        return gp_Dir(vec);
    };

    gp_Elips elips;
    if (majorR >= minorR) {
        const gp_Ax2 ax2(planePoint(plane, cx, cy), frame.normal, dirInPlane(uDirX, uDirY));
        elips = gp_Elips(ax2, majorR, minorR);
    } else {
        const gp_Ax2 ax2(planePoint(plane, cx, cy), frame.normal, dirInPlane(vDirX, vDirY));
        elips = gp_Elips(ax2, minorR, majorR);
    }

    BRepBuilderAPI_MakeEdge edgeBuilder(elips);
    if (!edgeBuilder.IsDone()) throw std::runtime_error("无法建立椭圆轮廓边");
    BRepBuilderAPI_MakeWire wireBuilder(edgeBuilder.Edge());
    if (!wireBuilder.IsDone()) throw std::runtime_error("无法建立椭圆闭合轮廓");
    BRepBuilderAPI_MakeFace faceBuilder(wireBuilder.Wire());
    if (!faceBuilder.IsDone()) throw std::runtime_error("无法建立椭圆平面轮廓");
    return faceBuilder.Face();
}

std::vector<std::vector<CompositeSegment2D>> parseCompositeLoops(const double *p, size_t count) {
    if (count < 35) throw std::invalid_argument("复合轮廓参数长度无效");
    for (size_t i = 33; i < count; ++i) {
        if (!std::isfinite(p[i])) throw std::invalid_argument("复合轮廓参数必须为有限数值");
    }
    const double loopCountVal = p[33];
    if (loopCountVal < 1.0 || loopCountVal != std::floor(loopCountVal)) {
        throw std::invalid_argument("复合轮廓环数量无效");
    }
    const size_t loopCount = static_cast<size_t>(loopCountVal);
    size_t cursor = 34;
    std::vector<std::vector<CompositeSegment2D>> loops;
    loops.reserve(loopCount);
    for (size_t l = 0; l < loopCount; ++l) {
        if (cursor >= count) throw std::invalid_argument("复合轮廓环数据截断");
        const double segCountVal = p[cursor++];
        if (segCountVal < 2.0 || segCountVal != std::floor(segCountVal)) {
            throw std::invalid_argument("复合轮廓线段数量无效");
        }
        const size_t segCount = static_cast<size_t>(segCountVal);
        if (segCount > (count - cursor) / 7) {
            throw std::invalid_argument("复合轮廓线段参数长度越界");
        }
        std::vector<CompositeSegment2D> segs;
        segs.reserve(segCount);
        for (size_t s = 0; s < segCount; ++s) {
            const double kindVal = p[cursor++];
            const double x0 = p[cursor++];
            const double y0 = p[cursor++];
            const double x1 = p[cursor++];
            const double y1 = p[cursor++];
            const double r = p[cursor++];
            const double sw = p[cursor++];
            segs.push_back({static_cast<int32_t>(kindVal), x0, y0, x1, y1, r, sw});
        }
        loops.push_back(std::move(segs));
    }
    if (cursor != count) {
        throw std::invalid_argument("复合轮廓参数存在多余数据");
    }
    return loops;
}

TopoDS_Face buildCompositeLoopFace(const double *p, size_t count, int32_t plane) {
    const auto frame = frameFor(plane);
    auto loops = parseCompositeLoops(p, count);

    for (size_t i = 0; i < loops.size(); ++i) {
        const double area = loopSignedArea2D(loops[i]);
        if (std::abs(area) <= 1e-9) {
            throw std::invalid_argument("复合轮廓面积过小或发生退化");
        }
        loops[i] = orientCompositeLoop(std::move(loops[i]), i == 0);
    }

    const TopoDS_Wire outerWire = buildWireFromSegments2D(plane, frame, loops[0]);
    const gp_Pln pln(planePoint(plane, 0, 0), frame.normal);
    BRepBuilderAPI_MakeFace faceBuilder(pln, outerWire, Standard_True);
    if (!faceBuilder.IsDone()) throw std::runtime_error("复合外轮廓平面构建失败");

    for (size_t i = 1; i < loops.size(); ++i) {
        const TopoDS_Wire innerWire = buildWireFromSegments2D(plane, frame, loops[i]);
        faceBuilder.Add(innerWire);
    }

    ShapeFix_Face faceFixer(faceBuilder.Face());
    faceFixer.Perform();
    const TopoDS_Face fixed = faceFixer.Face();
    if (fixed.IsNull()) throw std::runtime_error("复合轮廓面修复失败");

    GProp_GProps props;
    BRepGProp::SurfaceProperties(fixed, props);
    if (std::abs(props.Mass()) <= 1e-9) {
        throw std::invalid_argument("复合轮廓未构成有效面积区域");
    }
    return fixed;
}

void validateProfilePayloadSize(const double *p, size_t count) {
    if (!p || count < 33) throw std::invalid_argument("特征参数长度无效");
    const auto profile = static_cast<int32_t>(p[2]);
    if (profile == OS_GEOMETRY_SLOT) {
        if (count != 36) throw std::invalid_argument("槽口参数长度无效");
        for (size_t i = 33; i < 36; ++i) {
            if (!std::isfinite(p[i])) throw std::invalid_argument("槽口参数必须为有限数值");
        }
    } else if (profile == OS_GEOMETRY_ROTATED_RECTANGLE) {
        if (count != 41) throw std::invalid_argument("旋转矩形参数长度无效");
    } else if (profile == OS_GEOMETRY_ELLIPSE) {
        if (count != 37) throw std::invalid_argument("椭圆参数长度无效");
    } else if (profile == OS_GEOMETRY_COMPOSITE_LOOP) {
        if (count < 35) throw std::invalid_argument("复合轮廓参数长度无效");
    } else {
        if (count != 33) throw std::invalid_argument("特征参数长度无效");
    }
}

TopoDS_Face buildFaceForParameters(const double *p, size_t count, int32_t plane) {
    const auto profile = static_cast<int32_t>(p[2]);
    const auto sides = static_cast<int32_t>(p[3]);
    switch (profile) {
        case OS_GEOMETRY_SLOT:
            return buildExactSlotFace(p, plane);
        case OS_GEOMETRY_ROTATED_RECTANGLE:
            return buildRotatedRectangleFace(p, count, plane);
        case OS_GEOMETRY_ELLIPSE:
            return buildEllipseFace(p, count, plane);
        case OS_GEOMETRY_COMPOSITE_LOOP:
            return buildCompositeLoopFace(p, count, plane);
        default:
            return buildProfileFace(plane, profile, sides, p[4], p[5], p[6], p[7]);
    }
}

void validateRevolutionClearance(const double *p, size_t count, int32_t axis) {
    if (axis != OS_GEOMETRY_REVOLUTION_HORIZONTAL && axis != OS_GEOMETRY_REVOLUTION_VERTICAL) {
        throw std::invalid_argument("未知旋转轴");
    }
    const bool verticalAxis = (axis == OS_GEOMETRY_REVOLUTION_VERTICAL);
    const auto profile = static_cast<int32_t>(p[2]);
    const auto sides = static_cast<int32_t>(p[3]);
    const double startU = p[4], startV = p[5], endU = p[6], endV = p[7];

    auto checkMinMax = [](double minVal, double maxVal, const char *err) {
        if (minVal <= 1e-8 && maxVal >= -1e-8) {
            throw std::invalid_argument(err);
        }
    };

    if (profile == OS_GEOMETRY_RECTANGLE || profile == OS_GEOMETRY_POLYGON) {
        const double radialMin = verticalAxis ? std::min(startU, endU) : std::min(startV, endV);
        const double radialMax = verticalAxis ? std::max(startU, endU) : std::max(startV, endV);
        if (radialMin <= 0.0 && radialMax >= 0.0) {
            throw std::invalid_argument("旋转矩形轮廓必须位于旋转轴的一侧，不能跨越或接触旋转轴");
        }
    } else if (profile == OS_GEOMETRY_REGULAR_POLYGON || profile == OS_GEOMETRY_INSCRIBED_POLYGON) {
        if (sides < 3 || sides > 40) throw std::invalid_argument("多边形边数必须在 3 到 40 之间");
        double radius = std::hypot(endU - startU, endV - startV);
        double angle = std::atan2(endV - startV, endU - startU);
        if (profile == OS_GEOMETRY_INSCRIBED_POLYGON) {
            radius /= std::cos(kPi / sides);
            angle += kPi / sides;
        }
        double minimum = 1e100, maximum = -1e100;
        for (int32_t index = 0; index < sides; ++index) {
            const double theta = angle + index * 2.0 * kPi / sides;
            const double coordinate = verticalAxis ? startU + radius * std::cos(theta) : startV + radius * std::sin(theta);
            minimum = std::min(minimum, coordinate);
            maximum = std::max(maximum, coordinate);
        }
        checkMinMax(minimum, maximum, "旋转多边形轮廓必须位于旋转轴一侧");
    } else if (profile == OS_GEOMETRY_CIRCLE) {
        const double radius = std::hypot(endU - startU, endV - startV);
        const double centerDistance = std::abs(verticalAxis ? startU : startV);
        if (radius <= 1e-8 || centerDistance <= radius + 1e-8) {
            throw std::invalid_argument("旋转圆形轮廓必须与旋转轴保持间距");
        }
    } else if (profile == OS_GEOMETRY_ROTATED_RECTANGLE) {
        double minimum = 1e100, maximum = -1e100;
        for (int i = 0; i < 4; ++i) {
            const double coord = p[33 + i * 2 + (verticalAxis ? 0 : 1)];
            minimum = std::min(minimum, coord);
            maximum = std::max(maximum, coord);
        }
        checkMinMax(minimum, maximum, "旋转矩形轮廓必须位于旋转轴一侧");
    } else if (profile == OS_GEOMETRY_ELLIPSE) {
        const double centerCoord = verticalAxis ? startU : startV;
        const double majorR = p[35] > 0.0 ? p[35] : std::hypot(endU - startU, endV - startV);
        const double minorR = p[36] > 0.0 ? p[36] : std::hypot(p[33] - startU, p[34] - startV);
        const double maxExtent = std::max(majorR, minorR);
        checkMinMax(centerCoord - maxExtent, centerCoord + maxExtent, "旋转椭圆轮廓必须与旋转轴保持间距");
    } else if (profile == OS_GEOMETRY_SLOT) {
        const double half = p[3] * 0.5;
        const double sweep = p[35];
        double minimum = 1e100, maximum = -1e100;
        if (std::abs(sweep) < 1e-8) {
            const double a = verticalAxis ? startU : startV;
            const double b = verticalAxis ? endU : endV;
            minimum = std::min(a, b) - half;
            maximum = std::max(a, b) + half;
        } else {
            const double cx = p[33], cy = p[34];
            const double pathR = std::hypot(startU - cx, startV - cy);
            const double cCoord = verticalAxis ? cx : cy;
            minimum = cCoord - (pathR + half);
            maximum = cCoord + (pathR + half);
        }
        checkMinMax(minimum, maximum, "旋转槽口轮廓必须位于旋转轴一侧");
    } else if (profile == OS_GEOMETRY_COMPOSITE_LOOP) {
        const auto loops = parseCompositeLoops(p, count);
        double minimum = 1e100, maximum = -1e100;
        for (const auto &loop : loops) {
            for (const auto &seg : loop) {
                const double c0 = verticalAxis ? seg.x0 : seg.y0;
                const double c1 = verticalAxis ? seg.x1 : seg.y1;
                minimum = std::min(minimum, std::min(c0, c1));
                maximum = std::max(maximum, std::max(c0, c1));
                if (seg.kind == 1) {
                    const double dx = seg.x1 - seg.x0, dy = seg.y1 - seg.y0;
                    const double chord = std::hypot(dx, dy);
                    if (chord > 1e-10) {
                        const double mx = 0.5 * (seg.x0 + seg.x1), my = 0.5 * (seg.y0 + seg.y1);
                        const double h = seg.radius * std::cos(seg.sweep * 0.5) * (seg.sweep > 0.0 ? 1.0 : -1.0);
                        const double cx = mx + h * (-dy / chord);
                        const double cy = my + h * (dx / chord);
                        const double theta0 = std::atan2(seg.y0 - cy, seg.x0 - cx);
                        for (int k = 1; k < 16; ++k) {
                            const double th = theta0 + seg.sweep * k / 16.0;
                            const double coord = verticalAxis ? (cx + seg.radius * std::cos(th)) : (cy + seg.radius * std::sin(th));
                            minimum = std::min(minimum, coord);
                            maximum = std::max(maximum, coord);
                        }
                    }
                }
            }
        }
        checkMinMax(minimum, maximum, "旋转复合轮廓必须位于旋转轴一侧");
    }
}

TopoDS_Shape buildShape(int32_t plane, int32_t profile, int32_t polygonSides, double startU, double startV,
                        double endU, double endV, double depth) {
    const auto frame = frameFor(plane);
    const auto face = buildProfileFace(plane, profile, polygonSides, startU, startV, endU, endV);
    BRepPrimAPI_MakePrism prism(face, frame.extrusion * depth, Standard_True);
    prism.Build();
    if (!prism.IsDone() || prism.Shape().IsNull()) throw std::runtime_error("拉伸运算失败");
    return prism.Shape();
}

TopoDS_Shape buildRevolutionShape(int32_t plane, int32_t profile, int32_t polygonSides, double startU, double startV,
                                  double endU, double endV, int32_t axis, double angle = 2.0 * kPi) {
    if (axis != OS_GEOMETRY_REVOLUTION_HORIZONTAL && axis != OS_GEOMETRY_REVOLUTION_VERTICAL) {
        throw std::invalid_argument("未知旋转轴");
    }
    std::array<double, 33> tmp{};
    tmp[2] = profile;
    tmp[3] = polygonSides;
    tmp[4] = startU;
    tmp[5] = startV;
    tmp[6] = endU;
    tmp[7] = endV;
    validateRevolutionClearance(tmp.data(), tmp.size(), axis);

    const bool verticalAxis = (axis == OS_GEOMETRY_REVOLUTION_VERTICAL);
    const auto direction = verticalAxis ? planeVDirection(plane) : frameFor(plane).xDirection;
    const gp_Ax1 revolutionAxis(planePoint(plane, 0, 0), direction);
    const auto face = buildProfileFace(plane, profile, polygonSides, startU, startV, endU, endV);
    BRepPrimAPI_MakeRevol revolution(face, revolutionAxis, angle, Standard_True);
    revolution.Build();
    if (!revolution.IsDone() || revolution.Shape().IsNull()) throw std::runtime_error("旋转凸台运算失败");
    return revolution.Shape();
}

gp_Vec parameterDirection(const double *p) {
    if (p[20] != 0) return gp_Vec(p[30], p[31], p[32]);
    return frameFor(static_cast<int32_t>(p[1])).extrusion;
}

gp_Trsf parameterPlacement(const double *p) {
    gp_Trsf transform;
    if (p[20] != 0) {
        gp_Vec u(p[24], p[25], p[26]), v(p[27], p[28], p[29]), n(p[30], p[31], p[32]);
        if (std::abs(u.Magnitude() - 1) > 1e-6 || std::abs(v.Magnitude() - 1) > 1e-6 || std::abs(n.Magnitude() - 1) > 1e-6 ||
            std::abs(u.Dot(v)) > 1e-6 || std::abs(u.Dot(n)) > 1e-6 || std::abs(v.Dot(n)) > 1e-6) {
            throw std::invalid_argument("草图支撑坐标轴无效");
        }
        transform.SetValues(p[24], p[30], p[27], p[21],
                            p[25], p[31], p[28], p[22],
                            p[26], p[32], p[29], p[23]);
    }
    return transform;
}

TopoDS_Shape translated(const TopoDS_Shape &shape, const gp_Vec &offset) {
    gp_Trsf t;
    t.SetTranslation(offset);
    return BRepBuilderAPI_Transform(shape, t, Standard_True).Shape();
}

void ensureOutwardClosedSolid(TopoDS_Shape &shape) {
    GProp_GProps props;
    BRepGProp::VolumeProperties(shape, props);
    if (props.Mass() < 0.0) {
        shape.Reverse();
    }
}

TopoDS_Shape parameterShape(const double *p, size_t count, const TopoDS_Shape *base = nullptr, const double *baseParameters = nullptr) {
    for (size_t i = 0; i < 33; ++i) {
        if (!std::isfinite(p[i])) throw std::invalid_argument("特征参数必须为有限数值");
    }
    validateProfilePayloadSize(p, count);
    const auto plane = static_cast<int32_t>(p[20] != 0 ? OS_GEOMETRY_FRONT : p[1]);
    const auto profile = static_cast<int32_t>(p[2]), sides = static_cast<int32_t>(p[3]);
    const auto direction = parameterDirection(p);
    double offset = p[10];
    if (p[19] != 0 && baseParameters) {
        const double sign = baseParameters[11] != 0 ? -1 : 1;
        offset += sign * (baseParameters[12] != 0 ? baseParameters[8] / 2 : baseParameters[8]) + baseParameters[10];
    }

    if (p[0] == 1) {
        if (p[14] <= 0 || p[14] + p[15] > 360 + 1e-8 || p[15] < 0) {
            throw std::invalid_argument("旋转角度总和必须大于 0 且不超过 360°");
        }
        const int32_t revAxis = static_cast<int32_t>(p[13]);
        validateRevolutionClearance(p, count, revAxis);
        const double sign = p[11] != 0 ? -1 : 1;
        const double radians = sign * (p[14] + p[15]) * kPi / 180.0;
        const bool verticalAxis = (revAxis == OS_GEOMETRY_REVOLUTION_VERTICAL);
        const auto axisDirection = verticalAxis ? planeVDirection(plane) : frameFor(plane).xDirection;
        const gp_Ax1 revolutionAxis(planePoint(plane, 0, 0), axisDirection);
        TopoDS_Face face = buildFaceForParameters(p, count, plane);
        BRepPrimAPI_MakeRevol revolution(face, revolutionAxis, radians, Standard_True);
        revolution.Build();
        if (!revolution.IsDone() || revolution.Shape().IsNull()) throw std::runtime_error("旋转凸台运算失败");
        TopoDS_Shape shape = revolution.Shape();
        if (p[15] > 0) {
            gp_Trsf t;
            t.SetRotation(gp_Ax1(planePoint(plane, 0, 0), axisDirection), -sign * p[15] * kPi / 180.0);
            shape = BRepBuilderAPI_Transform(shape, t, Standard_True).Shape();
        }
        if (p[20] != 0) {
            shape = BRepBuilderAPI_Transform(shape, parameterPlacement(p), Standard_True).Shape();
            ensureOutwardClosedSolid(shape);
        }
        return translated(shape, direction * offset);
    } else if (p[0] == 0) {
        if (p[8] <= 0 || p[9] < 0 || p[16] < 0 || p[17] < 0) throw std::invalid_argument("深度／薄壁厚度无效");
        if (p[16] > 0 && (profile == OS_GEOMETRY_SLOT || profile == OS_GEOMETRY_ROTATED_RECTANGLE ||
                          profile == OS_GEOMETRY_ELLIPSE || profile == OS_GEOMETRY_COMPOSITE_LOOP)) {
            throw std::invalid_argument("当前轮廓类型暂不支持薄壁特征。");
        }
        const double sign = p[11] != 0 ? -1 : 1;
        double start = p[12] != 0 ? -p[8] / 2 : -p[9];
        double end = p[12] != 0 ? p[8] / 2 : p[8];
        auto placement = parameterPlacement(p);
        if (p[18] != 0) {
            if (!base) throw std::invalid_argument("完全贯穿仅适用于切除");
            Bnd_Box bounds;
            BRepBndLib::Add(*base, bounds);
            double x0, y0, z0, x1, y1, z1;
            bounds.Get(x0, y0, z0, x1, y1, z1);
            const gp_Pnt origin = p[20] != 0 ? gp_Pnt(p[21], p[22], p[23]) : gp_Pnt(0, 0, 0);
            double farthest = 0;
            for (double x : {x0, x1}) for (double y : {y0, y1}) for (double z : {z0, z1}) {
                const double along = gp_Vec(origin, gp_Pnt(x, y, z)).Dot(direction) * sign - offset * sign;
                farthest = std::max(farthest, along);
            }
            start = -1e-5;
            end = farthest + 1e-5;
            if (end <= 0) throw std::invalid_argument("贯穿方向未与实体相交，请反向");
        }
        TopoDS_Face face = buildFaceForParameters(p, count, plane);
        if (p[20] != 0) face = TopoDS::Face(BRepBuilderAPI_Transform(face, placement, Standard_True).Shape());
        face = TopoDS::Face(translated(face, direction * (offset + sign * start)));
        BRepPrimAPI_MakePrism prism(face, direction * (sign * (end - start)), Standard_True);
        prism.Build();
        if (!prism.IsDone()) throw std::runtime_error("参数化拉伸失败");
        TopoDS_Shape shape = prism.Shape();
        ensureOutwardClosedSolid(shape);
        if (p[16] > 0) {
            double inner[33];
            std::copy(p, p + 33, inner);
            inner[16] = 0;
            const double thickness = p[16];
            if (p[17] > 0) {
                if (p[18] != 0 || 2 * p[17] >= end - start - 1e-8) {
                    throw std::invalid_argument("封闭端面厚度超过可用深度或不能用于贯穿薄壁切除");
                }
                inner[8] = end - start - 2 * p[17];
                inner[9] = 0;
                inner[12] = 0;
                inner[10] = offset + sign * (start + p[17]);
                inner[19] = 0;
                inner[17] = 0;
            }
            if (profile == OS_GEOMETRY_RECTANGLE) {
                inner[4] = std::min(p[4], p[6]) + thickness;
                inner[6] = std::max(p[4], p[6]) - thickness;
                inner[5] = std::min(p[5], p[7]) + thickness;
                inner[7] = std::max(p[5], p[7]) - thickness;
                if (inner[6] <= inner[4] || inner[7] <= inner[5]) throw std::invalid_argument("薄壁厚度超过轮廓可用尺寸");
            } else if (profile == OS_GEOMETRY_CIRCLE || profile == OS_GEOMETRY_REGULAR_POLYGON || profile == OS_GEOMETRY_INSCRIBED_POLYGON) {
                const double oldRadius = std::hypot(p[6] - p[4], p[7] - p[5]);
                const double inset = profile == OS_GEOMETRY_REGULAR_POLYGON ? thickness / std::cos(kPi / sides) : thickness;
                const double radius = oldRadius - inset;
                if (radius <= 1e-8) throw std::invalid_argument("薄壁厚度超过轮廓半径");
                inner[6] = p[4] + (p[6] - p[4]) * radius / oldRadius;
                inner[7] = p[5] + (p[7] - p[5]) * radius / oldRadius;
            } else {
                throw std::invalid_argument("旧版非正多边形轮廓不支持薄壁，请重建为正多边形");
            }
            const auto inside = parameterShape(inner, 33, base, baseParameters);
            BRepAlgoAPI_Cut hollow(shape, inside);
            hollow.Build();
            if (!hollow.IsDone()) throw std::runtime_error("薄壁拉伸失败");
            shape = hollow.Shape();
        }
        return shape;
    } else {
        throw std::invalid_argument("未知特征类型");
    }
}

// ============================================================================
// Face provenance & history tracking
// ============================================================================

struct FaceTag {
    std::array<uint8_t, 16> feature_uuid{};
    int32_t role{99};
    int32_t sub_index{0};
};

using FaceTagMap = NCollection_DataMap<TopoDS_Shape, FaceTag, TopTools_ShapeMapHasher>;

enum class FaceRole : int32_t {
    StartCap = 0,
    EndCap = 1,
    SideWall = 2,
    RevolveStart = 3,
    RevolveEnd = 4,
    RevolveWall = 5,
    HoleWall = 6,
    HoleHead = 7,
    ImportedFace = 8,
    Unknown = 99
};

std::array<uint8_t, 16> uuidArray(const uint8_t *bytes) {
    std::array<uint8_t, 16> out{};
    if (bytes != nullptr) {
        std::memcpy(out.data(), bytes, 16);
    }
    return out;
}

void bindFaceTagsFromShape(const TopoDS_Shape &container, const FaceTag &tag, FaceTagMap &tags, bool overwrite = true) {
    for (TopExp_Explorer exp(container, TopAbs_FACE); exp.More(); exp.Next()) {
        const TopoDS_Shape &f = exp.Current();
        if (overwrite || !tags.IsBound(f)) {
            tags.Bind(f, tag);
        }
    }
}

FaceTagMap transformTags(const TopoDS_Shape &oldShape, BRepBuilderAPI_Transform &xform, const FaceTagMap &oldTags) {
    FaceTagMap newTags;
    TopTools_IndexedMapOfShape oldFaces;
    TopExp::MapShapes(oldShape, TopAbs_FACE, oldFaces);
    TopTools_IndexedMapOfShape newFaces;
    TopExp::MapShapes(xform.Shape(), TopAbs_FACE, newFaces);

    for (Standard_Integer i = 1; i <= oldFaces.Extent(); ++i) {
        const TopoDS_Shape &oldF = oldFaces(i);
        if (!oldTags.IsBound(oldF)) continue;
        const FaceTag tag = oldTags.Find(oldF);
        const TopTools_ListOfShape &mod = xform.Modified(oldF);
        if (!mod.IsEmpty()) {
            for (TopTools_ListIteratorOfListOfShape it(mod); it.More(); it.Next()) {
                bindFaceTagsFromShape(it.Value(), tag, newTags, false);
            }
        }
    }

    if (oldFaces.Extent() == newFaces.Extent()) {
        for (Standard_Integer i = 1; i <= newFaces.Extent(); ++i) {
            const TopoDS_Shape &newF = newFaces(i);
            const TopoDS_Shape &oldF = oldFaces(i);
            if (!newTags.IsBound(newF) && oldTags.IsBound(oldF)) {
                newTags.Bind(newF, oldTags.Find(oldF));
            }
        }
    }
    return newTags;
}

FaceTagMap propagateBooleanTags(BRepAlgoAPI_BooleanOperation &op,
                                const TopoDS_Shape &shapeA, const FaceTagMap &tagsA,
                                const TopoDS_Shape &shapeB, const FaceTagMap &tagsB,
                                const std::array<uint8_t, 16> &fallbackUuid) {
    FaceTagMap newTags;
    auto propagateFrom = [&](const TopoDS_Shape &src, const FaceTagMap &srcTags) {
        TopTools_IndexedMapOfShape srcFaces;
        TopExp::MapShapes(src, TopAbs_FACE, srcFaces);
        for (Standard_Integer i = 1; i <= srcFaces.Extent(); ++i) {
            const TopoDS_Shape &f = srcFaces(i);
            if (!srcTags.IsBound(f)) continue;
            if (op.IsDeleted(f)) continue;
            const FaceTag tag = srcTags.Find(f);
            const TopTools_ListOfShape &mod = op.Modified(f);
            if (mod.IsEmpty()) {
                if (!newTags.IsBound(f)) {
                    newTags.Bind(f, tag);
                }
            } else {
                for (TopTools_ListIteratorOfListOfShape it(mod); it.More(); it.Next()) {
                    bindFaceTagsFromShape(it.Value(), tag, newTags, false);
                }
            }
        }
    };

    propagateFrom(shapeA, tagsA);
    propagateFrom(shapeB, tagsB);

    TopTools_IndexedMapOfShape resultFaces;
    TopExp::MapShapes(op.Shape(), TopAbs_FACE, resultFaces);
    int32_t untaggedIdx = 0;
    for (Standard_Integer i = 1; i <= resultFaces.Extent(); ++i) {
        const TopoDS_Shape &rf = resultFaces(i);
        if (!newTags.IsBound(rf)) {
            newTags.Bind(rf, FaceTag{fallbackUuid, static_cast<int32_t>(FaceRole::Unknown), untaggedIdx++});
        }
    }
    return newTags;
}

TopoDS_Shape buildTaggedExtrusionShape(const double *p, size_t count,
                                       const std::array<uint8_t, 16> &featureUuid,
                                       const TopoDS_Shape *base, const double *baseParameters,
                                       FaceTagMap &outTags,
                                       bool isHoleDrill = false, int32_t holeIndex = 0) {
    for (size_t i = 0; i < 33; ++i) {
        if (!std::isfinite(p[i])) throw std::invalid_argument("特征参数必须为有限数值");
    }
    validateProfilePayloadSize(p, count);
    const auto plane = static_cast<int32_t>(p[20] != 0 ? OS_GEOMETRY_FRONT : p[1]);
    const auto profile = static_cast<int32_t>(p[2]);
    const auto sides = static_cast<int32_t>(p[3]);
    const auto direction = parameterDirection(p);

    if (p[8] <= 0 || p[9] < 0 || p[16] < 0 || p[17] < 0) throw std::invalid_argument("深度／薄壁厚度无效");
    if (p[16] > 0 && (profile == OS_GEOMETRY_SLOT || profile == OS_GEOMETRY_ROTATED_RECTANGLE ||
                      profile == OS_GEOMETRY_ELLIPSE || profile == OS_GEOMETRY_COMPOSITE_LOOP)) {
        throw std::invalid_argument("当前轮廓类型暂不支持薄壁特征。");
    }

    double offset = p[10];
    if (p[19] != 0 && baseParameters) {
        const double sign = baseParameters[11] != 0 ? -1 : 1;
        offset += sign * (baseParameters[12] != 0 ? baseParameters[8] / 2 : baseParameters[8]) + baseParameters[10];
    }

    const double sign = p[11] != 0 ? -1 : 1;
    double start = p[12] != 0 ? -p[8] / 2 : -p[9];
    double end = p[12] != 0 ? p[8] / 2 : p[8];
    auto placement = parameterPlacement(p);

    if (p[18] != 0) {
        if (!base || base->IsNull()) throw std::invalid_argument("完全贯穿仅适用于切除");
        Bnd_Box bounds;
        BRepBndLib::Add(*base, bounds);
        double x0, y0, z0, x1, y1, z1;
        bounds.Get(x0, y0, z0, x1, y1, z1);
        const gp_Pnt origin = p[20] != 0 ? gp_Pnt(p[21], p[22], p[23]) : gp_Pnt(0, 0, 0);
        double farthest = 0;
        for (double x : {x0, x1}) for (double y : {y0, y1}) for (double z : {z0, z1}) {
            const double along = gp_Vec(origin, gp_Pnt(x, y, z)).Dot(direction) * sign - offset * sign;
            farthest = std::max(farthest, along);
        }
        start = -1e-5;
        end = farthest + 1e-5;
        if (end <= 0) throw std::invalid_argument("贯穿方向未与实体相交，请反向");
    }

    TopoDS_Face face = buildFaceForParameters(p, count, plane);
    if (p[20] != 0) face = TopoDS::Face(BRepBuilderAPI_Transform(face, placement, Standard_True).Shape());
    face = TopoDS::Face(translated(face, direction * (offset + sign * start)));

    TopTools_IndexedMapOfShape profileEdges;
    TopExp::MapShapes(face, TopAbs_EDGE, profileEdges);

    BRepPrimAPI_MakePrism prism(face, direction * (sign * (end - start)), Standard_True);
    prism.Build();
    if (!prism.IsDone() || prism.Shape().IsNull()) throw std::runtime_error("参数化拉伸失败");
    TopoDS_Shape shape = prism.Shape();

    // Tag faces on prism.Shape()
    outTags.Clear();
    if (isHoleDrill) {
        bindFaceTagsFromShape(shape, FaceTag{featureUuid, static_cast<int32_t>(FaceRole::HoleWall), holeIndex}, outTags, true);
    } else {
        bindFaceTagsFromShape(prism.FirstShape(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::StartCap), 0}, outTags, true);
        bindFaceTagsFromShape(prism.LastShape(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::EndCap), 0}, outTags, true);
        for (Standard_Integer eIdx = 1; eIdx <= profileEdges.Extent(); ++eIdx) {
            const TopTools_ListOfShape &gen = prism.Generated(profileEdges(eIdx));
            for (TopTools_ListIteratorOfListOfShape it(gen); it.More(); it.Next()) {
                bindFaceTagsFromShape(it.Value(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::SideWall), static_cast<int32_t>(eIdx - 1)}, outTags, false);
            }
        }
        int32_t extraWall = static_cast<int32_t>(profileEdges.Extent());
        for (TopExp_Explorer exp(shape, TopAbs_FACE); exp.More(); exp.Next()) {
            if (!outTags.IsBound(exp.Current())) {
                outTags.Bind(exp.Current(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::SideWall), extraWall++});
            }
        }
    }

    ensureOutwardClosedSolid(shape);

    if (p[16] > 0) {
        double inner[33];
        std::copy(p, p + 33, inner);
        inner[16] = 0;
        const double thickness = p[16];
        if (p[17] > 0) {
            if (p[18] != 0 || 2 * p[17] >= end - start - 1e-8) {
                throw std::invalid_argument("封闭端面厚度超过可用深度或不能用于贯穿薄壁切除");
            }
            inner[8] = end - start - 2 * p[17];
            inner[9] = 0;
            inner[12] = 0;
            inner[10] = offset + sign * (start + p[17]);
            inner[19] = 0;
            inner[17] = 0;
        }
        if (profile == OS_GEOMETRY_RECTANGLE) {
            inner[4] = std::min(p[4], p[6]) + thickness;
            inner[6] = std::max(p[4], p[6]) - thickness;
            inner[5] = std::min(p[5], p[7]) + thickness;
            inner[7] = std::max(p[5], p[7]) - thickness;
            if (inner[6] <= inner[4] || inner[7] <= inner[5]) throw std::invalid_argument("薄壁厚度超过轮廓可用尺寸");
        } else if (profile == OS_GEOMETRY_CIRCLE || profile == OS_GEOMETRY_REGULAR_POLYGON || profile == OS_GEOMETRY_INSCRIBED_POLYGON) {
            const double oldRadius = std::hypot(p[6] - p[4], p[7] - p[5]);
            const double inset = profile == OS_GEOMETRY_REGULAR_POLYGON ? thickness / std::cos(kPi / sides) : thickness;
            const double radius = oldRadius - inset;
            if (radius <= 1e-8) throw std::invalid_argument("薄壁厚度超过轮廓半径");
            inner[6] = p[4] + (p[6] - p[4]) * radius / oldRadius;
            inner[7] = p[5] + (p[7] - p[5]) * radius / oldRadius;
        } else {
            throw std::invalid_argument("旧版非正多边形轮廓不支持薄壁，请重建为正多边形");
        }
        FaceTagMap innerTags;
        const auto inside = buildTaggedExtrusionShape(inner, 33, featureUuid, base, baseParameters, innerTags);
        BRepAlgoAPI_Cut hollow(shape, inside);
        hollow.Build();
        if (!hollow.IsDone() || hollow.Shape().IsNull()) throw std::runtime_error("薄壁拉伸失败");
        // Retag inner walls sequentially after outer walls.
        FaceTagMap innerRemapped;
        int32_t innerSub = 1000;
        for (TopExp_Explorer exp(inside, TopAbs_FACE); exp.More(); exp.Next()) {
            innerRemapped.Bind(exp.Current(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::SideWall), innerSub++});
        }
        outTags = propagateBooleanTags(hollow, shape, outTags, inside, innerRemapped, featureUuid);
        shape = hollow.Shape();
    }

    return shape;
}

TopoDS_Shape buildTaggedRevolutionShape(const double *p, size_t count,
                                        const std::array<uint8_t, 16> &featureUuid,
                                        const double *baseParameters,
                                        FaceTagMap &outTags) {
    for (size_t i = 0; i < 33; ++i) {
        if (!std::isfinite(p[i])) throw std::invalid_argument("特征参数必须为有限数值");
    }
    validateProfilePayloadSize(p, count);
    if (p[14] <= 0 || p[14] + p[15] > 360 + 1e-8 || p[15] < 0) {
        throw std::invalid_argument("旋转角度总和必须大于 0 且不超过 360°");
    }
    const auto plane = static_cast<int32_t>(p[20] != 0 ? OS_GEOMETRY_FRONT : p[1]);
    const int32_t revAxis = static_cast<int32_t>(p[13]);
    validateRevolutionClearance(p, count, revAxis);

    const auto direction = parameterDirection(p);
    double offset = p[10];
    if (p[19] != 0 && baseParameters) {
        const double sign = baseParameters[11] != 0 ? -1 : 1;
        offset += sign * (baseParameters[12] != 0 ? baseParameters[8] / 2 : baseParameters[8]) + baseParameters[10];
    }

    const double sign = p[11] != 0 ? -1 : 1;
    const double radians = sign * (p[14] + p[15]) * kPi / 180.0;
    const bool verticalAxis = (revAxis == OS_GEOMETRY_REVOLUTION_VERTICAL);
    const auto axisDirection = verticalAxis ? planeVDirection(plane) : frameFor(plane).xDirection;
    const gp_Ax1 revolutionAxis(planePoint(plane, 0, 0), axisDirection);

    TopoDS_Face face = buildFaceForParameters(p, count, plane);
    TopTools_IndexedMapOfShape profileEdges;
    TopExp::MapShapes(face, TopAbs_EDGE, profileEdges);

    BRepPrimAPI_MakeRevol revol(face, revolutionAxis, radians, Standard_True);
    revol.Build();
    if (!revol.IsDone() || revol.Shape().IsNull()) throw std::runtime_error("旋转运算失败");
    TopoDS_Shape shape = revol.Shape();

    outTags.Clear();
    if (std::abs(radians) < 2.0 * kPi - 1e-6) {
        bindFaceTagsFromShape(revol.FirstShape(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::RevolveStart), 0}, outTags, true);
        bindFaceTagsFromShape(revol.LastShape(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::RevolveEnd), 0}, outTags, true);
    }
    for (Standard_Integer eIdx = 1; eIdx <= profileEdges.Extent(); ++eIdx) {
        const TopTools_ListOfShape &gen = revol.Generated(profileEdges(eIdx));
        for (TopTools_ListIteratorOfListOfShape it(gen); it.More(); it.Next()) {
            bindFaceTagsFromShape(it.Value(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::RevolveWall), static_cast<int32_t>(eIdx - 1)}, outTags, false);
        }
    }
    int32_t extraWall = static_cast<int32_t>(profileEdges.Extent());
    for (TopExp_Explorer exp(shape, TopAbs_FACE); exp.More(); exp.Next()) {
        if (!outTags.IsBound(exp.Current())) {
            outTags.Bind(exp.Current(), FaceTag{featureUuid, static_cast<int32_t>(FaceRole::RevolveWall), extraWall++});
        }
    }

    if (p[15] > 0) {
        gp_Trsf t;
        t.SetRotation(gp_Ax1(planePoint(plane, 0, 0), axisDirection), -sign * p[15] * kPi / 180.0);
        BRepBuilderAPI_Transform xform(shape, t, Standard_True);
        outTags = transformTags(shape, xform, outTags);
        shape = xform.Shape();
    }
    if (p[20] != 0) {
        BRepBuilderAPI_Transform xform(shape, parameterPlacement(p), Standard_True);
        outTags = transformTags(shape, xform, outTags);
        shape = xform.Shape();
        ensureOutwardClosedSolid(shape);
    }
    if (std::abs(offset) > 1e-12) {
        gp_Trsf t;
        t.SetTranslation(direction * offset);
        BRepBuilderAPI_Transform xform(shape, t, Standard_True);
        outTags = transformTags(shape, xform, outTags);
        shape = xform.Shape();
    }
    return shape;
}

std::vector<OSFaceDescriptor> buildFaceDescriptors(const TopoDS_Shape &shape, const FaceTagMap &tags) {
    if (shape.IsNull()) return {};

    using TagKey = std::tuple<std::array<uint8_t, 16>, int32_t, int32_t>;
    std::map<TagKey, int32_t> counts;
    std::vector<FaceTag> orderedTags;

    uint32_t faceCount = 0;
    for (TopExp_Explorer exp(shape, TopAbs_FACE); exp.More(); exp.Next(), ++faceCount) {
        const TopoDS_Shape &f = exp.Current();
        FaceTag tag;
        if (tags.IsBound(f)) {
            tag = tags.Find(f);
        } else {
            tag.role = static_cast<int32_t>(FaceRole::Unknown);
            tag.sub_index = static_cast<int32_t>(faceCount);
        }
        orderedTags.push_back(tag);
        counts[{tag.feature_uuid, tag.role, tag.sub_index}] += 1;
    }

    std::vector<OSFaceDescriptor> descriptors;
    descriptors.reserve(faceCount);
    uint32_t faceId = 0;
    for (TopExp_Explorer exp(shape, TopAbs_FACE); exp.More(); exp.Next(), ++faceId) {
        const TopoDS_Face face = TopoDS::Face(exp.Current());
        const FaceTag &tag = orderedTags[faceId];
        OSFaceDescriptor desc{};
        desc.face_id = faceId;
        std::memcpy(desc.feature_uuid, tag.feature_uuid.data(), 16);
        desc.role = tag.role;
        desc.sub_index = tag.sub_index;
        desc.split_count = counts[{tag.feature_uuid, tag.role, tag.sub_index}];

        GProp_GProps props;
        BRepGProp::SurfaceProperties(face, props);
        desc.area = std::abs(props.Mass());
        const gp_Pnt center = props.CentreOfMass();
        desc.centroid[0] = center.X();
        desc.centroid[1] = center.Y();
        desc.centroid[2] = center.Z();

        BRepAdaptor_Surface surf(face);
        gp_Pln pln;
        bool isPlanar = false;
        if (surf.GetType() == GeomAbs_Plane) {
            pln = surf.Plane();
            isPlanar = true;
        } else {
            BRepLib_FindSurface finder(face, 1e-5, Standard_True);
            if (finder.Found()) {
                Handle(Geom_Plane) foundPlane = Handle(Geom_Plane)::DownCast(finder.Surface());
                if (!foundPlane.IsNull()) {
                    pln = foundPlane->Pln();
                    isPlanar = true;
                }
            }
        }

        if (isPlanar) {
            desc.is_planar = 1;
            const gp_Pnt loc = pln.Location();
            const gp_Dir xDir = pln.XAxis().Direction();
            gp_Dir yDir = pln.YAxis().Direction();
            gp_Dir nDir = pln.Axis().Direction();
            if (face.Orientation() == TopAbs_REVERSED) {
                nDir.Reverse();
                yDir.Reverse();
            }
            desc.origin[0] = loc.X();
            desc.origin[1] = loc.Y();
            desc.origin[2] = loc.Z();
            desc.u[0] = xDir.X();
            desc.u[1] = xDir.Y();
            desc.u[2] = xDir.Z();
            desc.v[0] = yDir.X();
            desc.v[1] = yDir.Y();
            desc.v[2] = yDir.Z();
            desc.normal[0] = nDir.X();
            desc.normal[1] = nDir.Y();
            desc.normal[2] = nDir.Z();
        } else {
            desc.is_planar = 0;
            const double uMid = 0.5 * (surf.FirstUParameter() + surf.LastUParameter());
            const double vMid = 0.5 * (surf.FirstVParameter() + surf.LastVParameter());
            gp_Pnt p;
            gp_Vec du, dv;
            surf.D1(uMid, vMid, p, du, dv);
            desc.origin[0] = p.X();
            desc.origin[1] = p.Y();
            desc.origin[2] = p.Z();
            gp_Vec n = du.Crossed(dv);
            if (n.SquareMagnitude() > 1e-24) {
                n.Normalize();
                if (face.Orientation() == TopAbs_REVERSED) n.Reverse();
                desc.normal[0] = n.X();
                desc.normal[1] = n.Y();
                desc.normal[2] = n.Z();
            }
        }
        descriptors.push_back(desc);
    }
    return descriptors;
}

void resolveSupportIntoParams(const OSFaceRefInput &ref,
                            const std::vector<OSFaceDescriptor> &descriptors,
                            std::vector<double> &params,
                            size_t stride,
                            size_t count,
                            int32_t &outStatusCode,
                            std::string &outError) {
    std::vector<const OSFaceDescriptor *> matches;
    for (const auto &d : descriptors) {
        if (std::memcmp(d.feature_uuid, ref.feature_uuid, 16) == 0 &&
            d.role == ref.role && d.sub_index == ref.sub_index) {
            matches.push_back(&d);
        }
    }
    if (matches.empty()) {
        outStatusCode = 2;
        outError = "草图支撑面已丢失，请检查前序特征或重新指定支撑面。";
        return;
    }
    int32_t maxSplit = static_cast<int32_t>(matches.size());
    for (const auto *m : matches) {
        maxSplit = std::max(maxSplit, m->split_count);
    }
    if (matches.size() != 1 || maxSplit > 1) {
        outStatusCode = 3;
        outError = "草图支撑面已被后续特征分裂，请重新指定支撑面。";
        return;
    }
    const OSFaceDescriptor &desc = *matches[0];
    if (desc.is_planar == 0) {
        outStatusCode = 4;
        outError = "草图支撑面在重建后已不再是平面，无法在其上更新草图。";
        return;
    }

    for (size_t offset = 0; offset + 33 <= count; offset += stride) {
        double *p = params.data() + offset;
        gp_Vec n(desc.normal[0], desc.normal[1], desc.normal[2]);
        if (n.Magnitude() <= 1e-12) {
            outStatusCode = 4;
            outError = "草图支撑面法向无效。";
            return;
        }
        n.Normalize();

        gp_Vec origU(p[24], p[25], p[26]);
        gp_Vec origV(p[27], p[28], p[29]);
        gp_Vec origN(p[30], p[31], p[32]);
        if (p[20] != 0 && origN.Magnitude() > 1e-12 && n.Dot(origN) < 0.0) {
            n.Reverse();
        }

        gp_Vec faceOrigin(desc.origin[0], desc.origin[1], desc.origin[2]);
        const double d = n.Dot(faceOrigin);
        const gp_Vec updatedOrigin = n * d;

        gp_Vec projectedU = origU - n * origU.Dot(n);
        gp_Vec newU;
        if (p[20] != 0 && projectedU.Magnitude() > 1e-9) {
            newU = projectedU.Normalized();
        } else {
            const double angle = std::atan2(n.X(), n.Y());
            const gp_Vec candidate(std::cos(angle), -std::sin(angle), 0.0);
            const gp_Vec ortho = candidate - n * candidate.Dot(n);
            if (ortho.Magnitude() > 1e-9) {
                newU = ortho.Normalized();
            } else {
                const gp_Vec axis = std::abs(n.X()) < 0.9 ? gp_Vec(1, 0, 0) : gp_Vec(0, 1, 0);
                newU = axis.Crossed(n).Normalized();
            }
        }

        double handedness = 1.0;
        if (p[20] != 0) {
            const gp_Vec origCross = origU.Crossed(origN);
            if (origV.Magnitude() > 1e-12 && origCross.Magnitude() > 1e-12 && origCross.Dot(origV) < 0.0) {
                handedness = -1.0;
            }
        }
        const gp_Vec newV = (newU.Crossed(n) * handedness).Normalized();

        p[20] = 1.0;
        p[21] = updatedOrigin.X();
        p[22] = updatedOrigin.Y();
        p[23] = updatedOrigin.Z();
        p[24] = newU.X();
        p[25] = newU.Y();
        p[26] = newU.Z();
        p[27] = newV.X();
        p[28] = newV.Y();
        p[29] = newV.Z();
        p[30] = n.X();
        p[31] = n.Y();
        p[32] = n.Z();
    }

    outStatusCode = 0;
}

void appendEdges(const TopoDS_Shape &shape, double deflection, std::vector<double> &positions, std::vector<uint32_t> *edgeIds = nullptr) {
    TopTools_IndexedMapOfShape edges;
    TopExp::MapShapes(shape, TopAbs_EDGE, edges);
    for (Standard_Integer edgeIndex = 1; edgeIndex <= edges.Extent(); ++edgeIndex) {
        const auto edge = TopoDS::Edge(edges(edgeIndex));
        BRepAdaptor_Curve curve(edge);
        GCPnts_QuasiUniformDeflection discretizer(curve, deflection);
        if (!discretizer.IsDone() || discretizer.NbPoints() < 2) continue;
        for (Standard_Integer index = 1; index < discretizer.NbPoints(); ++index) {
            const auto first = curve.Value(discretizer.Parameter(index));
            const auto second = curve.Value(discretizer.Parameter(index + 1));
            positions.insert(positions.end(), {first.X(), first.Y(), first.Z(), second.X(), second.Y(), second.Z()});
            if (edgeIds) edgeIds->push_back(static_cast<uint32_t>(edgeIndex));
        }
    }
}

void appendTriangles(const TopoDS_Shape &shape, std::vector<double> &positions,
                     std::vector<double> &normals, std::vector<uint32_t> &indices, std::vector<uint32_t> *faceIds = nullptr) {
    uint32_t faceId = 0;
    for (TopExp_Explorer explorer(shape, TopAbs_FACE); explorer.More(); explorer.Next(), ++faceId) {
        const auto face = TopoDS::Face(explorer.Current());
        TopLoc_Location location;
        const auto triangulation = BRep_Tool::Triangulation(face, location);
        if (triangulation.IsNull()) continue;

        BRepAdaptor_Surface surface(face);
        for (Standard_Integer index = 1; index <= triangulation->NbTriangles(); ++index) {
            Standard_Integer first, second, third;
            triangulation->Triangle(index).Get(first, second, third);
            if (face.Orientation() == TopAbs_REVERSED) std::swap(second, third);

            gp_Pnt points[3] = {
                triangulation->Node(first).Transformed(location.Transformation()),
                triangulation->Node(second).Transformed(location.Transformation()),
                triangulation->Node(third).Transformed(location.Transformation())
            };
            gp_Vec normal(points[0], points[1]);
            normal = normal.Crossed(gp_Vec(points[0], points[2]));
            if (normal.SquareMagnitude() <= 1e-24) continue;
            normal.Normalize();
            if (faceIds) faceIds->push_back(faceId);

            const Standard_Integer nodes[3] = {first, second, third};
            for (int corner = 0; corner < 3; ++corner) {
                const auto &point = points[corner];
                gp_Vec vertexNormal = normal;
                if (triangulation->HasUVNodes()) {
                    const auto uv = triangulation->UVNode(nodes[corner]);
                    gp_Pnt evaluated;
                    gp_Vec du, dv;
                    surface.D1(uv.X(), uv.Y(), evaluated, du, dv);
                    auto candidate = du.Crossed(dv);
                    if (candidate.SquareMagnitude() > 1e-24) {
                        candidate.Normalize();
                        if (face.Orientation() == TopAbs_REVERSED) candidate.Reverse();
                        vertexNormal = candidate;
                    }
                }
                positions.insert(positions.end(), {point.X(), point.Y(), point.Z()});
                normals.insert(normals.end(), {vertexNormal.X(), vertexNormal.Y(), vertexNormal.Z()});
                indices.push_back(static_cast<uint32_t>(indices.size()));
            }
        }
    }
}

template <typename T>
T *copyBuffer(const std::vector<T> &source) {
    if (source.empty()) return nullptr;
    auto *destination = static_cast<T *>(std::malloc(source.size() * sizeof(T)));
    if (destination == nullptr) throw std::bad_alloc();
    std::memcpy(destination, source.data(), source.size() * sizeof(T));
    return destination;
}

void tessellateShapeToMesh(const TopoDS_Shape &shape, double deflection, OSGeometryMesh *output) {
    if (shape.IsNull()) return;
    GProp_GProps properties;
    BRepGProp::VolumeProperties(shape, properties);
    const double volume = std::abs(properties.Mass());

    BRepMesh_IncrementalMesh mesher(shape, deflection, Standard_False, 0.25, Standard_True);
    if (!mesher.IsDone()) throw std::runtime_error("特征网格化失败");

    std::vector<double> positions, normals, edges;
    std::vector<uint32_t> indices, faceIds, edgeIds;
    appendTriangles(shape, positions, normals, indices, &faceIds);
    appendEdges(shape, deflection, edges, &edgeIds);

    TopTools_IndexedMapOfShape vertices;
    TopExp::MapShapes(shape, TopAbs_VERTEX, vertices);
    std::vector<double> vertexPositions;
    vertexPositions.reserve(static_cast<size_t>(vertices.Extent()) * 3);
    for (Standard_Integer i = 1; i <= vertices.Extent(); ++i) {
        const auto point = BRep_Tool::Pnt(TopoDS::Vertex(vertices(i)));
        vertexPositions.insert(vertexPositions.end(), {point.X(), point.Y(), point.Z()});
    }

    output->positions = copyBuffer(positions);
    output->normals = copyBuffer(normals);
    output->indices = copyBuffer(indices);
    output->edge_positions = copyBuffer(edges);
    output->edge_ids = copyBuffer(edgeIds);
    output->triangle_face_ids = copyBuffer(faceIds);
    output->vertex_positions = copyBuffer(vertexPositions);
    output->topology_vertex_count = static_cast<size_t>(vertices.Extent());
    output->vertex_count = positions.size() / 3;
    output->index_count = indices.size();
    output->edge_vertex_count = edges.size() / 3;
    output->volume = std::isfinite(volume) ? volume : 0.0;
}

TopoDS_Shape deserializeBRepBytes(const uint8_t *bytes, size_t size) {
    if (!bytes || size == 0) {
        throw std::invalid_argument("导入的 B-Rep 数据为空");
    }
    std::string buffer(reinterpret_cast<const char *>(bytes), size);
    std::istringstream stream(buffer, std::ios::binary);
    TopoDS_Shape shape;
    BRep_Builder builder;
    BRepTools::Read(shape, stream, builder);
    if (shape.IsNull()) {
        throw std::runtime_error("无法解析存储的 B-Rep 实体数据");
    }
    return shape;
}

void evaluateHistoryCore(const OSHistoryStep *steps, size_t stepCount,
                         const uint8_t * const *importedBreps, const size_t *importedBrepSizes,
                         const uint8_t *importedUuids16, size_t importedCount,
                         TopoDS_Shape &accumulatedShape,
                         FaceTagMap &accTags,
                         std::vector<OSFeatureStepStatus> &statuses,
                         int32_t &failedIndex) {
    failedIndex = -1;
    statuses.clear();
    statuses.resize(stepCount);
    for (size_t i = 0; i < stepCount; ++i) {
        std::memcpy(statuses[i].feature_uuid, steps[i].feature_uuid, 16);
        statuses[i].status_code = 0;
        statuses[i].error_message[0] = '\0';
    }

    accumulatedShape.Nullify();
    accTags.Clear();

    if (importedCount > 0) {
        if (!importedBreps || !importedBrepSizes || !importedUuids16) {
            throw std::invalid_argument("导入实体缓冲区参数无效");
        }
        if (importedCount == 1) {
            accumulatedShape = deserializeBRepBytes(importedBreps[0], importedBrepSizes[0]);
            const auto uid = uuidArray(importedUuids16);
            int32_t faceIdx = 0;
            for (TopExp_Explorer exp(accumulatedShape, TopAbs_FACE); exp.More(); exp.Next(), ++faceIdx) {
                accTags.Bind(exp.Current(), FaceTag{uid, static_cast<int32_t>(FaceRole::ImportedFace), faceIdx});
            }
        } else {
            BRep_Builder builder;
            TopoDS_Compound compound;
            builder.MakeCompound(compound);
            for (size_t idx = 0; idx < importedCount; ++idx) {
                const TopoDS_Shape body = deserializeBRepBytes(importedBreps[idx], importedBrepSizes[idx]);
                builder.Add(compound, body);
                const auto uid = uuidArray(importedUuids16 + idx * 16);
                int32_t faceIdx = 0;
                for (TopExp_Explorer exp(body, TopAbs_FACE); exp.More(); exp.Next(), ++faceIdx) {
                    accTags.Bind(exp.Current(), FaceTag{uid, static_cast<int32_t>(FaceRole::ImportedFace), faceIdx});
                }
            }
            accumulatedShape = compound;
        }
    }

    bool hasBaseParams = false;
    std::vector<double> firstBaseParams;

    auto applyCut = [&](const TopoDS_Shape &cutter, const FaceTagMap &cutterTags, const std::array<uint8_t, 16> &stepUuid) {
        if (accumulatedShape.IsNull()) {
            throw std::invalid_argument("切除前没有可用的基体实体");
        }
        GProp_GProps before;
        BRepGProp::VolumeProperties(accumulatedShape, before);
        BRepAlgoAPI_Cut cut(accumulatedShape, cutter);
        cut.Build();
        if (!cut.IsDone() || cut.Shape().IsNull()) {
            throw std::runtime_error("特征切除失败");
        }
        GProp_GProps after;
        BRepGProp::VolumeProperties(cut.Shape(), after);
        if (std::abs(after.Mass()) <= 1e-9 || std::abs(after.Mass()) >= std::abs(before.Mass()) - 1e-9) {
            throw std::invalid_argument("切除必须与实体相交且不能移除整个实体");
        }
        accTags = propagateBooleanTags(cut, accumulatedShape, accTags, cutter, cutterTags, stepUuid);
        accumulatedShape = cut.Shape();
    };

    auto applyFuse = [&](const TopoDS_Shape &tool, const FaceTagMap &toolTags, const std::array<uint8_t, 16> &stepUuid) {
        if (accumulatedShape.IsNull()) {
            accumulatedShape = tool;
            accTags = toolTags;
            return;
        }
        BRepAlgoAPI_Fuse fuse(accumulatedShape, tool);
        fuse.Build();
        if (!fuse.IsDone() || fuse.Shape().IsNull()) {
            throw std::runtime_error("凸台合并失败");
        }
        accTags = propagateBooleanTags(fuse, accumulatedShape, accTags, tool, toolTags, stepUuid);
        accumulatedShape = fuse.Shape();
    };

    for (size_t k = 0; k < stepCount; ++k) {
        const OSHistoryStep &step = steps[k];
        const auto stepUuid = uuidArray(step.feature_uuid);

        if (step.suppressed != 0) {
            statuses[k].status_code = 1;
            continue;
        }

        try {
            // Prepare mutable copy of parameters for support_ref resolution.
            std::vector<double> paramsCopy;
            if (step.params && step.param_count > 0) {
                paramsCopy.assign(step.params, step.params + step.param_count);
            }
            std::vector<double> holeParamsCopy;
            if (step.hole_params && step.hole_param_count > 0) {
                holeParamsCopy.assign(step.hole_params, step.hole_params + step.hole_param_count);
            }

            if (step.has_support_ref != 0) {
                if (accumulatedShape.IsNull()) {
                    statuses[k].status_code = 2;
                    setError(statuses[k].error_message, sizeof(statuses[k].error_message),
                             "草图支撑面已丢失，请检查前序特征或重新指定支撑面。");
                    failedIndex = static_cast<int32_t>(k);
                    break;
                }
                const auto descriptors = buildFaceDescriptors(accumulatedShape, accTags);
                int32_t resStatus = 0;
                std::string resError;
                if (step.kind == 4) {
                    if (holeParamsCopy.empty() || holeParamsCopy.size() % 37 != 0) {
                        throw std::invalid_argument("孔向导参数无效");
                    }
                    resolveSupportIntoParams(step.support_ref, descriptors, holeParamsCopy, 37, holeParamsCopy.size(), resStatus, resError);
                } else {
                    if (paramsCopy.size() < 33) {
                        throw std::invalid_argument("特征参数长度无效");
                    }
                    resolveSupportIntoParams(step.support_ref, descriptors, paramsCopy, paramsCopy.size(), paramsCopy.size(), resStatus, resError);
                }
                if (resStatus != 0) {
                    statuses[k].status_code = resStatus;
                    setError(statuses[k].error_message, sizeof(statuses[k].error_message), resError.c_str());
                    failedIndex = static_cast<int32_t>(k);
                    break;
                }
            }

            if (step.kind == 0) { // bossExtrude
                if (paramsCopy.size() < 33) throw std::invalid_argument("拉伸凸台参数无效");
                FaceTagMap toolTags;
                const TopoDS_Shape tool = buildTaggedExtrusionShape(paramsCopy.data(), paramsCopy.size(), stepUuid,
                                                                    accumulatedShape.IsNull() ? nullptr : &accumulatedShape,
                                                                    hasBaseParams ? firstBaseParams.data() : nullptr,
                                                                    toolTags);
                if (!hasBaseParams) {
                    firstBaseParams = paramsCopy;
                    hasBaseParams = true;
                }
                applyFuse(tool, toolTags, stepUuid);
            } else if (step.kind == 1) { // bossRevolve
                if (paramsCopy.size() < 33) throw std::invalid_argument("旋转凸台参数无效");
                FaceTagMap toolTags;
                const TopoDS_Shape tool = buildTaggedRevolutionShape(paramsCopy.data(), paramsCopy.size(), stepUuid,
                                                                     hasBaseParams ? firstBaseParams.data() : nullptr,
                                                                     toolTags);
                if (!hasBaseParams) {
                    firstBaseParams = paramsCopy;
                    hasBaseParams = true;
                }
                applyFuse(tool, toolTags, stepUuid);
            } else if (step.kind == 2) { // cutExtrude
                if (paramsCopy.size() < 33) throw std::invalid_argument("拉伸切除参数无效");
                FaceTagMap toolTags;
                const TopoDS_Shape tool = buildTaggedExtrusionShape(paramsCopy.data(), paramsCopy.size(), stepUuid,
                                                                    accumulatedShape.IsNull() ? nullptr : &accumulatedShape,
                                                                    hasBaseParams ? firstBaseParams.data() : nullptr,
                                                                    toolTags);
                applyCut(tool, toolTags, stepUuid);
            } else if (step.kind == 3) { // cutRevolve
                if (paramsCopy.size() < 33) throw std::invalid_argument("旋转切除参数无效");
                FaceTagMap toolTags;
                const TopoDS_Shape tool = buildTaggedRevolutionShape(paramsCopy.data(), paramsCopy.size(), stepUuid,
                                                                     hasBaseParams ? firstBaseParams.data() : nullptr,
                                                                     toolTags);
                applyCut(tool, toolTags, stepUuid);
            } else if (step.kind == 4) { // holeWizard
                if (accumulatedShape.IsNull()) throw std::invalid_argument("异型孔向导前没有可用的基体实体");
                if (holeParamsCopy.empty() || holeParamsCopy.size() % 37 != 0) throw std::invalid_argument("孔位置参数无效");
                const size_t holeCount = holeParamsCopy.size() / 37;
                for (size_t h = 0; h < holeCount; ++h) {
                    const double *hp = holeParamsCopy.data() + h * 37;
                    FaceTagMap drillTags;
                    const TopoDS_Shape drill = buildTaggedExtrusionShape(hp, 33, stepUuid, &accumulatedShape,
                                                                         hasBaseParams ? firstBaseParams.data() : nullptr,
                                                                         drillTags, true, static_cast<int32_t>(h));
                    applyCut(drill, drillTags, stepUuid);

                    if (hp[33] == 1) {
                        if (!std::isfinite(hp[34]) || hp[34] <= 2.0 * std::hypot(hp[6] - hp[4], hp[7] - hp[5]) ||
                            !std::isfinite(hp[35]) || hp[35] <= 0.0) {
                            throw std::invalid_argument("沉头孔尺寸无效");
                        }
                        double head[33];
                        std::copy(hp, hp + 33, head);
                        head[6] = head[4] + hp[34] / 2.0;
                        head[7] = head[5];
                        head[8] = hp[35];
                        head[18] = 0.0;
                        FaceTagMap headTags;
                        const TopoDS_Shape headShape = buildTaggedExtrusionShape(head, 33, stepUuid, &accumulatedShape,
                                                                                 hasBaseParams ? firstBaseParams.data() : nullptr,
                                                                                 headTags, true, static_cast<int32_t>(h));
                        bindFaceTagsFromShape(headShape, FaceTag{stepUuid, static_cast<int32_t>(FaceRole::HoleHead), static_cast<int32_t>(h)}, headTags, true);
                        applyCut(headShape, headTags, stepUuid);
                    } else if (hp[33] == 2) {
                        const double smallR = std::hypot(hp[6] - hp[4], hp[7] - hp[5]);
                        const double largeR = hp[34] / 2.0;
                        if (!std::isfinite(largeR) || largeR <= smallR || !std::isfinite(hp[36]) || hp[36] <= 0.0 || hp[36] >= 180.0) {
                            throw std::invalid_argument("锥形沉头尺寸无效");
                        }
                        const double height = (largeR - smallR) / std::tan(hp[36] * kPi / 360.0);
                        gp_Pnt center = planePoint(hp[20] != 0 ? OS_GEOMETRY_FRONT : static_cast<int32_t>(hp[1]), hp[4], hp[5]);
                        if (hp[20] != 0) center.Transform(parameterPlacement(hp));
                        const auto dir = parameterDirection(hp) * (hp[11] != 0 ? -1.0 : 1.0);
                        center.Translate(parameterDirection(hp) * hp[10]);
                        const TopoDS_Shape cone = BRepPrimAPI_MakeCone(gp_Ax2(center, gp_Dir(dir)), largeR, smallR, height).Shape();
                        FaceTagMap headTags;
                        bindFaceTagsFromShape(cone, FaceTag{stepUuid, static_cast<int32_t>(FaceRole::HoleHead), static_cast<int32_t>(h)}, headTags, true);
                        applyCut(cone, headTags, stepUuid);
                    } else if (hp[33] != 0) {
                        throw std::invalid_argument("未知孔类型");
                    }
                }
            } else if (step.kind == 5) { // linearPattern
                if (accumulatedShape.IsNull()) throw std::invalid_argument("线性阵列前没有可用的实体");
                const double *pp = step.pattern_params;
                const size_t pc = step.pattern_param_count;
                if (!pp || (pc != 3 && pc != 8) || !std::isfinite(pp[2]) || pp[2] <= 0.0 ||
                    pp[1] < 2.0 || pp[1] > 50.0 || pp[0] < 0.0 || pp[0] > 2.0) {
                    throw std::invalid_argument("阵列参数无效");
                }
                const int secondCount = (pc == 8) ? static_cast<int>(pp[5]) : 1;
                if (pc == 8 && (secondCount < 1 || secondCount > 50 || pp[1] * secondCount > 250.0 ||
                                !std::isfinite(pp[6]) || pp[6] <= 0.0 || pp[4] < 0.0 || pp[4] > 2.0 ||
                                (secondCount > 1 && pp[0] == pp[4]))) {
                    throw std::invalid_argument("第二方向阵列参数无效");
                }

                BRep_Builder builder;
                TopoDS_Compound compound;
                builder.MakeCompound(compound);
                FaceTagMap patternTags;
                int instanceIdx = 0;

                for (int j = 0; j < secondCount; ++j) {
                    for (int i = 0; i < static_cast<int>(pp[1]); ++i, ++instanceIdx) {
                        if (i == 0 && j == 0) {
                            builder.Add(compound, accumulatedShape);
                            for (TopExp_Explorer exp(accumulatedShape, TopAbs_FACE); exp.More(); exp.Next()) {
                                const TopoDS_Shape &f = exp.Current();
                                if (accTags.IsBound(f)) {
                                    patternTags.Bind(f, accTags.Find(f));
                                }
                            }
                        } else {
                            const double primary = i * pp[2] * (pc == 8 ? pp[3] : 1.0);
                            const double secondary = (pc == 8) ? j * pp[6] * pp[7] : 0.0;
                            gp_Vec offsetVec(pp[0] == 0 ? primary : 0.0, pp[0] == 1 ? primary : 0.0, pp[0] == 2 ? primary : 0.0);
                            if (pc == 8) {
                                offsetVec += gp_Vec(pp[4] == 0 ? secondary : 0.0, pp[4] == 1 ? secondary : 0.0, pp[4] == 2 ? secondary : 0.0);
                            }
                            gp_Trsf trsf;
                            trsf.SetTranslation(offsetVec);
                            BRepBuilderAPI_Transform xform(accumulatedShape, trsf, Standard_True);
                            const TopoDS_Shape instShape = xform.Shape();
                            builder.Add(compound, instShape);

                            FaceTagMap instTags = transformTags(accumulatedShape, xform, accTags);
                            int32_t fIdx = 0;
                            for (TopExp_Explorer exp(instShape, TopAbs_FACE); exp.More(); exp.Next(), ++fIdx) {
                                const TopoDS_Shape &f = exp.Current();
                                int32_t role = static_cast<int32_t>(FaceRole::SideWall);
                                if (instTags.IsBound(f)) role = instTags.Find(f).role;
                                patternTags.Bind(f, FaceTag{stepUuid, role, instanceIdx * 10000 + fIdx});
                            }
                        }
                    }
                }
                accumulatedShape = compound;
                accTags = std::move(patternTags);
            } else {
                throw std::invalid_argument("未知特征步骤类型");
            }

            if (!BRepCheck_Analyzer(accumulatedShape, Standard_True).IsValid()) {
                throw std::runtime_error("特征结果未通过拓扑有效性检查");
            }
        } catch (const Standard_Failure &failure) {
            statuses[k].status_code = 5;
            setError(statuses[k].error_message, sizeof(statuses[k].error_message), failure.GetMessageString());
            failedIndex = static_cast<int32_t>(k);
            break;
        } catch (const std::exception &failure) {
            statuses[k].status_code = 5;
            setError(statuses[k].error_message, sizeof(statuses[k].error_message), failure.what());
            failedIndex = static_cast<int32_t>(k);
            break;
        } catch (...) {
            statuses[k].status_code = 5;
            setError(statuses[k].error_message, sizeof(statuses[k].error_message), "特征构建未知错误");
            failedIndex = static_cast<int32_t>(k);
            break;
        }
    }
}

} // namespace

// ============================================================================
// Internal helpers shared with GeometryDataExchange.cpp
// ============================================================================

namespace opensolid_internal {

void setErrorMessage(char *buffer, size_t capacity, const char *message) {
    setError(buffer, capacity, message);
}

bool evaluateHistoryToShape(
    const OSHistoryStep *steps, size_t stepCount,
    const uint8_t * const *importedBreps, const size_t *importedBrepSizes,
    const uint8_t *importedUuids16, size_t importedCount,
    TopoDS_Shape &outShape,
    char *errorMessage, size_t errorCapacity, int32_t *failedStep) {
    try {
        FaceTagMap tags;
        std::vector<OSFeatureStepStatus> statuses;
        int32_t failedIndex = -1;
        evaluateHistoryCore(steps, stepCount, importedBreps, importedBrepSizes, importedUuids16, importedCount,
                            outShape, tags, statuses, failedIndex);
        if (failedIndex >= 0) {
            if (failedStep) *failedStep = failedIndex;
            const char *msg = statuses[static_cast<size_t>(failedIndex)].error_message;
            setError(errorMessage, errorCapacity, msg[0] != '\0' ? msg : "特征历史构建失败");
            return false;
        }
        if (outShape.IsNull()) {
            setError(errorMessage, errorCapacity,
                     "STEP/IGES 导出需要精确 B-Rep 实体；当前文档仅包含三角网格，请导出为 STL/OBJ/3MF。");
            return false;
        }
        return true;
    } catch (const Standard_Failure &failure) {
        setError(errorMessage, errorCapacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        setError(errorMessage, errorCapacity, failure.what());
    } catch (...) {
        setError(errorMessage, errorCapacity, "历史特征求值未知错误");
    }
    return false;
}

void tessellateImportedShape(
    const TopoDS_Shape &shape,
    double linearDeflection,
    const uint8_t *importedUuid16,
    OSGeometryMesh *outMesh,
    OSFaceDescriptor **outDescriptors,
    size_t *outDescriptorCount) {
    FaceTagMap tags;
    if (importedUuid16 != nullptr) {
        const auto uid = uuidArray(importedUuid16);
        int32_t faceIdx = 0;
        for (TopExp_Explorer exp(shape, TopAbs_FACE); exp.More(); exp.Next(), ++faceIdx) {
            tags.Bind(exp.Current(), FaceTag{uid, static_cast<int32_t>(FaceRole::ImportedFace), faceIdx});
        }
    }
    tessellateShapeToMesh(shape, linearDeflection, outMesh);
    if (outDescriptors != nullptr && outDescriptorCount != nullptr) {
        const auto descs = buildFaceDescriptors(shape, tags);
        *outDescriptors = copyBuffer(descs);
        *outDescriptorCount = descs.size();
    }
}

} // namespace opensolid_internal

// ============================================================================
// Public C ABI Functions
// ============================================================================

extern "C" int32_t os_geometry_evaluate_history(
    const OSHistoryStep *steps, size_t step_count,
    const uint8_t * const *imported_breps, const size_t *imported_brep_sizes,
    const uint8_t *imported_uuids_16, size_t imported_count,
    double linear_deflection,
    OSFeatureEvaluationResult *output, char *error_message, size_t error_capacity) {
    if (!output) {
        setError(error_message, error_capacity, "输出结构体为空");
        return 1;
    }
    *output = {};
    output->failed_feature_index = -1;

    try {
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0.0) {
            throw std::invalid_argument("网格精度参数无效");
        }
        if (step_count > 0 && !steps) {
            throw std::invalid_argument("特征历史步骤数组为空");
        }

        TopoDS_Shape shape;
        FaceTagMap tags;
        std::vector<OSFeatureStepStatus> statuses;
        int32_t failedIndex = -1;

        evaluateHistoryCore(steps, step_count, imported_breps, imported_brep_sizes, imported_uuids_16, imported_count,
                            shape, tags, statuses, failedIndex);

        if (!shape.IsNull()) {
            tessellateShapeToMesh(shape, linear_deflection, &output->mesh);
            const auto descs = buildFaceDescriptors(shape, tags);
            output->face_descriptors = copyBuffer(descs);
            output->face_descriptor_count = descs.size();
        }
        output->step_statuses = copyBuffer(statuses);
        output->step_count = statuses.size();
        output->failed_feature_index = failedIndex;
        return 0;
    } catch (const Standard_Failure &failure) {
        setError(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        setError(error_message, error_capacity, failure.what());
    } catch (...) {
        setError(error_message, error_capacity, "参数化历史特征未知错误");
    }
    os_geometry_evaluation_free(output);
    return 1;
}

extern "C" void os_geometry_evaluation_free(OSFeatureEvaluationResult *result) {
    if (!result) return;
    os_geometry_mesh_free(&result->mesh);
    std::free(result->face_descriptors);
    std::free(result->step_statuses);
    *result = {};
    result->failed_feature_index = -1;
}

extern "C" int32_t os_geometry_build_features(const double *baseParameters, size_t baseCount,
    const double *modifier, size_t modifierCount, int32_t modifierKind, double deflection,
    OSGeometryMesh *output, char *error, size_t capacity) {
    if (!output) { setError(error, capacity, "网格输出为空"); return 1; }
    *output = {};
    try {
        if (!baseParameters || !std::isfinite(deflection) || deflection <= 0) {
            throw std::invalid_argument("特征参数或精度无效");
        }
        validateProfilePayloadSize(baseParameters, baseCount);
        const auto base = parameterShape(baseParameters, baseCount);
        auto shape = base;
        auto applyCut = [&](const TopoDS_Shape &cutter) {
            GProp_GProps before; BRepGProp::VolumeProperties(shape, before);
            BRepAlgoAPI_Cut cut(shape, cutter); cut.Build();
            if (!cut.IsDone() || cut.Shape().IsNull()) throw std::runtime_error("特征切除失败");
            GProp_GProps after; BRepGProp::VolumeProperties(cut.Shape(), after);
            if (std::abs(after.Mass()) <= 1e-9 || std::abs(after.Mass()) >= std::abs(before.Mass()) - 1e-9) {
                throw std::invalid_argument("切除必须与实体相交且不能移除整个实体");
            }
            shape = cut.Shape();
        };
        std::function<void(const double *, size_t, int32_t)> applyModifier;
        applyModifier = [&](const double *mod, size_t modCount, int32_t modKind) {
            if (modKind == 4) {
                if (!mod) throw std::invalid_argument("特征历史为空");
                size_t cursor = 0;
                while (cursor < modCount) {
                    if (modCount - cursor < 2) throw std::invalid_argument("特征历史格式无效");
                    const auto kind = static_cast<int32_t>(mod[cursor]);
                    const double countValue = mod[cursor + 1];
                    if (!std::isfinite(countValue) || countValue < 0 || countValue > modCount - cursor - 2 ||
                        countValue != std::floor(countValue) || kind < 1 || kind > 5 || kind == 4) {
                        throw std::invalid_argument("特征历史记录无效");
                    }
                    const auto count = static_cast<size_t>(countValue);
                    applyModifier(mod + cursor + 2, count, kind);
                    cursor += count + 2;
                }
            } else if (modKind == 5) {
                if (!mod) throw std::invalid_argument("追加凸台参数无效");
                validateProfilePayloadSize(mod, modCount);
                BRepAlgoAPI_Fuse fuse(shape, parameterShape(mod, modCount)); fuse.Build();
                if (!fuse.IsDone() || fuse.Shape().IsNull()) throw std::runtime_error("凸台合并失败");
                shape = fuse.Shape();
            } else if (modKind == 1) {
                if (!mod) throw std::invalid_argument("切除参数无效");
                validateProfilePayloadSize(mod, modCount);
                applyCut(parameterShape(mod, modCount, &shape, baseParameters));
            } else if (modKind == 2) {
                if (!mod || (modCount != 3 && modCount != 8) || !std::isfinite(mod[2]) || mod[2] <= 0 ||
                    mod[1] < 2 || mod[1] > 50 || mod[0] < 0 || mod[0] > 2) {
                    throw std::invalid_argument("阵列参数无效");
                }
                const int secondCount = modCount == 8 ? static_cast<int>(mod[5]) : 1;
                if (modCount == 8 && (secondCount < 1 || secondCount > 50 || mod[1] * secondCount > 250 ||
                                      !std::isfinite(mod[6]) || mod[6] <= 0 || mod[4] < 0 || mod[4] > 2 ||
                                      (secondCount > 1 && mod[0] == mod[4]))) {
                    throw std::invalid_argument("第二方向阵列参数无效");
                }
                BRep_Builder builder; TopoDS_Compound compound; builder.MakeCompound(compound);
                for (int j = 0; j < secondCount; ++j) for (int i = 0; i < static_cast<int>(mod[1]); ++i) {
                    const double primary = i * mod[2] * (modCount == 8 ? mod[3] : 1);
                    const double secondary = modCount == 8 ? j * mod[6] * mod[7] : 0;
                    gp_Vec step(mod[0] == 0 ? primary : 0, mod[0] == 1 ? primary : 0, mod[0] == 2 ? primary : 0);
                    if (modCount == 8) step += gp_Vec(mod[4] == 0 ? secondary : 0, mod[4] == 1 ? secondary : 0, mod[4] == 2 ? secondary : 0);
                    builder.Add(compound, translated(base, step));
                }
                shape = compound;
            } else if (modKind == 3) {
                if (!mod || modCount == 0 || modCount % 37 != 0) throw std::invalid_argument("孔位置参数无效");
                for (size_t index = 0; index < modCount; index += 37) {
                    const double *p = mod + index;
                    applyCut(parameterShape(p, 33, &base, baseParameters));
                    if (p[33] == 1) {
                        if (!std::isfinite(p[34]) || p[34] <= 2 * std::hypot(p[6] - p[4], p[7] - p[5]) ||
                            !std::isfinite(p[35]) || p[35] <= 0) {
                            throw std::invalid_argument("沉头孔尺寸无效");
                        }
                        double head[33]; std::copy(p, p + 33, head);
                        head[6] = head[4] + p[34] / 2; head[7] = head[5]; head[8] = p[35]; head[18] = 0;
                        applyCut(parameterShape(head, 33, &base, baseParameters));
                    } else if (p[33] == 2) {
                        const double small = std::hypot(p[6] - p[4], p[7] - p[5]), large = p[34] / 2;
                        if (!std::isfinite(large) || large <= small || !std::isfinite(p[36]) || p[36] <= 0 || p[36] >= 180) {
                            throw std::invalid_argument("锥形沉头尺寸无效");
                        }
                        const double height = (large - small) / std::tan(p[36] * kPi / 360.0);
                        gp_Pnt center = planePoint(p[20] != 0 ? OS_GEOMETRY_FRONT : static_cast<int32_t>(p[1]), p[4], p[5]);
                        if (p[20] != 0) center.Transform(parameterPlacement(p));
                        const auto direction = parameterDirection(p) * (p[11] != 0 ? -1 : 1);
                        center.Translate(parameterDirection(p) * p[10]);
                        const auto cone = BRepPrimAPI_MakeCone(gp_Ax2(center, gp_Dir(direction)), large, small, height).Shape();
                        applyCut(cone);
                    } else if (p[33] != 0) {
                        throw std::invalid_argument("未知孔类型");
                    }
                }
            } else if (modKind != 0) {
                throw std::invalid_argument("未知修改特征");
            }
        };
        applyModifier(modifier, modifierCount, modifierKind);
        if (!BRepCheck_Analyzer(shape, Standard_True).IsValid()) throw std::runtime_error("特征结果未通过拓扑有效性检查");
        GProp_GProps properties; BRepGProp::VolumeProperties(shape, properties);
        const double volume = std::abs(properties.Mass());
        if (!std::isfinite(volume) || volume <= 0) throw std::runtime_error("特征体积无效");
        tessellateShapeToMesh(shape, deflection, output);
        output->volume = volume;
        return 0;
    } catch (const Standard_Failure &failure) { setError(error, capacity, failure.GetMessageString()); }
      catch (const std::exception &failure) { setError(error, capacity, failure.what()); }
      catch (...) { setError(error, capacity, "参数化特征未知错误"); }
    os_geometry_mesh_free(output);
    return 1;
}

extern "C" int32_t os_geometry_build_extrusion(
    int32_t plane, int32_t profile, int32_t polygon_sides, double start_u, double start_v, double end_u, double end_v,
    double depth, double linear_deflection, OSGeometryMesh *output,
    char *error_message, size_t error_capacity) {
    if (output == nullptr) {
        setError(error_message, error_capacity, "网格输出参数为空");
        return 1;
    }
    *output = {};

    try {
        if (!std::isfinite(depth) || depth <= 0) throw std::invalid_argument("拉伸深度必须是有限正数");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0) throw std::invalid_argument("网格精度参数无效");
        const auto shape = buildShape(plane, profile, polygon_sides, start_u, start_v, end_u, end_v, depth);
        if (!BRepCheck_Analyzer(shape, Standard_True).IsValid()) throw std::runtime_error("OCCT 返回的实体未通过拓扑有效性检查");

        GProp_GProps properties;
        BRepGProp::VolumeProperties(shape, properties);
        const double volume = std::abs(properties.Mass());
        if (!std::isfinite(volume) || volume <= 0) throw std::runtime_error("拉伸结果体积无效");

        BRepMesh_IncrementalMesh mesher(shape, linear_deflection, Standard_False, 0.25, Standard_True);
        if (!mesher.IsDone()) throw std::runtime_error("实体三角网格化失败");

        std::vector<double> positions;
        std::vector<double> normals;
        std::vector<uint32_t> indices;
        std::vector<double> edgePositions;
        appendTriangles(shape, positions, normals, indices);
        appendEdges(shape, linear_deflection, edgePositions);
        if (indices.empty()) throw std::runtime_error("实体没有可显示的三角网格");

        output->positions = copyBuffer(positions);
        output->normals = copyBuffer(normals);
        output->indices = copyBuffer(indices);
        output->edge_positions = copyBuffer(edgePositions);
        output->vertex_count = positions.size() / 3;
        output->index_count = indices.size();
        output->edge_vertex_count = edgePositions.size() / 3;
        output->volume = volume;
        return 0;
    } catch (const Standard_Failure &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.what());
    } catch (...) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, "OCCT 几何运算发生未知错误");
    }
    return 1;
}

extern "C" int32_t os_geometry_build_revolution(
    int32_t plane, int32_t profile, int32_t polygon_sides, double start_u, double start_v, double end_u, double end_v,
    int32_t axis, double linear_deflection, OSGeometryMesh *output,
    char *error_message, size_t error_capacity) {
    if (output == nullptr) {
        setError(error_message, error_capacity, "网格输出参数为空");
        return 1;
    }
    *output = {};

    try {
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0) {
            throw std::invalid_argument("网格精度参数无效");
        }
        const auto shape = buildRevolutionShape(plane, profile, polygon_sides, start_u, start_v, end_u, end_v, axis);
        if (!BRepCheck_Analyzer(shape, Standard_True).IsValid()) {
            throw std::runtime_error("OCCT 返回的旋转实体未通过拓扑有效性检查");
        }

        GProp_GProps properties;
        BRepGProp::VolumeProperties(shape, properties);
        const double volume = std::abs(properties.Mass());
        if (!std::isfinite(volume) || volume <= 0) throw std::runtime_error("旋转结果体积无效");

        BRepMesh_IncrementalMesh mesher(shape, linear_deflection, Standard_False, 0.25, Standard_True);
        if (!mesher.IsDone()) throw std::runtime_error("旋转实体三角网格化失败");

        std::vector<double> positions;
        std::vector<double> normals;
        std::vector<uint32_t> indices;
        std::vector<double> edgePositions;
        appendTriangles(shape, positions, normals, indices);
        appendEdges(shape, linear_deflection, edgePositions);
        if (indices.empty()) throw std::runtime_error("旋转结果没有可显示的三角网格");

        output->positions = copyBuffer(positions);
        output->normals = copyBuffer(normals);
        output->indices = copyBuffer(indices);
        output->edge_positions = copyBuffer(edgePositions);
        output->vertex_count = positions.size() / 3;
        output->index_count = indices.size();
        output->edge_vertex_count = edgePositions.size() / 3;
        output->volume = volume;
        return 0;
    } catch (const Standard_Failure &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.what());
    } catch (...) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, "OCCT 旋转运算发生未知错误");
    }
    return 1;
}

extern "C" int32_t os_geometry_build_cut_extrusion(
    int32_t plane,
    int32_t base_profile,
    int32_t base_polygon_sides,
    double base_start_u,
    double base_start_v,
    double base_end_u,
    double base_end_v,
    double base_depth,
    int32_t cut_profile,
    int32_t cut_polygon_sides,
    double cut_start_u,
    double cut_start_v,
    double cut_end_u,
    double cut_end_v,
    double cut_depth,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity) {
    if (output == nullptr) {
        setError(error_message, error_capacity, "网格输出参数为空");
        return 1;
    }
    *output = {};

    try {
        if (!std::isfinite(base_depth) || base_depth <= 0) throw std::invalid_argument("基体拉伸深度必须是有限正数");
        if (!std::isfinite(cut_depth) || cut_depth <= 0) throw std::invalid_argument("切除深度必须是有限正数");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0) throw std::invalid_argument("网格精度参数无效");

        const auto frame = frameFor(plane);
        const auto base = buildShape(plane, base_profile, base_polygon_sides, base_start_u, base_start_v, base_end_u, base_end_v, base_depth);
        const auto cutterAtSketchPlane = buildShape(plane, cut_profile, cut_polygon_sides, cut_start_u, cut_start_v,
                                                    cut_end_u, cut_end_v, cut_depth);
        gp_Trsf placement;
        placement.SetTranslation(frame.extrusion * (base_depth - cut_depth));
        const auto cutter = BRepBuilderAPI_Transform(cutterAtSketchPlane, placement, Standard_True).Shape();

        BRepAlgoAPI_Cut booleanCut(base, cutter);
        booleanCut.Build();
        if (!booleanCut.IsDone() || booleanCut.Shape().IsNull()) throw std::runtime_error("OCCT 拉伸切除运算失败");
        const auto shape = booleanCut.Shape();
        if (!BRepCheck_Analyzer(shape, Standard_True).IsValid()) throw std::runtime_error("OCCT 返回的切除结果未通过拓扑有效性检查");

        GProp_GProps baseProperties;
        GProp_GProps resultProperties;
        BRepGProp::VolumeProperties(base, baseProperties);
        BRepGProp::VolumeProperties(shape, resultProperties);
        const double baseVolume = std::abs(baseProperties.Mass());
        const double volume = std::abs(resultProperties.Mass());
        if (!std::isfinite(volume) || volume <= 0 || volume >= baseVolume - 1e-9) {
            throw std::invalid_argument("切除轮廓必须与实体相交，且不得移除整个实体");
        }

        BRepMesh_IncrementalMesh mesher(shape, linear_deflection, Standard_False, 0.25, Standard_True);
        if (!mesher.IsDone()) throw std::runtime_error("切除结果三角网格化失败");

        std::vector<double> positions;
        std::vector<double> normals;
        std::vector<uint32_t> indices;
        std::vector<double> edgePositions;
        appendTriangles(shape, positions, normals, indices);
        appendEdges(shape, linear_deflection, edgePositions);
        if (indices.empty()) throw std::runtime_error("切除结果没有可显示的三角网格");

        output->positions = copyBuffer(positions);
        output->normals = copyBuffer(normals);
        output->indices = copyBuffer(indices);
        output->edge_positions = copyBuffer(edgePositions);
        output->vertex_count = positions.size() / 3;
        output->index_count = indices.size();
        output->edge_vertex_count = edgePositions.size() / 3;
        output->volume = volume;
        return 0;
    } catch (const Standard_Failure &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.what());
    } catch (...) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, "OCCT 拉伸切除发生未知错误");
    }
    return 1;
}

extern "C" int32_t os_geometry_build_revolved_cut(
    int32_t plane,
    int32_t base_profile,
    int32_t base_polygon_sides,
    double base_start_u,
    double base_start_v,
    double base_end_u,
    double base_end_v,
    double base_depth,
    int32_t cut_profile,
    int32_t cut_polygon_sides,
    double cut_start_u,
    double cut_start_v,
    double cut_end_u,
    double cut_end_v,
    int32_t axis,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity) {
    if (output == nullptr) {
        setError(error_message, error_capacity, "网格输出参数为空");
        return 1;
    }
    *output = {};

    try {
        if (!std::isfinite(base_depth) || base_depth <= 0) throw std::invalid_argument("基体拉伸深度必须是有限正数");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0) throw std::invalid_argument("网格精度参数无效");
        const auto base = buildShape(plane, base_profile, base_polygon_sides,
                                     base_start_u, base_start_v, base_end_u, base_end_v, base_depth);
        const auto cutter = buildRevolutionShape(plane, cut_profile, cut_polygon_sides,
                                                 cut_start_u, cut_start_v, cut_end_u, cut_end_v, axis);
        BRepAlgoAPI_Cut booleanCut(base, cutter);
        booleanCut.Build();
        if (!booleanCut.IsDone() || booleanCut.Shape().IsNull()) throw std::runtime_error("OCCT 旋转切除运算失败");
        const auto shape = booleanCut.Shape();
        if (!BRepCheck_Analyzer(shape, Standard_True).IsValid()) throw std::runtime_error("OCCT 返回的旋转切除结果未通过拓扑有效性检查");

        GProp_GProps baseProperties;
        GProp_GProps resultProperties;
        BRepGProp::VolumeProperties(base, baseProperties);
        BRepGProp::VolumeProperties(shape, resultProperties);
        const double baseVolume = std::abs(baseProperties.Mass());
        const double volume = std::abs(resultProperties.Mass());
        if (!std::isfinite(volume) || volume <= 0 || volume >= baseVolume - 1e-9) {
            throw std::invalid_argument("旋转切除轮廓必须与实体相交，且不得移除整个实体");
        }

        BRepMesh_IncrementalMesh mesher(shape, linear_deflection, Standard_False, 0.25, Standard_True);
        if (!mesher.IsDone()) throw std::runtime_error("旋转切除结果三角网格化失败");
        std::vector<double> positions;
        std::vector<double> normals;
        std::vector<uint32_t> indices;
        std::vector<double> edgePositions;
        appendTriangles(shape, positions, normals, indices);
        appendEdges(shape, linear_deflection, edgePositions);
        if (indices.empty()) throw std::runtime_error("旋转切除结果没有可显示的三角网格");

        output->positions = copyBuffer(positions);
        output->normals = copyBuffer(normals);
        output->indices = copyBuffer(indices);
        output->edge_positions = copyBuffer(edgePositions);
        output->vertex_count = positions.size() / 3;
        output->index_count = indices.size();
        output->edge_vertex_count = edgePositions.size() / 3;
        output->volume = volume;
        return 0;
    } catch (const Standard_Failure &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.what());
    } catch (...) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, "OCCT 旋转切除发生未知错误");
    }
    return 1;
}

extern "C" int32_t os_geometry_build_linear_pattern(
    int32_t plane,
    int32_t profile,
    int32_t polygon_sides,
    double start_u,
    double start_v,
    double end_u,
    double end_v,
    double depth,
    int32_t axis,
    int32_t instance_count,
    double spacing,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity) {
    if (output == nullptr) {
        setError(error_message, error_capacity, "网格输出参数为空");
        return 1;
    }
    *output = {};

    try {
        if (!std::isfinite(depth) || depth <= 0) throw std::invalid_argument("基体拉伸深度必须是有限正数");
        if (axis < OS_GEOMETRY_AXIS_X || axis > OS_GEOMETRY_AXIS_Z) throw std::invalid_argument("未知线性阵列方向");
        if (instance_count < 2 || instance_count > 50) throw std::invalid_argument("阵列数量必须在 2 到 50 之间");
        if (!std::isfinite(spacing) || spacing <= 0) throw std::invalid_argument("阵列间距必须是有限正数");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0) throw std::invalid_argument("网格精度参数无效");

        const auto base = buildShape(plane, profile, polygon_sides, start_u, start_v, end_u, end_v, depth);
        BRep_Builder compoundBuilder;
        TopoDS_Compound compound;
        compoundBuilder.MakeCompound(compound);
        for (int32_t index = 0; index < instance_count; ++index) {
            gp_Vec translation(0, 0, 0);
            translation.SetCoord(axis == OS_GEOMETRY_AXIS_X ? spacing * index : 0,
                                 axis == OS_GEOMETRY_AXIS_Y ? spacing * index : 0,
                                 axis == OS_GEOMETRY_AXIS_Z ? spacing * index : 0);
            gp_Trsf placement;
            placement.SetTranslation(translation);
            const auto instance = BRepBuilderAPI_Transform(base, placement, Standard_True).Shape();
            compoundBuilder.Add(compound, instance);
        }

        if (!BRepCheck_Analyzer(compound, Standard_True).IsValid()) throw std::runtime_error("OCCT 返回的线性阵列未通过拓扑有效性检查");
        GProp_GProps properties;
        BRepGProp::VolumeProperties(compound, properties);
        const double volume = std::abs(properties.Mass());
        if (!std::isfinite(volume) || volume <= 0) throw std::runtime_error("线性阵列结果体积无效");

        BRepMesh_IncrementalMesh mesher(compound, linear_deflection, Standard_False, 0.25, Standard_True);
        if (!mesher.IsDone()) throw std::runtime_error("线性阵列三角网格化失败");
        std::vector<double> positions;
        std::vector<double> normals;
        std::vector<uint32_t> indices;
        std::vector<double> edgePositions;
        appendTriangles(compound, positions, normals, indices);
        appendEdges(compound, linear_deflection, edgePositions);
        if (indices.empty()) throw std::runtime_error("线性阵列结果没有可显示的三角网格");

        output->positions = copyBuffer(positions);
        output->normals = copyBuffer(normals);
        output->indices = copyBuffer(indices);
        output->edge_positions = copyBuffer(edgePositions);
        output->vertex_count = positions.size() / 3;
        output->index_count = indices.size();
        output->edge_vertex_count = edgePositions.size() / 3;
        output->volume = volume;
        return 0;
    } catch (const Standard_Failure &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, failure.what());
    } catch (...) {
        os_geometry_mesh_free(output);
        setError(error_message, error_capacity, "OCCT 线性阵列发生未知错误");
    }
    return 1;
}

extern "C" void os_geometry_mesh_free(OSGeometryMesh *mesh) {
    if (mesh == nullptr) return;
    std::free(mesh->positions);
    std::free(mesh->normals);
    std::free(mesh->indices);
    std::free(mesh->edge_positions);
    std::free(mesh->triangle_face_ids);
    std::free(mesh->vertex_positions);
    std::free(mesh->edge_ids);
    *mesh = {};
}

extern "C" const char *os_geometry_version(void) {
    return "OCCT 7.9.3";
}
