#include "assembly.hpp"
#include <BRepAlgoAPI_Common.hxx>
#include <BRepBndLib.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepExtrema_DistShapeShape.hxx>
#include <BRepGProp.hxx>
#include <Bnd_Box.hxx>
#include <GProp_GProps.hxx>
#include <Precision.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_ListOfShape.hxx>
#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <limits>
#include <map>
#include <stdexcept>
#include <tuple>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *why) {
    if (!ok) throw std::runtime_error(why);
}

struct Pair {
    uint32_t i=0, j=0;
    double distance=std::numeric_limits<double>::infinity(), volume=0;
    gp_Pnt a, b;
    auto rank() const { return std::make_tuple(distance,-volume,i,j); }

    void save(std::ostream &out) const {
        const uint32_t ids[] = {i,j};
        const double values[] = {distance,volume,a.X(),a.Y(),a.Z(),b.X(),b.Y(),b.Z()};
        out.write(reinterpret_cast<const char *>(ids),sizeof(ids));
        out.write(reinterpret_cast<const char *>(values),sizeof(values));
    }
};

// Check the common volume even for complete containment. A distance
// between the boundaries of two nested solids may be strictly positive.
Pair measure(uint32_t i, uint32_t j, const TopoDS_Shape &a, const TopoDS_Shape &b, bool mayOverlap) {
    Pair result;
    result.i=i;
    result.j=j;
    if (mayOverlap) {
        TopTools_ListOfShape args,tools;
        args.Append(a);
        tools.Append(b);
        BRepAlgoAPI_Common common;
        common.SetArguments(args);
        common.SetTools(tools);
        common.SetNonDestructive(Standard_True);
        common.Build();
        check(common.IsDone() && !common.HasErrors() && !common.Shape().IsNull(), "装配交集计算失败");
        if (TopExp_Explorer(common.Shape(),TopAbs_SOLID).More()) {
            check(BRepCheck_Analyzer(common.Shape(),Standard_True).IsValid(), "装配交集实体无效");
            GProp_GProps props;
            BRepGProp::VolumeProperties(common.Shape(),props,1.e-9,Standard_True);
            result.volume=props.Mass();
            check(std::isfinite(result.volume) && result.volume>0., "装配交集体积无效");
            result.a=result.b=props.CentreOfMass();
            result.distance=0.;
            return result;
        }
    }
    BRepExtrema_DistShapeShape dist(a,b,Precision::Confusion());
    check(dist.IsDone() && dist.NbSolution()>0 && std::isfinite(dist.Value()), "最小间隙计算失败");
    result.distance=dist.Value()<=Precision::Confusion() ? 0. : dist.Value();
    result.a=dist.PointOnShape1(1);
    result.b=dist.PointOnShape2(1);
    return result;
}
} // namespace

// OSC1: one OSA1 product table, no XDE labels. The distance threshold
// controls reporting only. Bounding boxes never become measured distances.
void checkAssembly(std::istream &in, std::ostream &out, const PartReader &readPart) {
    double threshold;
    uint32_t ignore,limit;
    in.read(reinterpret_cast<char *>(&threshold),sizeof(threshold));
    in.read(reinterpret_cast<char *>(&ignore),sizeof(ignore));
    in.read(reinterpret_cast<char *>(&limit),sizeof(limit));
    check(std::isfinite(threshold) && threshold>=0 && threshold<1.e10 &&
          ignore<=1 && limit>0 && limit<=256, "Invalid clearance options");
    const auto shapes=readPlacedProducts(in,readPart);
    check(shapes.size()>=2, "Select at least two assembly occurrences");
    std::vector<Bnd_Box> boxes(shapes.size());
    for (size_t i=0; i<shapes.size(); ++i) {
        BRepBndLib::AddOptimal(shapes[i],boxes[i],Standard_False,Standard_False);
        check(!boxes[i].IsVoid() && !boxes[i].IsOpen(), "Invalid assembly bounds");
        boxes[i].Enlarge(Precision::Confusion());
    }
    uint32_t examined=0,interferences=0,contacts=0,violations=0;
    double totalVolume=0.;
    Pair nearest;
    std::vector<Pair> pairs;
    // Two occurrences can share a Boolean only under a common translation.
    // Intern the exact linear maps and underlying definitions once per job.
    using Definition = std::tuple<uintptr_t,int,std::array<double,9>>;
    std::map<Definition,size_t> definitions;
    std::vector<size_t> ids;
    std::vector<gp_XYZ> origins;
    for (const auto &shape : shapes) {
        const auto tr = shape.Location().Transformation();
        std::array<double,9> matrix{};
        for (int k=0;k<9;++k) matrix[k]=tr.Value(k/3+1,k%3+1);
        Definition key{reinterpret_cast<uintptr_t>(shape.TShape().get()),shape.Orientation(),matrix};
        ids.push_back(definitions.emplace(key,definitions.size()).first->second);
        origins.push_back(tr.TranslationPart());
    }
    using Key = std::tuple<size_t,size_t,std::array<double,6>,bool>;
    std::map<Key,Pair> cache;
    uint32_t reused=0;
    auto evaluate = [&](uint32_t i,uint32_t j,bool overlap) {
        if (definitions.size()==shapes.size()) return measure(i,j,shapes[i],shapes[j],overlap);
        // TwoDiff retains the residual for widely separated coordinates.
        std::array<double,6> delta{};
        for (int k=0;k<3;++k) {
            double x=origins[j].Coord(k+1), y=origins[i].Coord(k+1);
            double d=x-y, v=x-d;
            delta[k]=d;
            delta[k+3]=(x-(d+v))+(v-y);
        }
        Key key{ids[i],ids[j],delta,overlap};
        auto it=cache.find(key);
        if (it!=cache.end()) {
            Pair p=it->second;
            gp_Vec shift(origins[i]-origins[p.i]);
            p.a.Translate(shift);
            p.b.Translate(shift);
            p.i=i; p.j=j;
            ++reused;
            return p;
        }
        auto p=measure(i,j,shapes[i],shapes[j],overlap);
        if (cache.size()<32768) cache.emplace(key,p);
        return p;
    };
    auto less=[](const Pair &x, const Pair &y) { return x.rank()<y.rank(); };
    for (uint32_t i=0; i<shapes.size(); ++i) {
        for (uint32_t j=i+1; j<shapes.size(); ++j) {
            const auto lower=boxes[i].Distance(boxes[j]);
            if (lower>std::max(threshold,nearest.distance)) continue;
            ++examined;
            const auto pair=evaluate(i,j,lower<=Precision::Confusion());
            if (less(pair,nearest)) nearest=pair;
            if (pair.volume>0) {
                ++interferences;
                totalVolume+=pair.volume;
            } else if (pair.distance==0) {
                ++contacts;
                if (ignore) continue;
            } else if (pair.distance>=threshold) continue;
            ++violations;
            auto at=std::lower_bound(pairs.begin(),pairs.end(),pair,less);
            if (pairs.size()<limit || at!=pairs.end()) {
                pairs.insert(at,pair);
                if (pairs.size()>limit) pairs.pop_back();
            }
        }
    }
    const uint32_t counts[]={static_cast<uint32_t>(shapes.size()),examined,interferences,
                             contacts,violations,static_cast<uint32_t>(pairs.size()),ignore};
    const double totals[]={nearest.distance,totalVolume};
    out.write("OSC1",4);
    out.write(reinterpret_cast<const char *>(counts),sizeof(counts));
    out.write(reinterpret_cast<const char *>(totals),sizeof(totals));
    nearest.save(out);
    for (const auto &pair : pairs) pair.save(out);
    if (reused) out.write(reinterpret_cast<const char *>(&reused),sizeof reused);
}
} // namespace opensolid_desktop
