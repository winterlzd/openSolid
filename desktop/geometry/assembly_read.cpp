#include "assembly.hpp"
#include "assembly_style.hpp"

#include <Interface_Static.hxx>
#include <STEPCAFControl_Reader.hxx>
#include <STEPConstruct_ExternRefs.hxx>
#include <TCollection_AsciiString.hxx>
#include <TDF_LabelIndexedMap.hxx>
#include <TDF_LabelSequence.hxx>
#include <TDataStd_Name.hxx>
#include <TDocStd_Document.hxx>
#include <TopExp_Explorer.hxx>
#include <XCAFDoc_DocumentTool.hxx>
#include <XCAFDoc_ShapeTool.hxx>
#include <gp_Quaternion.hxx>

#include <cmath>
#include <cstdint>
#include <stdexcept>
#include <string>
#include <vector>

namespace opensolid_desktop {
namespace {
void verify(bool ok, const char *message) {
    if (!ok) throw std::runtime_error(message);
}

std::string nameOf(const TDF_Label &item, const std::string &fallback) {
    Handle(TDataStd_Name) attr;
    if (!item.FindAttribute(TDataStd_Name::GetID(), attr) || attr->Get().IsEmpty()) return fallback;
    const TCollection_AsciiString value(attr->Get());
    std::string name(value.ToCString(), value.Length());
    verify(name.size() <= 4096, "装配名称超过 4096 字节");
    for (auto &c : name) {
        if (static_cast<unsigned char>(c) < 32 || c == 127) c = ' ';
    }
    return name.find_first_not_of(' ') == std::string::npos ? fallback : name;
}

void number(std::ostream &out, uint32_t value) {
    out.write(reinterpret_cast<const char *>(&value), sizeof(value));
}
void text(std::ostream &out, const std::string &name) {
    verify(!name.empty() && name.size() <= 4096, "装配名称长度无效");
    number(out, static_cast<uint32_t>(name.size()));
    out.write(name.data(), static_cast<std::streamsize>(name.size()));
}

struct Occurrence {
    uint32_t parent, part; // 1-based. Zero is the root parent or a group.
    std::string name;
    gp_Trsf local;
    ProductStyle style;
};

struct ProductTree {
    ProductMaterials materials;
    TDF_LabelIndexedMap parts;
    std::vector<Occurrence> nodes;
    std::string title = "STEP 装配体";

    void children(const TDF_Label &assembly, uint32_t parent, unsigned depth) {
        TDF_LabelSequence components;
        verify(XCAFDoc_ShapeTool::GetComponents(assembly, components) && !components.IsEmpty(),
               "STEP 装配体含空组");
        for (int i = 1; i <= components.Length(); ++i) {
            add(components.Value(i), parent, depth);
        }
    }

    void add(const TDF_Label &item, uint32_t parent, unsigned depth) {
        verify(nodes.size() < 4096, "STEP 装配体超过 4096 个节点");
        TDF_Label definition = item;
        gp_Trsf local;
        if (XCAFDoc_ShapeTool::IsReference(item)) {
            verify(XCAFDoc_ShapeTool::GetReferredShape(item, definition) &&
                   !XCAFDoc_ShapeTool::IsReference(definition), "STEP 实例缺少零件定义");
            local = XCAFDoc_ShapeTool::GetLocation(item).Transformation();
        }
        verify(!local.IsNegative() && std::abs(local.ScaleFactor()-1) <= 1e-9,
               "STEP 装配实例必须使用刚性变换");
        const bool group = XCAFDoc_ShapeTool::IsAssembly(definition);
        verify(!group || depth < 8, "STEP 子装配嵌套过深或包含循环");
        const auto fallback = nameOf(definition, group ? "子装配" : "零件");
        const auto part = group ? 0u : static_cast<uint32_t>(parts.Add(definition));
        nodes.push_back({parent, part, nameOf(item, fallback), local, styleOf(item, definition, group, materials)});
        if (group) children(definition, static_cast<uint32_t>(nodes.size()), depth+1);
    }

    void write(std::ostream &out, PartWriter writePart) const {
        verify(!parts.IsEmpty() && !nodes.empty(), "没有可导入的装配零件");
        out.write("OSI1", 4);
        number(out, static_cast<uint32_t>(parts.Extent()));
        number(out, static_cast<uint32_t>(nodes.size()));
        text(out, title);

        // Definitions are emitted once, but .osa embeds the snapshot at
        // each use. Budget for that expanded representation before decoding.
        constexpr uint64_t limit = 128u << 20;
        uint64_t size = 0;
        std::vector<uint32_t> counts(parts.Extent()+1);
        for (const auto &node : nodes) ++counts[node.part];
        for (int i = 1; i <= parts.Extent(); ++i) {
            const auto &definition = parts.FindKey(i);
            const auto shape = XCAFDoc_ShapeTool::GetShape(definition);
            verify(!shape.IsNull() && TopExp_Explorer(shape, TopAbs_SOLID).More() &&
                   !TopExp_Explorer(shape, TopAbs_FACE, TopAbs_SOLID).More(),
                   "STEP 装配导入要求每个零件只含封闭实体");
            text(out, nameOf(definition, "零件" + std::to_string(i)));
            const auto lengthOffset = out.tellp();
            number(out, 0);
            const auto start = out.tellp();
            writePart(shape, out);
            const auto end = out.tellp();
            const auto bytes = static_cast<uint64_t>(end - start);
            verify(counts[i] && bytes && bytes <= (limit-size)/counts[i], "装配几何展开后超过 128 MiB");
            size += bytes * counts[i];
            out.seekp(lengthOffset);
            number(out, static_cast<uint32_t>(bytes));
            out.seekp(end);
        }
        for (const auto &node : nodes) {
            number(out, node.parent);
            number(out, node.part);
            text(out, node.name);
            const auto &p = node.local.TranslationPart();
            const auto q = node.local.GetRotation();
            for (double v : {p.X(), p.Y(), p.Z(), q.X(), q.Y(), q.Z(), q.W()}) {
                verify(std::isfinite(v), "STEP 实例坐标无效");
                out.write(reinterpret_cast<const char *>(&v), sizeof(v));
            }
        }
        out.write("APP1", 4);
        number(out, static_cast<uint32_t>(nodes.size()));
        for (const auto &node : nodes) node.style.write(out);
    }
};
} // namespace

void importAssembly(std::ostream &out, PartWriter writePart) {
    STEPCAFControl_Reader reader;
    Interface_Static::SetCVal("xstep.cascade.unit", "MM");
    reader.SetNameMode(Standard_True);
    reader.SetColorMode(Standard_True);
    reader.SetLayerMode(Standard_False);
    reader.SetPropsMode(Standard_False);
    reader.SetGDTMode(Standard_False);
    reader.SetMatMode(Standard_False); // readMaterials handles SI prefixes and multi-solid products.
    reader.SetViewMode(Standard_False);
    reader.SetSHUOMode(Standard_False);
    XCAFDoc_ShapeTool::SetAutoNaming(Standard_False);

    verify(reader.ReadFile("input.step") == IFSelect_RetDone, "无法读取 STEP 装配文件");
    // STEPCAF normally resolves and opens documents during Transfer.
    // Import only the single, self-contained file chosen by the caller.
    STEPConstruct_ExternRefs refs(reader.Reader().WS());
    refs.LoadExternRefs();
    verify(refs.NbExternRefs() == 0, "请先将外部引用打包为自包含的 STEP 装配文件");
    Handle(TDocStd_Document) doc = new TDocStd_Document("BinXCAF");
    verify(reader.Transfer(doc), "STEP 装配转换失败");
    const auto tool = XCAFDoc_DocumentTool::ShapeTool(doc->Main());
    TDF_LabelSequence free;
    tool->GetFreeShapes(free);
    verify(!free.IsEmpty(), "STEP 装配体没有可读取的根节点");

    ProductTree tree;
    tree.materials = readMaterials(reader);
    if (free.Length() == 1) tree.title = nameOf(free.First(), tree.title);
    if (free.Length() == 1 && tool->IsAssembly(free.First())) {
        tree.children(free.First(), 0, 0);
    } else {
        for (int i = 1; i <= free.Length(); ++i) tree.add(free.Value(i), 0, 0);
    }
    tree.write(out, writePart);
}
} // namespace opensolid_desktop
