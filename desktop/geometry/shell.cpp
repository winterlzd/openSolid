#include "operations.hpp"

#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepOffset_MakeOffset.hxx>
#include <TopExp.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Face.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Pln.hxx>
#include <gp_Vec.hxx>

#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr double tolerance = 1.e-6;

TopoDS_Shape singleSolid(const TopoDS_Shape &shape, const char *message) {
    TopTools_IndexedMapOfShape solids;
    if (!shape.IsNull()) TopExp::MapShapes(shape, TopAbs_SOLID, solids);
    if (solids.Extent() != 1) throw std::invalid_argument(message);
    return solids(1);
}

struct FacePlane {
    int index;
    gp_Pln plane;
    gp_Dir normal;
};

struct RoundWall {
    int index;
    gp_Cylinder cylinder;
    double sign;
};

bool sameCylinder(const gp_Cylinder &c, const gp_Pnt &onAxis, const gp_Dir &axis, double radius) {
    return std::abs(c.Radius()-radius)<=tolerance &&
           c.Axis().Direction().IsParallel(axis,1.e-7) &&
           gp_Vec(onAxis,c.Location()).Crossed(gp_Vec(axis)).Magnitude()<=tolerance;
}

// Cylinder axes are unoriented. Reject coaxial portions with the same
// radius, including a wall split into several faces by another feature.
int findCylinder(const std::vector<RoundWall> &walls,const double *p) {
    const gp_Pnt origin(p[0],p[1],p[2]);
    const gp_Dir axis(p[3],p[4],p[5]);
    int match=0;
    for (const auto &wall:walls) {
        if (!sameCylinder(wall.cylinder,origin,axis,p[7])) continue;
        if (match) throw std::invalid_argument("抽壳圆柱面有多处同轴同径匹配，请检查分裂面");
        match=wall.index;
    }
    if (!match) throw std::invalid_argument("找不到抽壳所选的圆柱壁");
    return match;
}

// A selector identifies an oriented plane, not an index in either modeller.
// Reject split/copied coplanar faces rather than guessing which wall to move.
int findPlane(const std::vector<FacePlane> &planes, const double *p) {
    gp_Pnt point(p[0], p[1], p[2]);
    gp_Dir normal(p[3], p[4], p[5]);
    int match = 0;
    for (const auto &face : planes) {
        if (face.plane.Distance(point) > tolerance || !normal.IsEqual(face.normal, 1.e-7)) continue;
        if (match) throw std::invalid_argument("抽壳面存在多个同向共面匹配，请检查分裂面");
        match = face.index;
    }
    if (!match) throw std::invalid_argument("找不到抽壳所选平面，请检查开口和自定义壁厚");
    return match;
}

// A valid solid alone does not prove OCCT kept every requested wall. Check
// the generated faces against their own source, including the default walls.
void verifyOffsets(BRepOffset_MakeOffset &builder, const TopTools_IndexedMapOfShape &faces,
                   const std::vector<FacePlane> &planes, const std::vector<RoundWall> &walls,
                   const std::vector<double> &offsets) {
    for (const auto &face : planes) {
        if (offsets[face.index] == 0) continue; // opening
        const auto point = face.plane.Location().Translated(gp_Vec(face.normal) * offsets[face.index]);
        const auto &images = builder.Generated(faces(face.index));
        if (images.IsEmpty()) throw std::invalid_argument("抽壳后保留面消失，请检查壁厚");
        for (const auto &image : images) {
            BRepAdaptor_Surface surface(TopoDS::Face(image));
            if (surface.GetType() != GeomAbs_Plane || surface.Plane().Distance(point) > tolerance ||
                !surface.Plane().Axis().Direction().IsParallel(face.normal, 1.e-7))
                throw std::invalid_argument("抽壳实际偏移与指定壁厚不符");
        }
    }
    for (const auto &wall:walls) {
        const auto &c=wall.cylinder;
        const double radius=c.Radius()+offsets[wall.index]*wall.sign;
        const auto &images=builder.Generated(faces(wall.index));
        if (radius<=tolerance || images.IsEmpty()) throw std::invalid_argument("抽壳后圆柱壁消失，请减小壁厚");
        for (const auto &image:images) {
            const BRepAdaptor_Surface surface(TopoDS::Face(image));
            if (surface.GetType()!=GeomAbs_Cylinder ||
                !sameCylinder(surface.Cylinder(),c.Location(),c.Axis().Direction(),radius))
                throw std::invalid_argument("抽壳圆柱轴线或半径与指定壁厚不符");
        }
    }
}
} // namespace

TopoDS_Shape hollow(const TopoDS_Shape &base, int kind, const std::vector<double> &p) {
    // Kind 9 retains its original payload. Kind 21 adds an explicit opening
    // count, followed by six values per opening and seven per custom wall.
    // Kind 33 adds the support radius after each thickness (0 for a plane).
    const bool radial = kind == radialHollowSolid;
    const bool multi = kind == multiHollowSolid || radial;
    const size_t stride = radial ? 8 : 7;
    if (p.empty() || std::abs(p[0]) < tolerance)
        throw std::invalid_argument("抽壳壁厚无效");
    if (multi && (p.size()<2 || p[1]<0 || p[1]>2048 || p[1]!=std::floor(p[1])))
        throw std::invalid_argument("抽壳开口数量无效");
    const size_t start = multi ? 2 : 1;
    const size_t end = multi ? start + 6*static_cast<size_t>(p[1]) : p.size();
    if (end>p.size() || (end-start)%6 || (end-start)/6>2048 ||
        (multi && (end==p.size() || (p.size()-end)%stride || (p.size()-end)/stride>2048)))
        throw std::invalid_argument("抽壳开口或自定义壁厚参数无效");

    auto solid = singleSolid(base, "精确抽壳需要单个实体");
    TopTools_IndexedMapOfShape faces;
    TopExp::MapShapes(solid, TopAbs_FACE, faces);
    const double offset = p[0];
    std::vector<double> offsets(faces.Extent()+1, offset);
    std::vector<bool> selected(faces.Extent()+1);
    // Use the same sharp joins as the desktop wall model. The lower-level
    // builder exposes SetOffsetOnFace before it constructs the offset layer.
    BRepOffset_MakeOffset builder;
    builder.Initialize(solid, offset, tolerance, BRepOffset_Skin,
                       Standard_False, Standard_False, GeomAbs_Intersection);
    // Extract each underlying plane only once, even for many overrides.
    std::vector<FacePlane> planes;
    std::vector<RoundWall> walls;
    if (multi || end != start) {
        planes.reserve(faces.Extent());
        for (int i=1; i<=faces.Extent(); ++i) {
            const auto &face = TopoDS::Face(faces(i));
            BRepAdaptor_Surface surface(face);
            if (surface.GetType() == GeomAbs_Plane) {
                const auto plane = surface.Plane();
                planes.push_back({i, plane, planeNormal(plane, face)});
            } else if (multi && surface.GetType()==GeomAbs_Cylinder) {
                const auto c=surface.Cylinder();
                const bool outer=c.Position().Direct() != (face.Orientation()==TopAbs_REVERSED);
                walls.push_back({i,c,outer ? 1. : -1.});
            } else if (multi) {
                throw std::invalid_argument("精确多厚度抽壳仅支持平面和圆柱面");
            }
        }
    }
    for (size_t i=start; i<p.size(); i+=(i<end ? 6 : stride)) {
        const bool round = radial && i>=end && p[i+7]!=0;
        const int j = round ? findCylinder(walls,p.data()+i) : findPlane(planes,p.data()+i);
        if (selected[j]) throw std::invalid_argument("抽壳面重复，或为开口指定了壁厚");
        selected[j] = true;
        const auto &face = TopoDS::Face(faces(j));
        if (i < end) {
            offsets[j] = 0;
            builder.AddFace(face);
        } else {
            if (p[i+6] < tolerance) throw std::invalid_argument("抽壳自定义壁厚无效");
            offsets[j] = std::copysign(p[i+6], offset);
            builder.SetOffsetOnFace(face, offsets[j]);
        }
    }
    for (const auto &wall:walls)
        if (wall.cylinder.Radius()+offsets[wall.index]*wall.sign<=tolerance)
            throw std::invalid_argument("抽壳壁厚超过圆柱面可用半径");
    const bool open = end != start;
    if (open) builder.MakeThickSolid();
    else builder.MakeOffsetShape();
    if (!builder.IsDone()) throw std::invalid_argument("抽壳偏移失败，请检查壁厚和邻面");
    if (multi) verifyOffsets(builder, faces, planes, walls, offsets);
    TopoDS_Shape result = builder.Shape();
    if (!open) {
        auto layer = singleSolid(result, "抽壳偏移体分裂或消失");
        BRepAlgoAPI_Cut cut(offset < 0 ? solid : layer, offset < 0 ? layer : solid);
        if (!cut.IsDone() || cut.HasErrors()) throw std::invalid_argument("封闭抽壳切除失败");
        result = cut.Shape();
    }
    auto shell = singleSolid(result, "抽壳产生了分离或无效的实体");
    TopTools_IndexedMapOfShape skins;
    TopExp::MapShapes(shell, TopAbs_SHELL, skins);
    if (skins.Extent() != (open ? 1 : 2))
        throw std::invalid_argument("抽壳后的内外表面数量不正确，请检查开口和壁厚");
    return shell;
}
} // namespace opensolid_desktop
