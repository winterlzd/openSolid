#include "operations.hpp"

#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <BRepGProp.hxx>
#include <BRepOffset_MakeOffset.hxx>
#include <BRepPrimAPI_MakeCylinder.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <BRep_Tool.hxx>
#include <GProp_GProps.hxx>
#include <ShapeUpgrade_UnifySameDomain.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopTools_MapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Vertex.hxx>
#include <gp_Ax2.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Lin.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr double tol = 1.e-6;
void require(bool ok, const char *msg) {
    if (!ok) throw std::invalid_argument(msg);
}

TopoDS_Shape solid(const TopoDS_Shape &shape) {
    TopTools_IndexedMapOfShape solids;
    if (!shape.IsNull()) TopExp::MapShapes(shape, TopAbs_SOLID, solids);
    require(solids.Extent()==1, "移动或补面会分裂或移除整个实体");
    return solids(1);
}

void volumeChange(double before, const TopoDS_Shape &shape, double change) {
    const double actual = solidVolume(shape);
    require(std::abs(actual-before-change) <=
            std::max({1.e-7, std::abs(change)*1.e-7, before*1.e-10}),
            "直接编辑影响了支承范围以外的材料，请检查相邻几何");
}

// Remove only the artificial seam between coplanar patches / half cylinders.
// Never take a change in the volume as a successful repair.
TopoDS_Shape unified(const TopoDS_Shape &shape) {
    auto body = solid(shape);
    ShapeUpgrade_UnifySameDomain join(body, Standard_True, Standard_True, Standard_False);
    join.Build();
    auto result = solid(join.Shape());
    volumeChange(solidVolume(body), result, 0);
    return result;
}

struct PlaneEdit {
    gp_Pnt point;
    gp_Dir normal;
    double distance;

    TopoDS_Face find(const TopoDS_Shape &shape, bool moved) const {
        TopoDS_Face match;
        const auto q = moved ? point.Translated(gp_Vec(normal)*distance) : point;
        for (TopExp_Explorer it(shape, TopAbs_FACE);it.More();it.Next()) {
            const auto face = TopoDS::Face(it.Current());
            const BRepAdaptor_Surface s(face);
            if (s.GetType()!=GeomAbs_Plane) continue;
            const auto pl=s.Plane();
            if (pl.Distance(q)>tol || !planeNormal(pl,face).IsEqual(normal,1.e-7)) continue;
            require(match.IsNull(), "多个平面共用支承，无法唯一确定移动面");
            match=face;
        }
        require(!match.IsNull(), moved ? "移动后没有找到对应的精确平面" : "找不到待移动的精确平面");
        return match;
    }
};

// Sweep the entire trimmed face (including all inner wires) for orthogonal
// neighbours. For inclined neighbours, use sharp intersection offsets so
// that the stationary faces are extended/trimmed on their own supports.
TopoDS_Shape offsetPlanes(const TopoDS_Shape &stock,const std::vector<double> &p) {
    require(p.size()>=8 && (p.size()-1)%7==0 && p.size()<=1+7*256, "平移面参数无效");
    std::vector<PlaneEdit> targets;
    TopTools_MapOfShape picked;
    for (size_t i=1;i<p.size();i+=7) {
        PlaneEdit t{gp_Pnt(p[i],p[i+1],p[i+2]),gp_Dir(p[i+3],p[i+4],p[i+5]),p[i+6]};
        require(std::abs(t.distance)>=tol && picked.Add(t.find(stock,false)), "移动面重复或位移过小");
        targets.push_back(t);
    }
    auto result=stock;
    if (p[0]==0) {
        for (const auto &t:targets) {
            auto face=t.find(result,false);
            GProp_GProps props;
            BRepGProp::SurfaceProperties(face,props,1.e-10);
            BRepPrimAPI_MakePrism tool(face,gp_Vec(t.normal)*t.distance,Standard_True);
            require(tool.IsDone(), "无法沿端面原有边界生成移动区域");
            auto before=solidVolume(result);
            result=unified(combine(result, tool.Shape(), t.distance>0 ? 1 : 2));
            volumeChange(before,result,t.distance*props.Mass());
        }
    } else {
        BRepOffset_MakeOffset builder;
        builder.Initialize(stock,0.,1.e-7,BRepOffset_Skin,Standard_False,Standard_False,GeomAbs_Intersection);
        for (const auto &t:targets) builder.SetOffsetOnFace(t.find(stock,false),t.distance);
        builder.MakeOffsetShape();
        require(builder.IsDone(),"无法重新计算倾斜邻面的交线");
        result=solid(builder.Shape());
    }
    for (const auto &t:targets) t.find(result,true);
    return result;
}

struct RoundEdit {
    gp_Pnt mid;
    gp_Dir axis;
    double signedRadius, height, newRadius;
    gp_Vec shift;

    // In addition to the oriented cylindrical support, check the axial
    // interval and area. A counterbore, a split wall or a second coaxial
    // hole on another level cannot substitute for the selected feature.
    bool matches(const TopoDS_Face &face,bool moved) const {
        const BRepAdaptor_Surface s(face);
        if (s.GetType()!=GeomAbs_Cylinder) return false;
        const auto c=s.Cylinder();
        const bool outer=c.Position().Direct()!=(face.Orientation()==TopAbs_REVERSED);
        const gp_Pnt center=moved ? mid.Translated(shift) : mid;
        const double r=moved ? newRadius : std::abs(signedRadius);
        if (outer!=(signedRadius>0) || !c.Axis().Direction().IsParallel(axis,1.e-7) ||
            gp_Lin(c.Axis()).Distance(center)>tol || std::abs(c.Radius()-r)>tol) return false;
        double lo=height,hi=-height;
        for (TopExp_Explorer it(face,TopAbs_VERTEX);it.More();it.Next()) {
            const auto v=BRep_Tool::Pnt(TopoDS::Vertex(it.Current()));
            const double z=gp_Vec(center,v).Dot(gp_Vec(axis));
            lo=std::min(lo,z); hi=std::max(hi,z);
        }
        if (std::abs(lo+height*.5)>tol || std::abs(hi-height*.5)>tol) return false;
        GProp_GProps props;
        BRepGProp::SurfaceProperties(face,props,1.e-10);
        const double area=2*std::acos(-1.)*r*height;
        return std::abs(props.Mass()-area)<=std::max(1.e-7,area*1.e-7);
    }

    TopoDS_Face find(const TopoDS_Shape &shape,bool moved) const {
        TopoDS_Face match;
        for (TopExp_Explorer it(shape,TopAbs_FACE);it.More();it.Next()) {
            auto face=TopoDS::Face(it.Current());
            if (!matches(face,moved)) continue;
            require(match.IsNull(),"存在多个匹配圆柱面，无法唯一定位");
            match=face;
        }
        require(!match.IsNull(),moved ? "编辑后的圆柱面不完整或与目标不符" : "找不到匹配的完整圆柱面");
        return match;
    }

    TopoDS_Shape tool(double r,bool moved) const {
        const auto q=moved ? mid.Translated(shift) : mid;
        return BRepPrimAPI_MakeCylinder(gp_Ax2(q.Translated(gp_Vec(axis)*(-.5*height)),axis),r,height).Shape();
    }
};

TopoDS_Shape roundFaces(const TopoDS_Shape &stock,const std::vector<double> &p) {
    require(p.size()>=13 && (p.size()-1)%12==0 && p.size()<=1+12*256,"圆柱编辑参数无效");
    const bool erase=p[0]==2;
    auto result=unified(stock);
    std::vector<RoundEdit> targets;
    TopTools_MapOfShape picked;
    for (size_t i=1;i<p.size();i+=12) {
        RoundEdit t{gp_Pnt(p[i],p[i+1],p[i+2]),gp_Dir(p[i+3],p[i+4],p[i+5]),
                    p[i+6],p[i+7],p[i+8],gp_Vec(p[i+9],p[i+10],p[i+11])};
        require(std::abs(t.signedRadius)>tol && t.height>tol && t.newRadius>tol &&
                std::abs(t.shift.Dot(gp_Vec(t.axis)))<=tol && picked.Add(t.find(result,false)),
                "圆柱移动参数不适用，或重复选择了同一支撑");
        targets.push_back(t);
    }
    // Heal before recreating any translated features. Two holes may move
    // into each other's previous footprints without affecting each other.
    for (const auto &t:targets) {
        const double before=solidVolume(result);
        const double r=std::abs(t.signedRadius);
        const double areaFactor=std::copysign(std::acos(-1.)*t.height,t.signedRadius);
        if (erase || t.shift.Magnitude()>1.e-9) {
            result=unified(combine(result,t.tool(r,false),t.signedRadius>0 ? 2 : 1));
            volumeChange(before,result,-areaFactor*r*r);
        } else {
            const double larger=std::max(r,t.newRadius),smaller=std::min(r,t.newRadius);
            require(larger-smaller>=1.e-7,"圆柱半径没有变化");
            const auto band=combine(t.tool(larger,false),t.tool(smaller,false),2);
            const double change=areaFactor*(t.newRadius*t.newRadius-r*r);
            result=unified(combine(result,band,change>0 ? 1 : 2));
            volumeChange(before,result,change);
        }
    }
    if (!erase) {
        for (const auto &t:targets) {
            if (t.shift.Magnitude()<=1.e-9) continue;
            const double before=solidVolume(result);
            const double volume=std::acos(-1.)*t.height*t.newRadius*t.newRadius;
            result=unified(combine(result,t.tool(t.newRadius,true),t.signedRadius>0 ? 1 : 2));
            volumeChange(before,result,std::copysign(volume,t.signedRadius));
        }
        for (const auto &t:targets) t.find(result,true);
    }
    return result;
}
} // namespace

TopoDS_Shape directFaces(const TopoDS_Shape &base,const std::vector<double> &p) {
    require(!p.empty() && (p[0]==0 || p[0]==-1 || p[0]==1 || p[0]==2), "直接编辑类型无效");
    auto stock=solid(base);
    const auto result=p[0]<=0 ? offsetPlanes(stock,p) : roundFaces(stock,p);
    BRepAlgoAPI_Check self(result,Standard_False,Standard_True);
    require(!self.HasErrors() && self.IsValid(),"编辑后的实体发生自交");
    return result;
}
} // namespace opensolid_desktop
