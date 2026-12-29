// Open surfaces never pass through the solid Boolean feature stack. Rebuild
// the analytic curves in common order, sew only the strips in this feature,
// then trim the result without capping the cut.
#include "operations.hpp"
#include <istream>

#include <BRepAdaptor_Surface.hxx>
#include <BRepAdaptor_Curve.hxx>
#include <gp_Ax3.hxx>
#include <gp_Circ.hxx>
#include <gp_Cone.hxx>
#include <gp_Cylinder.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <OSD_Parallel.hxx>
#include <BRepAlgoAPI_Common.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakePolygon.hxx>
#include <BRepBuilderAPI_Sewing.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepBuilderAPI_MakeSolid.hxx>
#include <BRepLib.hxx>
#include <BRep_Tool.hxx>
#include <BRepTools.hxx>
#include <gp_Pln.hxx>
#include <gp_Trsf.hxx>
#include <TopLoc_Location.hxx>
#include <BRepOffsetAPI_MakeOffsetShape.hxx>
#include <BRepOffsetAPI_MakeThickSolid.hxx>
#include <TopoDS_Shell.hxx>
#include <TopoDS_Wire.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepCheck_Shell.hxx>
#include <BRepClass3d_SolidClassifier.hxx>
#include <BRepGProp.hxx>
#include <GProp_GProps.hxx>
#include <BRepFill.hxx>
#include <BRepPrimAPI_MakeBox.hxx>
#include <BRepBndLib.hxx>
#include <Bnd_Box.hxx>
#include <gp_Ax2.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <TopTools_ListOfShape.hxx>
#include <gp_Ax1.hxx>
#include <BRep_Builder.hxx>
#include <GC_MakeArcOfCircle.hxx>
#include <Geom_TrimmedCurve.hxx>
#include <Geom_BSplineSurface.hxx>
#include <TColStd_Array1OfInteger.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TColStd_Array2OfReal.hxx>
#include <TColgp_Array2OfPnt.hxx>
#include <ShapeAnalysis_FreeBounds.hxx>
#include <TopExp_Explorer.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Compound.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Solid.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *message) {
    if (!ok) throw std::invalid_argument(message);
}

// OCCT 7.9.3 normally calls BRepLib::SameParameter(edge) with a
// default tolerance of 1e-5 mm. This can reject geometrically identical
// analytic and rational arcs: the recomputed pcurve exceeds our 1e-6 mm
// maximum. Refine the pcurve, keeping both sewing thresholds unchanged.
// A failure is handled by the enclosing SameParameterEdge operation.
class SurfaceSewing final : public BRepBuilderAPI_Sewing {
public:
    SurfaceSewing() : BRepBuilderAPI_Sewing(1e-6) {
        SetMaxTolerance(1e-6);
        SetNonManifoldMode(Standard_False);
    }
protected:
    void SameParameter(const TopoDS_Edge& edge) const override {
        BRepLib::SameParameter(edge, 1e-8);
    }
};

gp_Pnt point(const double *p) { return {p[0], p[1], p[2]}; }

TopoDS_Edge curve(const double *p) {
    const gp_Pnt a = point(p+1), b = point(p+7);
    check(a.Distance(b) > 1e-7, "曲面截面边过短");
    if (p[0] == 1) {
        GC_MakeArcOfCircle arc(a, point(p+4), b);
        check(arc.IsDone(), "无法建立截面圆弧");
        BRepBuilderAPI_MakeEdge edge(arc.Value());
        check(edge.IsDone(), "无法建立圆弧边线");
        return edge.Edge();
    }
    check(p[0] == 0, "未知的截面曲线");
    BRepBuilderAPI_MakeEdge edge(a,b);
    check(edge.IsDone(), "无法建立截面直边");
    return edge.Edge();
}

TopoDS_Face cap(const double *p, size_t cols) {
    BRepBuilderAPI_MakeWire wire;
    for (size_t j=0;j<cols;++j) {
        wire.Add(curve(p+10*j));
        check(wire.IsDone(), "放样端面边线未连通");
    }
    check(wire.Wire().Closed(), "放样端部轮廓未闭合");
    BRepBuilderAPI_MakeFace face(wire.Wire(),Standard_True);
    check(face.IsDone(), "无法建立放样端平面");
    return face.Face();
}

// Corresponding arcs on parallel, coaxial sections bound a true cylinder
// or cone. Keep their support in the STEP model, including inward tapers
// and clockwise holes. A translated or twisted pair is a general ruling.
TopoDS_Face coaxialWall(const double *a, const double *b,
                        const TopoDS_Edge &first, const TopoDS_Edge &last) {
    const BRepAdaptor_Curve lower(first), upper(last);
    if (lower.GetType()!=GeomAbs_Circle || upper.GetType()!=GeomAbs_Circle) return {};
    const gp_Circ c = lower.Circle(), d = upper.Circle();
    const gp_Vec start(c.Location(),point(a+1)), mid(c.Location(),point(a+4));
    const gp_Vec cross = start.Crossed(mid);
    if (cross.Magnitude() < 1.e-12) return {};
    const gp_Ax3 axes(c.Location(), gp_Dir(cross), gp_Dir(start));
    const gp_Vec normal(axes.Direction()), delta(c.Location(),d.Location());
    const double h = delta.Dot(normal);
    if (std::abs(h)<1.e-7 || (delta-normal*h).Magnitude()>1.e-8) return {};
    const double sweep = lower.LastParameter()-lower.FirstParameter();
    if (std::abs(sweep-(upper.LastParameter()-upper.FirstParameter()))>1.e-9) return {};
    for (int k: {1,4,7}) {
        const gp_Vec u(c.Location(),point(a+k)), v(d.Location(),point(b+k));
        if ((u*(d.Radius()/c.Radius())-v).Magnitude()>1.e-8 ||
            std::abs(normal.Dot(u))>1.e-8) return {};
    }
    const double dr = d.Radius()-c.Radius();
    if (std::abs(dr) < 1.e-9) {
        BRepBuilderAPI_MakeFace wall(gp_Cylinder(axes,c.Radius()), 0, sweep,
                                     std::min(0.,h), std::max(0.,h));
        if (wall.IsDone()) return wall.Face();
    } else {
        const double angle = std::atan(dr/h);
        if (std::abs(angle)<1.e-11 || std::abs(angle)>1.56) return {};
        const double v = h/std::cos(angle);
        BRepBuilderAPI_MakeFace wall(gp_Cone(axes,angle,c.Radius()), 0, sweep,
                                     std::min(0.,v), std::max(0.,v));
        if (wall.IsDone()) return wall.Face();
    }
    return {};
}

TopoDS_Shape buildSurface(const double *p, size_t rows, size_t cols, bool extrude,
                          bool close=false, bool taperedSweep=false, bool recognize=false) {
    BRepBuilderAPI_Sewing sew(1e-6);
    if (close) {
        sew.Add(cap(p,cols));
        sew.Add(cap(p+10*(rows-1)*cols,cols));
    }
    for (size_t i=1; i<rows; ++i) {
        for (size_t j=0; j<cols; ++j) {
            const auto *a = p + 10*((i-1)*cols+j);
            const auto *b = a + 10*cols;
            if (extrude) {
                const gp_Vec delta(point(a+1),point(b+1));
                check(a[0]==b[0] && delta.Magnitude() > 1e-7 &&
                      (gp_Vec(point(a+4),point(b+4))-delta).Magnitude()<1e-6 &&
                      (gp_Vec(point(a+7),point(b+7))-delta).Magnitude()<1e-6, "拉伸截面平移不一致");
                BRepPrimAPI_MakePrism prism(curve(a),delta,Standard_True,Standard_True);
                check(prism.IsDone(), "精确拉伸曲面失败");
                sew.Add(prism.Shape());
            } else if (a[0] == 0 && b[0] == 0 && (taperedSweep ||
                       (recognize && gp_Vec(point(a+1),point(a+7)).IsParallel(
                           gp_Vec(point(b+1),point(b+7)),1e-12)))) {
                // Translating and uniformly scaling a straight edge makes
                // a planar trapezoid. Preserve that surface as a true
                // plane for downstream support sketches and STEP readers.
                BRepBuilderAPI_MakePolygon wire(point(a+1), point(a+7), point(b+7), point(b+1), Standard_True);
                check(wire.IsDone(), "扫描直边侧面无法闭合");
                BRepBuilderAPI_MakeFace face(wire.Wire(), Standard_True);
                check(face.IsDone(), "扫描直边没有形成有效的平面");
                sew.Add(face.Face());
            } else {
                const auto first=curve(a), last=curve(b);
                TopoDS_Face face;
                if ((taperedSweep || recognize) && a[0]==1 && b[0]==1)
                    face = coaxialWall(a,b,first,last);
                if (face.IsNull()) face = BRepFill::Face(first,last);
                check(!face.IsNull(), "精确直纹放样失败");
                sew.Add(face);
            }
        }
    }
    sew.Perform();
    check(sew.NbMultipleEdges()==0 && sew.NbDegeneratedShapes()==0, "放样曲面缝合后存在多重边或退化边");
    if (close) check(sew.NbFreeEdges()==0, "放样封口后仍有开放边线");
    return sew.SewedShape();
}

void checkOpen(const TopoDS_Shape &s) {
    check(!s.IsNull() && TopExp_Explorer(s, TopAbs_FACE).More(), "剪裁后无有效曲面");
    check(!TopExp_Explorer(s, TopAbs_SOLID).More(), "曲面被意外封闭");
    check(BRepCheck_Analyzer(s, Standard_True).IsValid(), "开放片体拓扑无效");
}
size_t count(const TopoDS_Shape &shape, TopAbs_ShapeEnum kind) {
    size_t n = 0;
    for (TopExp_Explorer it(shape, kind); it.More(); it.Next()) ++n;
    return n;
}

// OSG1 surface operation 6. Each tensor-product patch carries two clamped
// knot vectors (expanded, normalized to [0,1]) followed by Euclidean poles
// and positive weights, ordered by V rows with U varying fastest.
// Bézier spans use the same representation with no interior knots.
struct KnotVector {
    std::vector<double> values;
    std::vector<int> multiplicities;

    KnotVector(const std::vector<double> &p, size_t &i, size_t end, int poles, int degree) {
        const size_t length = static_cast<size_t>(poles + degree + 1);
        check(length <= end-i, "缺少曲面节点向量");
        for (size_t k=0; k<length; ++k) {
            const auto v = p[i++];
            check(v >= 0 && v <= 1, "曲面节点超出规范参数范围");
            if (values.empty() || v != values.back()) {
                check(values.empty() || v-values.back() >= 1e-10, "曲面节点逆序或间距过小");
                values.push_back(v);
                multiplicities.push_back(1);
            } else {
                ++multiplicities.back();
            }
        }
        check(values.front()==0 && values.back()==1 &&
              multiplicities.front()==degree+1 && multiplicities.back()==degree+1,
              "精确曲面需要两端夹持的节点向量");
        for (size_t k=1; k+1<values.size(); ++k)
            check(multiplicities[k] <= degree, "曲面内部节点重复度过高");
    }

    void fill(TColStd_Array1OfReal &knots, TColStd_Array1OfInteger &mult) const {
        for (int i=1; i<=knots.Length(); ++i) {
            knots(i)=values[i-1];
            mult(i)=multiplicities[i-1];
        }
    }
};

TopoDS_Face splinePatch(const std::vector<double> &p, size_t &i, size_t end) {
    auto next = [&](int lo, int hi) {
        check(i<end && p[i]==std::trunc(p[i]) && p[i]>=lo && p[i]<=hi, "曲面次数或控制点数无效");
        return static_cast<int>(p[i++]);
    };
    const int du=next(1,8), dv=next(1,8), nu=next(du+1,64), nv=next(dv+1,64);
    check(nu*nv<=1024, "曲面控制点过多");
    KnotVector u(p,i,end,nu,du), v(p,i,end,nv,dv);
    check(static_cast<size_t>(4*nu*nv)<=end-i, "曲面控制网不完整");
    TColgp_Array2OfPnt poles(1,nu,1,nv);
    TColStd_Array2OfReal weights(1,nu,1,nv);
    for (int y=1; y<=nv; ++y) {
        for (int x=1; x<=nu; ++x) {
            poles(x,y)=point(p.data()+i);
            weights(x,y)=p[i+3];
            check(weights(x,y)>=1e-6 && weights(x,y)<=1e6, "曲面权重超出范围");
            i+=4;
        }
    }
    const int ku=static_cast<int>(u.values.size()), kv=static_cast<int>(v.values.size());
    TColStd_Array1OfReal uk(1,ku), vk(1,kv);
    TColStd_Array1OfInteger um(1,ku), vm(1,kv);
    u.fill(uk,um);
    v.fill(vk,vm);
    Handle(Geom_BSplineSurface) s = new Geom_BSplineSurface(poles,weights,uk,vk,um,vm,du,dv);
    // Only identify a duplicate homogeneous column. Never close a gap
    // using the kernel's modelling tolerance.
    bool closed=ku>2;
    for(int j=1;j<=nv;++j) closed=closed && poles(1,j).IsEqual(poles(nu,j),0.) && weights(1,j)==weights(nu,j);
    if(closed) s->SetUPeriodic();
    bool closedV=kv>2 && !closed;
    for(int i=1;i<=nu;++i) closedV=closedV && poles(i,1).IsEqual(poles(i,nv),0.) && weights(i,1)==weights(i,nv);
    if(closedV) s->SetVPeriodic();
    // Check interior samples of every non-empty span independently. At
    // repeated knots the one-sided derivatives need not agree.
    for (int y=1; y<kv; ++y) {
        for (int x=1; x<ku; ++x) {
            gp_Pnt a;
            gp_Vec b,c;
            s->D1((uk(x)+uk(x+1))*0.5,(vk(y)+vk(y+1))*0.5,a,b,c);
            check(b.Crossed(c).Magnitude()>1e-12, "曲面存在退化节点区间");
        }
    }
    BRepBuilderAPI_MakeFace make(s,1e-8);
    check(make.IsDone(), "无法创建有理 B 样条曲面");
    const auto face=make.Face();
    checkOpen(face);
    return face;
}

TopoDS_Shape finishSheet(SurfaceSewing &sew, size_t patches, size_t loops, double area) {
    sew.Perform();
    const auto result=sew.SewedShape();
    checkOpen(result);
    check((result.ShapeType()==TopAbs_SHELL || result.ShapeType()==TopAbs_FACE) &&
          sew.NbMultipleEdges()==0 && sew.NbDegeneratedShapes()==0 &&
          count(result,TopAbs_FACE)==patches && area>1e-10 &&
          std::abs(sheetArea(result)-area)<=std::max(1e-7,area*1e-6),
          "精确曲面未连通、退化或缝合改变了源片体");
    ShapeAnalysis_FreeBounds boundary(result,Standard_True,Standard_True,Standard_True);
    check(!TopExp_Explorer(boundary.GetOpenWires(),TopAbs_WIRE).More() &&
          count(boundary.GetClosedWires(),TopAbs_WIRE)==loops,
          "精确曲面自由边界与截面不符");
    // Validate the full sewn shell, including interactions between batches.
    // OCCT keeps per-thread intersection state. Limit parallel checks to
    // medium sheets: the added workspace on long strips can exceed the
    // memory needed by the rest of the STEP operation several times over.
    BRepAlgoAPI_Check selfCheck;
    selfCheck.SetData(result, Standard_False, Standard_True);
    if (patches >= 256 && patches <= 512) {
        const int processors = OSD_Parallel::NbLogicalProcessors();
        if (processors >= 2 && processors <= 8) selfCheck.SetRunParallel(Standard_True);
    }
    selfCheck.Perform();
    check(!selfCheck.HasErrors() && selfCheck.IsValid(), "精确曲面自相交");
    return result;
}

TopoDS_Shape splineSheet(const std::vector<double> &p, size_t end, size_t patches, size_t loops) {
    check(patches>=1 && patches<=4096 && (loops==1 || loops==2), "精确曲面片数或边界数无效");
    SurfaceSewing sew;
    size_t i=4;
    double area=0;
    for (size_t k=0; k<patches; ++k) {
        const auto face=splinePatch(p,i,end);
        area+=sheetArea(face);
        sew.Add(face);
    }
    check(i==end, "曲面控制网参数有多余数据");
    return finishSheet(sew,patches,loops,area);
}

TopoDS_Shell knit(const std::vector<double> &p, size_t end, size_t inputs, size_t boundaryLoops) {
    check(inputs >= 2 && inputs <= 16, "精确缝合片体数无效");
    const bool closed = boundaryLoops == 0;
    SurfaceSewing sewer;
    size_t index = 4, faces = 0, leaves = 0;
    double area = 0;
    for (size_t i = 0; i < inputs; ++i) {
        check(index < end, "精确缝合源片体缺失");
        const auto raw = p[index++];
        check(raw == std::trunc(raw) && raw >= 4 && raw <= static_cast<double>(end-index),
              "精确缝合源片体参数越界");
        const size_t size = static_cast<size_t>(raw);
        // A closed knit can accept one level of open groups.
        // Reconstruct and validate each open shell independently before
        // the final sewing; do not flatten or reuse its tessellation.
        const bool group = closed && p[index] == 4;
        check((group || p[index] == 1 || p[index] == 2 || p[index] == 3 || p[index] == 6 ||
               p[index] == 7 || p[index] == 8),
              "精确缝合源需要解析片体或一级开放缝合组");
        if (group) {
            const double n = p[index+1];
            check(n >= 2 && n <= 16 && n == std::trunc(n), "精确缝合源片体组大小无效");
            leaves += static_cast<size_t>(n);
        } else {
            ++leaves;
        }
        check(leaves <= 16, "精确缝合合计最多允许 16 个原始片体");
        const auto shape = openSurface({}, std::vector<double>(p.begin()+index, p.begin()+index+size));
        index += size;
        faces += count(shape, TopAbs_FACE);
        check(faces <= 512, "精确缝合最多允许 512 个解析面");
        area += sheetArea(shape);
        sewer.Add(shape);
    }
    check(index == end, "精确缝合参数有多余数据");
    sewer.Perform();
    const auto result = sewer.SewedShape();
    check(!result.IsNull() && result.ShapeType() == TopAbs_SHELL &&
          sewer.NbMultipleEdges() == 0 && sewer.NbDegeneratedShapes() == 0,
          "缝合未得到单个连通壳（开放片体或闭壳），或存在多重边、退化边");
    const auto shell = TopoDS::Shell(result);
    if (closed) {
        check(sewer.NbFreeEdges() == 0, "缝合成实体需要完整闭壳，不能有开放边界");
        BRepCheck_Shell topology(shell);
        check(topology.Closed() == BRepCheck_NoError && topology.Orientation() == BRepCheck_NoError,
              "解析壳未闭合，或边不满足流形定向");
    } else {
        check(sewer.NbFreeEdges() > 0, "缝合变成了闭合壳；此操作不会自动生成实体");
        ShapeAnalysis_FreeBounds boundary(shell, Standard_True, Standard_True, Standard_True);
        check(!TopExp_Explorer(boundary.GetOpenWires(), TopAbs_WIRE).More() &&
              count(boundary.GetClosedWires(), TopAbs_WIRE) == boundaryLoops,
              "精确缝合的自由边界与模型不一致");
    }
    checkOpen(shell);
    check(count(result, TopAbs_FACE) == faces &&
          std::abs(sheetArea(result)-area) <= std::max(1e-7, area*1e-6),
          "精确缝合改变了源片体面积或面数");
    BRepAlgoAPI_Check selfCheck(result, Standard_False, Standard_True);
    check(!selfCheck.HasErrors() && selfCheck.IsValid(), "精确缝合检测到片体自相交");
    return shell;
}

TopoDS_Shape checkedSolid(TopoDS_Shell shell) {
    shell.Closed(Standard_True);
    BRepBuilderAPI_MakeSolid make(shell);
    check(make.IsDone(), "无法从解析闭壳生成实体");
    auto solid = make.Solid();
    check(BRepLib::OrientClosedSolid(solid) && BRepCheck_Analyzer(solid, Standard_True).IsValid(),
          "缝合实体的外法向或拓扑无效");
    BRepClass3d_SolidClassifier classifier(solid);
    classifier.PerformInfinitePoint(1e-7);
    check(classifier.State() == TopAbs_OUT, "缝合实体的无穷远点不在外部");
    GProp_GProps volume;
    BRepGProp::VolumeProperties(solid,volume,1e-9,Standard_True);
    check(std::isfinite(volume.Mass()) && volume.Mass() > 1e-9, "缝合实体没有有限的正体积");
    return solid;
}

// OSG1 solid 14/9. Carry the actual end edge of one segment into
// the next. This preserves planar, cylindrical and toroidal walls through
// elbows in different planes and avoids fitting a surface to a polygon.
TopoDS_Shape profilePathTool(const std::vector<double> &p) {
    check(p.size()>=5 && p[1]==std::trunc(p[1]) && p[1]>=1 && p[1]<=1024 &&
          p[2]==std::trunc(p[2]) && p[2]>=1 && p[2]<=257 &&
          (p[4]==0 || p[4]==1), "扫描轮廓或路径段数无效");
    const auto steps=static_cast<size_t>(p[1]), rings=static_cast<size_t>(p[2]);
    const bool closed=p[4]!=0;
    size_t cursor=5+steps*7, faces=0;
    TopTools_ListOfShape args,holes;
    TopoDS_Shape outer;
    double expected=0.;
    for (size_t ring=0; ring<rings; ++ring) {
        check(cursor<p.size() && p[cursor]==std::trunc(p[cursor]) &&
              p[cursor]>=2 && p[cursor]<=2048, "扫描截面边数无效");
        const auto cols=static_cast<size_t>(p[cursor++]);
        faces+=steps*cols;
        check(faces<=4096 && cursor+cols*10<=p.size(), "扫描侧壁数量超出范围");
        BRepBuilderAPI_Sewing sewing(1.e-6);
        if (!closed) sewing.Add(cap(p.data()+cursor,cols));
        BRepBuilderAPI_MakeWire end;
        for (size_t j=0; j<cols; ++j,cursor+=10) {
            auto edge=curve(p.data()+cursor);
            for (size_t k=0; k<steps; ++k) {
                const double *motion=p.data()+5+7*k;
                const gp_Vec v(motion[1],motion[2],motion[3]);
                TopoDS_Shape next;
                if (motion[0]==0.) {
                    check(v.Magnitude()>1.e-7, "扫描直线过短");
                    BRepPrimAPI_MakePrism prism(edge,v,Standard_True,Standard_True);
                    check(prism.IsDone(), "扫描直线段失败");
                    sewing.Add(prism.Shape());
                    next=prism.LastShape();
                } else {
                    const gp_Vec axis(motion[4],motion[5],motion[6]);
                    check(motion[0]>0 && motion[0]<2.*std::acos(-1.) &&
                          std::abs(axis.Magnitude()-1.)<1.e-7, "扫描转角或旋转轴无效");
                    BRepPrimAPI_MakeRevol turn(edge,gp_Ax1(point(motion+1),gp_Dir(axis)),
                                              motion[0],Standard_True);
                    check(turn.IsDone(), "扫描圆弧段失败");
                    sewing.Add(turn.Shape());
                    next=turn.LastShape();
                }
                check(!next.IsNull() && next.ShapeType()==TopAbs_EDGE, "扫描末端边界丢失");
                edge=TopoDS::Edge(next);
            }
            if (!closed) {
                end.Add(edge);
                check(end.IsDone(), "扫描末端线框断开");
            }
        }
        if (!closed) {
            check(end.Wire().Closed(), "扫描末端未闭合");
            BRepBuilderAPI_MakeFace face(end.Wire(),Standard_True);
            check(face.IsDone(), "扫描末端封盖失败");
            sewing.Add(face.Face());
        }
        sewing.Perform();
        const auto &skin=sewing.SewedShape();
        check(sewing.NbFreeEdges()==0 && sewing.NbMultipleEdges()==0 &&
              sewing.NbDegeneratedShapes()==0 && !skin.IsNull() && skin.ShapeType()==TopAbs_SHELL,
              "扫描侧壁未形成单一闭壳");
        BRepAlgoAPI_Check self(skin,Standard_False,Standard_True);
        check(!self.HasErrors() && self.IsValid(), "扫描侧壁自相交");
        const auto body=checkedSolid(TopoDS::Shell(skin));
        if (ring==0) {
            outer=body;
            args.Append(body);
            expected=solidVolume(body);
        } else {
            holes.Append(body);
            expected-=solidVolume(body);
        }
    }
    check(cursor==p.size() && expected>1.e-8, "扫描轮廓数据或体积无效");
    if (holes.IsEmpty()) return outer;
    BRepAlgoAPI_Cut cut;
    cut.SetArguments(args);
    cut.SetTools(holes);
    cut.SetNonDestructive(Standard_True);
    cut.Build();
    check(cut.IsDone() && !cut.HasErrors() && !cut.Shape().IsNull() &&
          count(cut.Shape(), TopAbs_SOLID)==1 &&
          std::abs(solidVolume(cut.Shape())-expected)<=std::max(1.e-6,expected*1.e-6),
          "扫描内孔与实体壁相交或截面退化");
    return cut.Shape();
}

// Pair the free wires by their supporting plane, never by the order in
// which the sewing algorithm happens to enumerate them. Inner end wires
// belong to the very same face as the outer one, avoiding coplanar cuts
// through thin material and preserving the actual knot subdivisions.
TopoDS_Shape sealLoft(const std::vector<TopoDS_Shape> &sides) {
    struct End {
        gp_Pln plane;
        std::vector<TopoDS_Wire> wires;
    };
    std::vector<End> ends;
    SurfaceSewing sew;
    size_t patches = 0;
    double area = 0;
    for (size_t i = 0; i < sides.size(); ++i) {
        const auto &side = sides[i];
        patches += count(side, TopAbs_FACE);
        check(patches <= 4096, "放样侧壁超过 4096 片");
        sew.Add(side);
        area += sheetArea(side);
        ShapeAnalysis_FreeBounds bounds(side, Standard_True, Standard_True, Standard_True);
        check(count(bounds.GetClosedWires(), TopAbs_WIRE) == 2 &&
              count(bounds.GetOpenWires(), TopAbs_WIRE) == 0, "各层放样侧壁必须恰有两个闭合端口");
        for (TopExp_Explorer it(bounds.GetClosedWires(), TopAbs_WIRE); it.More(); it.Next()) {
            const auto wire = TopoDS::Wire(it.Current());
            check(wire.Closed(), "放样存在未闭合的端口");
            BRepBuilderAPI_MakeFace disk(wire, Standard_True);
            check(disk.IsDone(), "放样端口不共面");
            const BRepAdaptor_Surface support(disk.Face());
            check(support.GetType() == GeomAbs_Plane, "放样端口需要平面");
            const gp_Pln plane = support.Plane();
            if (i == 0) {
                ends.push_back({plane, {wire}});
            } else {
                End *match = nullptr;
                for (auto &end : ends) {
                    if (end.plane.Axis().Direction().IsParallel(plane.Axis().Direction(),1e-7) &&
                        end.plane.Distance(plane.Location()) <= 1e-6) {
                        check(!match, "内孔端口与两个端面同时匹配");
                        match = &end;
                    }
                }
                check(match && match->wires.size() == i, "找不到唯一匹配的内孔端口");
                match->wires.push_back(wire);
            }
        }
    }
    for (const auto &end : ends) {
        check(end.wires.size() == sides.size(), "端盖内孔数不一致");
        BRepBuilderAPI_MakeFace cap(end.plane,end.wires.front(),Standard_True);
        check(cap.IsDone(), "放样端盖无法封口");
        for (size_t i=1; i<end.wires.size(); ++i) {
            BRepBuilderAPI_MakeFace disk(end.plane,end.wires[i],Standard_True);
            check(disk.IsDone(), "放样内孔端口不共面");
            cap.Add(TopoDS::Wire(BRepTools::OuterWire(disk.Face()).Reversed()));
        }
        check(cap.IsDone(), "无法生成带孔放样端面");
        checkOpen(cap.Face());
        const double a = sheetArea(cap.Face());
        check(a > 1e-10 && std::isfinite(a), "放样端面退化");
        area += a;
        sew.Add(cap.Face());
    }
    sew.Perform();
    const auto result = sew.SewedShape();
    check(!result.IsNull() && result.ShapeType() == TopAbs_SHELL &&
          sew.NbMultipleEdges() == 0 && sew.NbDegeneratedShapes() == 0 && sew.NbFreeEdges() == 0,
          "放样封口后未形成单一闭壳");
    const auto shell = TopoDS::Shell(result);
    BRepCheck_Shell topology(shell);
    check(topology.Closed() == BRepCheck_NoError && topology.Orientation() == BRepCheck_NoError &&
          count(shell, TopAbs_FACE) == patches + 2 &&
          std::abs(sheetArea(shell) - area) <= std::max(1e-7, area*1e-6),
          "放样封口后定向、面积或面数异常");
    BRepAlgoAPI_Check selfCheck(shell, Standard_False, Standard_True);
    check(!selfCheck.HasErrors() && selfCheck.IsValid(), "放样侧壁或内孔发生自交");
    return checkedSolid(shell);
}

// OSG1 solid 14/6 uses the same tensor-product representation as an
// open sheet. The fourth value selects the Boolean mode, never a trim.
TopoDS_Shape cappedSpline(const std::vector<double> &p) {
    check(p[1] >= 1 && p[1] <= 256 && p[1] == std::trunc(p[1]) && p[2] == 2 &&
          (p[3] == 0 || p[3] == 1 || p[3] == 2), "精确插值放样的侧壁或布尔选项无效");
    return sealLoft({splineSheet(p, p.size(), static_cast<size_t>(p[1]), 2)});
}

// OSG1 solid 14/13. Length-framed, untrimmed side sheets only. Keep
// this non-recursive: nested feature operations are not valid skins.
TopoDS_Shape hollowLoft(const std::vector<double> &p) {
    check(p[1] >= 2 && p[1] <= 33 && p[1] == std::trunc(p[1]) && p[2] == 0 &&
          (p[3] == 0 || p[3] == 1 || p[3] == 2), "多环放样的孔数或布尔选项无效");
    std::vector<TopoDS_Shape> sides;
    size_t at = 4, patches = 0;
    for (size_t i=0; i<static_cast<size_t>(p[1]); ++i) {
        check(at < p.size() && p[at] >= 4 && p[at] <= p.size()-at-1 &&
              p[at] == std::trunc(p[at]), "多环放样的截面长度无效");
        const size_t n = static_cast<size_t>(p[at]);
        ++at;
        const double *v = p.data()+at;
        check((v[0] == 2 || v[0] == 6) && v[3] == 0 && v[1] == std::trunc(v[1]) &&
              v[2] == std::trunc(v[2]) && v[1] >= 1 && v[1] <= 256 && v[2] >= 2 && v[2] <= 4096,
              "多环放样需要直纹或有理样条侧壁");
        const size_t rows = static_cast<size_t>(v[1]), cols = static_cast<size_t>(v[2]);
        patches += v[0] == 6 ? rows : (rows-1)*cols;
        check(patches <= 4096, "多环放样面片过多");
        if (v[0] == 6) {
            check(cols == 2, "放样样条侧壁需要两个端口");
            sides.push_back(splineSheet(std::vector<double>(v,v+n),n,rows,cols));
        } else {
            check(rows >= 2 && rows <= 16 && n == 4+10*rows*cols, "多环直纹截面数量或长度无效");
            auto side = buildSurface(v+4,rows,cols,false,false,false,true);
            checkOpen(side);
            check(side.ShapeType() == TopAbs_SHELL && count(side,TopAbs_FACE) == (rows-1)*cols,
                  "多环直纹侧壁未形成单一连续片体");
            sides.push_back(side);
        }
        at += n;
    }
    check(at == p.size(), "多环放样参数长度不匹配");
    return sealLoft(sides);
}

void checkNormalRange(const TopoDS_Face &face, double lo, double hi) {
    check(lo <= hi && lo >= -1.e7 && hi <= 1.e7, "法向偏移超出范围");
    const auto surface = Handle(Geom_BSplineSurface)::DownCast(BRep_Tool::Surface(face));
    check(!surface.IsNull() && surface->IsCNu(2) && surface->IsCNv(2) &&
          (surface->NbUKnots() - 1) * (surface->NbVKnots() - 1) <= 64,
          "法向偏移需要两个方向均为 C2 且最多 64 个节点区间组合");
    // The authoring kernel bounds both fundamental forms on subdivided
    // Bernstein boxes. Also check the worker's recovered basis directly:
    // OCCT's simple offset can report success past a focal point.
    for (int v = 1; v < surface->NbVKnots(); ++v) {
        for (int u = 1; u < surface->NbUKnots(); ++u) {
            for (int y = 0; y <= 8; ++y) {
                for (int x = 0; x <= 8; ++x) {
                    const double a = (surface->UKnot(u)*(8-x) + surface->UKnot(u+1)*x) / 8;
                    const double b = (surface->VKnot(v)*(8-y) + surface->VKnot(v+1)*y) / 8;
                    gp_Pnt pt;
                    gp_Vec du, dv, duu, dvv, duv;
                    surface->D2(a, b, pt, du, dv, duu, dvv, duv);
                    auto n = du.Crossed(dv);
                    check(n.Magnitude() > 1.e-12, "源曲面存在退化点");
                    n.Normalize();
                    for (const double z : {lo, hi}) {
                        const double e = du.SquareMagnitude() - z*n.Dot(duu);
                        const double f = du.Dot(dv) - z*n.Dot(duv);
                        const double g = dv.SquareMagnitude() - z*n.Dot(dvv);
                        check(e > 0 && g > 0 && e*g - f*f > 1.e-12*e*g,
                              "法向偏移超过局部曲率限制");
                    }
                }
            }
        }
    }
}

TopoDS_Shape parallelSheet(const TopoDS_Face &face, double distance) {
    if (distance == 0) return face;
    BRepOffsetAPI_MakeOffsetShape builder;
    builder.PerformBySimple(face, distance);
    check(builder.IsDone() && !builder.Shape().IsNull() && builder.Shape().ShapeType() == TopAbs_FACE,
          "无法构造完整的等距曲面");
    const auto result = TopoDS::Face(builder.Shape());
    checkOpen(result);
    BRepAlgoAPI_Check self(result, Standard_False, Standard_True);
    check(!self.HasErrors() && self.IsValid(), "等距曲面检测到自交");
    const auto src = BRep_Tool::Surface(face);
    const auto dst = BRep_Tool::Surface(result);
    // A successful builder alone does not establish the sign or size of
    // the offset. Compare the old and new analytic UV coordinates.
    for (int i = 0; i <= 8; ++i) {
        for (int j = 0; j <= 8; ++j) {
            const double u = i / 8., v = j / 8.;
            gp_Pnt q;
            gp_Vec du, dv;
            src->D1(u, v, q, du, dv);
            const auto target = q.Translated(du.Crossed(dv).Normalized() * distance);
            check(target.Distance(dst->Value(u, v)) <= std::max(1.e-6, std::abs(distance)*1.e-9),
                  "等距曲面的法向位置与目标不符");
        }
    }
    return result;
}
} // namespace

// OSG1 25. The first four numbers are the Boolean mode, signed normal
// distance, centre flag, and the independent integral of det(I - z S)
// over the requested thickness. A single clamped tensor patch follows.
// Mode 2 appends the lower normal distance for a wall on an offset sheet.
// Mode 3 stores the start offset, sketch normal, surviving wire count
// and the full analytic source history, including its trimming planes.
TopoDS_Shape normalWall(const std::vector<double> &p) {
    if (p.size() >= 12 && p[2] == 3) {
        const gp_Vec n(p[4],p[5],p[6]);
        check((p[0] == 0 || p[0] == 1) && p[1] >= 1.e-3 && p[1] <= 1.e7 &&
              (p[3] == 0 || p[3] == -p[1] || p[3] == -p[1]/2) &&
              std::abs(n.Magnitude()-1) < 1.e-8 && (p[8]==3 || p[8]==8) && p[11] > 0,
              "平面加厚方向或距离无效");
        const auto sheet = openSurface({}, std::vector<double>(p.begin()+8,p.end()));
        check(count(sheet,TopAbs_FACE)==1 && count(sheet,TopAbs_WIRE)==p[7],
              "平面加厚需保留一个区域且边界数与剪裁结果一致");
        const auto start = TopoDS::Face(TopExp_Explorer(sheet,TopAbs_FACE).Current());
        const BRepAdaptor_Surface patch(start);
        check(patch.GetType()==GeomAbs_Plane &&
              patch.Plane().Axis().Direction().IsParallel(gp_Dir(n),1.e-8), "填充面法向与加厚方向不一致");
        gp_Trsf shift;
        shift.SetTranslation(n*p[3]);
        BRepPrimAPI_MakePrism prism(start.Moved(TopLoc_Location(shift)), n*p[1], Standard_True);
        check(prism.IsDone() && prism.Shape().ShapeType()==TopAbs_SOLID, "剪裁后的填充面未能加厚成实体");
        auto solid=TopoDS::Solid(prism.Shape());
        check(BRepLib::OrientClosedSolid(solid) && count(solid,TopAbs_SHELL)==1 &&
              BRepCheck_Analyzer(solid,Standard_True).IsValid(), "平面加厚实体拓扑无效");
        const double expected=sheetArea(start)*p[1];
        check(expected>0 && std::abs(solidVolume(solid)-expected)<=std::max(1.e-6,1.e-7*expected),
              "平面加厚体积与剪裁面积不符");
        return solid;
    }
    check(p.size() > 8 && (p[0] == 0 || p[0] == 1) &&
          std::abs(p[1]) >= 1.e-3 && std::abs(p[1]) <= 1.e7 &&
          (p[2] == 0 || ((p[2] == 1 || p[2] == 2) && p[1] > 0)) && p[3] > 0 && std::isfinite(p[3]),
          "曲面法向加厚参数无效");
    size_t i = 4;
    const size_t end = p.size() - (p[2] == 2 ? 1 : 0);
    const auto face = splinePatch(p, i, end);
    check(i == end, "曲面法向加厚参数有多余数据");
    double lo = std::min(0., p[1]), hi = std::max(0., p[1]);
    if (p[2] != 0) {
        lo = p[2] == 2 ? p.back() : -p[1]/2;
        hi = lo + p[1];
    }
    checkNormalRange(face, std::min(lo, 0.), std::max(hi, 0.));
    const auto start = parallelSheet(face, p[2] == 0 ? 0. : lo);
    BRepOffsetAPI_MakeThickSolid wall;
    wall.MakeThickSolidBySimple(start, p[1]);
    check(wall.IsDone() && !wall.Shape().IsNull() && wall.Shape().ShapeType() == TopAbs_SOLID,
          "无法构造曲面法向加厚实体");
    auto solid = TopoDS::Solid(wall.Shape());
    check(BRepLib::OrientClosedSolid(solid) && count(solid, TopAbs_SHELL) == 1 &&
          count(solid, TopAbs_FACE) == 6 && BRepCheck_Analyzer(solid, Standard_True).IsValid(),
          "法向加厚的封口或拓扑无效");
    BRepAlgoAPI_Check self(solid, Standard_False, Standard_True);
    check(!self.HasErrors() && self.IsValid(), "法向加厚检测到自交");
    const double volume = solidVolume(solid);
    check(std::isfinite(volume) && volume > 0 &&
          std::abs(volume - p[3]) <= std::max(2.e-6, 1.e-7*p[3]),
          "法向加厚实体体积与曲面积分不一致");
    return solid;
}

TopoDS_Shape knitSolid(const std::vector<double> &p) {
    check(p.size() >= 4 && p[0] == 5 && p[1] >= 2 && p[1] <= 16 &&
          p[1] == std::trunc(p[1]) && p[2] == 0 && p[3] == 0,
          "缝合成实体参数无效");
    return checkedSolid(knit(p, p.size(), static_cast<size_t>(p[1]), 0));
}

TopoDS_Shape ruledSolid(const std::vector<double> &p) {
    if (p.size()>=5 && p[0]==9) return profilePathTool(p);
    if (p.size() >= 4 && p[0] == 6) return cappedSpline(p);
    if (p.size() >= 4 && p[0] == 13) return hollowLoft(p);
    check(p.size()>=4 && (p[0]==2 || (p[0]==3 && p[1]<=3) || (p[0]==4 && p[1]==2)) &&
          p[1]==std::trunc(p[1]) && p[2]==std::trunc(p[2]) &&
          p[1]>=2 && p[1]<=16 && p[2]>=2 && p[2]<=4096, "直纹实体截面数量无效");
    const auto rows=static_cast<size_t>(p[1]), cols=static_cast<size_t>(p[2]);
    check((rows-1)*cols<=4096 && p.size()==4+10*rows*cols, "直纹实体参数长度无效");
    const auto shell=buildSurface(p.data()+4,rows,cols,p[0]==4,true,p[0]==3);
    check(!shell.IsNull() && shell.ShapeType()==TopAbs_SHELL, "放样封口后未形成单一壳体");
    BRepBuilderAPI_MakeSolid make(TopoDS::Shell(shell));
    check(make.IsDone(), "无法将直纹放样转为实体");
    auto body=make.Solid();
    check(BRepLib::OrientClosedSolid(body) && BRepCheck_Analyzer(body,Standard_True).IsValid(),
          "放样端盖或侧面产生无效实体");
    return body;
}

// OSG1 high length bit: consume one control net at a time. A batch can
// have several components; only the final sewn topology defines its loops.
TopoDS_Shape readSplineSheet(std::istream &in, size_t length) {
    auto take = [&](std::vector<double> &v, size_t n) {
        check(n<=length,"曲面数据长度不足");
        length-=n;
        const auto start=v.size();
        v.resize(start+n);
        in.read(reinterpret_cast<char *>(v.data()+start),n*sizeof(double));
        check(in.good(),"曲面数据截断");
        for (size_t i=start;i<v.size();++i)
            check(std::isfinite(v[i]) && std::abs(v[i])<1e10,"曲面参数无效");
    };
    std::vector<double> h,p;
    take(h,4);
    check(h[0]==6 && h[1]>=1 && h[1]<=16384 && h[1]==std::trunc(h[1]) &&
          (h[2]==1 || h[2]==2) && h[3]>=0 && h[3]<=64 && h[3]==std::trunc(h[3]),"分批曲面头无效");
    const size_t patches=h[1], cuts=h[3];
    SurfaceSewing whole;
    double area=0;
    for (size_t first=0;first<patches;first+=128) {
        SurfaceSewing batch;
        const size_t countInBatch=std::min<size_t>(128,patches-first);
        for (size_t k=0;k<countInBatch;++k) {
            p.clear();
            take(p,4);
            for (auto x:p) check(x>=1 && x<=64 && x==std::trunc(x),"分批曲面控制网尺寸无效");
            check(p[2]*p[3]<=1024,"曲面控制点过多");
            take(p,p[0]+p[1]+p[2]+p[3]+2+4*p[2]*p[3]);
            size_t i=0;
            const auto face=splinePatch(p,i,p.size());
            area+=sheetArea(face);
            batch.Add(face);
        }
        batch.Perform();
        check(!batch.SewedShape().IsNull() && batch.NbMultipleEdges()==0 && batch.NbDegeneratedShapes()==0 &&
              count(batch.SewedShape(),TopAbs_FACE)==countInBatch,"分批缝合产生退化或丢失曲面片");
        whole.Add(batch.SewedShape());
    }
    check(length==6*cuts,"分批曲面裁剪参数长度无效");
    auto result=finishSheet(whole,patches,h[2],area);
    if (!cuts) return result;
    std::vector<double> trim{0,0,0,h[3]};
    take(trim,length);
    return openSurface(result,trim);
}

TopoDS_Shape openSurface(const TopoDS_Shape &imported, const std::vector<double> &p) {
    check(p.size()>=4, "曲面参数缺失");
    for (size_t i=0;i<4;++i)
        check(p[i]==std::trunc(p[i]) && p[i]>=0 && p[i]<=4096, "曲面数量字段无效");
    const size_t rows=static_cast<size_t>(p[1]), cols=static_cast<size_t>(p[2]);
    const size_t cuts=static_cast<size_t>(p[3]);
    check(cuts<=64 && 4+6*cuts<=p.size(), "曲面裁剪参数长度无效");
    const size_t end = p.size()-6*cuts;
    TopoDS_Shape result;
    if (p[0]==7) {
        check(rows == 1 && cols == 1 && end > 8, "等距曲面需要单片控制网");
        size_t i = 4;
        const auto face = splinePatch(p, i, end-1);
        const double distance = p[end-1];
        check(i == end-1 && std::isfinite(distance), "等距曲面偏移量或参数长度无效");
        checkNormalRange(face, std::min(0., distance), std::max(0., distance));
        result = parallelSheet(face, distance);
    } else if (p[0]==8) {
        check(rows>=1 && rows<=65 && cols==1, "平面填充轮廓数量无效");
        result=planarProfileFace(std::vector<double>(p.begin()+4,p.begin()+end));
        check(count(result, TopAbs_WIRE)==rows, "填充后的内环数与草图不一致");
    } else if (p[0]==6) {
        result=splineSheet(p,end,rows,cols);
    } else if (p[0]==4) {
        check(cols>0, "精确开放缝合必须保留开放边界");
        result=knit(p,end,rows,cols);
    } else if (p[0]==3) {
        check(rows==1 && cols>=2 && cols<=1024 && end==4+10*cols, "精确填充截面参数无效");
        result=cap(p.data()+4,cols);
    } else if (p[0]==0) {
        check(!imported.IsNull() && rows==0 && cols==0 && cuts>0 && end==4, "未找到导入曲面");
        result=imported;
    } else {
        check(((p[0]==1 && rows==2) || (p[0]==2 && rows>=2 && rows<=16)) &&
              cols>0 && (rows-1)*cols<=4096 && end==4+10*rows*cols, "曲面截面数量或参数长度无效");
        result=buildSurface(p.data()+4,rows,cols,p[0]==1);
    }
    checkOpen(result);
    double priorArea = cuts ? sheetArea(result) : 0;
    for (size_t i=0;i<cuts;++i) {
        const double *v=p.data()+end+6*i;
        const gp_Pnt origin=point(v);
        const gp_Vec normal(v[3],v[4],v[5]);
        check(std::abs(normal.Magnitude()-1)<1e-7, "剪裁基准面法线无效");
        for (TopExp_Explorer it(result, TopAbs_FACE); it.More(); it.Next()) {
            const BRepAdaptor_Surface patch(TopoDS::Face(it.Current()));
            if (patch.GetType() != GeomAbs_Plane) continue;
            const auto pl = patch.Plane();
            check(!pl.Axis().Direction().IsParallel(gp_Dir(normal), 1e-10) ||
                  pl.Distance(origin) > 1e-7, "剪裁平面与曲面共面，无法确定保留侧");
        }
        // Infinite half-spaces can be misclassified by OCCT on imported
        // cylindrical shells. A finite prism with the same near plane is
        // equivalent if every other wall lies strictly beyond the bounds.
        Bnd_Box bounds;
        BRepBndLib::AddOptimal(result,bounds,Standard_False,Standard_True);
        check(!bounds.IsVoid() && !bounds.IsOpen(), "曲面范围无效");
        const auto lo=bounds.CornerMin(),hi=bounds.CornerMax();
        const gp_Pnt center((lo.XYZ()+hi.XYZ())*0.5);
        const double reach=lo.Distance(hi)+1.0;
        const double height=gp_Vec(origin,center).Dot(normal);
        check(std::abs(height)<reach, "平面未穿过精确片体");
        gp_Ax2 basis(center.Translated(normal*(-height)),gp_Dir(normal));
        basis.SetLocation(basis.Location().Translated(
            (gp_Vec(basis.XDirection())+gp_Vec(basis.YDirection()))*(-reach)));
        const auto box=BRepPrimAPI_MakeBox(basis,2*reach,2*reach,2*reach).Solid();
        BRepAlgoAPI_Common cut(result,box);
        check(cut.IsDone() && !cut.HasErrors(), "精确剪裁曲面失败");
        result=cut.Shape();
        checkOpen(result);
        // Common also succeeds for a disjoint cutting plane that keeps the
        // entire input. Count a trim only if it removed measurable area.
        const double keptArea = sheetArea(result);
        check(priorArea - keptArea > std::max(1e-10, priorArea * 1e-9),
              "剪裁平面未实际分割曲面或剪除面积过小");
        priorArea = keptArea;
    }
    return result;
}

TopoDS_Shape group(const std::vector<TopoDS_Shape> &shapes) {
    if (shapes.empty()) return {};
    if (shapes.size()==1) return shapes.front();
    BRep_Builder builder;
    TopoDS_Compound out;
    builder.MakeCompound(out);
    for (const auto &s:shapes) builder.Add(out,s);
    return out;
}

// Keep original face and shell groupings. A free face must not contribute
// signed volume or become an argument of a later solid Boolean operation.
TopoDS_Shape splitFreeSheets(TopoDS_Shape &base) {
    if (base.IsNull() || !TopExp_Explorer(base, TopAbs_FACE, TopAbs_SOLID).More()) return {};
    std::vector<TopoDS_Shape> sheets,solids;
    for (TopExp_Explorer it(base, TopAbs_SOLID);it.More();it.Next()) solids.push_back(it.Current());
    for (TopExp_Explorer it(base, TopAbs_SHELL, TopAbs_SOLID);it.More();it.Next()) sheets.push_back(it.Current());
    for (TopExp_Explorer it(base, TopAbs_FACE, TopAbs_SHELL);it.More();it.Next()) sheets.push_back(it.Current());
    base=group(solids);
    return group(sheets);
}
} // namespace opensolid_desktop
