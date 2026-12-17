#include "operations.hpp"
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <BRepOffsetAPI_DraftAngle.hxx>
#include <ShapeUpgrade_UnifySameDomain.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_MapOfShape.hxx>
#include <TopoDS.hxx>
#include <gp_Cone.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Lin.hxx>
#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *why) {
    if (!ok) throw std::invalid_argument(why);
}

struct Wall {
    gp_Pnt point;
    gp_Dir direction;
    double radius; // Signed for inner/outer cylindrical walls, zero for planes.

    bool matches(const TopoDS_Face &face) const {
        const BRepAdaptor_Surface surface(face);
        if (radius==0) {
            if (surface.GetType()!=GeomAbs_Plane) return false;
            const auto plane=surface.Plane();
            return plane.Distance(point)<=1.e-6 &&
                   planeNormal(plane,face).IsEqual(direction,1.e-7);
        }
        if (surface.GetType()!=GeomAbs_Cylinder) return false;
        const auto cylinder=surface.Cylinder();
        return std::abs(cylinder.Radius()-std::abs(radius))<=1.e-6 &&
               cylinder.Axis().Direction().IsParallel(direction,1.e-7) &&
               gp_Lin(cylinder.Axis()).Distance(point)<=1.e-6;
    }

    // Verify the signed slope and the invariant intersection of the wall
    // with the neutral plane, independent of OCCT's surface orientation.
    bool tapered(const TopoDS_Face &face,const gp_Pln &neutral,double slope) const {
        const BRepAdaptor_Surface surface(face);
        const auto axis=neutral.Axis().Direction();
        const double h=gp_Vec(neutral.Location(),point).Dot(gp_Vec(axis));
        const auto anchor=point.Translated(gp_Vec(axis)*(-h));
        if (radius==0) {
            if (surface.GetType()!=GeomAbs_Plane) return false;
            const auto plane=surface.Plane();
            const gp_Dir expected(gp_Vec(direction)-gp_Vec(axis)*slope);
            return plane.Distance(anchor)<=1.e-6 &&
                   planeNormal(plane,face).IsEqual(expected,1.e-7);
        }
        if (surface.GetType()!=GeomAbs_Cone) return false;
        const auto cone=surface.Cone();
        const auto z=cone.Axis().Direction();
        const auto tangent=std::tan(cone.SemiAngle());
        const double r=cone.RefRadius()+gp_Vec(cone.Location(),anchor).Dot(gp_Vec(z))*tangent;
        return z.IsParallel(axis,1.e-7) && gp_Lin(cone.Axis()).Distance(anchor)<=1.e-6 &&
               std::abs(r-std::abs(radius))<=1.e-6 &&
               std::abs(tangent*z.Dot(axis)-(radius>0?slope:-slope))<=1.e-7;
    }
};
} // namespace

TopoDS_Shape draftFaces(const TopoDS_Shape &base,const std::vector<double> &p) {
    check(p.size()>=14 && p.size()%7==0 && p.size()<=7*257 &&
          std::abs(p[0])>1.e-7 && std::abs(p[0])<std::acos(-1.)/4., "拔模参数无效");
    const gp_Dir axis(p[4],p[5],p[6]);
    const gp_Pln neutral(gp_Pnt(p[1],p[2],p[3]),axis);
    std::vector<Wall> targets;
    bool joinSeams=false;
    for (size_t i=7;i<p.size();i+=7) {
        const Wall wall{gp_Pnt(p[i],p[i+1],p[i+2]),gp_Dir(p[i+3],p[i+4],p[i+5]),p[i+6]};
        check(wall.radius==0 ? wall.direction.IsNormal(axis,1.e-7)
                            : wall.direction.IsParallel(axis,1.e-7), "拔模方向与壁面不相容");
        targets.push_back(wall);
        if (wall.radius!=0 && !joinSeams) {
            int count=0;
            for (TopExp_Explorer it(base,TopAbs_FACE);it.More();it.Next()) {
                if (wall.matches(TopoDS::Face(it.Current()))) ++count;
            }
            joinSeams=count>1;
        }
    }
    TopoDS_Shape stock=base;
    if (joinSeams) {
        // Sketch circles may be two semicircles in an exact inner wire.
        // Remove their shared seams only. Disconnected coaxial patches
        // remain separate faces and still fail the uniqueness check.
        ShapeUpgrade_UnifySameDomain unify(base,Standard_True,Standard_True,Standard_False);
        unify.Build();
        stock=unify.Shape();
        const double volume=solidVolume(base);
        check(!stock.IsNull() && std::abs(solidVolume(stock)-volume)<=std::max(1.e-7,volume*1.e-8),
              "合并圆柱接缝改变了实体体积");
    }
    BRepOffsetAPI_DraftAngle draft(stock);
    TopTools_MapOfShape chosen;
    for (const auto &wall:targets) {
        TopoDS_Face selected;
        for (TopExp_Explorer it(stock,TopAbs_FACE);it.More();it.Next()) {
            const auto &face=TopoDS::Face(it.Current());
            if (!wall.matches(face)) continue;
            check(selected.IsNull(),"同一支撑上存在多个拔模面，无法唯一对应");
            selected=face;
        }
        check(!selected.IsNull(),"找不到对应的精确拔模面");
        if (!chosen.Add(selected) || draft.ModifiedFaces().Contains(selected)) continue;
        // Positive desktop angles add stock on the positive side of the
        // neutral plane. OCCT defines the positive sense as removing it.
        draft.Add(selected,axis,-p[0],neutral);
        check(draft.AddDone(),"无法建立拔模面与相邻面的交线");
    }
    for (const auto &face:draft.ModifiedFaces()) {
        check(chosen.Contains(face),"拔模会自动改变未选择的相切壁面，请同时选择相切面");
    }
    draft.Build();
    check(draft.IsDone() && !draft.Shape().IsNull(),"中性面拔模失败");
    const auto result=draft.Shape();
    for (const auto &wall:targets) {
        bool found=false;
        for (TopExp_Explorer it(result,TopAbs_FACE);it.More();it.Next()) {
            if (wall.tapered(TopoDS::Face(it.Current()),neutral,std::tan(p[0]))) {
                found=true;
                break;
            }
        }
        check(found,"精确拔模后的角度或中性面交线不符");
    }
    BRepAlgoAPI_Check self(result,Standard_False,Standard_True);
    check(!self.HasErrors() && self.IsValid(),"拔模造成精确实体自相交");
    return result;
}
} // namespace opensolid_desktop
