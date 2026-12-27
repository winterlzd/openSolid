// Exact surface evaluations with adaptive quadrature for an offset wall.
// Integrating all ten polynomials together avoids ten nested pcurve
// integrations and exposes poorly converged higher moments.
#include "operations.hpp"

#include <Adaptor2d_Curve2d.hxx>
#include <BRepAdaptor_Curve2d.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepTools_WireExplorer.hxx>
#include <BRep_Tool.hxx>
#include <GCE2d_MakeSegment.hxx>
#include <Geom2dAdaptor_Curve.hxx>
#include <Geom2d_TrimmedCurve.hxx>
#include <Geom_BSplineSurface.hxx>
#include <Precision.hxx>
#include <GProp_GProps.hxx>
#include <Standard_Failure.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Vertex.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Pnt2d.hxx>
#include <gp_Vec.hxx>
#include <gp_Vec2d.hxx>

#include <algorithm>
#include <array>
#include <cmath>
#include <vector>

namespace opensolid_desktop {
namespace {
using Values = std::array<double,10>;
using Nodes = std::array<double,2>;

constexpr Nodes g8[] = {
    {.1834346424956498,.3626837833783620}, {.5255324099163290,.3137066458778873},
    {.7966664774136267,.2223810344533745}, {.9602898564975363,.1012285362903763},
};
constexpr Nodes g16[] = {
    {.09501250983763744,.1894506104550685}, {.2816035507792589,.1826034150449236},
    {.4580167776572274,.16915651939500254}, {.6178762444026438,.14959598881657673},
    {.755404408355003,.12462897125553387}, {.8656312023878318,.09515851168249278},
    {.9445750230732326,.06225352393864789}, {.9894009349916499,.027152459411754095},
};

struct Rect { double u0,u1,v0,v1; };

// Only integrate a rectangle if the four actual pcurves describe the
// four complete sides, exactly once. A hole, a diagonal trim, a curved
// boundary or a seam split by a Boolean uses the general OCCT algorithm.
bool rectangular(const TopoDS_Face &face,const BRepAdaptor_Surface &s) {
    const double u=s.FirstUParameter(), v=s.FirstVParameter();
    const double du=s.LastUParameter()-u, dv=s.LastVParameter()-v;
    if (!(du>0 && dv>0) || s.IsUPeriodic() || s.IsVPeriodic()) return false;
    auto corner=[&](const gp_Pnt2d &p) {
        const double x=(p.X()-u)/du, y=(p.Y()-v)/dv;
        if (!(std::abs(x-std::round(x))<1.e-11 && std::abs(y-std::round(y))<1.e-11 &&
              std::abs(x-.5)<.51 && std::abs(y-.5)<.51)) return -1;
        return (x>.5 ? 1 : 0) + (y>.5 ? 2 : 0);
    };
    int sides=0;
    for (TopExp_Explorer it(face,TopAbs_EDGE);it.More();it.Next()) {
        const auto &edge=TopoDS::Edge(it.Current());
        if (edge.Orientation()!=TopAbs_FORWARD && edge.Orientation()!=TopAbs_REVERSED) return false;
        BRepAdaptor_Curve2d c(edge,face);
        if (c.GetType()!=GeomAbs_Line) return false;
        int a=corner(c.Value(c.FirstParameter())), b=corner(c.Value(c.LastParameter()));
        if (a<0 || b<0 || (a^b)==0 || (a^b)==3) return false;
        if (a>b) std::swap(a,b);
        const int bit=1 << (a*4+b);
        if (sides & bit) return false;
        sides|=bit;
    }
    return sides==((1<<1)|(1<<2)|(1<<7)|(1<<11));
}

struct Flux {
    Values sums{}, magnitudes{};

    // For a homogeneous monomial p of degree k, div(X*p)=(3+k)*p.
    // Apply the divergence theorem with a common, nearby origin.
    void add(const gp_Pnt &p,double weight) {
        const double x=p.X(), y=p.Y(), z=p.Z();
        const Values values={weight/3.,weight*x/4.,weight*y/4.,weight*z/4.,
            weight*x*x/5.,weight*y*y/5.,weight*z*z/5.,
            weight*x*y/5.,weight*x*z/5.,weight*y*z/5.};
        for (size_t i=0;i<sums.size();++i) {
            sums[i]+=values[i];
            magnitudes[i]+=std::abs(values[i]);
        }
    }
};

template<size_t N>
Flux integrate(const BRepAdaptor_Surface &s,const Rect &r,const Nodes (&nodes)[N], const gp_Vec &shift) {
    Flux f;
    const double scale=(r.u1-r.u0)*(r.v1-r.v0)*.25;
    for (auto i:nodes) for (double x:{-i[0],i[0]}) {
        const double u=r.u0+(r.u1-r.u0)*(.5+.5*x);
        for (auto j:nodes) for (double y:{-j[0],j[0]}) {
            const double v=r.v0+(r.v1-r.v0)*(.5+.5*y);
            gp_Pnt p;
            gp_Vec a,b;
            s.D1(u,v,p,a,b);
            p.Translate(shift);
            f.add(p,scale*i[1]*j[1]*a.Crossed(b).Dot(gp_Vec(p.XYZ())));
        }
    }
    return f;
}

struct Sum {
    Values total{}, residue{};
    double absoluteVolume=0.;
    int budget=2048;
    int sections=262144;
    gp_Vec shift{0.,0.,0.};

    bool cell(const BRepAdaptor_Surface &s,const Rect &r,double sign,int depth) {
        if (--budget<0) return false;
        const auto fine=integrate(s,r,g16,shift), coarse=integrate(s,r,g8,shift);
        for (size_t k=0;k<total.size();++k) {
            if (!std::isfinite(fine.sums[k]) || !std::isfinite(coarse.sums[k])) return false;
            if (std::abs(fine.sums[k]-coarse.sums[k])>1.e-10*fine.magnitudes[k]+1.e-14) {
                if (depth>=6) return false;
                const double u=(r.u0+r.u1)/2, v=(r.v0+r.v1)/2;
                return cell(s,{r.u0,u,r.v0,v},sign,depth+1) &&
                       cell(s,{u,r.u1,r.v0,v},sign,depth+1) &&
                       cell(s,{r.u0,u,v,r.v1},sign,depth+1) &&
                       cell(s,{u,r.u1,v,r.v1},sign,depth+1);
            }
        }
        accumulate(fine,sign);
        return true;
    }

    void accumulate(const Flux &fine, double sign) {
        for (size_t k=0;k<total.size();++k) {
            const double y=sign*fine.sums[k]-residue[k];
            const double t=total[k]+y;
            residue[k]=(t-total[k])-y;
            total[k]=t;
        }
        absoluteVolume+=fine.magnitudes[0];
    }
};

std::vector<double> intervals(const BRepAdaptor_Surface &s,bool u) {
    const int n=u?s.NbUIntervals(GeomAbs_CN):s.NbVIntervals(GeomAbs_CN);
    if (n<1 || n>2048) return {};
    TColStd_Array1OfReal a(1,n+1);
    if (u) s.UIntervals(a,GeomAbs_CN); else s.VIntervals(a,GeomAbs_CN);
    std::vector<double> ts{u?s.FirstUParameter():s.FirstVParameter()};
    const double last=u?s.LastUParameter():s.LastVParameter();
    for (int k=2;k<=n;++k) if (a(k)>ts.back() && a(k)<last) ts.push_back(a(k));
    ts.push_back(last);
    return ts;
}

// A dense trim can cross hundreds of knots. Apply Green's theorem
// along the oriented pcurves, subtracting holes. The inner integral
// runs across a single span. No display mesh enters the calculation.
enum class SectionKind { Affine, Chord, Curved };

struct TrimBoundary {
    const BRepAdaptor_Surface &surface;
    bool alongU, area;
    double start;
    Sum &sum;
    SectionKind kind;

    // Su x Sv is affine in r. For area integrate its norm, checking a
    // second rule as the surface may be close to a singularity.
    template<size_t N>
    static double length(const gp_Vec &a, const gp_Vec &b, const Nodes (&rule)[N]) {
        double result=0.;
        for (auto pair:rule) for (double x:{-pair[0],pair[0]})
            result+=pair[1]*(a+b*x).Magnitude();
        return result;
    }

    // A rational degree-one section is a straight segment with a
    // nonuniform speed. Reparameterize it by its two endpoints. Any
    // tangent motion of the moving endpoint parallel to the chord
    // vanishes in the cross product, even for nonseparable weights.
    bool chord(const gp_Pnt2d &uv, double weight, Flux &out) const {
        gp_Pnt a,b;
        gp_Vec au,av,bu,bv;
        surface.D1(alongU ? start : uv.X(),alongU ? uv.Y() : start,a,au,av);
        surface.D1(uv.X(),uv.Y(),b,bu,bv);
        const gp_Vec delta(a,b);
        const auto n0=alongU ? delta.Crossed(av) : au.Crossed(delta);
        const auto n1=alongU ? delta.Crossed(bv) : bu.Crossed(delta);
        const auto mid=(n1+n0)*.5, slope=(n1-n0)*.5;
        if (area) {
            const double fine=length(mid,slope,g16);
            if (std::abs(fine-length(mid,slope,g8))>1.e-10*fine) return false;
            out.sums[0]+=weight*fine;
            out.magnitudes[0]+=std::abs(weight*fine);
        } else {
            constexpr double node=.577350269189625765;
            a.Translate(sum.shift);
            for (double x:{-node,node}) {
                const auto p=a.Translated(delta*(.5+.5*x));
                out.add(p,weight*(mid+slope*x).Dot(gp_Vec(p.XYZ())));
            }
        }
        return true;
    }

    // A small rolling-ball fillet has a curved (usually rational
    // quadratic) cross-section. Integrate all ten terms together over
    // one span. Subdivide that span independently of the pcurve.
    template<size_t N>
    Flux section(const gp_Pnt2d &uv, double lo, double hi, const Nodes (&rule)[N]) const {
        Flux f;
        for (auto pair:rule) for (double x:{-pair[0],pair[0]}) {
            const double r=lo+(hi-lo)*(.5+.5*x);
            gp_Pnt p;
            gp_Vec du,dv;
            surface.D1(alongU ? r : uv.X(),alongU ? uv.Y() : r,p,du,dv);
            const auto n=du.Crossed(dv);
            const double w=pair[1]*(hi-lo);
            if (area) {
                const double value=w*n.Magnitude();
                f.sums[0]+=value;
                f.magnitudes[0]+=std::abs(value);
            } else {
                p.Translate(sum.shift);
                f.add(p,w*n.Dot(gp_Vec(p.XYZ())));
            }
        }
        return f;
    }

    bool curved(const gp_Pnt2d &uv, double lo, double hi, double weight, Flux &out, int depth=0) const {
        if (--sum.sections<0) return false;
        const auto fine=section(uv,lo,hi,g16), coarse=section(uv,lo,hi,g8);
        for (size_t i=0;i<fine.sums.size();++i) {
            if (!std::isfinite(fine.sums[i]) || !std::isfinite(coarse.sums[i])) return false;
            if (std::abs(fine.sums[i]-coarse.sums[i])>1.e-10*fine.magnitudes[i]+1.e-14) {
                const double mid=lo+(hi-lo)*.5;
                if (depth>=6 || mid==lo || mid==hi) return false;
                return curved(uv,lo,mid,weight,out,depth+1) && curved(uv,mid,hi,weight,out,depth+1);
            }
        }
        for (size_t i=0;i<fine.sums.size();++i) {
            out.sums[i]+=weight*fine.sums[i];
            out.magnitudes[i]+=std::abs(weight)*fine.magnitudes[i];
        }
        return true;
    }

    template<size_t N>
    bool evaluate(const Adaptor2d_Curve2d &curve, double lo, double hi,
                  const Nodes (&rule)[N], Flux &out) const {
        const double radius=area && surface.GetType()==GeomAbs_Cylinder ? surface.Cylinder().Radius() : 0.;
        for (auto pair:rule) for (double x:{-pair[0],pair[0]}) {
            gp_Pnt2d uv;
            gp_Vec2d d;
            curve.D1(lo+(hi-lo)*(.5+.5*x),uv,d);
            const double span=(alongU ? uv.X() : uv.Y())-start;
            const double common=pair[1]*(hi-lo)*.25*(alongU ? d.Y() : -d.X());
            const double weight=common*span;
            if (weight==0.) continue;
            if (kind==SectionKind::Chord) {
                if (!chord(uv,common,out)) return false;
                continue;
            }
            if (kind==SectionKind::Curved) {
                if (!curved(uv,start,alongU ? uv.X() : uv.Y(),common,out)) return false;
                continue;
            }
            if (radius>0.) {
                // The area Jacobian is constant on the whole cylinder.
                const double value=weight*2.*radius;
                out.sums[0]+=value;
                out.magnitudes[0]+=std::abs(value);
                continue;
            }
            // Two-point Gauss is exact for moments: position and normal
            // are affine and their scalar product is at most linear in r.
            constexpr double node=.577350269189625765;
            gp_Vec normals[2];
            for (int i=0;i<2;++i) {
                const double r=start+span*(i ? .5+.5*node : .5-.5*node);
                gp_Pnt p;
                gp_Vec du,dv;
                surface.D1(alongU ? r : uv.X(),alongU ? uv.Y() : r,p,du,dv);
                normals[i]=du.Crossed(dv);
                if (!area) {
                    p.Translate(sum.shift);
                    out.add(p,weight*normals[i].Dot(gp_Vec(p.XYZ())));
                }
            }
            if (area) {
                const gp_Vec a=(normals[0]+normals[1])*.5;
                const gp_Vec b=(normals[1]-normals[0])*(.5/node);
                const double inner=length(a,b,g16);
                if (std::abs(inner-length(a,b,g8))>1.e-10*inner) return false;
                out.sums[0]+=weight*inner;
                out.magnitudes[0]+=std::abs(weight*inner);
            }
        }
        return true;
    }

    bool segment(const Adaptor2d_Curve2d &curve, double a, double b,
                 double sign, int depth=0) const {
        if (--sum.budget<0) return false;
        Flux fine,coarse;
        if (!evaluate(curve,a,b,g16,fine) || !evaluate(curve,a,b,g8,coarse)) return false;
        for (size_t i=0;i<fine.sums.size();++i) {
            if (!std::isfinite(fine.sums[i]) || !std::isfinite(coarse.sums[i])) return false;
            if (std::abs(fine.sums[i]-coarse.sums[i])>1.e-9*fine.magnitudes[i]+1.e-13) {
                const double mid=a+(b-a)*.5;
                if (depth>=10 || !(a<mid && mid<b)) return false;
                return segment(curve,a,mid,sign,depth+1) && segment(curve,mid,b,sign,depth+1);
            }
        }
        sum.accumulate(fine,sign);
        return true;
    }

    // Split each pcurve span at crossings of knots in the non-linear
    // parameter. A spline pcurve need not have a linear parameterization.
    bool edge(const Adaptor2d_Curve2d &curve, const std::vector<double> &knots,
              double sign) const {
        const int n=curve.NbIntervals(GeomAbs_CN);
        if (n<1 || n>sum.budget) return false;
        TColStd_Array1OfReal cuts(1,n+1);
        curve.Intervals(cuts,GeomAbs_CN);
        auto parameter=[&](double t) {
            const auto p=curve.Value(t);
            return alongU ? p.Y() : p.X();
        };
        for (int i=1;i<=n;++i) {
            const double a=cuts(i), b=cuts(i+1);
            if (!(a<b)) return false;
            const double x=parameter(a),y=parameter(b);
            if (!std::isfinite(x) || !std::isfinite(y)) return false;
            auto first=std::upper_bound(knots.begin()+1,knots.end()-1,std::min(x,y));
            auto last=std::lower_bound(first,knots.end()-1,std::max(x,y));
            double previous=a;
            while (first!=last) {
                const double target=x<y ? *first++ : *--last;
                double lo=a,hi=b;
                for (int k=0;k<44;++k) {
                    const double mid=lo+(hi-lo)*.5;
                    if ((parameter(mid)<target)==(x<y)) lo=mid;
                    else hi=mid;
                }
                const double cut=lo+(hi-lo)*.5;
                if (cut>previous && !segment(curve,previous,cut,sign)) return false;
                previous=cut;
            }
            if (previous<b && !segment(curve,previous,b,sign)) return false;
        }
        return true;
    }

    // Green's theorem requires a closed path in parameter space. On
    // imported threads the two pcurves at a *shared* vertex may end at
    // slightly different positions, both within its model tolerance.
    // Integrate the short missing interval, without healing or modifying
    // any geometry. Never bridge a seam or join separate wires.
    bool junction(const TopoDS_Vertex &vertex, const gp_Pnt2d &a, const gp_Pnt2d &b,
                  const std::vector<double> &knots) const {
        if (a.IsEqual(b,Precision::PConfusion())) return true;
        if ((surface.IsUPeriodic() && std::abs(b.X()-a.X())>surface.UPeriod()*.5) ||
            (surface.IsVPeriodic() && std::abs(b.Y()-a.Y())>surface.VPeriod()*.5)) return false;
        const auto point=BRep_Tool::Pnt(vertex);
        const auto tolerance=BRep_Tool::Tolerance(vertex)+Precision::Confusion();
        for (double f:{0.,.25,.5,.75,1.}) {
            const auto p=surface.Value(a.X()+f*(b.X()-a.X()),a.Y()+f*(b.Y()-a.Y()));
            if (!(point.Distance(p)<=tolerance)) return false;
        }
        return edge(Geom2dAdaptor_Curve(GCE2d_MakeSegment(a,b).Value()),knots,1.);
    }

    bool wire(const TopoDS_Wire &w, const TopoDS_Face &face,
              const std::vector<double> &knots) const {
        int remaining=0;
        for (TopExp_Explorer it(w,TopAbs_EDGE);it.More();it.Next()) ++remaining;
        gp_Pnt2d startUV,endUV;
        TopoDS_Vertex startVertex,previous;
        for (BRepTools_WireExplorer it(w,face);it.More();it.Next()) {
            // A disconnected or branched wire can be only partly visited.
            if (--remaining<0) return false;
            const auto &e=it.Current();
            if (e.Orientation()!=TopAbs_FORWARD && e.Orientation()!=TopAbs_REVERSED) return false;
            BRepAdaptor_Curve2d curve(e,face);
            const bool forward=e.Orientation()==TopAbs_FORWARD;
            const auto a=curve.Value(forward ? curve.FirstParameter() : curve.LastParameter());
            const auto v=TopExp::FirstVertex(e,Standard_True);
            if (v.IsNull()) return false;
            if (startVertex.IsNull()) {
                startUV=a;
                startVertex=v;
            } else if (!v.IsSame(previous) || !junction(v,endUV,a,knots)) return false;
            if (!edge(curve,knots,forward ? 1. : -1.)) return false;
            endUV=curve.Value(forward ? curve.LastParameter() : curve.FirstParameter());
            previous=TopExp::LastVertex(e,Standard_True);
        }
        return !remaining && !startVertex.IsNull() && previous.IsSame(startVertex) &&
               junction(startVertex,endUV,startUV,knots);
    }
};

bool hasDenseTrims(const TopoDS_Face &face) {
    for (TopExp_Explorer it(face,TopAbs_EDGE);it.More();it.Next()) {
        BRepAdaptor_Curve2d c(TopoDS::Edge(it.Current()),face);
        if (c.GetType()==GeomAbs_BSplineCurve && c.NbIntervals(GeomAbs_CN)>=8) return true;
    }
    return false;
}

bool trimmed(const TopoDS_Face &input, const BRepAdaptor_Surface &s, bool area, Sum &sum) {
    const auto face=TopoDS::Face(input.Oriented(TopAbs_FORWARD));
    bool alongU=false;
    auto kind=SectionKind::Affine;
    if (s.GetType()==GeomAbs_BSplineSurface) {
        const int nu=s.NbUPoles(), nv=s.NbVPoles();
        if (std::max(nu,nv)>4097 || nu*nv>65536 ||
            (std::max(nu,nv)<8 && !hasDenseTrims(face))) return false;
        const auto spline=s.BSpline();
        if (spline.IsNull()) return false;
        // A trimmed patch may have extension poles outside the face.
        // Extra knots outside the active span do not break affinity.
        auto singleSpan=[&](bool u) {
            if (u ? s.IsUPeriodic() : s.IsVPeriodic()) return false;
            const double lo=u ? s.FirstUParameter() : s.FirstVParameter();
            const double hi=u ? s.LastUParameter() : s.LastVParameter();
            const int nk=u ? spline->NbUKnots() : spline->NbVKnots();
            for (int k=2;k<nk;++k) {
                const double knot=u ? spline->UKnot(k) : spline->VKnot(k);
                if (knot>lo && knot<hi) return false;
            }
            return hi>lo;
        };
        const bool u=singleSpan(true), v=singleSpan(false);
        if (!u && !v) return false;
        alongU=u && (!v || s.UDegree()<=s.VDegree());
        const int degree=alongU ? s.UDegree() : s.VDegree();
        if (degree>4) return false;
        if (degree>1) {
            kind=SectionKind::Curved;
        } else {
            // Degree one alone does not imply an affine parameter.
            for (int i=1;i<=(alongU ? nv : nu);++i) {
                const double w=alongU ? spline->Weight(1,i) : spline->Weight(i,1);
                for (int j=2;j<=(alongU ? nu : nv);++j) {
                    if ((alongU ? spline->Weight(j,i) : spline->Weight(i,j))!=w)
                        kind=SectionKind::Chord;
                }
            }
        }
    } else if (s.GetType()==GeomAbs_Cylinder || s.GetType()==GeomAbs_Cone) {
        if (!hasDenseTrims(face)) return false;
    } else return false;
    const auto knots=intervals(s,!alongU);
    if (knots.empty()) return false;
    const double start=alongU ? s.FirstUParameter() : s.FirstVParameter();
    TrimBoundary boundary{s,alongU,area,start,sum,kind};
    sum.budget=65536;
    for (TopExp_Explorer it(face,TopAbs_WIRE);it.More();it.Next()) {
        if (!boundary.wire(TopoDS::Wire(it.Current()),face,knots)) return false;
    }
    if (!(std::abs(sum.total[0])>1.e-8*sum.absoluteVolume)) return false;
    for (double x:sum.total) if (!std::isfinite(x)) return false;
    return true;
}

// Signed mass, first moments and inertia about the same cone apex as
// BRepGProp_VinertGK. Keep the origin local when combining faces so
// that mixed solids with planar caps or trimmed walls use one frame.
class PatchMoments final : public GProp_GProps {
public:
    PatchMoments(const gp_Pnt &pivot, const Values &v) : GProp_GProps(pivot) {
        dim=v[0];
        g.SetCoord(v[1]/dim,v[2]/dim,v[3]/dim);
        inertia.SetCols(gp_XYZ(v[5]+v[6],-v[7],-v[8]),
                        gp_XYZ(-v[7],v[4]+v[6],-v[9]),
                        gp_XYZ(-v[8],-v[9],v[4]+v[5]));
    }
};
} // namespace

bool trimmedPatchArea(const TopoDS_Face &face, double &result) {
    try {
        Sum sum;
        if (!trimmed(face,BRepAdaptor_Surface(face),true,sum)) return false;
        result=std::abs(sum.total[0]);
        return true;
    } catch (const Standard_Failure &) {
        return false;
    }
}

// Integrate all ten terms together for dense trimmed faces and intact
// high-degree rectangular patches. A failed convergence or eligibility
// check leaves the caller's mass properties completely unchanged.
bool addPatchMoments(const TopoDS_Face &face, const gp_Pnt &pivot, GProp_GProps &volume) {
    try {
        const BRepAdaptor_Surface s(face);
        Sum boundary;
        boundary.shift=gp_Vec(pivot,gp_Pnt(0,0,0));
        if (trimmed(face,s,false,boundary)) {
            if (face.Orientation()==TopAbs_REVERSED)
                for (auto &x:boundary.total) x=-x;
            volume.Add(PatchMoments(pivot,boundary.total));
            return true;
        }
        if (s.GetType()!=GeomAbs_BSplineSurface ||
            std::max(s.UDegree(),s.VDegree())<5 || !rectangular(face,s)) return false;
        const auto u=intervals(s,true), v=intervals(s,false);
        if (u.empty() || v.empty() || (u.size()-1)*(v.size()-1)>4096) return false;
        const double sign=face.Orientation()==TopAbs_FORWARD?1.:-1.;
        Sum sum;
        sum.budget=32768;
        sum.shift=gp_Vec(pivot,gp_Pnt(0,0,0));
        for (size_t i=1;i<u.size();++i) for (size_t j=1;j<v.size();++j)
            if (!sum.cell(s,{u[i-1],u[i],v[j-1],v[j]},sign,0)) return false;
        if (!(std::abs(sum.total[0])>1.e-8*sum.absoluteVolume)) return false;
        for (double x:sum.total) if (!std::isfinite(x)) return false;
        volume.Add(PatchMoments(pivot,sum.total));
        return true;
    } catch (const Standard_Failure &) {
        return false;
    }
}

bool offsetWallMoments(const TopoDS_Shape &local,std::array<double,10> &out) {
    std::vector<TopoDS_Face> faces;
    bool offset=false;
    for (TopExp_Explorer it(local,TopAbs_FACE);it.More();it.Next()) {
        const auto &face=TopoDS::Face(it.Current());
        if (face.Orientation()!=TopAbs_FORWARD && face.Orientation()!=TopAbs_REVERSED) return false;
        const auto type=BRepAdaptor_Surface(face).GetType();
        if (type==GeomAbs_OffsetSurface) offset=true;
        else if (type!=GeomAbs_BSplineSurface) return false;
        faces.push_back(face);
        if (faces.size()>6) return false;
    }
    if (!offset || faces.size()!=6) return false;
    Sum sum;
    for (const auto &face:faces) {
        const BRepAdaptor_Surface s(face);
        if (!rectangular(face,s)) return false;
        const auto u=intervals(s,true),v=intervals(s,false);
        if (u.empty() || v.empty()) return false;
        const double sign=face.Orientation()==TopAbs_FORWARD?1.:-1.;
        for (size_t i=1;i<u.size();++i) for (size_t j=1;j<v.size();++j)
            if (!sum.cell(s,{u[i-1],u[i],v[j-1],v[j]},sign,0)) return false;
    }
    auto &a=sum.total;
    if (!(a[0]>1.e-8*sum.absoluteVolume)) return false;
    const double x=a[1]/a[0], y=a[2]/a[0], z=a[3]/a[0];
    const double xx=a[4]-x*a[1], yy=a[5]-y*a[2], zz=a[6]-z*a[3];
    if (!(xx>0 && yy>0 && zz>0)) return false;
    out={a[0],x,y,z,yy+zz,xx+zz,xx+yy,x*a[2]-a[7],x*a[3]-a[8],y*a[3]-a[9]};
    return true;
}
} // namespace opensolid_desktop
