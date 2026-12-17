#include "operations.hpp"
#include <BRepAdaptor_Surface.hxx>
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
constexpr int degree=13;
using Complex=std::complex<double>;

void check(bool ok,const char *msg) {
    if(!ok) throw std::invalid_argument(msg);
}

// One coordinate factor of the screw surface is a spiral
//    (radius + v*dr) * exp(i*(angle + v*turn)).
// Interpolate its first six derivatives and value at both ends of each
// span. The degree-13 Hermite remainder for a unit circle is bounded by
// (pi/4)^14 / 14! per coordinate on a quarter turn.
// These are Bernstein coefficients, independent of the display mesh.
struct Spiral {
    int spans;
    TColStd_Array1OfReal knots;
    TColStd_Array1OfInteger mult;
    std::vector<Complex> poles;

    Spiral(double r0,double r1,double angle,double sweep)
        : spans(std::max(1,static_cast<int>(std::ceil(std::abs(sweep)/(pi/2))))),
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
            area+=props.Mass();
            radius=c.Radius();
            center=mid;
        }
        const double expected=2*pi*radius*span;
        check(std::abs(area-expected)<=std::max(1.e-7,expected*1.e-8) && area>0,
              "精确螺纹需要完整且无中断的圆柱面");
        origin=center.Translated(gp_Vec(axis)*(offset-.5*span));
    }

    // At a fixed axial station a straight flank is an Archimedean spiral.
    // Tensor the spin with that section for planar, exactly located ends.
    TopoDS_Shape tooth(int index) const {
        const double overlap=.06*pitch;
        const double back=radius-std::copysign(overlap,height);
        const double wide=land+overlap/std::sqrt(3.);
        struct Corner {double r,z;};
        const Corner corners[4]={{back,-wide},{radius+height,-tip},{radius+height,tip},{back,wide}};
        const Spiral travel(1.,1.,phase+index*2*pi/starts,omega*length);
        BRepBuilderAPI_Sewing sew(1.e-6);
        BRepBuilderAPI_MakeWire start,end;
        for(int edge=0;edge<4;edge++) {
            const auto a=corners[edge],b=corners[(edge+1)%4];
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
            start.Add(BRepBuilderAPI_MakeEdge(surface->UIso(0.)).Edge());
            end.Add(BRepBuilderAPI_MakeEdge(surface->UIso(1.)).Edge());
        }
        check(start.IsDone() && end.IsDone(),"螺纹端部边界未闭合");
        BRepBuilderAPI_MakeFace first(start.Wire(),Standard_True),last(end.Wire(),Standard_True);
        check(first.IsDone() && last.IsDone(),"无法封闭螺纹的平面端部");
        sew.Add(first.Face());
        sew.Add(last.Face());
        sew.Perform();
        const auto shape=sew.SewedShape();
        check(!shape.IsNull() && shape.ShapeType()==TopAbs_SHELL && sew.NbFreeEdges()==0,
              "螺纹牙型无法缝合成闭壳");
        BRepBuilderAPI_MakeSolid make(TopoDS::Shell(shape));
        check(make.IsDone(),"无法建立螺纹工具");
        auto solid=make.Solid();
        check(BRepLib::OrientClosedSolid(solid) && BRepCheck_Analyzer(solid,Standard_True).IsValid(),
              "螺纹工具实体无效");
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
    std::vector<TopoDS_Shape> tools;
    for(int i=0;i<t.starts;i++) tools.push_back(t.tooth(i));
    const auto result=combine(base,group(tools),t.cut ? 2 : 1);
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
