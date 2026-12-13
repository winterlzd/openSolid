#include "operations.hpp"

#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepOffsetAPI_MakeOffsetShape.hxx>
#include <BRepOffsetAPI_MakeThickSolid.hxx>
#include <TopExp.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Face.hxx>
#include <gp_Pln.hxx>

#include <cmath>
#include <stdexcept>
#include <string>

namespace opensolid_desktop {
namespace {
constexpr double tolerance = 1.e-6;

TopoDS_Shape singleSolid(const TopoDS_Shape &shape, const char *message) {
    TopTools_IndexedMapOfShape solids;
    if (!shape.IsNull()) TopExp::MapShapes(shape, TopAbs_SOLID, solids);
    if (solids.Extent() != 1) throw std::invalid_argument(message);
    return solids(1);
}

TopTools_ListOfShape openings(const TopoDS_Shape &solid, const std::vector<double> &p) {
    TopTools_IndexedMapOfShape faces, selected;
    TopExp::MapShapes(solid, TopAbs_FACE, faces);
    TopTools_ListOfShape result;
    for (size_t i=1; i<p.size(); i+=6) {
        gp_Pnt point(p[i], p[i+1], p[i+2]);
        gp_Dir normal(p[i+3], p[i+4], p[i+5]);
        TopoDS_Face match;
        for (int j=1; j<=faces.Extent(); ++j) {
            const auto &f = TopoDS::Face(faces(j));
            BRepAdaptor_Surface surface(f);
            if (surface.GetType() != GeomAbs_Plane) continue;
            const auto plane = surface.Plane();
            const auto n = planeNormal(plane, f);
            if (plane.Distance(point) > tolerance || !normal.IsEqual(n, 1.e-7)) continue;
            if (!match.IsNull()) throw std::invalid_argument("抽壳开口存在多个同向共面匹配，请检查分裂面");
            match = f;
        }
        if (match.IsNull() || selected.Contains(match))
            throw std::invalid_argument("第 " + std::to_string((i-1)/6+1) + " 个抽壳开口失效或重复");
        selected.Add(match);
        result.Append(match);
    }
    return result;
}
} // namespace

TopoDS_Shape hollow(const TopoDS_Shape &base, const std::vector<double> &p) {
    if (p.empty() || p.size()%6 != 1 || p.size()>1+2048*6 || std::abs(p[0]) < tolerance)
        throw std::invalid_argument("壁厚或移除面无效");
    auto solid = singleSolid(base, "精确抽壳需要单个实体");
    auto remove = openings(solid, p);
    TopoDS_Shape result;
    const double offset = p[0];
    // Intersect adjacent offset planes, matching the sharp corners of the
    // desktop wall model. Rounding their junctions changes material volume.
    if (!remove.IsEmpty()) {
        BRepOffsetAPI_MakeThickSolid builder;
        builder.MakeThickSolidByJoin(solid, remove, offset, tolerance, BRepOffset_Skin,
                                     Standard_False, Standard_False, GeomAbs_Intersection);
        if (!builder.IsDone()) throw std::invalid_argument("开口抽壳失败，请检查壁厚和邻面");
        result = builder.Shape();
    } else {
        BRepOffsetAPI_MakeOffsetShape builder;
        builder.PerformByJoin(solid, offset, tolerance, BRepOffset_Skin,
                              Standard_False, Standard_False, GeomAbs_Intersection);
        if (!builder.IsDone()) throw std::invalid_argument("封闭抽壳偏移失败，请检查壁厚");
        auto layer = singleSolid(builder.Shape(), "抽壳偏移体分裂或消失");
        BRepAlgoAPI_Cut cut(offset < 0 ? solid : layer, offset < 0 ? layer : solid);
        if (!cut.IsDone() || cut.HasErrors()) throw std::invalid_argument("封闭抽壳切除失败");
        result = cut.Shape();
    }
    auto shell = singleSolid(result, "抽壳产生了分离或无效的实体");
    TopTools_IndexedMapOfShape skins;
    TopExp::MapShapes(shell, TopAbs_SHELL, skins);
    if (skins.Extent() != (remove.IsEmpty() ? 2 : 1))
        throw std::invalid_argument("抽壳后的内外表面数量不正确，请检查开口和壁厚");
    return shell;
}
} // namespace opensolid_desktop
