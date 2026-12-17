#include "operations.hpp"
#include <BRepAlgoAPI_Check.hxx>
#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeSolid.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepBuilderAPI_Sewing.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepLib.hxx>
#include <BRepTools.hxx>
#include <Geom_BSplineSurface.hxx>
#include <Geom_Curve.hxx>
#include <TColStd_Array1OfInteger.hxx>
#include <TColStd_Array1OfReal.hxx>
#include <TColStd_Array2OfReal.hxx>
#include <TColgp_Array2OfPnt.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Shell.hxx>
#include <TopoDS_Solid.hxx>
#include <TopoDS_Wire.hxx>
#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
constexpr int degree = 11;
void check(bool ok, const char *message) {
    if (!ok) throw std::invalid_argument(message);
}

int count(double value, int limit) {
    check(value >= 1 && value <= limit && value == std::trunc(value), "扫描曲面参数数量无效");
    return static_cast<int>(value);
}

// Each control frame is an affine map of the local profile. Its two
// vectors already include the taper. Interior poles need not be orthogonal.
struct Frame {
    gp_Pnt origin;
    gp_Vec u, v;
    explicit Frame(const double *p)
        : origin(p[0],p[1],p[2]), u(p[3],p[4],p[5]), v(p[6],p[7],p[8]) {}
    gp_Pnt point(const double *xy) const {
        return origin.Translated(u * xy[0] + v * xy[1]);
    }
    gp_Pln plane() const {
        return gp_Pln(origin, gp_Dir(u.Crossed(v)));
    }
};

struct Motion {
    int spans;
    std::vector<Frame> frames;
};

using Caps = std::array<std::vector<TopoDS_Wire>,2>;

void addCap(BRepBuilderAPI_Sewing &sew, const gp_Pln &plane, const std::vector<TopoDS_Wire> &loops) {
    check(!loops.empty(), "扫描末端缺少轮廓");
    BRepBuilderAPI_MakeFace cap(plane,loops.front(),Standard_True);
    check(cap.IsDone(), "扫描端面轮廓未闭合");
    for (size_t i=1; i<loops.size(); ++i) {
        BRepBuilderAPI_MakeFace disk(plane,loops[i],Standard_True);
        check(disk.IsDone(), "扫描端面的内孔未闭合");
        cap.Add(TopoDS::Wire(BRepTools::OuterWire(disk.Face()).Reversed()));
    }
    check(cap.IsDone(), "无法生成带孔扫描端面");
    sew.Add(cap.Face());
}
} // namespace

TopoDS_Shape frameSweepTool(const std::vector<double> &p) {
    check(p.size() >= 5 && p[4] > 0, "扫描体积参数无效");
    const int moves = count(p[1],1024), rings = count(p[2],257);
    size_t at = 5;
    std::vector<Motion> motions(moves);
    int total = 0;
    for (auto &m : motions) {
        m.spans = count(p.at(at++),2048);
        total += m.spans;
        const int rows = degree*m.spans + 1;
        check(total <= 2048 && at + 9*rows <= p.size(), "扫描路径控制点数量无效");
        m.frames.reserve(rows);
        for (int i=0; i<rows; ++i,at+=9) m.frames.emplace_back(p.data()+at);
    }
    const size_t section = at;
    BRepBuilderAPI_Sewing sew(1.e-6);
    sew.SetMaxTolerance(1.e-6);
    Caps caps;
    // Use one tensor-product face per motion and section edge. Knot
    // spans within a motion share their endpoints without adding seams.
    for (int k=0; k<moves; ++k) {
        const auto &m = motions[k];
        const int rows = static_cast<int>(m.frames.size());
        TColStd_Array1OfReal uKnots(1,m.spans+1);
        TColStd_Array1OfInteger uMult(1,m.spans+1);
        for (int i=0; i<=m.spans; ++i) {
            uKnots(i+1) = double(i)/m.spans;
            uMult(i+1) = degree + (i==0 || i==m.spans);
        }
        at = section;
        int edges = 0;
        for (int r=0; r<rings; ++r) {
            const int n = count(p.at(at++),4096);
            edges += n;
            check(edges*moves<=4096 && edges*total<=16384, "扫描侧面或曲面片过多");
            BRepBuilderAPI_MakeWire ends[2];
            for (int e=0; e<n; ++e) {
                const int d = count(p.at(at++),3);
                const double w = p.at(at++);
                check(w>0 && w<=1 && (d==2 || w==1) && at+2*(d+1)<=p.size(), "扫描轮廓控制点无效");
                TColgp_Array2OfPnt poles(1,rows,1,d+1);
                TColStd_Array2OfReal weights(1,rows,1,d+1);
                for (int i=0; i<rows; ++i) {
                    for (int j=0; j<=d; ++j) {
                        poles(i+1,j+1) = m.frames[i].point(p.data()+at+2*j);
                        weights(i+1,j+1) = j==1 ? w : 1.;
                    }
                }
                at += 2*(d+1);
                TColStd_Array1OfReal knots(1,2);
                knots(1)=0.; knots(2)=1.;
                TColStd_Array1OfInteger mult(1,2);
                mult(1)=mult(2)=d+1;
                Handle(Geom_BSplineSurface) wall = new Geom_BSplineSurface(
                    poles,weights,uKnots,knots,uMult,mult,degree,d);
                BRepBuilderAPI_MakeFace face(wall,1.e-7);
                check(face.IsDone(), "扫描侧壁生成失败");
                sew.Add(face.Face());
                for (int side=0; side<2; ++side) {
                    if (k != (side ? moves-1 : 0)) continue;
                    BRepBuilderAPI_MakeEdge edge(wall->UIso(side));
                    check(edge.IsDone(), "扫描端面边界曲线无效");
                    ends[side].Add(edge.Edge());
                    check(ends[side].IsDone(), "扫描端面边界不连续");
                }
            }
            for (int side=0; side<2; ++side)
                if (k == (side ? moves-1 : 0)) caps[side].push_back(ends[side].Wire());
        }
        check(at==p.size(), "扫描轮廓数据长度无效");
    }
    addCap(sew,motions.front().frames.front().plane(),caps[0]);
    addCap(sew,motions.back().frames.back().plane(),caps[1]);
    sew.Perform();
    const auto shell = sew.SewedShape();
    check(!shell.IsNull() && shell.ShapeType()==TopAbs_SHELL && sew.NbFreeEdges()==0 &&
          sew.NbMultipleEdges()==0, "扫描壁面未缝合成单一闭壳");
    if (moves>1) {
        BRepAlgoAPI_Check self(shell,Standard_False,Standard_True);
        check(!self.HasErrors() && self.IsValid(), "扫描路径折回造成侧壁自交");
    }
    BRepBuilderAPI_MakeSolid make(TopoDS::Shell(shell));
    check(make.IsDone(), "无法封闭扫描实体");
    auto solid = make.Solid();
    check(BRepLib::OrientClosedSolid(solid) && BRepCheck_Analyzer(solid,Standard_True).IsValid(),
          "扫描实体有效性检查失败");
    check(std::abs(solidVolume(solid)-p[4]) <= std::max(1.e-6,p[4]*1.e-7),
          "扫描实体体积不符合截面沿程积分");
    return solid;
}
} // namespace opensolid_desktop
