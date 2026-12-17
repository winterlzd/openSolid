#include "operations.hpp"
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAlgoAPI_Splitter.hxx>
#include <BRepBndLib.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepGProp.hxx>
#include <BRepLib.hxx>
#include <BRepOffsetAPI_MakeThickSolid.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <Bnd_Box.hxx>
#include <GCE2d_MakeSegment.hxx>
#include <GProp_GProps.hxx>
#include <Geom2d_BezierCurve.hxx>
#include <Geom2d_TrimmedCurve.hxx>
#include <GeomProjLib.hxx>
#include <Geom_Circle.hxx>
#include <Geom_CylindricalSurface.hxx>
#include <Geom_Plane.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TColgp_Array1OfPnt2d.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopTools_MapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Solid.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Cylinder.hxx>
#include <algorithm>
#include <cmath>
#include <stdexcept>
#include <utility>
#include <gp_Ax3.hxx>
#include <gp_Pnt2d.hxx>

namespace opensolid_desktop {
namespace {
constexpr double pi=3.14159265358979323846;
enum Mode { projectedLoop, projectedChain, raised, recessed, scribed, wrapped, engraved };

void check(bool ok, const char *msg) {
    if (!ok) throw std::invalid_argument(msg);
}

struct Segment {
    gp_Pnt2d a,b,center;
    double sweep;
};
using Loop=std::vector<Segment>;

struct Profile {
    int mode;
    double depth,radius,area;
    gp_Pnt origin;
    gp_Dir x,y,z;
    std::vector<std::pair<gp_Pnt,gp_Dir>> selectors;
    std::vector<Loop> loops;

    explicit Profile(const std::vector<double> &p) {
        size_t offset=0;
        auto take=[&](size_t n) {
            check(n<=p.size()-offset,"面上轮廓参数不完整");
            auto a=p.data()+offset;
            offset+=n;
            return a;
        };
        auto count=[&](int low,int high) {
            const auto v=*take(1);
            check(v>=low && v<=high && v==std::trunc(v),"面上特征的选项或数量无效");
            return static_cast<int>(v);
        };
        auto dir=[](const double *a) {
            const gp_Vec v(a[0],a[1],a[2]);
            check(std::abs(v.Magnitude()-1.)<1.e-7,"面上特征方向无效");
            return gp_Dir(v);
        };
        mode=count(0,6);
        const auto *a=take(12);
        depth=a[0]; radius=a[1]; area=a[2];
        origin=gp_Pnt(a[3],a[4],a[5]);
        x=dir(a+6); y=dir(a+9);
        check(std::abs(x.Dot(y))<=1.e-8,"面上特征坐标系不正交");
        z=x.Crossed(y);
        check((mode<scribed || radius>1.e-6) && (mode==projectedChain || area>0) &&
              (mode<raised || mode==scribed || std::abs(depth)>1.e-5),"包覆尺寸无效");
        const int n=count(1,mode<=projectedChain ? 256 : 1);
        for(int i=0;i<n;++i) {
            const auto *s=take(6);
            selectors.emplace_back(gp_Pnt(s[0],s[1],s[2]),dir(s+3));
        }
        const int rings=count(1,mode==projectedChain ? 1 : 257);
        for(int i=0;i<rings;++i) {
            Loop loop;
            const int pieces=count(1,2048);
            for(int j=0;j<pieces;++j) {
                const auto *e=take(7);
                Segment s{{e[0],e[1]},{e[2],e[3]},{e[4],e[5]},e[6]};
                check(s.a.Distance(s.b)>1.e-8 && std::abs(s.sweep)<2*pi &&
                      (s.sweep==0 || s.a.Distance(s.center)>1.e-8),"面上轮廓存在退化边");
                loop.push_back(s);
            }
            loops.push_back(std::move(loop));
        }
        check(offset==p.size(),"面上轮廓包含多余参数");
    }

    gp_Pnt at(const gp_Pnt2d &p) const {
        return origin.Translated(gp_Vec(x)*p.X()+gp_Vec(y)*p.Y());
    }
};

TopoDS_Face planeFace(const TopoDS_Shape &base, const gp_Pnt &hint, const gp_Dir &axis) {
    TopoDS_Face found;
    for(TopExp_Explorer it(base,TopAbs_FACE);it.More();it.Next()) {
        const auto f=TopoDS::Face(it.Current());
        const BRepAdaptor_Surface surface(f);
        if(surface.GetType()!=GeomAbs_Plane || surface.Plane().Distance(hint)>1.e-6 ||
           !planeNormal(surface.Plane(),f).IsEqual(axis,1.e-7)) continue;
        check(found.IsNull(),"同一支撑平面上存在多个候选面");
        found=f;
    }
    check(!found.IsNull(),"未匹配到选中的支撑平面");
    return found;
}

// Recompute the cylindrical frame from the actual axis and trimmed axial
// range. STEP may split a single wall into two semicylindrical faces.
TopTools_ListOfShape cylindricalFaces(const TopoDS_Shape &base,Profile &p) {
    TopTools_ListOfShape matches;
    const auto hint=p.origin;
    double height=0;
    for(TopExp_Explorer it(base,TopAbs_FACE);it.More();it.Next()) {
        const auto face=TopoDS::Face(it.Current());
        BRepAdaptor_Surface s(face,Standard_True);
        if(s.GetType()!=GeomAbs_Cylinder) continue;
        const auto c=s.Cylinder();
        const auto n=c.Axis().Direction();
        if(!n.IsParallel(p.z,1.e-7) || std::abs(c.Radius()-p.radius)>1.e-6) continue;
        const double lo=s.FirstVParameter(),hi=s.LastVParameter();
        const auto mid=c.Location().Translated(gp_Vec(n)*(.5*(lo+hi)));
        if(mid.Distance(hint)>1.e-5) continue;
        const bool inward=(face.Orientation()==TopAbs_REVERSED)==c.Direct();
        if(p.mode!=scribed && inward!=(p.depth<0)) continue;
        if(!matches.IsEmpty()) check(std::abs(height-(hi-lo))<1.e-6,"圆柱支撑面范围不唯一");
        height=hi-lo;
        p.origin=mid;
        p.radius=c.Radius();
        matches.Append(face);
    }
    check(!matches.IsEmpty(),"找不到匹配的圆柱支撑面或材料侧");
    return matches;
}

TopoDS_Edge projectEdge(const Profile &p,const Segment &s,const gp_Pln &target,
                        bool extendStart,bool extendEnd,const gp_Pnt &center,double size) {
    const gp_Dir n=target.Axis().Direction();
    const double dot=n.Dot(p.z);
    check(std::abs(dot)>1.e-8,"投影方向与目标面平行");
    auto project=[&](const gp_Pnt &q) {
        return q.Translated(gp_Vec(p.z)*(gp_Vec(q,target.Location()).Dot(gp_Vec(n))/dot));
    };
    const auto start=p.at(s.a);
    if(s.sweep==0) {
        auto a=project(start),b=project(p.at(s.b));
        const gp_Vec along=gp_Vec(a,b).Normalized();
        if(extendStart) a.Translate(-along*(size+center.Distance(a)));
        if(extendEnd) b.Translate(along*(size+center.Distance(b)));
        return BRepBuilderAPI_MakeEdge(a,b).Edge();
    }
    check(!extendStart && !extendEnd,"开放分割线两端需为直线");
    const auto origin=p.at(s.center);
    const gp_Ax2 frame(origin,s.sweep>0?p.z:p.z.Reversed(),gp_Dir(gp_Vec(origin,start)));
    Handle(Geom_Curve) circle=new Geom_Circle(frame,start.Distance(origin));
    Handle(Geom_Curve) image=GeomProjLib::ProjectOnPlane(circle,new Geom_Plane(target),p.z,Standard_True);
    check(!image.IsNull(),"分割圆弧无法投影到目标面");
    return BRepBuilderAPI_MakeEdge(image,0.,std::abs(s.sweep)).Edge();
}

TopoDS_Face planarPatch(Profile &p,const TopoDS_Face &target) {
    GProp_GProps props;
    BRepGProp::SurfaceProperties(target,props,1.e-10);
    p.origin=props.CentreOfMass();
    const gp_Pln plane(p.origin,p.z);
    BRepBuilderAPI_MakeFace face;
    bool outer=true;
    for(const auto &loop:p.loops) {
        BRepBuilderAPI_MakeWire wire;
        for(const auto &seg:loop) wire.Add(projectEdge(p,seg,plane,false,false,p.origin,0));
        check(wire.IsDone(),"无法闭合平面包覆边界");
        if(outer) {
            face.Init(new Geom_Plane(plane),Standard_False,1.e-7);
            outer=false;
        }
        face.Add(wire.Wire());
    }
    check(face.IsDone(),"无法建立平面包覆区域");
    return face.Face();
}

// Convert the developed profile to exact cylinder parameters. A circular
// arc in the flat sketch becomes an ellipse in UV, represented by rational
// quadratic Bezier spans. Never interpolate sampled display points.
TopoDS_Face cylinderPatch(const Profile &p) {
    double lo=p.loops[0][0].a.X(),hi=lo;
    for(const auto &s:p.loops.front()) {
        lo=std::min(lo,s.a.X());
        hi=std::max(hi,s.a.X());
        if(s.sweep==0) continue;
        const double start=std::atan2(s.a.Y()-s.center.Y(),s.a.X()-s.center.X());
        const double r=s.a.Distance(s.center);
        for(int k=-3;k<=3;k++) {
            const double t=(k*pi-start)/s.sweep;
            if(t<0 || t>1) continue;
            const double u=s.center.X()+r*std::cos(k*pi);
            lo=std::min(lo,u);
            hi=std::max(hi,u);
        }
    }
    const double mid=(hi+lo)*.5;
    const double seam=std::remainder(mid/p.radius,2*pi)-pi;
    const gp_Dir start(gp_Vec(p.x)*std::cos(seam)+gp_Vec(p.y)*std::sin(seam));
    Handle(Geom_Surface) surface=new Geom_CylindricalSurface(gp_Ax3(p.origin,p.z,start),p.radius);
    auto uv=[&](gp_Pnt2d pt) {return gp_Pnt2d(pi+(pt.X()-mid)/p.radius,pt.Y());};
    check(hi-lo<2*pi*p.radius-1.e-6,"包覆轮廓超过圆柱周长");
    BRepBuilderAPI_MakeFace face;
    face.Init(surface,Standard_False,1.e-7);
    for(const auto &loop:p.loops) {
        BRepBuilderAPI_MakeWire wire;
        auto add=[&](const Handle(Geom2d_Curve) &curve) {
            BRepBuilderAPI_MakeEdge edge(curve,surface);
            check(edge.IsDone(),"无法建立圆柱面参数边");
            wire.Add(edge.Edge());
            check(wire.IsDone(),"无法连接圆柱面参数边");
        };
        for(const auto &e:loop) {
            if(e.sweep==0) {
                add(GCE2d_MakeSegment(uv(e.a),uv(e.b)).Value());
                continue;
            }
            const int n=static_cast<int>(std::ceil(std::abs(e.sweep)/(pi*.5)));
            const double startAngle=std::atan2(e.a.Y()-e.center.Y(),e.a.X()-e.center.X());
            const double radius=e.a.Distance(e.center),step=e.sweep/n,w=std::cos(step*.5);
            auto point=[&](double distance,double angle) {
                return gp_Pnt2d(e.center.X()+distance*std::cos(angle),e.center.Y()+distance*std::sin(angle));
            };
            TColgp_Array1OfPnt2d poles(1,3);
            TColStd_Array1OfReal weights(1,3);
            weights(1)=weights(3)=1.;
            weights(2)=w;
            auto a=e.a;
            for(int i=0;i<n;++i) {
                const auto b=i+1==n?e.b:point(radius,startAngle+(i+1)*step);
                poles(1)=uv(a);
                poles(2)=uv(point(radius/w,startAngle+(i+.5)*step));
                poles(3)=uv(b);
                add(new Geom2d_BezierCurve(poles,weights));
                a=b;
            }
        }
        check(wire.IsDone(),"圆柱面包覆轮廓无效");
        face.Add(wire.Wire());
    }
    check(face.IsDone(),"无法封闭圆柱面包覆轮廓");
    auto patch=face.Face();
    check(BRepLib::BuildCurves3d(patch,1.e-8),"圆柱面边界三维曲线重建失败");
    BRepLib::SameParameter(patch,1.e-7,Standard_True);
    return patch;
}

void checkFootprint(const TopoDS_Face &patch,const TopTools_ListOfShape &walls,double area) {
    check(BRepCheck_Analyzer(patch,Standard_True).IsValid(),"包覆边界无效或跨越接缝");
    GProp_GProps props;
    BRepGProp::SurfaceProperties(patch,props,1.e-9);
    check(std::abs(props.Mass()-area)<=std::max(1.e-6,area*1.e-6),"包覆表面积与展开轮廓不符");
    TopTools_ListOfShape args;
    args.Append(patch);
    BRepAlgoAPI_Cut residue;
    residue.SetNonDestructive(Standard_True);
    residue.SetArguments(args);
    residue.SetTools(walls);
    residue.Build();
    check(residue.IsDone() && !residue.HasErrors() && !residue.Shape().IsNull() &&
          !TopExp_Explorer(residue.Shape(),TopAbs_FACE).More(),"包覆轮廓超出所选面或跨越孔口");
}

int count(const TopoDS_Shape &s,TopAbs_ShapeEnum kind) {
    int n=0;
    for(TopExp_Explorer it(s,kind);it.More();it.Next()) ++n;
    return n;
}

TopoDS_Shape split(const TopoDS_Shape &base,const TopTools_ListOfShape &tools,
                   const TopTools_ListOfShape &targets,bool cylinder) {
    TopTools_ListOfShape args;
    args.Append(base);
    BRepAlgoAPI_Splitter op;
    op.SetNonDestructive(Standard_True);
    op.SetArguments(args);
    op.SetTools(tools);
    op.Build();
    check(op.IsDone() && !op.HasErrors() && !op.Shape().IsNull(),"无法在实体表面分割边界");
    const auto result=op.Shape();
    TopTools_MapOfShape allowed;
    for(const auto &face:targets) {
        check(allowed.Add(face),"重复的投影目标面");
        if(!cylinder) check(op.Modified(face).Extent()>1,"投影没有分割所选平面");
    }
    for(TopExp_Explorer it(base,TopAbs_FACE);it.More();it.Next()) {
        check(allowed.Contains(it.Current()) || op.Modified(it.Current()).Extent()<=1,
              "投影线影响了未选择的面");
    }
    check(count(result,TopAbs_FACE)>count(base,TopAbs_FACE),"投影没有增加独立面");
    return result;
}

TopoDS_Shape project(const TopoDS_Shape &base,const Profile &p) {
    Bnd_Box bounds;
    BRepBndLib::AddOptimal(base,bounds,Standard_False,Standard_False);
    const auto a=bounds.CornerMin(),b=bounds.CornerMax();
    const auto center=a.Translated(gp_Vec(a,b)*.5);
    TopTools_ListOfShape tools,targets;
    for(const auto &sel:p.selectors) {
        auto target=planeFace(base,sel.first,sel.second);
        targets.Append(target);
        const auto plane=BRepAdaptor_Surface(target).Plane();
        for(const auto &path:p.loops) {
            for(size_t i=0;i<path.size();i++) {
                tools.Append(projectEdge(p,path[i],plane,p.mode==projectedChain && i==0,
                                         p.mode==projectedChain && i+1==path.size(),center,a.Distance(b)+1));
            }
        }
    }
    return split(base,tools,targets,false);
}
} // namespace

TopoDS_Shape imprint(const TopoDS_Shape &base,const std::vector<double> &args) {
    Profile p(args);
    TopoDS_Shape result;
    double change=0;
    if(p.mode<=projectedChain) {
        result=project(base,p);
    } else {
        TopTools_ListOfShape walls;
        TopoDS_Face patch;
        const bool cylinder=p.mode>=scribed;
        if(cylinder) {
            walls=cylindricalFaces(base,p);
            patch=cylinderPatch(p);
        } else {
            auto target=planeFace(base,p.selectors[0].first,p.selectors[0].second);
            walls.Append(target);
            patch=planarPatch(p,target);
        }
        checkFootprint(patch,walls,p.area);
        if(p.mode==scribed) {
            TopTools_ListOfShape tools;
            tools.Append(patch);
            result=split(base,tools,walls,true);
        } else {
            const bool cut=p.mode==engraved || p.mode==recessed;
            const double h=cut ? -p.depth : p.depth;
            TopoDS_Shape tool;
            if(cylinder) {
                check(p.radius+h>1.e-5,"包覆深度达到圆柱轴线");
                BRepOffsetAPI_MakeThickSolid wall;
                wall.MakeThickSolidBySimple(patch,h);
                check(wall.IsDone() && !wall.Shape().IsNull() && wall.Shape().ShapeType()==TopAbs_SOLID,
                      "无法构造包覆偏移与侧壁");
                auto solid=TopoDS::Solid(wall.Shape());
                check(BRepLib::OrientClosedSolid(solid),"包覆工具未闭合");
                tool=solid;
            } else {
                BRepPrimAPI_MakePrism prism(patch,gp_Vec(p.z)*h,Standard_True);
                check(prism.IsDone(),"平面包覆拉伸失败");
                tool=prism.Shape();
            }
            change=p.area*std::abs(h)*(cylinder ? 1+h/(2*p.radius) : 1);
            check(BRepCheck_Analyzer(tool,Standard_True).IsValid() &&
                  std::abs(solidVolume(tool)-change)<=std::max(1.e-6,change*2.e-6),
                  "包覆工具与展开轮廓不符");
            if(cut) change=-change;
            result=combine(base,tool,cut ? 2 : 1);
        }
    }
    const double before=solidVolume(base);
    check(count(result,TopAbs_SOLID)==1 &&
          std::abs(solidVolume(result)-before-change)<=
          std::max({1.e-6,before*1.e-9,std::abs(change)*2.e-6}),
          "面上特征穿透实体、与其他材料重叠或未能保持实体");
    BRepAlgoAPI_Check self(result,Standard_False,Standard_True);
    check(!self.HasErrors() && self.IsValid(),"面上特征自相交");
    return result;
}
} // namespace opensolid_desktop
