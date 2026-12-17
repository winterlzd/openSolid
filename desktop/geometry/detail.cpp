#include "operations.hpp"

#include <BRepAdaptor_Curve.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <GC_MakeArcOfCircle.hxx>
#include <Geom_TrimmedCurve.hxx>
#include <ShapeUpgrade_UnifySameDomain.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS_Wire.hxx>
#include <BRepFilletAPI_MakeChamfer.hxx>
#include <BRepFilletAPI_MakeFillet.hxx>
#include <BRep_Tool.hxx>
#include <ElCLib.hxx>
#include <TopExp.hxx>
#include <TopTools_IndexedDataMapOfShapeListOfShape.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Face.hxx>
#include <TopoDS_Vertex.hxx>
#include <gp_Circ.hxx>
#include <gp_Cylinder.hxx>
#include <gp_Vec.hxx>
#include <gp_Pln.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>
#include <string>

namespace opensolid_desktop {
namespace {
constexpr double tolerance = 1.e-6;
constexpr double turn = 6.28318530717958647692;
constexpr size_t stride = 22; // internal/cad/detail_picks.go
using EdgeMap = TopTools_IndexedDataMapOfShapeListOfShape;

struct Pick {
    size_t index;
    const double *v;

    void require(bool ok, const char *what) const {
        if (!ok) throw std::invalid_argument("第 " + std::to_string(index+1) + " 条边线，" + what);
    }
    gp_Pnt point(int i) const { return gp_Pnt(v[i], v[i+1], v[i+2]); }
    gp_Dir axis(int i) const { return gp_Dir(v[i], v[i+1], v[i+2]); }
    bool endpoints(const BRepAdaptor_Curve &curve) const {
        const auto a = curve.Value(curve.FirstParameter());
        const auto b = curve.Value(curve.LastParameter());
        return (a.Distance(point(4)) <= tolerance && b.Distance(point(7)) <= tolerance)
            || (b.Distance(point(4)) <= tolerance && a.Distance(point(7)) <= tolerance);
    }
    bool matches(const BRepAdaptor_Curve &curve) const {
        if (v[0] == 0 || v[0] == 3) return curve.GetType() == GeomAbs_Line && endpoints(curve);
        if (curve.GetType() != GeomAbs_Circle) return false;
        const auto circle = curve.Circle();
        if (std::abs(circle.Radius()-v[3]) > tolerance ||
            circle.Location().Distance(point(10)) > tolerance ||
            !circle.Axis().Direction().IsParallel(axis(13), 1.e-7)) return false;
        if (v[0] == 1) return true;
        // Two arcs on opposite sides of the chord share both endpoints.
        if (!endpoints(curve) || circle.Distance(point(16)) > tolerance) return false;
        double u = ElCLib::Parameter(circle, point(16));
        u += turn * std::ceil((curve.FirstParameter()-u)/turn);
        return u > curve.FirstParameter()+1.e-9 && u < curve.LastParameter()-1.e-9;
    }
    TopoDS_Face support(const TopTools_ListOfShape &faces) const {
        TopoDS_Face result;
        for (const auto &s : faces) {
            const auto &face = TopoDS::Face(s);
            BRepAdaptor_Surface surface(face);
            if (surface.GetType() != GeomAbs_Plane) continue;
            const auto normal = planeNormal(surface.Plane(), face);
            if (!normal.IsEqual(axis(19), 1.e-7)) continue;
            require(result.IsNull(), v[0]==3 ? "柱根圆角支撑面不唯一" : "倒角基准面不唯一");
            result = face;
        }
        require(!result.IsNull(), v[0]==3 ? "无法匹配柱根圆角平面" : "无法唯一匹配倒角的第一侧平面");
        return result;
    }
};

struct Selection {
    int edge;
    Pick pick;
};

// A circular rim may have several trimmed arcs including a seam. Their
// total angle alone cannot distinguish an incomplete or overlapping chain.
bool closedRim(const EdgeMap &all, const std::vector<int> &matches) {
    if (matches.empty()) return false;
    const auto &first = TopoDS::Edge(all.FindKey(matches.front()));
    auto start = TopExp::FirstVertex(first);
    auto end = TopExp::LastVertex(first);
    if (start.IsNull() || end.IsNull()) return false;
    std::vector<int> pending(matches.begin()+1, matches.end());
    while (!pending.empty()) {
        if (end.IsSame(start)) return false;
        auto next = pending.end();
        TopoDS_Vertex dest;
        for (auto it = pending.begin(); it != pending.end(); ++it) {
            const auto &e = TopoDS::Edge(all.FindKey(*it));
            const auto a = TopExp::FirstVertex(e), b = TopExp::LastVertex(e);
            if (!a.IsSame(end) && !b.IsSame(end)) continue;
            if (next != pending.end()) return false;
            next = it;
            dest = a.IsSame(end) ? b : a;
        }
        if (next == pending.end()) return false;
        end = dest;
        pending.erase(next);
    }
    return end.IsSame(start);
}

// Two convex straight generators delimit the disappearing face. Match
// both endpoint pairs and all three plane orientations before cutting.
// This rejects split or stale selectors even on coincident supports.
TopoDS_Shape fullRound(const TopoDS_Shape &base,const EdgeMap &all,const Pick &p) {
    const gp_Pnt a=p.point(4), b=p.point(7), center=p.point(10);
    const gp_Vec delta(p.v[13],p.v[14],p.v[15]);
    const double r=p.v[3],len=delta.Magnitude();
    p.require(len>tolerance && a.Distance(b)>tolerance && r>tolerance,"完整圆角尺寸退化");
    const gp_Vec x=gp_Vec(a,b).Normalized(), z=delta.Normalized(), y=z.Crossed(x);
    const gp_Dir normals[]={p.axis(16),p.axis(19)};
    const gp_Pnt starts[]={a,b};
    const gp_Pnt apex=center.Translated(y*r);
    TopoDS_Face middle;
    double removal=0., angle=0.;
    for (int side=0; side<2; ++side) {
        const auto &n=normals[side];
        const double alpha=p.v[side+1];
        const auto q=starts[side];
        p.require(alpha>0 && alpha<turn/2 && std::abs(x.Dot(z))<1.e-7 &&
                  std::abs(n.Dot(gp_Dir(z)))<1.e-7 &&
                  std::abs(n.Angle(gp_Dir(y))-alpha)<1.e-7 &&
                  n.Dot(gp_Dir(x))*(side?1:-1)>0 &&
                  q.Distance(apex.Translated(x*((side?1.:-1.)*r*std::tan(alpha*.5))))<=tolerance,
                  "三面相切圆弧参数不一致");
        removal+=r*r*len*(std::tan(alpha*.5)-alpha*.5);
        angle+=alpha;
        bool found=false;
        for (int i=1;i<=all.Extent();++i) {
            const auto &edge=TopoDS::Edge(all.FindKey(i));
            if (BRep_Tool::Degenerated(edge) || all.FindFromIndex(i).Extent()!=2) continue;
            const BRepAdaptor_Curve c(edge);
            if (c.GetType()!=GeomAbs_Line) continue;
            const gp_Pnt u=c.Value(c.FirstParameter()),v=c.Value(c.LastParameter()),end=q.Translated(delta);
            if (!(u.Distance(q)<=tolerance && v.Distance(end)<=tolerance) &&
                !(v.Distance(q)<=tolerance && u.Distance(end)<=tolerance)) continue;
            TopoDS_Face top,flank;
            for (const auto &s:all.FindFromIndex(i)) {
                const auto &f=TopoDS::Face(s);
                const BRepAdaptor_Surface surf(f);
                if (surf.GetType()!=GeomAbs_Plane) continue;
                const auto normal=planeNormal(surf.Plane(),f);
                if (normal.IsEqual(gp_Dir(y),1.e-7)) top=f;
                if (normal.IsEqual(n,1.e-7)) flank=f;
            }
            p.require(!found && !top.IsNull() && !flank.IsNull() &&
                      (middle.IsNull() || middle.IsSame(top)), "完整圆角的相邻面不唯一或已改变");
            found=true;
            middle=top;
        }
        p.require(found,"完整圆角没有对应的解析直边");
    }
    const double pad=std::max(1.e-4,std::min(len,r)*.02);
    const gp_Vec back=z*(-pad),left{normals[0]},right{normals[1]};
    const gp_Pnt start=center.Translated(back+left*r), finish=center.Translated(back+right*r);
    GC_MakeArcOfCircle crown(start,apex.Translated(back),finish);
    p.require(crown.IsDone(),"完整圆角截面圆弧失败");
    BRepBuilderAPI_MakeWire wire;
    wire.Add(BRepBuilderAPI_MakeEdge(crown.Value()).Edge());
    const gp_Pnt rim[]={finish,finish.Translated(right*pad),b.Translated(back+(y+right)*pad),
                        a.Translated(back+(y+left)*pad),start.Translated(left*pad),start};
    for (size_t i=1;i<6;++i) wire.Add(BRepBuilderAPI_MakeEdge(rim[i-1],rim[i]).Edge());
    p.require(wire.IsDone() && wire.Wire().Closed(),"完整圆角截面未闭合");
    BRepBuilderAPI_MakeFace section(wire.Wire(),Standard_True);
    p.require(section.IsDone(),"完整圆角截面无效");
    BRepPrimAPI_MakePrism tool(section.Face(),z*(len+2*pad));
    p.require(tool.IsDone(),"完整圆角切削体失败");
    BRepAlgoAPI_Cut cut;
    TopTools_ListOfShape stock,tools;
    stock.Append(base);
    tools.Append(tool.Shape());
    cut.SetArguments(stock);
    cut.SetTools(tools);
    cut.SetNonDestructive(Standard_True);
    cut.Build();
    p.require(cut.IsDone() && !cut.HasErrors(),"完整圆角切削失败");
    // The crown touches the middle plane along a generator. Remove this
    // seam without erasing deliberate split lines elsewhere on the stock.
    ShapeUpgrade_UnifySameDomain unify(cut.Shape(),Standard_True,Standard_True,Standard_False);
    for (int i=1;i<=all.Extent();++i) {
        const auto &edge=all.FindKey(i);
        unify.KeepShape(edge);
        for (const auto &part:cut.Modified(edge))
            if (part.ShapeType()==TopAbs_EDGE) unify.KeepShape(part);
    }
    unify.Build();
    const auto result=unify.Shape();
    p.require(!result.IsNull() && BRepCheck_Analyzer(result,Standard_True).IsValid(),
              "完整圆角生成无效实体");
    TopExp_Explorer solids(result,TopAbs_SOLID);
    p.require(solids.More(),"完整圆角切除了整个实体");
    solids.Next();
    p.require(!solids.More(),"完整圆角切断了实体");
    double skin=0.;
    for (TopExp_Explorer it(result,TopAbs_FACE);it.More();it.Next()) {
        const auto &face=TopoDS::Face(it.Current());
        BRepAdaptor_Surface s(face);
        if (s.GetType()!=GeomAbs_Cylinder) continue;
        const auto c=s.Cylinder();
        if (std::abs(c.Radius()-r)<tolerance && c.Axis().Direction().IsParallel(gp_Dir(z),1.e-7)
            && gp_Vec(center,c.Location()).Crossed(z).Magnitude()<tolerance)
            skin+=sheetArea(face);
    }
    p.require(std::abs(skin-r*len*angle)<=std::max(1.e-6,skin*1.e-7) &&
              std::abs(solidVolume(base)-solidVolume(result)-removal)<=std::max(1.e-6,removal*1.e-6),
              "完整圆角与已有特征相交或邻面空间不足");
    return result;
}

template<typename Builder>
TopoDS_Shape finish(Builder &builder, const TopTools_IndexedMapOfShape &requested) {
    // OCCT propagates to tangent neighbors automatically. Reject any
    // unselected neighbor, including a partial edge at a split.
    for (int n=1; n<=builder.NbContours(); ++n) {
        for (int j=1; j<=builder.NbEdges(n); ++j) {
            if (!requested.Contains(builder.Edge(n, j)))
                throw std::invalid_argument("精确修饰会延伸至未选择的相切边线，请选中完整的相切链");
        }
    }
    builder.Build();
    if (!builder.IsDone()) throw std::invalid_argument("精确修饰失败，请检查距离、半径及邻面尺寸");
    return builder.Shape();
}
} // namespace

TopoDS_Shape detail(const TopoDS_Shape &base, int kind, const std::vector<double> &p) {
    if (p.empty() || p.size() % stride != 0 || p.size() / stride > 2048)
        throw std::invalid_argument("精确修饰参数无效");
    EdgeMap all;
    TopExp::MapShapesAndUniqueAncestors(base, TopAbs_EDGE, TopAbs_FACE, all);
    if (p[0]==4 && kind==filletEdges && p.size()==stride)
        return fullRound(base,all,Pick{0,p.data()});
    TopTools_IndexedMapOfShape requested;
    std::vector<Selection> selected;
    const bool roots = p.front() == 3;
    for (size_t offset=0; offset<p.size(); offset+=stride) {
        Pick pick{offset/stride, p.data()+offset};
        const double *v = pick.v;
        pick.require((v[0] == 3) == roots && (!roots || (kind == filletEdges && v[1] == v[2])),
                     "柱根圆角需单独选择一组等半径直边");
        pick.require((v[0] == 0 || v[0] == 1 || v[0] == 2 || v[0] == 3)
                     && v[1] > 0 && v[2] > 0 && (v[0] == 0 || v[3] > 0), "边线类型或尺寸无效");
        std::vector<int> matches;
        double radians = 0;
        for (int i=1; i<=all.Extent(); ++i) {
            const auto &edge = TopoDS::Edge(all.FindKey(i));
            if (BRep_Tool::Degenerated(edge) || all.FindFromIndex(i).Extent() != 2) continue;
            const BRepAdaptor_Curve curve(edge);
            if (!pick.matches(curve)) continue;
            matches.push_back(i);
            if (v[0] == 1) radians += curve.LastParameter()-curve.FirstParameter();
        }
        if (v[0] == 1) {
            pick.require(std::abs(radians-turn) < 1.e-7 && closedRim(all, matches),
                         "精确圆边缺失、分裂或存在重合");
        } else {
            pick.require(matches.size() == 1, "没有唯一匹配的精确边线");
        }
        for (int i : matches) {
            pick.require(!requested.Contains(all.FindKey(i)), "不能重复修饰同一条精确边");
            requested.Add(all.FindKey(i));
            selected.push_back({i, pick});
        }
    }
    if (roots) {
        // Resolve every pick on the same input. Each addition must touch
        // only its original contact bands, including after earlier rolls.
        TopoDS_Shape result = base;
        for (const auto &sel : selected) {
            const auto &pick = sel.pick;
            const auto &faces = all.FindFromIndex(sel.edge);
            const auto flat = pick.support(faces);
            TopoDS_Face wall;
            for (const auto &s : faces) {
                const auto &f = TopoDS::Face(s);
                const BRepAdaptor_Surface surface(f);
                if (surface.GetType() != GeomAbs_Cylinder) continue;
                const auto cylinder = surface.Cylinder();
                if (std::abs(cylinder.Radius()-pick.v[3]) <= tolerance
                    && cylinder.Axis().Direction().IsParallel(pick.axis(13),1.e-8)
                    && gp_Vec(pick.point(10),cylinder.Location()).Crossed(gp_Vec(pick.axis(13))).Magnitude() <= tolerance)
                    wall = f;
            }
            pick.require(!wall.IsNull(), "无法匹配精确圆柱支撑");
            result = rootFillet(result, TopoDS::Edge(all.FindKey(sel.edge)), flat, wall, pick.v[1]);
        }
        return result;
    }
    if (kind == filletEdges) {
        BRepFilletAPI_MakeFillet maker(base);
        for (auto sel : selected) {
            const auto &e = TopoDS::Edge(all.FindKey(sel.edge));
            if (!maker.Contour(e)) maker.Add(sel.pick.v[1], e);
            sel.pick.require(maker.Contour(e) > 0, "无法添加圆角");
        }
        return finish(maker, requested);
    }
    BRepFilletAPI_MakeChamfer maker(base);
    for (auto sel : selected) {
        const auto &e = TopoDS::Edge(all.FindKey(sel.edge));
        const double d1 = sel.pick.v[1], d2 = sel.pick.v[2];
        if (!maker.Contour(e)) {
            if (std::abs(d1-d2) <= 1.e-10) maker.Add(d1, e);
            else maker.Add(d1, d2, e, sel.pick.support(all.FindFromIndex(sel.edge)));
        }
        sel.pick.require(maker.Contour(e) > 0, "无法添加倒角");
    }
    return finish(maker, requested);
}
} // namespace opensolid_desktop
