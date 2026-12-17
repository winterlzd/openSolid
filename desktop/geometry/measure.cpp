#include "measure.hpp"
#include "analytic_support.hpp"
#include <BRep_Builder.hxx>
#include <TopoDS_Compound.hxx>

#include <BRepBuilderAPI_MakeVertex.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepExtrema_DistShapeShape.hxx>
#include <BRepAdaptor_Curve.hxx>
#include <BRep_Tool.hxx>
#include <GCPnts_AbscissaPoint.hxx>
#include <Precision.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopLoc_Location.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Vertex.hxx>
#include <gp_Circ.hxx>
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

    TopoDS_Shape at(uint32_t i, uint32_t mate, double expected, FaceIntegral area) const {
        check(i && i <= faces.size() && mate <= faces.size() && mate != i, "精确测量面索引失效");
        const auto &f = faces[i-1];
        double actual = area(f);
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
            actual += area(g);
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

TopoDS_Shape commonEdge(const TopoDS_Shape &a, const TopoDS_Shape &b) {
    check(!a.IsSame(b), "请选择两个不同面之间的边线");
    TopTools_IndexedMapOfShape edges, shared;
    TopExp::MapShapes(a,TopAbs_EDGE,edges);
    for (TopExp_Explorer it(b,TopAbs_EDGE); it.More(); it.Next()) {
        const auto &e = TopoDS::Edge(it.Current());
        if (edges.Contains(e) && !BRep_Tool::Degenerated(e)) shared.Add(e);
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

Target readTarget(std::istream &in, const std::vector<Product> &products, FaceIntegral area) {
    const uint32_t k = get<uint32_t>(in), product = get<uint32_t>(in);
    const uint32_t first = get<uint32_t>(in), second = get<uint32_t>(in);
    const uint32_t mate1 = get<uint32_t>(in), mate2 = get<uint32_t>(in);
    const double area1 = get<double>(in), area2 = get<double>(in);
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
    case edge:
        result = commonEdge(p.at(first,mate1,area1,area),p.at(second,mate2,area2,area));
        break;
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
} // namespace

void measureSelections(std::istream &in, std::ostream &out, const PartReader &load, FaceIntegral area, SolidIntegral volume) {
    check(get<uint32_t>(in) == 0x31534d4f, "Invalid OMS1 request");
    const uint32_t count = get<uint32_t>(in), refs = get<uint32_t>(in);
    check(count >= 1 && count <= refs && refs <= 2, "精确测量需要一或两个引用");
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
    const Target a = readTarget(in,products,area);
    double primary = 0, secondary = 0;
    uint32_t kind = a.kind;
    gp_Pnt p, q;
    if (refs == 2) {
        const Target b = readTarget(in,products,area);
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
