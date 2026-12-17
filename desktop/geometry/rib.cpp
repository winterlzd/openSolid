#include "operations.hpp"
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepBndLib.hxx>
#include <BRepPrimAPI_MakeBox.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <Bnd_Box.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <algorithm>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *why) {
    if (!ok) throw std::invalid_argument(why);
}

int countSolids(const TopoDS_Shape &s) {
    int n=0;
    for (TopExp_Explorer it(s,TopAbs_SOLID);it.More();it.Next()) ++n;
    return n;
}

// Original rib features clip a forward extrusion by the pre-feature stock
// envelope. Rebuild that envelope from the B-Rep, including exact extrema
// of curved walls. A unit prism carries the trimmed section and its holes.
TopoDS_Shape bounded(const TopoDS_Shape &base, const TopoDS_Shape &unit,
                     const gp_Pnt &origin, const gp_Dir &axis) {
    Bnd_Box bounds;
    BRepBndLib::AddOptimal(base,bounds,Standard_False,Standard_False);
    check(!bounds.IsVoid() && !bounds.IsOpen(),"筋需要有限实体包围盒");
    const auto lo=bounds.CornerMin();
    const auto hi=bounds.CornerMax();
    TopoDS_Face start;
    for (TopExp_Explorer it(unit,TopAbs_FACE);it.More();it.Next()) {
        const auto face=TopoDS::Face(it.Current());
        BRepAdaptor_Surface surf(face);
        if (surf.GetType()!=GeomAbs_Plane || surf.Plane().Distance(origin)>1.e-7 ||
            !planeNormal(surf.Plane(),face).IsOpposite(axis,1.e-7)) continue;
        check(start.IsNull(),"无法唯一确定筋的起始截面");
        start=face;
    }
    check(!start.IsNull(),"筋缺少平面起始截面");
    BRepPrimAPI_MakePrism prism(start,gp_Vec(axis)*(1.1*lo.Distance(hi)),Standard_True);
    check(prism.IsDone(),"无法拉伸筋截面");
    BRepPrimAPI_MakeBox box(lo,hi);
    TopTools_ListOfShape args,tools;
    args.Append(prism.Shape());
    tools.Append(box.Shape());
    BRepAlgoAPI_Common common;
    common.SetNonDestructive(Standard_True);
    common.SetArguments(args);
    common.SetTools(tools);
    common.Build();
    check(common.IsDone() && !common.HasErrors() && !common.Shape().IsNull() &&
          countSolids(common.Shape())==1,"筋在实体包围盒内必须形成一个连通实体");
    return common.Shape();
}
} // namespace

TopoDS_Shape ribSolid(const TopoDS_Shape &base, const std::vector<double> &p) {
    check(p.size()>=12 && (p[0]==0 || p[0]==1),"筋的参数无效");
    const std::vector<double> profile(p.begin()+7,p.end());
    const double mode=profile.at(3);
    check(mode==0 || mode==1 || mode==2,"筋的布尔模式无效");
    auto tool=profile[0]==10 ? nextPlaneTool(base,profile) : ruledTool(profile);
    if (p[0]==1) {
        tool=bounded(base,tool,gp_Pnt(p[1],p[2],p[3]),gp_Dir(p[4],p[5],p[6]));
    }
    check(solidVolume(tool)>1.e-8,"筋的截面或高度退化");
    const auto result=combine(base,tool,mode);
    if (mode==1) {
        const double before=solidVolume(base);
        check(countSolids(result)<=countSolids(base),"筋未连接到基体，请调整方向或终止面");
        check(solidVolume(result)>before+std::max(1.e-8,before*1.e-12),"筋完全位于原实体内部");
    }
    return result;
}
} // namespace opensolid_desktop
