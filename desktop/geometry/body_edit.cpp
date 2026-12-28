#include "operations.hpp"

#include "analytic_support.hpp"
#include <BRepAlgoAPI_Cut.hxx>
#include <BRepAlgoAPI_Splitter.hxx>
#include <BRepBndLib.hxx>
#include <BRepBuilderAPI_MakeFace.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <Bnd_Box.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopTools_ListOfShape.hxx>
#include <TopoDS.hxx>
#include <gp_Vec.hxx>

#include <algorithm>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
// Wire format shared with internal/cad: operation, logical body count, then
// (role, count, support[7]...) per body. Counts above 256 encode count-256
// typed supports (9 values including kind and detail).
// The positions in this list never index the kernel's solid enumeration.
enum Edit { filter, move, copy, subtract, join, common, split, decorate, scaleGroups };

void require(bool ok, const char *message) {
    if (!ok) throw std::invalid_argument(message);
}

struct Reader {
    const std::vector<double> &values;
    size_t pos = 0;

    const double *take(size_t n) {
        require(n <= values.size()-pos, "实体操作参数不完整");
        const auto *start = values.data()+pos;
        pos += n;
        return start;
    }

    int integer(int lo, int hi) {
        const auto value = *take(1);
        require(value >= lo && value <= hi && value == std::trunc(value), "实体操作的计数或选项无效");
        return static_cast<int>(value);
    }
};

gp_Dir direction(const double *p) {
    const gp_Vec v(p[0], p[1], p[2]);
    require(std::abs(v.Magnitude()-1) < 1.e-7, "实体解析支撑方向无效");
    return gp_Dir(v);
}

std::vector<AnalyticSupport> supports(const TopoDS_Shape &solid) {
    std::vector<AnalyticSupport> result;
    for (TopExp_Explorer it(solid, TopAbs_FACE); it.More(); it.Next()) {
        const auto s = analyticSupport(BRepAdaptor_Surface(TopoDS::Face(it.Current())));
        if (s.kind) result.push_back(s);
    }
    return result;
}

struct Body {
    int role;
    TopoDS_Shape solid;
    size_t solids = 1;
};

// Require a unique geometric match for every body, including untouched
// bodies. Never break ties by order, volume, nearest centre or a mesh index.
std::vector<Body> identify(const TopoDS_Shape &base, Reader &input, bool allowGroups = false) {
    const int n = input.integer(1, 256);
    TopTools_IndexedMapOfShape solids;
    TopExp::MapShapes(base, TopAbs_SOLID, solids);
    const int total = solids.Extent();
    const bool grouped = allowGroups && total > n && total <= 4096;
    require(total == n || grouped, "精确实体数量与输入历史不符，无法安全选择实体");
    std::vector<std::vector<AnalyticSupport>> descriptors;
    for (int i=1; i<=total; ++i) descriptors.push_back(supports(solids(i)));
    std::vector<Body> result;
    std::vector<bool> used(total);
    size_t comparisons = 0;
    auto contains = [&](const auto &haystack, const auto &needles) {
        return std::all_of(needles.begin(), needles.end(), [&](const auto &target) {
            return std::any_of(haystack.begin(), haystack.end(), [&](const auto &face) {
                require(++comparisons <= 16000000, "解析实体匹配超出容量");
                return target.matches(face);
            });
        });
    };
    for (int i=0; i<n; ++i) {
        const int role = input.integer(0, lastKind);
        const int tag = input.integer(n == 1 ? 0 : 1, 512);
        const bool typed = tag > 256;
        const int count = typed ? tag - 256 : tag;
        std::vector<AnalyticSupport> expected;
        for (int j=0; j<count; ++j) {
            const auto *p = input.take(7);
            require(p[6] >= 0, "实体支撑半径无效");
            const int kind = typed ? input.integer(1, 5) : (p[6] > 0 ? 2 : 1);
            const double detail = typed ? *input.take(1) : 0.;
            require((kind == 1 && p[6] == 0 && detail == 0) ||
                    ((kind == 2 || kind == 3) && p[6] > 0 && detail == 0) ||
                    (kind == 4 && detail != 0 && std::abs(detail) < std::acos(0.)) ||
                    (kind == 5 && detail > 0 && p[6] > 0), "实体解析支撑参数无效");
            expected.push_back({kind, gp_Pnt(p[0],p[1],p[2]), direction(p+3), p[6], detail});
        }
        if (grouped) {
            // A logical region set or legacy array can own more than one
            // solid. Prove the entire partition in both directions: each
            // solid belongs to exactly one row, and the union of its
            // assigned supports must cover every support in that row.
            std::vector<TopoDS_Shape> members;
            std::vector<AnalyticSupport> covered;
            for (int k=0; k<total; ++k) {
                const auto &actual = descriptors[k];
                if (actual.empty() || !contains(expected, actual)) continue;
                require(!used[k], "实体分组的解析支撑有歧义");
                used[k] = true;
                members.push_back(solids(k+1));
                covered.insert(covered.end(), actual.begin(), actual.end());
            }
            require(!members.empty() && contains(covered, expected), "实体分组缺少解析支撑");
            result.push_back({role, group(members), members.size()});
            continue;
        }
        int found = -1;
        for (int k=0; k<n; ++k) {
            if (!contains(descriptors[k], expected)) continue;
            require(found == -1, "多个精确实体符合相同的解析支撑，无法唯一选择实体");
            found = k;
        }
        require(found != -1 && !used[found], "实体解析支撑丢失或重复，无法安全匹配");
        used[found] = true;
        result.push_back({role, solids(found+1)});
    }
    require(std::all_of(used.begin(), used.end(), [](bool v) { return v; }), "存在未匹配的精确实体");
    return result;
}

TopoDS_Shape booleanEdit(const std::vector<Body> &bodies, int op) {
    TopoDS_Shape main;
    std::vector<TopoDS_Shape> tools, untouched;
    for (const auto &body : bodies) {
        if (body.role == 0) untouched.push_back(body.solid);
        else if (body.role == 1 && main.IsNull()) main = body.solid;
        else if (body.role == 2) tools.push_back(body.solid);
        else throw std::invalid_argument("组合操作的主实体或工具实体无效");
    }
    require(!main.IsNull() && !tools.empty(), "组合操作需要一个主实体和至少一个工具实体");
    if (op == subtract) {
        const auto before = solidVolume(main);
        // Tools may intersect each other. Subtract individually to avoid
        // treating overlapping tools as one invalid compound.
        for (const auto &tool : tools) {
            TopTools_ListOfShape args, cutters;
            args.Append(main);
            cutters.Append(tool);
            BRepAlgoAPI_Cut cut;
            cut.SetNonDestructive(Standard_True);
            cut.SetArguments(args);
            cut.SetTools(cutters);
            cut.Build();
            require(cut.IsDone() && !cut.HasErrors() && !cut.Shape().IsNull() &&
                    TopExp_Explorer(cut.Shape(), TopAbs_SOLID).More() &&
                    BRepCheck_Analyzer(cut.Shape()).IsValid(), "组合相减未留下有效实体");
            main = cut.Shape();
        }
        const auto after = solidVolume(main);
        require(after > 0 && before-after > 1.e-8, "组合相减未去除主实体材料");
    } else {
        tools.insert(tools.begin(), main);
        main = apply(group(tools), combineAll, {static_cast<double>(tools.size()), op == common ? 1. : 0.});
    }
    untouched.insert(untouched.begin(), main);
    return group(untouched);
}

// Bound the cutting face from the exact solid in a frame centred near the
// workpiece. Translating the sketch origin along its plane must have no effect.
void splitSolid(const Body &body, const gp_Pnt &origin, const gp_Dir &normal,
                std::vector<TopoDS_Shape> &result) {
    Bnd_Box box;
    BRepBndLib::AddOptimal(body.solid, box, Standard_False, Standard_False);
    require(!box.IsVoid() && !box.IsOpen(), "分割输入必须是有界实体");
    double x0,y0,z0,x1,y1,z1;
    box.Get(x0,y0,z0,x1,y1,z1);
    const gp_Pnt centre((x0+x1)*.5, (y0+y1)*.5, (z0+z1)*.5);
    const gp_Vec n(normal);
    const auto point = centre.Translated(n * gp_Vec(centre, origin).Dot(n));
    const auto size = gp_Pnt(x0,y0,z0).Distance(gp_Pnt(x1,y1,z1)) + 1.;
    BRepBuilderAPI_MakeFace face(gp_Pln(point, normal), -size, size, -size, size);
    require(face.IsDone(), "精确分割平面无效");
    TopTools_ListOfShape args, tools;
    args.Append(body.solid);
    tools.Append(face.Face());
    BRepAlgoAPI_Splitter splitter;
    splitter.SetArguments(args);
    splitter.SetTools(tools);
    splitter.SetNonDestructive(Standard_True);
    splitter.Build();
    require(splitter.IsDone() && !splitter.HasErrors() && !splitter.Shape().IsNull(), "精确分割失败");
    TopTools_IndexedMapOfShape pieces;
    TopExp::MapShapes(splitter.Shape(), TopAbs_SOLID, pieces);
    // 6 and 7 are targeted bodies expected to lie on just one side.
    if (body.role >= 6) {
        require(pieces.Extent() == 1, "分割产生了预期外的实体，请检查分割平面");
        if (body.role == 6) result.push_back(body.solid);
        return;
    }
    require(pieces.Extent() == 2, "精确分割需在平面两侧各生成一个实体");
    TopoDS_Shape positive, negative;
    double volume = 0;
    for (int i=1; i<=2; ++i) {
        const auto &piece = pieces(i);
        require(BRepCheck_Analyzer(piece).IsValid(), "分割产生无效实体");
        const double offset = gp_Vec(point, exactCenter(piece)).Dot(n);
        auto &target = offset > 0 ? positive : negative;
        require(std::abs(offset) > 1.e-7 && target.IsNull(), "分割结果无法按平面方向唯一识别");
        target = piece;
        volume += solidVolume(piece);
    }
    require(std::abs(solidVolume(body.solid)-volume) <= std::max(1.e-6, volume*1.e-7),
            "分割前后总体积不一致");
    // 2 consumes both pieces, 3 keeps positive, 4 negative, 5 both.
    if (body.role == 3 || body.role == 5) result.push_back(positive);
    if (body.role == 4 || body.role == 5) result.push_back(negative);
}
} // namespace

// The Go side owns material data. Return shapes in logical body order
// only after a bijection has been established, even for coincident caps.
std::vector<TopoDS_Shape> materialBodies(const TopoDS_Shape &base, const std::vector<double> &p) {
    Reader input{p};
    const auto bodies = identify(base, input, true);
    require(input.pos == p.size(), "实体质量表有多余参数");
    std::vector<TopoDS_Shape> result;
    for (const auto &body : bodies) {
        require(body.role == 0, "实体质量表不能包含编辑操作");
        result.push_back(body.solid);
    }
    return result;
}

TopoDS_Shape editBodies(const TopoDS_Shape &base, const std::vector<double> &p) {
    Reader input{p};
    const int op = input.integer(filter, scaleGroups);
    const auto bodies = identify(base, input, op == scaleGroups || op == filter || op == move || op == copy);
    std::vector<TopoDS_Shape> result;
    if (op == scaleGroups) {
        const auto *s = input.take(3);
        std::vector<double> factors = {1, s[0]};
        if (s[0] != s[1] || s[1] != s[2]) factors.insert(factors.end(), {s[1], s[2]});
        for (const auto &body : bodies) {
            require(body.role == 0, "缩放分组不能包含其他编辑操作");
            result.push_back(apply(body.solid, scaleAll, factors));
        }
    } else if (op == filter) {
        for (const auto &body : bodies) {
            require(body.role <= 1, "删除或保留实体的选项无效");
            if (body.role == 1) result.push_back(body.solid);
        }
    } else if (op == move || op == copy) {
        const int count = input.integer(1, op == move ? 1 : 500);
        std::vector<TopoDS_Shape> selected;
        size_t outputSolids = 0;
        for (const auto &body : bodies) {
            require(body.role <= 1, "移动或复制实体的选项无效");
            if (body.role) {
                selected.push_back(body.solid);
                outputSolids += body.solids * count;
            }
            if (op == copy || !body.role) {
                result.push_back(body.solid);
                outputSolids += body.solids;
            }
        }
        require(!selected.empty() && outputSolids <= 4096,
                "移动或复制的实体数量无效");
        const auto source = group(selected);
        for (int i=0; i<count; ++i) {
            const auto *m = input.take(12);
            result.push_back(apply(source, outputFrame, std::vector<double>(m, m+12)));
        }
    } else if (op == split) {
        const auto *q = input.take(6);
        const gp_Pnt origin(q[0], q[1], q[2]);
        const auto normal = direction(q+3);
        bool changed = false;
        for (const auto &body : bodies) {
            require(body.role <= 7, "分割实体的选项无效");
            if (body.role == 0) result.push_back(body.solid);
            if (body.role >= 2) {
                splitSolid(body, origin, normal, result);
                if (body.role < 6) changed = true;
            }
        }
        require(changed, "分割工具未切开任何实体");
    } else if (op == decorate) {
        bool changed = false;
        for (const auto &body : bodies) {
            const int kind = body.role;
            if (!kind) {
                result.push_back(body.solid);
                continue;
            }
            const auto n = input.integer(1, 1<<20);
            const auto *params = input.take(n);
            if (kind == ruledBody && params[0] == 11) {
                // A completed planar trim/extend replaces this member
                // alone. All other supports have already been matched.
                result.push_back(ruledTool(std::vector<double>(params, params+n)));
                changed = true;
                continue;
            }
            require(kind == hollowSolid || kind == multiHollowSolid || kind == radialHollowSolid ||
                    kind == filletEdges ||
                    kind == chamferEdges || kind == stationFilletEdges || kind == faceDraft ||
                    kind == domeFace || kind == faceImprint || kind == threadBody || kind == directFaceEdit, "不支持该局部实体操作");
            result.push_back(apply(body.solid, kind, std::vector<double>(params, params+n)));
            changed = true;
        }
        require(changed, "实体修饰需要至少一个目标");
    } else {
        result.push_back(booleanEdit(bodies, op));
    }
    require(input.pos == p.size() && !result.empty(), "实体操作结果为空或有多余参数");
    return group(result);
}
} // namespace opensolid_desktop
