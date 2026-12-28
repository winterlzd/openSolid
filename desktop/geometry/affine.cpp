#include "operations.hpp"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepBuilderAPI_GTransform.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepTools_ReShape.hxx>
#include <BRep_Builder.hxx>
#include <BRep_Tool.hxx>
#include <Geom_Plane.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_MapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Iterator.hxx>
#include <TopoDS_Vertex.hxx>
#include <gp_Ax3.hxx>
#include <gp_GTrsf.hxx>
#include <gp_Vec.hxx>

#include <stdexcept>

namespace opensolid_desktop {

// GTransform converts *all* supports to B-splines. A diagonal affine map
// preserves a plane and a straight edge exactly. Restore those definitions
// using the original topology and OCCT's modification history. Inferring a
// plane from the flatness of a sampled patch would also flatten shallow
// curved walls and select the wrong face in subsequent operations.
TopoDS_Shape stretchBody(const TopoDS_Shape &solid, const gp_GTrsf &stretch) {
    BRepBuilderAPI_GTransform mapped(solid, stretch, Standard_True);
    if (!mapped.IsDone() || mapped.Shape().IsNull())
        throw std::invalid_argument("非等比缩放失败");

    TopTools_MapOfShape planes, lines, seen;
    for (TopExp_Explorer it(solid, TopAbs_FACE); it.More(); it.Next()) {
        const auto &face = TopoDS::Face(it.Current());
        if (BRepAdaptor_Surface(face).GetType() != GeomAbs_Plane) continue;
        for (const auto &image : mapped.Modified(face)) {
            if (image.ShapeType() == TopAbs_FACE) planes.Add(image);
        }
    }
    if (planes.IsEmpty()) return mapped.Shape();
    for (TopExp_Explorer it(solid, TopAbs_EDGE); it.More(); it.Next()) {
        const auto &edge = TopoDS::Edge(it.Current());
        if (!seen.Add(edge) || BRep_Tool::Degenerated(edge) ||
            BRepAdaptor_Curve(edge).GetType() != GeomAbs_Line) continue;
        for (const auto &image : mapped.Modified(edge)) {
            if (image.ShapeType() == TopAbs_EDGE) lines.Add(image);
        }
    }
    // Keep transformed p-curves on every edge incident to a curved face.
    // Planar faces can derive their p-curves directly from the 3D boundary.
    for (TopExp_Explorer it(mapped.Shape(), TopAbs_FACE); it.More(); it.Next()) {
        if (planes.Contains(it.Current())) continue;
        for (TopExp_Explorer e(it.Current(), TopAbs_EDGE); e.More(); e.Next()) lines.Remove(e.Current());
    }
    Handle(BRepTools_ReShape) boundary = new BRepTools_ReShape();
    for (TopExp_Explorer it(mapped.Shape(), TopAbs_EDGE); it.More(); it.Next()) {
        if (!lines.Remove(it.Current())) continue;
        auto edge = TopoDS::Edge(it.Current());
        edge.Orientation(TopAbs_FORWARD);
        TopoDS_Vertex start, end;
        TopExp::Vertices(edge, start, end);
        if (start.IsNull() || end.IsNull() || start.IsSame(end))
            throw std::invalid_argument("缩放后的直边缺少独立端点");
        BRepBuilderAPI_MakeEdge straight(start, end);
        if (!straight.IsDone()) throw std::invalid_argument("无法恢复缩放直边");
        boundary->Replace(edge, straight.Edge());
    }

    BRep_Builder builder;
    Handle(BRepTools_ReShape) faces = new BRepTools_ReShape();
    for (TopExp_Explorer it(mapped.Shape(), TopAbs_FACE); it.More(); it.Next()) {
        if (!planes.Remove(it.Current())) continue;
        auto face = TopoDS::Face(it.Current());
        face.Orientation(TopAbs_FORWARD);
        // D1 is the exact oriented frame of the transformed affine plane,
        // including the face location. The U,V axes may no longer be square.
        BRepAdaptor_Surface surface(face);
        gp_Pnt origin;
        gp_Vec u, v;
        surface.D1((surface.FirstUParameter()+surface.LastUParameter())*.5,
                   (surface.FirstVParameter()+surface.LastVParameter())*.5, origin, u, v);
        const gp_Ax3 frame(origin, gp_Dir(u.Crossed(v)), gp_Dir(u));
        TopoDS_Face restored;
        builder.MakeFace(restored, new Geom_Plane(frame), BRep_Tool::Tolerance(face));
        // Reuse mapped vertices, the outer wire, every inner wire and all
        // shared edges. ReShape preserves incidence and shell orientation.
        for (TopoDS_Iterator child(face); child.More(); child.Next())
            builder.Add(restored, boundary->Apply(child.Value()));
        faces->Replace(face, restored);
    }

    const auto result = faces->Apply(mapped.Shape());
    if (result.IsNull() || !BRepCheck_Analyzer(result, Standard_True).IsValid())
        throw std::invalid_argument("非等比缩放后解析面或边的拓扑无效");
    return result;
}

} // namespace opensolid_desktop
