#include "operations.hpp"
#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <BRepPrimAPI_MakeSphere.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS.hxx>
#include <gp_Ax2.hxx>
#include <gp_Circ.hxx>
#include <gp_Elips.hxx>
#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr double pi = 3.14159265358979323846;
void check(bool ok, const char *why) {
    if (!ok) throw std::invalid_argument(why);
}

// The tessellation supplies a selector only. Derive the working radius and
// center from a single full, unperforated circular boundary in the B-Rep.
// Imported STEP disks may have a seam splitting the rim into several arcs.
bool disk(const TopoDS_Face &face, const gp_Pnt &point, const gp_Dir &outward,
          double radius, gp_Circ &rim) {
    BRepAdaptor_Surface surface(face);
    if (surface.GetType()!=GeomAbs_Plane ||
        !planeNormal(surface.Plane(),face).IsEqual(outward,1.e-7)) return false;
    TopExp_Explorer wires(face,TopAbs_WIRE);
    if (!wires.More()) return false;
    const auto wire=wires.Current();
    wires.Next();
    if (wires.More()) return false;
    double sweep=0;
    for (TopExp_Explorer it(wire,TopAbs_EDGE);it.More();it.Next()) {
        BRepAdaptor_Curve edge(TopoDS::Edge(it.Current()));
        if (edge.GetType()!=GeomAbs_Circle) return false;
        const auto c=edge.Circle();
        if (c.Location().Distance(point)>1.e-5 || std::abs(c.Radius()-radius)>1.e-5 ||
            !c.Axis().Direction().IsParallel(outward,1.e-7)) return false;
        if (sweep==0) rim=c;
        else if (rim.Location().Distance(c.Location())>1.e-7 ||
                 std::abs(rim.Radius()-c.Radius())>1.e-7) return false;
        sweep+=edge.LastParameter()-edge.FirstParameter();
    }
    return std::abs(sweep-2*pi)<=1.e-7;
}

TopoDS_Shape ellipsoid(const gp_Circ &rim, const gp_Dir &axis, double height) {
    const auto &center=rim.Location();
    const gp_Dir radial=rim.Position().XDirection();
    const double radius=rim.Radius();
    const auto side=center.Translated(gp_Vec(radial)*radius);
    const auto apex=center.Translated(gp_Vec(axis)*height);
    TopoDS_Edge arc;
    if (height<=radius) {
        gp_Elips curve(gp_Ax2(center,radial.Crossed(axis),radial),radius,height);
        arc=BRepBuilderAPI_MakeEdge(curve,0,pi/2).Edge();
    } else {
        gp_Elips curve(gp_Ax2(center,axis.Crossed(radial),axis),height,radius);
        arc=BRepBuilderAPI_MakeEdge(curve,0,pi/2).Edge();
        arc.Reverse();
    }
    BRepBuilderAPI_MakeWire boundary;
    boundary.Add(BRepBuilderAPI_MakeEdge(center,side).Edge());
    boundary.Add(arc);
    boundary.Add(BRepBuilderAPI_MakeEdge(apex,center).Edge());
    check(boundary.IsDone(),"无法闭合椭球冠母线");
    BRepBuilderAPI_MakeFace profile(boundary.Wire(),Standard_True);
    check(profile.IsDone(),"无法建立椭球冠截面");
    BRepPrimAPI_MakeRevol revol(profile.Face(),gp_Ax1(center,axis));
    check(revol.IsDone(),"椭球冠旋转失败");
    return revol.Shape();
}
} // namespace

TopoDS_Shape domeFaces(const TopoDS_Shape &base, const std::vector<double> &p) {
    check(p.size()>=10 && (p.size()-3)%7==0 && p.size()<=3+256*7 &&
          p[0]>1.e-4 && (p[1]==0 || p[1]==1) && (p[2]==0 || p[2]==1),
          "圆顶参数无效");
    const double h=p[0];
    const bool reverse=p[1]==1;
    auto stock=base;
    for (size_t i=3;i<p.size();i+=7) {
        const gp_Pnt hint(p[i],p[i+1],p[i+2]);
        const gp_Dir outward(p[i+3],p[i+4],p[i+5]);
        gp_Circ rim;
        bool found=false;
        for (TopExp_Explorer it(stock,TopAbs_FACE);it.More();it.Next()) {
            gp_Circ candidate;
            if (!disk(TopoDS::Face(it.Current()),hint,outward,p[i+6],candidate)) continue;
            check(!found,"匹配了多个圆顶基准面");
            found=true;
            rim=candidate;
        }
        check(found,"未找到完整、无孔的圆顶圆面");
        const gp_Dir axis=reverse ? outward.Reversed() : outward;
        const double r=rim.Radius();
        TopoDS_Shape cap;
        double delta=0;
        if ((p[2]==1 || h>r) && std::abs(h-r)>1.e-9) {
            cap=ellipsoid(rim,axis,h);
            delta=2*pi*r*r*h/3;
        } else {
            const double radius=(r*r+h*h)/(2*h);
            const auto center=rim.Location().Translated(gp_Vec(axis)*(h-radius));
            BRepPrimAPI_MakeSphere sphere(gp_Ax2(center,axis),radius,std::atan2(radius-h,r),pi/2);
            cap=sphere.Shape();
            delta=pi*h*(3*r*r+h*h)/6;
        }
        const double before=solidVolume(stock);
        check(std::abs(solidVolume(cap)-delta)<=std::max(1.e-7,delta*1.e-6),
              "圆顶体积与解析截面不符");
        auto next=combine(stock,cap,reverse ? 2 : 1);
        TopExp_Explorer solids(next,TopAbs_SOLID);
        check(solids.More(),"圆顶操作未保留实体");
        solids.Next();
        check(!solids.More(),"圆顶必须与基体相连且不能切断基体");
        check(std::abs(solidVolume(next)-before-(reverse ? -delta : delta))<=
              std::max({1.e-7,delta*1.e-6,before*1.e-10}),"圆顶与其他壁面相交或穿透基体");
        stock=next;
    }
    BRepAlgoAPI_Check self(stock,Standard_False,Standard_True);
    check(!self.HasErrors() && self.IsValid(),"圆顶造成实体自相交");
    return stock;
}
} // namespace opensolid_desktop
