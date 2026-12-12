#include "operations.hpp"

#include <BRepBuilderAPI_MakeEdge.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepBuilderAPI_MakeSolid.hxx>
#include <BRepBuilderAPI_MakeWire.hxx>
#include <BRepBuilderAPI_Sewing.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepLib.hxx>
#include <BRepPrimAPI_MakePrism.hxx>
#include <BRepPrimAPI_MakeRevol.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Iterator.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Shell.hxx>
#include <TopoDS_Solid.hxx>
#include <TopoDS_Wire.hxx>
#include <gp_Circ.hxx>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *message) {
    if (!ok) throw std::invalid_argument(message);
}

// The seam is always along the sketch normal. Adjacent cylinders and tori
// therefore have the same seam even when curvature changes sign.
struct Station {
    gp_Pnt origin;
    gp_Dir tangent;
    gp_Dir normal;

    TopoDS_Edge ring(double r) const {
        return BRepBuilderAPI_MakeEdge(gp_Circ(gp_Ax2(origin,tangent,normal),r)).Edge();
    }

    TopoDS_Face cap(double outer, double inner) const {
        const auto wire=BRepBuilderAPI_MakeWire(ring(outer)).Wire();
        BRepBuilderAPI_MakeFace face(gp_Pln(origin,tangent),wire,Standard_True);
        if (inner>0) {
            auto hole=BRepBuilderAPI_MakeWire(ring(inner)).Wire();
            hole.Reverse();
            face.Add(hole);
        }
        check(face.IsDone(), "无法创建管路端面");
        return face.Face();
    }
};

gp_Pnt point(const double *xyz) { return gp_Pnt(xyz[0],xyz[1],xyz[2]); }

struct Segment {
    double angle;
    gp_Pnt start, end, center;
    gp_Dir normal;

    Station station(const gp_Pnt &at) const {
        gp_Vec t(start,end);
        if (angle!=0) {
            t=gp_Vec(normal).Crossed(gp_Vec(center,at));
            if (angle<0) t.Reverse();
        }
        return {at,gp_Dir(t),normal};
    }

    void addWall(BRepBuilderAPI_Sewing &sew, double radius) const {
        const auto edge=station(start).ring(radius);
        if (angle==0) {
            BRepPrimAPI_MakePrism sweep(edge,gp_Vec(start,end));
            check(sweep.IsDone(), "无法创建直管段");
            sew.Add(sweep.Shape());
        } else {
            check(start.Distance(center)>radius && std::abs(angle)<=2*std::acos(-1.0), "管路弯曲半径或转角无效");
            BRepPrimAPI_MakeRevol bend(edge,gp_Ax1(center,normal),angle);
            check(bend.IsDone(), "无法创建圆弧管段");
            sew.Add(bend.Shape());
        }
    }
};

TopoDS_Solid seal(BRepBuilderAPI_Sewing &sew) {
    sew.Perform();
    const auto &shell=sew.SewedShape();
    check(!shell.IsNull() && shell.ShapeType()==TopAbs_SHELL && sew.NbFreeEdges()==0,
          "管路接头未闭合，请检查路径的相切关系");
    BRepBuilderAPI_MakeSolid make(TopoDS::Shell(shell));
    check(make.IsDone(), "无法创建管路实体");
    auto body=make.Solid();
    check(BRepLib::OrientClosedSolid(body) && BRepCheck_Analyzer(body,Standard_True).IsValid(),
          "管路壁面未形成有效实体");
    return body;
}
} // namespace

TopoDS_Shape pipeSolid(const std::vector<double> &p) {
    check(p.size()>=8 && p[1]>p[2] && p[2]>=0 && (p[3]==0 || p[3]==1) &&
          p[4]==std::trunc(p[4]) && p[4]>0 && p[4]<=1024 &&
          p.size()==8+10*static_cast<size_t>(p[4]), "管路尺寸或段数无效");
    const auto outer=p[1], inner=p[2];
    const bool closed=p[3]!=0;
    const gp_Dir normal(p[5],p[6],p[7]);
    BRepBuilderAPI_Sewing wall(2e-6), cavity(2e-6);
    for (size_t i=8; i<p.size(); i+=10) {
        const auto s=p.data()+i;
        const Segment seg{s[0],point(s+1),point(s+4),point(s+7),normal};
        seg.addWall(wall,outer);
        if (inner>0) seg.addWall(closed ? cavity : wall,inner);
        if (!closed && i==8) wall.Add(seg.station(seg.start).cap(outer,inner));
        if (!closed && i+10==p.size()) wall.Add(seg.station(seg.end).cap(outer,inner));
    }
    const auto body=seal(wall);
    if (!closed || inner==0) return body;

    // A closed hollow sweep has two disjoint shells. Keep the void as a
    // reversed inner shell in one solid, never as a second additive solid.
    const auto bore=seal(cavity);
    BRepBuilderAPI_MakeSolid make(body);
    make.Add(TopoDS::Shell(TopoDS_Iterator(bore).Value().Reversed()));
    check(make.IsDone(), "无法创建闭合管路的内腔");
    return make.Solid();
}
} // namespace opensolid_desktop
