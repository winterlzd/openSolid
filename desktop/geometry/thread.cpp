#include "operations.hpp"
#include <BRepAdaptor_Surface.hxx>
#include <BRepAdaptor_Curve.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepPrimAPI_MakeCylinder.hxx>
#include <BRepTools.hxx>
#include <GC_MakeArcOfCircle.hxx>
#include <Geom_TrimmedCurve.hxx>
#include <TopTools_MapOfShape.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Circ.hxx>
#include <gp_Pln.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeSolid.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepBuilderAPI_Sewing.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepGProp.hxx>
#include <BRepLib.hxx>
#include <GProp_GProps.hxx>
#include <Geom_BSplineSurface.hxx>
#include <TColStd_Array1OfInteger.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TColgp_Array2OfPnt.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Solid.hxx>
#include <gp_Cylinder.hxx>
#include <algorithm>
#include <cmath>
#include <complex>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr double pi=3.14159265358979323846;
constexpr int degree=11;
using Complex=std::complex<double>;

void check(bool ok,const char *msg) {
    if(!ok) throw std::invalid_argument(msg);
}

// One coordinate factor of the screw surface is a spiral
//    (radius + v*dr) * exp(i*(angle + v*turn)).
// Interpolate its first five derivatives and value at both ends of each
// span. The degree-11 Hermite remainder for a unit circle is bounded by
// (pi/6)^12 / 12! per coordinate on a sixth turn.
// These are Bernstein coefficients, independent of the display mesh.
struct Spiral {
    int spans;
    TColStd_Array1OfReal knots;
    TColStd_Array1OfInteger mult;
    std::vector<Complex> poles;

    Spiral(double r0,double r1,double angle,double sweep)
        : spans(std::max(1,static_cast<int>(std::ceil(std::abs(sweep)/(pi/3))))),
          knots(1,spans+1),mult(1,spans+1),poles(spans*degree+1) {
        for(int i=0;i<=spans;++i) {
            knots(i+1)=double(i)/spans;
            mult(i+1)=(i==0 || i==spans) ? degree+1 : degree;
        }
        for(int i=0;i<spans;++i) {
            for(int end=0;end<2;++end) {
                const double u=double(i+end)/spans;
                const double sign=end?-1.:1.;
                const double r=r0+(r1-r0)*u, dr=sign*(r1-r0)/spans;
                const Complex speed(0,sign*sweep/spans);
                const Complex phase=std::polar(1.,angle+sweep*u);
                for(int k=0;k<=degree/2;++k) {
                    Complex power(1.,0.),pole(r,0.);
                    double coef=1;
                    for(int j=1;j<=k;++j) {
                        coef*=double(k-j+1)/(j*(degree-j+1));
                        pole+=coef*power*(r*speed+double(j)*dr);
                        power*=speed;
                    }
                    poles[i*degree+(end ? degree-k : k)]=phase*pole;
                }
            }
        }
    }
};

struct Thread {
    gp_Pnt origin;
    gp_Dir axis,x,y;
    int starts;
    bool cut,inward;
    double pitch,length,radius,height,land,tip,phase,omega;

    explicit Thread(const std::vector<double> &p) {
        check(p.size()==19 && p[9]>0 && p[9]<1.e4 && p[10]>0 && p[11]>=0 &&
              p[13]>=.01 && p[13]<=p[9] && p[12]>=.5*p[13] && p[12]+p[11]<=p[10]+1.e-6 &&
              p[12]/p[13]<=128.+1.e-8 && p[14]>=1 && p[14]<=8 && p[14]==std::trunc(p[14]),
              "螺纹长度、直径、头数或螺距无效");
        for(int i=16;i<19;i++) check(p[i]==0 || p[i]==1,"螺纹选项无效");
        origin=gp_Pnt(p[0],p[1],p[2]);
        axis=gp_Dir(p[3],p[4],p[5]);
        x=gp_Dir(p[6],p[7],p[8]);
        check(std::abs(axis.Dot(x))<1.e-8,"螺纹截面坐标系无效");
        y=axis.Crossed(x);
        radius=p[9];
        pitch=p[13];
        length=p[12];
        starts=static_cast<int>(p[14]);
        phase=p[15];
        omega=(p[16] ? -2*pi : 2*pi)/(pitch*starts);
        cut=p[17]!=0;
        inward=p[18]!=0;
        const bool decreasing=cut!=inward;
        height=(decreasing?-1:1)*5*std::sqrt(3.)*pitch/16.;
        land=(decreasing?7.:6.)*pitch/16.;
        tip=(decreasing?2.:1.)*pitch/16.;
    }

    TopTools_MapOfShape walls;

    void locate(const TopoDS_Shape &base,double span,double offset) {
        double area=0;
        gp_Pnt center;
        for(TopExp_Explorer it(base,TopAbs_FACE);it.More();it.Next()) {
            const auto face=TopoDS::Face(it.Current());
            BRepAdaptor_Surface surf(face,Standard_True);
            if(surf.GetType()!=GeomAbs_Cylinder) continue;
            const auto c=surf.Cylinder();
            const auto dir=c.Axis().Direction();
            if(std::abs(c.Radius()-radius)>1.e-6 || !dir.IsParallel(axis,1.e-8) ||
               ((face.Orientation()==TopAbs_REVERSED)==c.Direct())!=inward) continue;
            const double lo=surf.FirstVParameter(),hi=surf.LastVParameter();
            const auto mid=c.Location().Translated(gp_Vec(dir)*(.5*(lo+hi)));
            if(mid.Distance(origin)>1.e-6 || std::abs(hi-lo-span)>1.e-6) continue;
            GProp_GProps props;
            BRepGProp::SurfaceProperties(face,props,1.e-10);
            walls.Add(face);
            area+=props.Mass();
            radius=c.Radius();
            center=mid;
        }
        const double expected=2*pi*radius*span;
        check(std::abs(area-expected)<=std::max(1.e-7,expected*1.e-8) && area>0,
              "精确螺纹需要完整且无中断的圆柱面");
        origin=center.Translated(gp_Vec(axis)*(offset-.5*span));
    }

    gp_Pnt at(double z,double r,double angle) const {
        return origin.Translated(gp_Vec(axis)*z+gp_Vec(x)*(r*std::cos(angle))+gp_Vec(y)*(r*std::sin(angle)));
    }

    // Replacing a whole wall is safe only when no other feature enters
    // the machining band. Use two ordinary cylinders for the stock test.
    void checkStock(const TopoDS_Shape &base) const {
        const double reach=height+std::copysign(1.e-5,height);
        const double lo=radius+std::min(0.,reach),hi=radius+std::max(0.,reach);
        const gp_Ax2 frame(origin,axis,x);
        auto outside=BRepPrimAPI_MakeCylinder(frame,hi,length).Shape();
        auto inside=BRepPrimAPI_MakeCylinder(frame,lo,length).Shape();
        BRepAlgoAPI_Cut band(outside,inside);
        check(band.IsDone() && !band.HasErrors(),"无法确认螺纹的加工范围");
        BRepAlgoAPI_Common common;
        TopTools_ListOfShape args,tools;
        args.Append(base);
        tools.Append(band.Shape());
        common.SetArguments(args);
        common.SetTools(tools);
        common.SetNonDestructive(Standard_True);
        common.Build();
        check(common.IsDone() && !common.HasErrors() && !common.Shape().IsNull(),"无法确认螺纹余量");
        const auto stock=common.Shape();
        const double material=TopExp_Explorer(stock,TopAbs_SOLID).More() ? solidVolume(stock) : 0.;
        const double volume=pi*(hi*hi-lo*lo)*length;
        check(std::abs(material-(cut?volume:0.))<=std::max(1.e-6,volume*1.e-7),
              "螺纹与其他材料相交或壁厚不足");
    }

    using Ends=std::array<BRepBuilderAPI_MakeWire,2>;

    // At each axial station the flanks are Archimedean spirals. Tensor
    // this section with the axial spin. The last land joins directly to
    // the next start. No intersections of long helices are necessary.
    void addStart(int index,BRepBuilderAPI_Sewing &sew,Ends &rims,const bool flush[2]) const {
        struct Corner { double r,z; };
        const Corner corners[]={{radius,-land},{radius+height,-tip},{radius+height,tip},
                                {radius,land},{radius,pitch-land}};
        const double alpha=phase-std::copysign(index*2*pi/starts,omega);
        const Spiral travel(1.,1.,alpha,omega*length);
        Ends caps;
        for(int edge=0;edge<4;edge++) {
            const auto a=corners[edge],b=corners[edge+1];
            const Spiral section(a.r,b.r,-omega*a.z,-omega*(b.z-a.z));
            const int rows=static_cast<int>(travel.poles.size());
            const int cols=static_cast<int>(section.poles.size());
            TColgp_Array2OfPnt poles(1,rows,1,cols);
            for(int i=0;i<rows;i++) {
                const auto c=origin.Translated(gp_Vec(axis)*(length*i/(rows-1)));
                for(int j=0;j<cols;j++) {
                    const auto pt=travel.poles[i]*section.poles[j];
                    poles(i+1,j+1)=c.Translated(gp_Vec(x)*pt.real()+gp_Vec(y)*pt.imag());
                }
            }
            Handle(Geom_BSplineSurface) surface=new Geom_BSplineSurface(
                poles,travel.knots,section.knots,travel.mult,section.mult,degree,degree);
            BRepBuilderAPI_MakeFace face(surface,1.e-7);
            check(face.IsDone(),"螺纹螺旋面生成失败");
            sew.Add(face.Face());
            for(int j=0;j<2;++j) {
                if(!flush[j] && edge==3) continue;
                BRepBuilderAPI_MakeEdge side(surface->UIso(j));
                check(side.IsDone(),"螺纹端部曲线构造失败");
                if(flush[j]) rims[j].Add(side.Edge());
                else caps[j].Add(side.Edge());
            }
        }
        for(int j=0;j<2;++j) {
            if(flush[j]) continue;
            const double z=j*length,theta=alpha+omega*z;
            GC_MakeArcOfCircle arc(at(z,radius,theta-omega*land),at(z,radius,theta),at(z,radius,theta+omega*land));
            check(arc.IsDone(),"螺纹端部圆弧无效");
            caps[j].Add(BRepBuilderAPI_MakeEdge(arc.Value()).Edge());
            check(caps[j].IsDone(),"螺纹端部边界未闭合");
            BRepBuilderAPI_MakeFace cap(gp_Pln(at(z,0,0),axis),caps[j].Wire(),Standard_True);
            check(cap.IsDone(),"无法封闭螺纹的平面端部");
            sew.Add(cap.Face());
        }
    }

    // If the thread starts exactly at the end of the stock, substitute
    // just its complete circular wire. Preserve the other holes and rim.
    bool replaceRim(const TopoDS_Face &face,double z,BRepBuilderAPI_MakeWire &rim,BRepBuilderAPI_Sewing &sew) const {
        BRepAdaptor_Surface surf(face);
        if(surf.GetType()!=GeomAbs_Plane) return false;
        const auto pl=surf.Plane();
        const auto center=at(z,0,0);
        if(!pl.Axis().Direction().IsParallel(axis,1.e-8) || pl.Distance(center)>1.e-6) return false;
        const auto front=TopoDS::Face(face.Oriented(TopAbs_FORWARD));
        const auto outer=BRepTools::OuterWire(front);
        TopoDS_Wire target;
        for(TopExp_Explorer wi(front,TopAbs_WIRE);wi.More();wi.Next()) {
            double sweep=0;
            for(TopExp_Explorer ei(wi.Current(),TopAbs_EDGE);ei.More();ei.Next()) {
                BRepAdaptor_Curve curve(TopoDS::Edge(ei.Current()));
                if(curve.GetType()!=GeomAbs_Circle || std::abs(curve.Circle().Radius()-radius)>1.e-6 ||
                   curve.Circle().Location().Distance(center)>1.e-6) {sweep=0;break;}
                sweep+=std::abs(curve.LastParameter()-curve.FirstParameter());
            }
            if(std::abs(sweep-2*pi)<1.e-7) {target=TopoDS::Wire(wi.Current());break;}
        }
        if(target.IsNull()) return false;
        check(rim.IsDone() && !outer.IsNull() && outer.IsSame(target)!=inward,"螺纹端面内外环不符");
        BRepBuilderAPI_MakeFace mk(pl,inward?outer:rim.Wire(),Standard_True);
        if(inward) {
            BRepBuilderAPI_MakeFace disk(pl,rim.Wire(),Standard_True);
            check(disk.IsDone(),"螺纹孔边界未闭合");
            mk.Add(TopoDS::Wire(BRepTools::OuterWire(disk.Face()).Reversed()));
        }
        for(TopExp_Explorer wi(front,TopAbs_WIRE);wi.More();wi.Next())
            if(!wi.Current().IsSame(outer) && !wi.Current().IsSame(target)) mk.Add(TopoDS::Wire(wi.Current()));
        check(mk.IsDone(),"无法更新螺纹端面");
        sew.Add(mk.Face());
        return true;
    }

    TopoDS_Shape replaceWall(const TopoDS_Shape &base,double before,double after) const {
        BRepBuilderAPI_Sewing sew(1.e-6);
        sew.SetMaxTolerance(1.e-6);
        Ends rims;
        const bool flush[]={before<=1.e-7,after<=1.e-7};
        for(int i=0;i<starts;++i) addStart(i,sew,rims,flush);
        bool done[2]={};
        for(TopExp_Explorer it(base,TopAbs_FACE);it.More();it.Next()) {
            const auto f=TopoDS::Face(it.Current());
            if(walls.Contains(f)) continue;
            if(flush[0] && !done[0] && (done[0]=replaceRim(f,0,rims[0],sew))) continue;
            if(flush[1] && !done[1] && (done[1]=replaceRim(f,length,rims[1],sew))) continue;
            sew.Add(f);
        }
        for(int j=0;j<2;++j) {
            if(flush[j]) {
                check(done[j],"贯至端面的螺纹需要完整的平面圆环或圆盘");
            } else {
                const gp_Ax2 frame(at(j?length:-before,0,0),axis,x);
                BRepPrimAPI_MakeCylinder cylinder(frame,radius,j?after:before);
                sew.Add(cylinder.Face());
            }
        }
        sew.Perform();
        const auto shell=sew.SewedShape();
        check(!shell.IsNull() && shell.ShapeType()==TopAbs_SHELL && sew.NbFreeEdges()==0,
              "螺纹牙型与圆柱端面未缝合成闭壳");
        BRepBuilderAPI_MakeSolid make(TopoDS::Shell(shell));
        check(make.IsDone(),"无法建立螺纹实体");
        auto solid=make.Solid();
        check(BRepLib::OrientClosedSolid(solid) && BRepCheck_Analyzer(solid,Standard_True).IsValid(),
              "螺纹壁面未形成有效实体");
        return solid;
    }

    double volumeChange() const {
        // Integral of r dr d(theta) dz over the engaged tooth. The total
        // over all starts is independent of lead angle, phase and handedness.
        const double v=2*pi*length/pitch*std::abs(height)*
            (radius*(land+tip)+height*(land+2*tip)/3.);
        return cut ? -v : v;
    }
};
} // namespace

TopoDS_Shape threadSolid(const TopoDS_Shape &base,const std::vector<double> &p) {
    Thread t(p);
    t.locate(base,p[10],p[11]);
    t.checkStock(base);
    const auto result=t.replaceWall(base,p[11],p[10]-p[11]-p[12]);
    TopExp_Explorer solids(result,TopAbs_SOLID);
    check(solids.More(),"螺纹加工未保留实体");
    solids.Next();
    check(!solids.More(),"螺纹穿透了过薄的壁面或形成分离实体");
    const double before=solidVolume(base),delta=t.volumeChange();
    check(std::abs(solidVolume(result)-before-delta)<=std::max({1.e-6,std::abs(delta)*1.e-5,before*1.e-9}),
          "螺纹与其他材料相交或牙型体积不符");
    return result;
}
} // namespace opensolid_desktop
