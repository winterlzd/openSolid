#include "measure.hpp"
#include "analytic_support.hpp"
#include <BRep_Builder.hxx>
#include <TopoDS_Compound.hxx>

#include <BRepBuilderAPI_MakeVertex.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepExtrema_DistShapeShape.hxx>
#include <BRepAdaptor_Curve.hxx>
#include <Geom2d_Curve.hxx>
#include <Geom_BSplineSurface.hxx>
#include <ElSLib.hxx>
#include <BRep_Tool.hxx>
#include <GCPnts_AbscissaPoint.hxx>
#include <Precision.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopLoc_Location.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopTools_IndexedDataMapOfShapeListOfShape.hxx>
#include <Geom_BSplineCurve.hxx>
#include <Geom2d_BSplineCurve.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Vertex.hxx>
#include <gp_Circ.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Trsf.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <istream>
#include <ostream>
#include <stdexcept>
#include <vector>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *why) {
    if (!ok) throw std::invalid_argument(why);
}

template<class T> T get(std::istream &in) {
    T x{};
    in.read(reinterpret_cast<char *>(&x), sizeof x);
    return x;
}

template<class T> void put(std::ostream &out, T x) {
    out.write(reinterpret_cast<const char *>(&x), sizeof x);
}

enum Selection : uint32_t { point = 0, face = 1, edge = 2, body = 3, pairDistance = 4 };

TopoDS_Shape joined(const TopoDS_Shape &a,const TopoDS_Shape &b) {
    TopoDS_Compound pair;
    BRep_Builder builder;
    builder.MakeCompound(pair);
    builder.Add(pair,a);
    builder.Add(pair,b);
    return pair;
}

// Occurrence indices exist for one immutable checkpoint. The desktop
// resolves public TopoIDs before writing the request. Recheck both the
// count and the integrated areas after reading the same B-Rep.
struct Product {
    TopoDS_Shape shape;
    std::vector<TopoDS_Face> faces;
    // A long chain can reference the same many-sided cap on every edge.
    // Cache the integral for this immutable request, never the comparison
    // with a caller's expected area or the adjacency checks.
    mutable std::vector<double> areas;

    double faceArea(uint32_t index, FaceIntegral area) const {
        if (areas.empty()) areas.resize(faces.size());
        auto &value = areas[index-1];
        if (value == 0) value = area(faces[index-1]);
        return value;
    }

    TopoDS_Shape at(uint32_t i, uint32_t mate, double expected, FaceIntegral area) const {
        check(i && i <= faces.size() && mate <= faces.size() && mate != i, "精确测量面索引失效");
        const auto &f = faces[i-1];
        double actual = faceArea(i,area);
        if (mate) {
            const auto &g = faces[mate-1];
            const auto s = analyticSupport(BRepAdaptor_Surface(f));
            check(s.kind >= 2 && s.kind <= 5 && s.matches(analyticSupport(BRepAdaptor_Surface(g))), "周期曲面支撑不一致");
            TopTools_IndexedMapOfShape edges;
            TopExp::MapShapes(f,TopAbs_EDGE,edges);
            bool adjacent = false;
            for (TopExp_Explorer it(g,TopAbs_EDGE); it.More(); it.Next())
                if (edges.Contains(it.Current()) && !BRep_Tool::Degenerated(TopoDS::Edge(it.Current()))) adjacent = true;
            check(adjacent, "周期曲面没有连续的公共边");
            actual += faceArea(mate,area);
        }
        check(expected > 0 && std::isfinite(expected) &&
              std::abs(expected-actual) <= std::max(1.e-7, 1.e-7*expected), "测量面的面积校验失败，请重新构建");
        return mate ? joined(f,faces[mate-1]) : TopoDS_Shape(f);
    }

    TopoDS_Shape solid(uint32_t anchor) const {
        check(anchor <= faces.size(), "实体定位面无效");
        TopoDS_Shape match;
        for (TopExp_Explorer it(shape,TopAbs_SOLID); it.More(); it.Next()) {
            if (anchor) {
                TopExp_Explorer f(it.Current(),TopAbs_FACE);
                for (; f.More(); f.Next()) if (f.Current().IsEqual(faces[anchor-1])) break;
                if (!f.More()) continue;
            }
            check(match.IsNull(), "实体定位面有多个符合的实体");
            match = it.Current();
        }
        check(!match.IsNull(), "找不到测量实体");
        return match;
    }
};

using Witness = std::vector<gp_Pnt>;
Witness readWitness(std::istream &in, bool enabled) {
    if (!enabled) return {};
    const auto count=get<uint32_t>(in);
    check(count==0 || (count>=2 && count<=5),"边线见证数量错误");
    Witness points;
    for (uint32_t i=0;i<count;++i) {
        double x=get<double>(in),y=get<double>(in),z=get<double>(in);
        check(std::isfinite(x)&&std::isfinite(y)&&std::isfinite(z),"边线见证无效");
        points.emplace_back(x,y,z);
    }
    return points;
}

// A cylinder seam may cut a closed intersection anywhere inside a spline
// span. Recover the connected cycle first, then order its charts by U.
// Keep the original edge and pcurve together for the final 3D check.
struct PeriodicPath {
    struct Piece {
        TopoDS_Edge edge;
        Handle(Geom2d_Curve) pc;
        double a,b,first,last;
        TopoDS_Vertex start,end;
        std::vector<double> lengths;
    };
    std::vector<Piece> pieces;
    double origin=0,period=0,phasePeriod=0;
    bool alongV=false;
    bool spiral=false;
    bool axialFold=false;
    bool localCharts=false;
    TopoDS_Edge seed;

    TopoDS_Shape collect(const TopoDS_Face &face,const TopTools_IndexedMapOfShape &shared,const Witness &w) {
        BRepAdaptor_Surface s(face,false);
        spiral=w.front().Distance(w.back())>1e-6;
        // The fixed coordinate advances along the seam for an open
        // spiral and around the periodic axis for a closed intersection.
        phasePeriod=s.IsVPeriodic()?s.VPeriod():s.UPeriod();
        alongV=s.IsVPeriodic()!=spiral;
        origin=alongV?s.FirstVParameter():s.FirstUParameter();
        period=(alongV?s.LastVParameter():s.LastUParameter())-origin;
        constexpr double tol=1e-6;
        TopTools_IndexedMapOfShape vertices;
        std::vector<std::vector<int>> incident(1);
        for(int i=1;i<=shared.Extent();++i) {
            const auto &e=TopoDS::Edge(shared(i));
            for(const auto &v:{TopExp::FirstVertex(e),TopExp::LastVertex(e)}) {
                const int k=vertices.Add(v);
                if(size_t(k)==incident.size()) incident.emplace_back();
                incident[k].push_back(i);
            }
        }
        int anchor=0;
        for(int i=1;i<=vertices.Extent();++i) {
            if(BRep_Tool::Pnt(TopoDS::Vertex(vertices(i))).Distance(w.front())>tol) continue;
            check(!anchor,"周期缝见证对应多个顶点"); anchor=i;
        }
        check(anchor,"周期缝见证顶点缺失");
        int at=anchor,prior=0;
        BRep_Builder builder; TopoDS_Compound cycle; builder.MakeCompound(cycle);
        do {
            const auto &pair=incident[at];
            check(pair.size()==(spiral && !prior?1:2) && pieces.size()<64,"周期碎边分叉或数量超限");
            const int i=pair[0]==prior?pair[1]:pair[0];
            auto e=TopoDS::Edge(shared(i));
            if(!prior) seed=e;
            double a,b;
            auto pc=BRep_Tool::CurveOnSurface(e,face,a,b);
            check(!pc.IsNull() && b>a && BRep_Tool::SameParameter(e),"周期碎边缺少同步参数曲线");
            if(alongV) pc=Handle(Geom2d_Curve)::DownCast(pc->Mirrored(gp_Ax2d(gp_Pnt2d(0,0),gp_Dir2d(1,1))));
            else if(spiral) pc=Handle(Geom2d_Curve)::DownCast(pc->Copy());
            auto start=TopExp::FirstVertex(e),end=TopExp::LastVertex(e);
            const bool forward=vertices.FindIndex(start)==at;
            at=forward?vertices.FindIndex(end):vertices.FindIndex(start);
            prior=i;
            if(spiral?!forward:pc->Value(a).X()>pc->Value(b).X()) {std::swap(a,b);std::swap(start,end);}
            double first=(pc->Value(a).X()-origin)/period;
            const double shift=spiral?0:std::floor(first+1e-9);
            first-=shift;
            double last=first;
            const int divisions=spiral?256:64;
            for(int j=1;j<=divisions;++j) {
                const double next=(pc->Value(a+(b-a)*j/divisions).X()-origin)/period-shift;
                if(next<=last){check(spiral,"周期碎边参数回折");axialFold=true;}last=next;
            }
            pieces.push_back({e,pc,a,b,first,last,start,end,{}});
            builder.Add(cycle,e);
            if(spiral && incident[at].size()==1) break;
        } while(at!=anchor);
        if(!spiral) std::sort(pieces.begin(),pieces.end(),[](const Piece &x,const Piece &y){return x.first<y.first;});
        check(pieces.front().start.IsSame(vertices(anchor)) && std::abs(pieces.front().first)<1e-8 &&
              std::abs(pieces.back().last-1)<1e-8,"周期剪裁边未完整覆盖参数域");
        if(spiral) check(BRep_Tool::Pnt(pieces.back().end).Distance(w.back())<=tol,"螺旋交线终点失配");
        for(size_t i=0;i+size_t(spiral)<pieces.size();++i) {
            const auto &x=pieces[i], &y=pieces[(i+1)%pieces.size()];
            const double delta=x.pc->Value(x.b).Y()-y.pc->Value(y.a).Y();
            if(spiral) y.pc->Translate(gp_Vec2d(0,phasePeriod*std::round(delta/phasePeriod)));
            check(x.end.IsSame(y.start) && std::abs(x.last-y.first-(i+1==pieces.size()?1.:0.))<1e-8 &&
                  std::abs(x.pc->Value(x.b).Y()-y.pc->Value(y.a).Y())<1e-7,"周期碎边存在断口或重叠");
            gp_Pnt p,q;gp_Vec u,v;
            BRepAdaptor_Curve(x.edge).D1(x.b,p,u); BRepAdaptor_Curve(y.edge).D1(y.a,q,v);
            if(x.a>x.b) u.Reverse();
            if(y.a>y.b) v.Reverse();
            check(p.Distance(q)<=tol && u.Magnitude()>1e-12 && v.Magnitude()>1e-12 && u.Angle(v)<=1e-5,"周期碎边接缝不相切");
        }
        if(axialFold) {
            // Switch the independent coordinate only after the incident
            // edges have been oriented and the periodic chart lifted.
            origin=pieces.front().pc->Value(pieces.front().a).Y();
            period=pieces.back().pc->Value(pieces.back().b).Y()-origin;
            check(std::abs(period)>=phasePeriod,"回折交线周向覆盖不足");
            for(auto &p:pieces){
                p.pc=Handle(Geom2d_Curve)::DownCast(p.pc->Mirrored(gp_Ax2d(gp_Pnt2d(0,0),gp_Dir2d(1,1))));
                p.first=(p.pc->Value(p.a).X()-origin)/period;
                p.last=p.first;
                for(int i=1;i<=256;++i){
                    const double t=p.a+(p.b-p.a)*i/256.;
                    double next=(p.pc->Value(t).X()-origin)/period;
                    if(next<=p.last) localCharts=true;
                    p.last=next;
                }
            }
            alongV=!alongV;
            if(localCharts) {
                // Keep the lifted pcurves, but search by cumulative spatial
                // distance instead of sorting either chart coordinate.
                double length=0;
                for(auto &p:pieces) {
                    BRepAdaptor_Curve c(p.edge);
                    p.first=length;
                    p.lengths.push_back(length);
                    gp_Pnt prev=c.Value(p.a);
                    for(int i=1;i<=1024;++i) {
                        auto q=c.Value(p.a+(p.b-p.a)*i/1024.);
                        length+=prev.Distance(q);
                        check(length>p.lengths.back(),"交线弧长退化");
                        p.lengths.push_back(length);prev=q;
                    }
                    p.last=length;
                }
                for(auto &p:pieces) {
                    p.first/=length;p.last/=length;
                    for(auto &x:p.lengths) x/=length;
                }
            }
        }
        for(const auto &point:w) {
            BRepExtrema_DistShapeShape dist(BRepBuilderAPI_MakeVertex(point).Vertex(),cycle);
            check(dist.IsDone() && dist.NbSolution()>0 && dist.Value()<=tol,"未找到满足周期分支几何见证的精确边");
        }
        return cycle;
    }

    gp_Pnt2d value(double f,gp_Pnt *point=nullptr,const gp_Pnt *targetPoint=nullptr,gp_Vec *direction=nullptr) const {
        auto it=std::lower_bound(pieces.begin(),pieces.end(),f,[](const Piece &p,double x){return p.last<x;});
        const auto &p=it==pieces.end()?pieces.back():*it;
        const double target=p.pc->Value(p.a).X()+(f-p.first)*period;
        double a=p.a,b=p.b;
        // The lifted phase decreases on negative windings, independently
        // of the underlying edge parameter direction.
        for(int k=0;!localCharts && k<48;++k) {
            double mid=(a+b)/2;
            if((p.pc->Value(mid).X()-target)*period<0) a=mid; else b=mid;
        }
        double t=(a+b)/2;
        if(localCharts){
            const double station=std::clamp(f,p.first,p.last);
            auto hi=std::lower_bound(p.lengths.begin()+1,p.lengths.end(),station);
            const double x=(hi-p.lengths.begin()-1)+(station-hi[-1])/(*hi-hi[-1]);
            t=p.a+(p.b-p.a)*x/(p.lengths.size()-1);
            if(direction){
                gp_Pnt q;BRepAdaptor_Curve(p.edge).D1(t,q,*direction);
                check(direction->SquareMagnitude()>1e-24,"回折交线切向退化");
                if(p.b<p.a)direction->Reverse();
            }
        }
        if(point) {
            BRepAdaptor_Curve curve(p.edge);
            // SameParameter is approximate. Remove tangential drift only
            // on this fragment before checking the actual spatial residual.
            if(targetPoint) for(int i=0;i<4;++i) {
                gp_Vec tangent; gp_Pnt q;curve.D1(t,q,tangent);
                if(tangent.SquareMagnitude()<1e-24) break;
                t=std::clamp(t+gp_Vec(q,*targetPoint).Dot(tangent)/tangent.SquareMagnitude(),std::min(p.a,p.b),std::max(p.a,p.b));
            }
            *point=curve.Value(t);
        }
        const double axis=localCharts?p.pc->Value(t).X():origin+period*f,cross=p.pc->Value(t).Y();
        return alongV?gp_Pnt2d(cross,axis):gp_Pnt2d(axis,cross);
    }
};

TopoDS_Shape commonEdge(const TopoDS_Shape &a, const TopoDS_Shape &b,const Witness &w,PeriodicPath *path,const Product &product) {
    check(!a.IsSame(b), "请选择两个不同面之间的边线");
    TopTools_IndexedMapOfShape edges, shared;
    TopExp::MapShapes(a,TopAbs_EDGE,edges);
    for (TopExp_Explorer it(b,TopAbs_EDGE); it.More(); it.Next()) {
        const auto &e = TopoDS::Edge(it.Current());
        if (edges.Contains(e) && !BRep_Tool::Degenerated(e)) shared.Add(e);
    }
    if(path && w.size()>=3 && a.ShapeType()==TopAbs_FACE && b.ShapeType()==TopAbs_FACE) {
        const auto &face=TopoDS::Face(a);
        BRepAdaptor_Surface s(face,false);
        if(s.GetType()==GeomAbs_BSplineSurface && (s.IsUPeriodic()!=s.IsVPeriodic()) && BRepAdaptor_Surface(TopoDS::Face(b)).GetType()==GeomAbs_Cylinder) {
            if(w.front().Distance(w.back())>1e-6) {
                // Split faces retain the same located geometry. Only follow
                // edges connected to the validated starting occurrence.
                auto same=[](const TopoDS_Face &x,const TopoDS_Face &y){
                    TopLoc_Location l,r;
                    return BRep_Tool::Surface(x,l)==BRep_Tool::Surface(y,r) && l==r;
                };
                TopTools_IndexedMapOfShape all;
                for(const auto &f:product.faces) if(same(f,face)) TopExp::MapShapes(f,TopAbs_EDGE,edges);
                for(const auto &f:product.faces) if(same(f,TopoDS::Face(b))) {
                    for(TopExp_Explorer it(f,TopAbs_EDGE);it.More();it.Next()) if(edges.Contains(it.Current())) all.Add(it.Current());
                }
                auto result=path->collect(face,all,w);
                check(shared.Contains(path->seed),"螺旋交线起始面失配");
                return result;
            }
            return path->collect(face,shared,w);
        }
    }
    if (!w.empty()) {
        // Never choose by enumeration order or by nearest distance alone.
        TopoDS_Shape match;
        constexpr double tol=1.e-6;
        auto consider=[&](const TopoDS_Shape &candidate,const gp_Pnt &start,const gp_Pnt &end) {
            if (!(start.Distance(w.front())<=tol && end.Distance(w.back())<=tol) &&
                !(start.Distance(w.back())<=tol && end.Distance(w.front())<=tol)) return;
            bool valid=true;
            for (size_t k=1;k+1<w.size();++k) {
                BRepExtrema_DistShapeShape dist(BRepBuilderAPI_MakeVertex(w[k]).Vertex(),candidate);
                check(dist.IsDone() && dist.NbSolution()>0,"无法验证分支内点");
                if (!(dist.Value()<=tol)) {valid=false;break;}
            }
            if (!valid) return;
            check(match.IsNull(),"几何见证对应多条精确边");
            match=candidate;
        };
        // Periodic support seams can split a witnessed path in two.
        // Only join through a shared degree-two vertex with matching tangents.
        struct Half {TopoDS_Edge edge; TopoDS_Vertex joint; gp_Vec tangent; gp_Pnt end;};
        std::vector<Half> left,right;
        for (int i=1;i<=shared.Extent();++i) {
            const auto &edge=TopoDS::Edge(shared(i));
            BRepAdaptor_Curve c(edge);
            const auto lo=c.FirstParameter(),hi=c.LastParameter();
            consider(edge,c.Value(lo),c.Value(hi));
            if(w.size()<3 || (a.ShapeType()!=TopAbs_COMPOUND && b.ShapeType()!=TopAbs_COMPOUND)) continue;
            for(bool first:{true,false}) {
                auto p=c.Value(first?lo:hi);
                if(std::min(p.Distance(w.front()),p.Distance(w.back()))>tol) continue;
                gp_Pnt q; gp_Vec d;
                c.D1(first?hi:lo,q,d);
                if(first) d.Reverse();
                Half half{edge,first?TopExp::LastVertex(edge):TopExp::FirstVertex(edge),d,p};
                if(p.Distance(w.front())<=tol) left.push_back(half);
                if(p.Distance(w.back())<=tol) right.push_back(half);
            }
        }
        for(const auto &l:left) for(const auto &r:right) {
            if(l.edge.IsSame(r.edge) || !l.joint.IsSame(r.joint) || l.tangent.Magnitude()<1e-12 ||
               r.tangent.Magnitude()<1e-12 || !l.tangent.IsOpposite(r.tangent,1e-5)) continue;
            int degree=0;
            for(int k=1;k<=shared.Extent();++k) {
                const auto &e=TopoDS::Edge(shared(k));
                degree+=TopExp::FirstVertex(e).IsSame(l.joint)+TopExp::LastVertex(e).IsSame(l.joint);
            }
            if(degree==2) consider(joined(l.edge,r.edge),l.end,r.end);
        }
        check(!match.IsNull(),"未找到满足分支几何见证的精确边");
        return match;
    }
    if (shared.Extent() == 1) return shared(1);
    check(shared.Extent() == 2 && (a.ShapeType()==TopAbs_COMPOUND || b.ShapeType()==TopAbs_COMPOUND),
          "两个相邻面之间没有唯一的精确边");
    // Two semicircles on one paired cylinder may form one closed rim.
    const auto &e = TopoDS::Edge(shared(1)), &f = TopoDS::Edge(shared(2));
    const auto ea = TopExp::FirstVertex(e), eb = TopExp::LastVertex(e);
    const auto fa = TopExp::FirstVertex(f), fb = TopExp::LastVertex(f);
    const BRepAdaptor_Curve u(e), v(f);
    check(!ea.IsSame(eb) && ((ea.IsSame(fa) && eb.IsSame(fb)) || (ea.IsSame(fb) && eb.IsSame(fa))) &&
          u.GetType()==GeomAbs_Circle && v.GetType()==GeomAbs_Circle, "圆柱边线未构成唯一的圆环");
    const auto c = u.Circle(), d = v.Circle();
    check(std::abs(c.Radius()-d.Radius())<=1.e-6 && c.Location().Distance(d.Location())<=1.e-6 &&
          c.Axis().Direction().IsParallel(d.Axis().Direction(),1.e-7) &&
          std::abs((u.LastParameter()-u.FirstParameter())+(v.LastParameter()-v.FirstParameter())-2*std::acos(-1.))<1.e-7,
          "圆柱端部曲线不共圆");
    return joined(e,f);
}

double edgeLength(const TopoDS_Edge &e) {
    const BRepAdaptor_Curve c(e);
    return GCPnts_AbscissaPoint::Length(c, c.FirstParameter(), c.LastParameter(), 1.e-8);
}

// Include hole rims. Exclude parametric seams, collapsed pole edges and
// shared edges between a pair of adjacent periodic patches.
double perimeter(const TopoDS_Shape &boundary) {
    TopTools_IndexedMapOfShape edges;
    std::vector<unsigned> counts(1);
    for (TopExp_Explorer f(boundary,TopAbs_FACE); f.More(); f.Next()) {
        for (TopExp_Explorer it(f.Current(),TopAbs_EDGE); it.More(); it.Next()) {
            const auto &e = TopoDS::Edge(it.Current());
            // A trim can run exactly along a former parametric seam.
            // Count actual uses in these wires. IsClosed(edge,face)
            // also accepts two pcurves with only one surviving use.
            if (BRep_Tool::Degenerated(e)) continue;
            const int id = edges.Add(e);
            if (id >= static_cast<int>(counts.size())) counts.push_back(0);
            ++counts[id];
        }
    }
    double sum = 0;
    for (int i=1; i<=edges.Extent(); ++i) if (counts[i]==1) sum += edgeLength(TopoDS::Edge(edges(i)));
    return sum;
}

struct Target {
    uint32_t kind = 0;
    TopoDS_Shape shape;
};

Target readTarget(std::istream &in, const std::vector<Product> &products, FaceIntegral area,bool witnessed) {
    const uint32_t k = get<uint32_t>(in), product = get<uint32_t>(in);
    const uint32_t first = get<uint32_t>(in), second = get<uint32_t>(in);
    const uint32_t mate1 = get<uint32_t>(in), mate2 = get<uint32_t>(in);
    const double area1 = get<double>(in), area2 = get<double>(in);
    auto w=readWitness(in,witnessed);
    check(w.empty() || k==edge,"仅边线支持分支见证");
    std::array<double,12> m{};
    for (double &v : m) {
        v = get<double>(in);
        check(std::isfinite(v) && std::abs(v) < 1.e10, "无效的测量坐标");
    }
    if (k == point) {
        check(product == 0 && !first && !second, "点引用无效");
        return {point, BRepBuilderAPI_MakeVertex(gp_Pnt(m[3],m[7],m[11])).Vertex()};
    }
    check(product && product <= products.size(), "测量引用缺少精确模型");
    const auto &p = products[product-1];
    TopoDS_Shape result;
    switch (k) {
    case face:
        result = p.at(first,mate1,area1,area);
        break;
    case edge: {
        PeriodicPath path;
        result = commonEdge(p.at(first,mate1,area1,area),p.at(second,mate2,area2,area),w,&path,p);
        break;
    }
    case body:
        result = p.solid(first);
        break;
    default:
        throw std::invalid_argument("未知的精确测量对象");
    }
    const gp_Vec x(m[0],m[4],m[8]), y(m[1],m[5],m[9]), z(m[2],m[6],m[10]);
    check(std::abs(x.Magnitude()-1) < 1.e-8 && std::abs(y.Magnitude()-1) < 1.e-8 &&
          std::abs(x.Dot(y)) < 1.e-8 && (x.Crossed(y)-z).Magnitude() < 1.e-8, "精确测量要求刚性变换");
    gp_Trsf tr;
    tr.SetValues(m[0],m[1],m[2],m[3],m[4],m[5],m[6],m[7],m[8],m[9],m[10],m[11]);
    return {k,result.Moved(TopLoc_Location(tr))};
}
// Sample the pcurve on the selected incident face, including inner wires.
// Return the normal curvature perpendicular to the edge via the second form.
void sampleTrim(std::istream &in,std::ostream &out,const Product &p,FaceIntegral area,bool witnessed,bool fullForm,bool spans,bool fragments,bool stations,bool arc,bool residual) {
    auto a=get<uint32_t>(in), b=get<uint32_t>(in);
    auto ma=get<uint32_t>(in), mb=get<uint32_t>(in);
    auto support=p.at(a,ma,get<double>(in),area);
    auto other=p.at(b,mb,get<double>(in),area);
    auto w=readWitness(in,witnessed);
    PeriodicPath path;
    auto shared=commonEdge(support,other,w,spans?&path:nullptr,p);
    const bool loop=!path.pieces.empty();
    check(!path.axialFold||arc,"轴向回折需要弧长采样");
    TopTools_IndexedMapOfShape edges;
    TopExp::MapShapes(shared,TopAbs_EDGE,edges);
    const bool split=!loop && !w.empty() && edges.Extent()==2;
    put(out,uint32_t(split||loop?1:edges.Extent()));
    if(fragments) put(out,uint32_t(path.pieces.size()));
    double total=0,offset=0,maxGap=0;
    if (split) for (int j=1;j<=2;++j) total+=edgeLength(TopoDS::Edge(edges(j)));
    gp_Pnt last;
    for (int j=1;j<=(loop?1:edges.Extent());++j) {
        auto e=loop?path.seed:TopoDS::Edge(edges(j));
        TopoDS_Face face;
        for (TopExp_Explorer f(support,TopAbs_FACE);f.More();f.Next()) {
            for (TopExp_Explorer it(f.Current(),TopAbs_EDGE);it.More();it.Next()) {
                if (!it.Current().IsSame(e)) continue;
                check(face.IsNull(),"剪裁边支撑不唯一");
                face=TopoDS::Face(f.Current());
                e=TopoDS::Edge(it.Current());
            }
        }
        check(!face.IsNull(),"缺少剪裁支撑面");
        double lo,hi;
        auto pc=BRep_Tool::CurveOnSurface(e,face,lo,hi);
        check(!pc.IsNull() && hi>lo && BRep_Tool::SameParameter(e),"剪裁边缺少同步参数曲线");
        BRepAdaptor_Surface s(face,!path.spiral);
        BRepAdaptor_Curve curve(e);
        if (j==1 && !w.empty() && w.front().Distance(curve.Value(hi))<w.front().Distance(curve.Value(lo))) std::swap(lo,hi);
        gp_Cylinder cylinder;
        if(loop) {
            check(other.ShapeType()==TopAbs_FACE,"周期闭环需要唯一刀具面");
            BRepAdaptor_Surface tool(TopoDS::Face(other));
            check(tool.GetType()==GeomAbs_Cylinder,"周期闭环需要圆柱刀具");
            cylinder=tool.Cylinder();
        }
        if (j>1 && last.Distance(curve.Value(lo))>last.Distance(curve.Value(hi))) std::swap(lo,hi);
        // Independently approximated Boolean pcurves may disagree at a
        // common vertex. Project that B-Rep vertex onto the torus, using
        // the nearest periodic lift. The correction has flat end jets.
        auto endpoint=[&](double t) {
            if(s.GetType()!=GeomAbs_Torus || w.empty()) return gp_Vec2d(0,0);
            const auto v=t==curve.FirstParameter()?TopExp::FirstVertex(e):TopExp::LastVertex(e);
            const auto p=BRep_Tool::Pnt(v);
            double u0,v0;
            ElSLib::Parameters(s.Torus(),p,u0,v0);
            const auto q=pc->Value(t);
            check(p.Distance(s.Value(q.X(),q.Y()))<=1e-6,"圆环剪裁端点超差");
            return gp_Vec2d(std::remainder(u0-q.X(),2*M_PI),std::remainder(v0-q.Y(),2*M_PI));
        };
        const auto startFix=endpoint(lo),endFix=endpoint(hi);
        const double length=split?edgeLength(e):0;
        // Find transverse support-knot crossings in traversal order. Keep
        // independent one-sided interpolation stencils for each interval.
        std::vector<double> cuts{0,1};
        std::vector<double> turns;
        // Differentiate the implicit cylinder equation in the regular
        // coordinate chosen after unwrapping the entire incident chain.
        auto solve=[&](gp_Pnt2d &uv) {
            const gp_Vec axis(cylinder.Axis().Direction());
            for(int k=0;k<8;++k) {
                gp_Pnt pt;gp_Vec u,v;
                s.D1(uv.X(),uv.Y(),pt,u,v);
                gp_Vec r(cylinder.Location(),pt);r-=axis*r.Dot(axis);
                const double den=r.Dot(path.alongV?u:v),err=r.SquareMagnitude()-cylinder.Radius()*cylinder.Radius();
                check(std::abs(den)>1e-12,"周期交线与刀具相切");
                if(std::abs(err)<1e-11) return -r.Dot(path.alongV?v:u)/den;
                if(path.alongV) uv.SetX(uv.X()-err/(2*den));
                else uv.SetY(uv.Y()-err/(2*den));
            }
            throw std::invalid_argument("周期交线未收敛");
        };
        // A moving section normal to the oriented edge tangent stays
        // regular through either type of turn. Correct both coordinates
        // against the cylinder and the section through the 3D predictor.
        auto local=[&](double f,gp_Vec2d &d,gp_Pnt &edge) {
            gp_Vec tangent;
            auto uv=path.value(f,&edge,nullptr,&tangent);
            tangent.Normalize();
            const gp_Vec axis(cylinder.Axis().Direction());
            for(int k=0;k<8;++k){
                gp_Pnt pt;gp_Vec u,v;s.D1(uv.X(),uv.Y(),pt,u,v);
                gp_Vec r(cylinder.Location(),pt);r-=axis*r.Dot(axis);
                const double a=r.Dot(u),b=r.Dot(v),c=tangent.Dot(u),h=tangent.Dot(v);
                const double det=a*h-b*c;
                check(std::abs(det)>1e-12,"回折交线局部图表退化");
                const double e=(r.SquareMagnitude()-cylinder.Radius()*cylinder.Radius())*.5;
                const double g=gp_Vec(edge,pt).Dot(tangent);
                if(std::abs(e)<1e-11 && std::abs(g)<1e-12){d.SetCoord(-b/det,a/det);return uv;}
                uv.SetCoord(uv.X()+(b*g-h*e)/det,uv.Y()+(c*e-a*g)/det);
            }
            throw std::invalid_argument("回折交线局部反求失败");
        };
        size_t axialCount=0;
        if(path.spiral && stations) for(int which=0;which<=(path.localCharts?1:0);++which) {
            const size_t before=turns.size();
            auto slope=[&](double f){
                if(path.localCharts){
                    gp_Vec2d d;gp_Pnt edge;local(f,d,edge);
                    const bool phase=which==0;
                    return s.IsUPeriodic()==phase?d.X():d.Y();
                }
                auto q=path.value(f);return solve(q);
            };
            double prev=slope(0);
            for(int i=1;i<=512;++i) {
                double a=(i-1)/512.,b=i/512.,next=slope(b);
                if((prev<0)!=(next<0)) {
                    for(int k=0;k<44;++k) {
                        double mid=(a+b)/2;
                        if((slope(mid)<0)==(prev<0)) a=mid; else b=mid;
                    }
                    if(a>1e-9 && b<1-1e-9) turns.push_back((a+b)/2);
                }
                prev=next;
            }
            if(path.axialFold && (!path.localCharts||which==1)) axialCount=turns.size()-before;
        }
        check(!path.axialFold || axialCount>0,"无法确认轴向驻点");
        check(!path.localCharts || turns.size()>axialCount,"无法确认周向驻点");
        cuts.insert(cuts.end(),turns.begin(),turns.end());
        if(spans && !split && s.GetType()==GeomAbs_BSplineSurface) {
            const auto bs=s.BSpline();
            for(bool u:{true,false}) {
                const int count=u?bs->NbUKnots():bs->NbVKnots();
                if(count<=2) continue;
                check(count<=128,"剪裁支撑节点过多");
                if(loop && u!=path.alongV && !path.axialFold) {
                    check(count<=65,"剪裁边跨节点次数过多");
                    for(int k=2;k<count;++k) cuts.push_back(((u?bs->UKnot(k):bs->VKnot(k))-path.origin)/path.period);
                    continue;
                }
                auto coord=[&](double f){
                    gp_Vec2d d;gp_Pnt edge;
                    auto q=path.localCharts?local(f,d,edge):loop?path.value(f):pc->Value(lo+f*(hi-lo));
                    if(path.spiral && stations && !path.localCharts) solve(q);
                    return u?q.X():q.Y();
                };
                std::vector<double> grid=turns;
                for(int i=1;i<=256;++i) grid.push_back(i/256.);
                std::sort(grid.begin(),grid.end());
                double x=coord(0);
                double begin=0;
                for(double end:grid) {
                    const double y=coord(end);
                    const bool wrapped=path.spiral && (u==s.IsUPeriodic());
                    for(int k=wrapped?1:2;k<count;++k) {
                        double knot=u?bs->UKnot(k):bs->VKnot(k);
                        if(wrapped) {
                            check(std::abs(y-x)<path.phasePeriod/2,"螺旋交线相位采样不足");
                            knot+=path.phasePeriod*std::round(((x+y)/2-knot)/path.phasePeriod);
                        }
                        if((x<knot)==(y<knot)) continue;
                        double a=begin,b=end;
                        for(int l=0;l<45;++l) {
                            double mid=(a+b)/2;
                            if((coord(mid)<knot)==(x<knot)) a=mid; else b=mid;
                        }
                        if(a>1e-9 && b<1-1e-9) cuts.push_back((a+b)/2);
                        check(cuts.size()<=65,"剪裁边跨节点次数过多");
                    }
                    x=y;begin=end;
                }
            }
            std::sort(cuts.begin(),cuts.end());
            cuts.erase(std::unique(cuts.begin(),cuts.end(),[](double x,double y){return y-x<1e-9;}),cuts.end());
        }
        if(spans && j==1) {
            check(cuts.size()<=65,"剪裁边跨节点次数过多");
            put(out,uint32_t(cuts.size()-1));
            if(stations) {
                put(out,uint32_t(turns.size()-axialCount));
                if(arc) put(out,uint32_t(axialCount));
                for(auto f:cuts) put(out,f);
            }
        }
        for(size_t part=1;part<cuts.size();++part) for(int i=0;i<=256;++i) {
            double f0=cuts[part-1]+(cuts[part]-cuts[part-1])*i/256.;
            double t=i==256 && part+1==cuts.size()?hi:lo+(hi-lo)*f0;
            if(split) {
                const double distance=total*i/256.;
                if((j==1 && distance>length) || (j==2 && distance<=offset)) continue;
                if(i && i<256) {
                    GCPnts_AbscissaPoint at(1e-10,curve,(hi>lo?1:-1)*(distance-offset),lo);
                    check(at.IsDone(),"分支弧长定位失败");
                    t=at.Parameter();
                }
            }
            gp_Pnt2d uv; gp_Vec2d d;
            gp_Pnt edgePoint;
            if(path.localCharts) uv=local(f0,d,edgePoint);
            else if(loop) uv=path.value(f0,&edgePoint);
            else {pc->D1(t,uv,d);edgePoint=curve.Value(t);}
            const double f=(t-lo)/(hi-lo),blend=f*f*f*(10+f*(6*f-15));
            uv.Translate(startFix*(1-blend)+endFix*blend);
            d+=(endFix-startFix)*(30*f*f*(1-f)*(1-f)/(hi-lo));
            gp_Vec u,v,uu,vv,uv2;
            // Eliminate derivative noise from the approximate pcurve.
            // Solve at fixed periodic coordinate, retaining the 3D
            // edge distance check below as an independent branch guard.
            if(loop && !path.localCharts) {
                double slope=solve(uv);
                if(path.alongV) d.SetCoord(slope,1.);
                else d.SetCoord(1.,slope);
                if(path.period<0) d.Reverse();
            }
            s.D2(uv.X(),uv.Y(),last,u,v,uu,vv,uv2);
            // Measure the nearest point on this same oriented fragment,
            // even below tolerance, so the reported gap excludes phase drift.
            if(loop && (path.spiral || last.Distance(edgePoint)>1.e-6)) path.value(f0,&edgePoint,&last);
            maxGap=std::max(maxGap,last.Distance(edgePoint));
            if(!(last.Distance(edgePoint)<=1.e-6))
                throw std::invalid_argument("剪裁边与支撑面偏差过大，偏差 "+std::to_string(last.Distance(edgePoint)*1e6)+" nm，参数 "+std::to_string(f0));
            auto normal=u.Crossed(v);
            auto tangent=u*d.X()+v*d.Y();
            check(normal.Magnitude()>1.e-13 && tangent.Magnitude()>1.e-13,"剪裁边存在奇点");
            auto n=normal.Normalized();
            tangent.Normalize();
            // Both pieces of a seam-spanning branch use the traversal
            // direction, regardless of their underlying curve orientation.
            if (split && hi<lo) { tangent.Reverse(); d.Reverse(); }
            auto across=n.Crossed(tangent);
            double x=across.Crossed(v).Dot(n)/normal.Magnitude();
            double y=u.Crossed(across).Dot(n)/normal.Magnitude();
            double k=n.Dot(uu*(x*x)+uv2*(2*x*y)+vv*(y*y));
            for(double value:{last.X(),last.Y(),last.Z(),across.X(),across.Y(),across.Z(),n.X(),n.Y(),n.Z(),k}) {
                check(std::isfinite(value),"剪裁面导数无效");
                put(out,value);
            }
            if (fullForm) {
                // Orthonormal basis (across, normal x across). The latter
                // points opposite the pcurve tangent, including on reversals.
                const double dx=-d.X()/(u*d.X()+v*d.Y()).Magnitude();
                const double dy=-d.Y()/(u*d.X()+v*d.Y()).Magnitude();
                const double mixed=n.Dot(uu*(x*dx)+uv2*(x*dy+y*dx)+vv*(y*dy));
                const double along=n.Dot(uu*(dx*dx)+uv2*(2*dx*dy)+vv*(dy*dy));
                check(std::isfinite(mixed)&&std::isfinite(along),"剪裁面第二基本形式无效");
                put(out,mixed); put(out,along);
            }
        }
        if(split) {offset+=length;last=curve.Value(hi);}
    }
    if(residual)put(out,maxGap);
}
// A Boolean section can satisfy OCCT's edge tolerance and still miss the
// support by several nm. Refit all three representations synchronously.
struct CutSample {
    double t;
    gp_Pnt p;
    gp_Pnt2d w,c;
    gp_Vec dp;
    gp_Vec2d dw,dc;
};

void refineEdge(const TopoDS_Edge &edge,const TopoDS_Face &wall,const TopoDS_Face &tool) {
    BRepAdaptor_Surface s(wall,false),c(tool,false);
    BRepAdaptor_Curve line(edge);
    if(line.GetType()!=GeomAbs_BSplineCurve || !BRep_Tool::SameParameter(edge) ||
       !edge.Location().IsIdentity() || BRep_Tool::Tolerance(edge)<=1e-6 ||
       BRep_Tool::IsClosed(edge,wall) || BRep_Tool::IsClosed(edge,tool)) return;
    double a,b,l,h;
    auto pc=BRep_Tool::CurveOnSurface(edge,wall,a,b);
    auto tc=BRep_Tool::CurveOnSurface(edge,tool,l,h);
    if(pc.IsNull() || tc.IsNull() || !(a<b) || a!=l || b!=h)return;
    const auto cyl=c.Cylinder();
    const gp_Vec axis(cyl.Axis().Direction());
    double gap=0;
    for(int i=0;i<=512;++i){
        double t=a+(b-a)*i/512.;auto uv=pc->Value(t);auto p=line.Value(t);
        gp_Pnt q;gp_Vec u,v;s.D1(uv.X(),uv.Y(),q,u,v);
        auto n=u.Crossed(v);if(n.SquareMagnitude()<1e-24)return;
        // The two individual normal distances underestimate the distance
        // to the section at shallow incidence. Resolve both corrections
        // in the normal plane of the intersection before screening.
        gp_Vec radial(cyl.Location(),p);radial-=axis*radial.Dot(axis);
        if(radial.SquareMagnitude()<1e-24)return;
        const double dr=cyl.Radius()-radial.Magnitude();
        radial.Normalize();n.Normalize();
        const double dw=gp_Vec(p,q).Dot(n),cosine=radial.Dot(n);
        const double sine=radial.Crossed(n).Magnitude();
        if(sine<1e-8)return;
        gap=std::max(gap,std::hypot(dr,(dw-dr*cosine)/sine));
    }
    if(gap<=1e-6)return;
    // The intersection can move farther than either normal residual at
    // shallow incidence. Bound the search, then verify both new pcurves.
    const double trust=std::min(1e-4,16*BRep_Tool::Tolerance(edge));
    auto sample=[&](double t,CutSample &z){
        gp_Pnt predictor;gp_Vec velocity;line.D1(t,predictor,velocity);
        if(velocity.SquareMagnitude()<1e-24)return false;
        const auto tangent=velocity.Normalized();
        z.t=t;z.w=pc->Value(t);
        for(int k=0;k<8;++k){
            gp_Vec u,v;s.D1(z.w.X(),z.w.Y(),z.p,u,v);
            gp_Vec r(cyl.Location(),z.p);r-=axis*r.Dot(axis);
            double x=r.Dot(u),y=r.Dot(v),m=tangent.Dot(u),n=tangent.Dot(v),det=x*n-y*m;
            if(std::abs(det)<1e-12)return false;
            double e=(r.SquareMagnitude()-cyl.Radius()*cyl.Radius())*.5;
            double g=gp_Vec(predictor,z.p).Dot(tangent);
            if(std::abs(e)<1e-10 && std::abs(g)<1e-11){
                if(z.p.Distance(predictor)>trust)return false;
                z.dw=gp_Vec2d(-y,x)*(velocity.Magnitude()/det);
                z.dp=u*z.dw.X()+v*z.dw.Y();
                double angle,height;ElSLib::Parameters(cyl,z.p,angle,height);
                angle+=2*M_PI*std::round((tc->Value(t).X()-angle)/(2*M_PI));
                z.c.SetCoord(angle,height);
                // Mirrored cylinders can have an indirect local frame.
                gp_Pnt origin;gp_Vec du,dv;c.D1(angle,height,origin,du,dv);
                z.dc.SetCoord(du.Dot(z.dp)/du.SquareMagnitude(),dv.Dot(z.dp)/dv.SquareMagnitude());
                return true;
            }
            z.w.Translate(gp_Vec2d(y*g-n*e,m*e-x*g)/det);
        }
        return false;
    };
    CutSample first,last;
    if(!sample(a,first)||!sample(b,last)||first.p.Distance(line.Value(a))>1e-7||last.p.Distance(line.Value(b))>1e-7)return;
    std::vector<CutSample> nodes{first};
    auto split=[&](auto &&self,const CutSample &x,const CutSample &y,int depth)->bool{
        if(depth>18 || nodes.size()>4096)return false;
        const double dt=y.t-x.t;
        bool ok=depth>=3;
        for(double f:{.25,.5,.75}){
            if(!ok)break;
            double h=f*f*(3-2*f),i=f*(1-f)*(1-f)*dt,j=-f*f*(1-f)*dt;
            auto p=x.p.Translated(gp_Vec(x.p,y.p)*h+x.dp*i+y.dp*j);
            auto w=x.w.Translated(gp_Vec2d(x.w,y.w)*h+x.dw*i+y.dw*j);
            auto v=x.c.Translated(gp_Vec2d(x.c,y.c)*h+x.dc*i+y.dc*j);
            ok=p.Distance(s.Value(w.X(),w.Y()))<2e-8 && p.Distance(c.Value(v.X(),v.Y()))<2e-8 &&
               p.Distance(line.Value(x.t+f*dt))<=trust;
        }
        if(ok){nodes.push_back(y);return true;}
        CutSample mid;
        if(!sample((x.t+y.t)/2,mid))return false;
        return self(self,x,mid,depth+1)&&self(self,mid,y,depth+1);
    };
    if(!split(split,first,last,0))return;
    // Double interior knots give C1 cubics. The omitted Bezier join is
    // implied by its two handles and the adjacent parameter widths.
    int count=int(nodes.size());
    TColStd_Array1OfReal knots(1,count);TColStd_Array1OfInteger mult(1,count);
    TColgp_Array1OfPnt p(1,2*count);TColgp_Array1OfPnt2d w(1,2*count),v(1,2*count);
    for(int k=0;k<count;++k){
        const auto &z=nodes[k];knots(k+1)=z.t;mult(k+1)=(k==0||k==count-1)?4:2;
        for(int j=0;j<2;++j){
            double d=(nodes[std::clamp(k+2*j-1,0,count-1)].t-z.t)/3;
            int i=2*k+j+1;p(i)=z.p.Translated(z.dp*d);w(i)=z.w.Translated(z.dw*d);v(i)=z.c.Translated(z.dc*d);
        }
    }
    Handle(Geom_BSplineCurve) space=new Geom_BSplineCurve(p,knots,mult,3);
    Handle(Geom2d_BSplineCurve) wallPC=new Geom2d_BSplineCurve(w,knots,mult,3),toolPC=new Geom2d_BSplineCurve(v,knots,mult,3);
    for(int i=1;i<count;++i)for(int j=0;j<=8;++j){
        double t=knots(i)+(knots(i+1)-knots(i))*j/8.;auto pt=space->Value(t);
        auto uv=wallPC->Value(t),ab=toolPC->Value(t);
        const double dw=pt.Distance(s.Value(uv.X(),uv.Y())),dc=pt.Distance(c.Value(ab.X(),ab.Y()));
        if(!(dw<1e-7 && dc<1e-7 && pt.Distance(line.Value(t))<=trust))return;
    }
    BRep_Builder builder;
    builder.UpdateEdge(edge,space,1e-7);
    builder.UpdateEdge(edge,wallPC,wall,1e-7);
    builder.UpdateEdge(edge,toolPC,tool,1e-7);
    builder.Range(edge,a,b);
}
} // namespace

void refinePeriodicCuts(const TopoDS_Shape &solid){
    TopTools_IndexedDataMapOfShapeListOfShape faces;
    for(TopExp_Explorer it(solid,TopAbs_FACE);it.More();it.Next()){
        auto wall=TopoDS::Face(it.Current());BRepAdaptor_Surface s(wall,false);
        if(s.GetType()!=GeomAbs_BSplineSurface || s.IsUPeriodic()==s.IsVPeriodic())continue;
        if(faces.IsEmpty()) TopExp::MapShapesAndAncestors(solid,TopAbs_EDGE,TopAbs_FACE,faces);
        for(TopExp_Explorer e(wall,TopAbs_EDGE);e.More();e.Next()){
            auto edge=TopoDS::Edge(e.Current());auto &list=faces.FindFromKey(edge);
            if(list.Extent()!=2 || BRep_Tool::Degenerated(edge))continue;
            auto tool=TopoDS::Face(list.First().IsSame(wall)?list.Last():list.First());
            if(BRepAdaptor_Surface(tool,false).GetType()==GeomAbs_Cylinder)refineEdge(edge,wall,tool);
        }
    }
}

void measureSelections(std::istream &in, std::ostream &out, const PartReader &load, FaceIntegral area, SolidIntegral volume) {
    auto magic=get<uint32_t>(in);
    bool residual=magic==0x38544d4f;
    bool arc=magic==0x37544d4f || residual;
    bool stations=magic==0x36544d4f || arc;
    bool fragments=magic==0x35544d4f || stations;
    bool spans=magic==0x34544d4f || fragments;
    bool fullForm=magic==0x33544d4f || spans;
    bool trim=magic==0x31544d4f || magic==0x32544d4f || fullForm;
    bool witnessed=magic==0x32544d4f || magic==0x32534d4f || fullForm;
    check(trim || witnessed || magic == 0x31534d4f, "Invalid measurement request");
    const uint32_t count = get<uint32_t>(in), refs = get<uint32_t>(in);
    check(trim ? count==1 && refs>=2 && refs<=512 : count >= 1 && count <= refs && refs <= 2, "精确测量引用数无效");
    std::vector<Product> products(count);
    for (auto &p : products) {
        const auto n = get<uint32_t>(in);
        check(n && n <= 200000, "测量模型的面数量无效");
        p.shape = load(in);
        check(!p.shape.IsNull() && BRepCheck_Analyzer(p.shape).IsValid(), "测量模型不是有效的 B-Rep");
        for (TopExp_Explorer it(p.shape,TopAbs_FACE); it.More(); it.Next()) {
            check(p.faces.size() < n, "测量面数量超出范围");
            p.faces.push_back(TopoDS::Face(it.Current()));
        }
        check(p.faces.size() == n, "测量面数量发生变化");
    }
    if (trim) {
        out.write("OMD1",4);
        put(out,magic);
        for(uint32_t i=0;i<refs;++i) sampleTrim(in,out,products.front(),area,witnessed,fullForm,spans,fragments,stations,arc,residual);
        check(in.peek()==std::char_traits<char>::eof(),"Unexpected trim data");
        return;
    }
    const Target a = readTarget(in,products,area,witnessed);
    double primary = 0, secondary = 0;
    uint32_t kind = a.kind;
    gp_Pnt p, q;
    if (refs == 2) {
        const Target b = readTarget(in,products,area,witnessed);
        check(a.kind != point || b.kind != point, "请至少选择一个拓扑对象");
        kind = pairDistance;
        BRepExtrema_DistShapeShape dist(a.shape,b.shape,Precision::Confusion());
        check(dist.IsDone() && dist.NbSolution()>0, "无法计算最短距离");
        primary = dist.Value();
        p = dist.PointOnShape1(1);
        q = dist.PointOnShape2(1);
        check(std::abs(p.Distance(q)-primary) <= std::max(1.e-6,primary*1.e-8), "最短距离与端点不一致");
    } else if (a.kind == edge) {
        for (TopExp_Explorer it(a.shape,TopAbs_EDGE); it.More(); it.Next()) primary += edgeLength(TopoDS::Edge(it.Current()));
    } else if (a.kind == face) {
        for (TopExp_Explorer it(a.shape,TopAbs_FACE); it.More(); it.Next()) primary += area(TopoDS::Face(it.Current()));
        secondary = perimeter(a.shape);
    } else if (a.kind == body) {
        primary = volume(a.shape);
        for (TopExp_Explorer it(a.shape,TopAbs_FACE); it.More(); it.Next())
            secondary += area(TopoDS::Face(it.Current()));
    } else {
        throw std::invalid_argument("单选精确测量需要面、边或实体");
    }
    check(in.peek() == std::char_traits<char>::eof(), "Unexpected trailing measurement data");
    out.write("OMD1",4);
    put(out,kind);
    for (double v : {primary,secondary,p.X(),p.Y(),p.Z(),q.X(),q.Y(),q.Z()}) {
        check(std::isfinite(v), "精确测量结果不是有限数值");
        put(out,v);
    }
}
} // namespace opensolid_desktop
