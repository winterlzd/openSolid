#include "assembly.hpp"
#include "step_writer.hpp"
#include "assembly_style.hpp"

#include <BRepBndLib.hxx>
#include <BRepGProp.hxx>
#include <Bnd_Box.hxx>
#include <GProp_GProps.hxx>
#include <STEPCAFControl_Writer.hxx>
#include <TDataStd_Name.hxx>
#include <TDocStd_Document.hxx>
#include <TopExp_Explorer.hxx>
#include <TopLoc_Location.hxx>
#include <XCAFDoc_DocumentTool.hxx>
#include <XCAFDoc_ShapeTool.hxx>
#include <gp_Quaternion.hxx>

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <fstream>
#include <set>
#include <stdexcept>
#include <string>
#include <vector>

namespace opensolid_desktop {
namespace {
void check(bool ok, const char *message) {
    if (!ok) throw std::runtime_error(message);
}

uint32_t number(std::istream &in) {
    uint32_t value;
    in.read(reinterpret_cast<char *>(&value), sizeof(value));
    return value;
}

std::string text(std::istream &in) {
    const uint32_t length = number(in);
    check(length > 0 && length <= 4096, "Invalid label length");
    std::string result(length, '\0');
    in.read(result.data(), length);
    for (unsigned char c : result) check(c >= 32 && c != 127, "Control character in assembly label");
    return result;
}

gp_Trsf placement(std::istream &in) {
    std::array<double, 7> p;
    in.read(reinterpret_cast<char *>(p.data()), p.size() * sizeof(double));
    for (double v : p) check(std::isfinite(v) && std::abs(v) < 1e10, "Invalid placement");
    gp_Quaternion rotation(p[3], p[4], p[5], p[6]);
    check(std::abs(rotation.SquareNorm()-1) <= 1e-6, "Non-rigid placement");
    rotation.Normalize();
    gp_Trsf result;
    result.SetRotation(rotation);
    result.SetTranslationPart(gp_Vec(p[0], p[1], p[2]));
    return result;
}

} // namespace

std::string stepText(const std::string &name) {
    // Encode non-ASCII UTF-16 units with STEP string directives. A literal
    // backslash is data too, even if the next characters look like a directive.
    const TCollection_ExtendedString utf16(name.c_str(), Standard_True);
    constexpr char hex[] = "0123456789ABCDEF";
    std::string encoded;
    bool extended = false;
    for (int i = 1; i <= utf16.Length(); ++i) {
        const auto c = static_cast<uint16_t>(utf16.Value(i));
        if (c >= 127 || c == '\\' || (c == ' ' && (i == 1 || i == utf16.Length()))) {
            if (!extended) encoded += "\\X2\\";
            extended = true;
            for (int shift : {12, 8, 4, 0}) encoded += hex[(c >> shift) & 15];
        } else {
            if (extended) encoded += "\\X0\\";
            extended = false;
            encoded += static_cast<char>(c);
        }
    }
    if (extended) encoded += "\\X0\\";
    return encoded;
}

namespace {
void label(const TDF_Label &item, const std::string &name) {
    check(!item.IsNull(), "XDE could not create an assembly label");
    TDataStd_Name::Set(item, TCollection_ExtendedString(stepText(name).c_str()));
}

// OCCT 7.9 wraps long STEP literals at 72 columns, sometimes between
// the backslash and X0 of a Unicode escape. Our names never contain raw
// control characters. Join only those generated continuations before
// readback so independent readers see complete STEP string directives.
void publishSTEP(const char *path) {
    std::ifstream source("assembly-raw.step", std::ios::binary);
    std::ofstream target(path, std::ios::binary);
    check(source && target, "Could not open assembly STEP stream");
    target.exceptions(std::ios::failbit | std::ios::badbit);
    std::string line;
    bool inside = false;
    while (std::getline(source, line)) {
        if (!line.empty() && line.back() == '\r') line.pop_back();
        for (char c : line) {
            if (c == '\'') inside = !inside;
        }
        target << line;
        if (!inside) target << '\n';
    }
    target.close();
    check(source.eof() && !source.bad() && !inside, "Incomplete assembly STEP stream");
}

struct Instance {
    uint32_t part, parent = 0;
    std::string id, name;
    gp_Trsf world;
};

struct Group {
    TDF_Label item;
    uint32_t parent = 0, depth = 0, count = 0;
    std::string name = "openSolid";
    gp_Trsf world, local;
};

// A single part may be a multi-solid body. Retain its local B-Rep intact
// even if its top-level type is a compound.
uint32_t solidCount(const TopoDS_Shape &part, bool allowSheets) {
    uint32_t count = 0;
    for (TopExp_Explorer it(part, TopAbs_SOLID); it.More(); it.Next()) ++count;
    check(count && (allowSheets || !TopExp_Explorer(part, TopAbs_FACE, TopAbs_SOLID).More()),
          "Assembly requires closed solids");
    return count;
}

struct Signature {
    double volume;
    gp_Pnt center;
    Bnd_Box box;
};

std::vector<Signature> signatures(const TopoDS_Shape &shape) {
    std::vector<Signature> result;
    for (TopExp_Explorer it(shape, TopAbs_SOLID); it.More(); it.Next()) {
        GProp_GProps props;
        BRepGProp::VolumeProperties(it.Current(), props, 1e-9, Standard_True);
        Bnd_Box box;
        BRepBndLib::AddOptimal(it.Current(), box, Standard_False, Standard_False);
        check(!box.IsVoid() && !box.IsOpen(), "Invalid solid bounds");
        result.push_back({std::abs(props.Mass()), props.CentreOfMass(), box});
    }
    return result;
}

struct Products {
    std::vector<TopoDS_Shape> shapes;
    std::vector<Instance> instances;
    uint64_t solids = 0;
};

// XDE exchange and geometric checks use the same part and placement reader.
// Keep physical occurrences in wire order so pair indices remain stable.
Products readProducts(std::istream &in, const PartReader &readPart, bool allowSheets) {
    Products result;
    check(number(in) == 0x3141534f, "Invalid OSA1 request");
    const auto definitions = number(in), count = number(in);
    check(0 < definitions && definitions <= count && count <= 4096, "Invalid assembly counts");
    result.shapes.reserve(definitions);
    std::vector<uint32_t> sizes(definitions), usage(definitions);
    for (uint32_t i = 0; i < definitions; ++i) {
        try {
            const auto part = readPart(in);
            sizes[i] = solidCount(part, allowSheets);
            result.shapes.push_back(part);
        } catch (const std::exception &error) {
            throw std::runtime_error("Part " + std::to_string(i + 1) + ": " + error.what());
        }
    }
    std::set<std::string> ids;
    result.instances.resize(count);
    for (auto &instance : result.instances) {
        instance.part = number(in);
        check(instance.part < definitions, "Unknown assembly part");
        ++usage[instance.part];
        result.solids += sizes[instance.part];
        instance.id = text(in);
        check(ids.insert(instance.id).second, "Duplicate assembly occurrence");
        instance.name = text(in);
        instance.world = placement(in);
    }
    check(result.solids <= 200000 && std::find(usage.begin(), usage.end(), 0) == usage.end(),
          "Unused definition or oversized assembly");

    return result;
}
} // namespace

std::vector<TopoDS_Shape> readPlacedProducts(std::istream &in, const PartReader &readPart) {
    const auto products = readProducts(in, readPart, false);
    check(in.peek() == std::char_traits<char>::eof(), "Unexpected placement data");
    std::vector<TopoDS_Shape> placed;
    placed.reserve(products.instances.size());
    for (const auto &inst : products.instances) {
        placed.push_back(products.shapes[inst.part].Moved(TopLoc_Location(inst.world)));
    }
    return placed;
}

TopoDS_Shape assemble(std::istream &in, PartReader readPart, const char *output,
                      std::vector<uint32_t> &occurrences) {
    // Inspecting physical assemblies for SLDASM can include a component's
    // independent sheets. XDE STEP transfer and collision queries still
    // require closed solids exclusively.
    const bool allowSheets = output == nullptr;
    auto products = readProducts(in, readPart, allowSheets);
    auto &instances = products.instances;
    const auto definitions = products.shapes.size();
    const auto solids = products.solids;
    Handle(TDocStd_Document) doc = new TDocStd_Document("BinXCAF");
    const auto tool = XCAFDoc_DocumentTool::ShapeTool(doc->Main());
    XCAFDoc_ShapeTool::SetAutoNaming(Standard_False);
    std::vector<TDF_Label> parts(definitions);
    for (size_t i = 0; i < definitions; ++i) {
        const auto &shape = products.shapes[i];
        parts[i] = tool->AddShape(output ? prepareSTEPShape(shape) : shape, Standard_False);
    }
    MaterialNames materials;
    std::vector<Group> groups(1);
    if (in.peek() != std::char_traits<char>::eof()) {
        check(number(in) == 0x31454458, "Invalid XDE1 metadata");
        const auto size = number(in);
        check(size && size <= 4097, "Invalid assembly group count");
        groups.resize(size);
        for (const auto &part : parts) label(part, text(in));
        groups[0].name = text(in);
        for (uint32_t i = 1; i < size; ++i) {
            auto &group = groups[i];
            group.name = text(in);
            group.parent = number(in);
            check(group.parent < i, "Invalid assembly parent");
            auto &parent = groups[group.parent];
            ++parent.count;
            group.depth = parent.depth + 1;
            check(group.depth <= 8, "Excessive assembly depth");
            group.local = placement(in);
            group.world = parent.world.Multiplied(group.local);
        }
        for (auto &instance : instances) {
            instance.parent = number(in);
            check(instance.parent < size, "Invalid component parent");
        }
        materials = applyStyles(in, doc, parts);
    } else {
        for (uint32_t i = 0; i < definitions; ++i) label(parts[i], "Part " + std::to_string(i+1));
    }

    for (auto &group : groups) {
        group.item = tool->NewShape();
        label(group.item, group.name);
    }
    // Insert each group when its first leaf occurs. Listing all direct
    // parts first would reorder interleaved siblings on round trip.
    std::vector<bool> attached(groups.size());
    attached[0] = true;
    auto attach = [&](auto &self, uint32_t index) -> void {
        if (attached[index]) return;
        const auto &group = groups[index];
        self(self, group.parent);
        label(tool->AddComponent(groups[group.parent].item, group.item, TopLoc_Location(group.local)), group.name);
        attached[index] = true;
    };
    // Distinct occurrences reference a shared product. Use a fresh location
    // for every occurrence, including instances placed at the origin.
    occurrences.clear();
    occurrences.reserve(instances.size());
    for (const auto &inst : instances) {
        occurrences.push_back(inst.part);
        attach(attach, inst.parent);
        auto &parent = groups[inst.parent];
        const auto local = parent.world.Inverted().Multiplied(inst.world);
        label(tool->AddComponent(parent.item, parts[inst.part], TopLoc_Location(local)), inst.name);
        ++parent.count;
    }
    for (const auto &group : groups) check(group.count, "Empty sub-assembly");
    tool->UpdateAssemblies();
    const auto result = tool->GetShape(groups.front().item);
    check(!result.IsNull() && solidCount(result, allowSheets) == solids, "XDE lost assembly instances");
    if (output) {
        STEPCAFControl_Writer writer;
        writer.SetNameMode(Standard_True);
        writer.SetColorMode(Standard_True);
        writer.SetMaterialMode(Standard_True);
        check(writer.Transfer(doc, STEPControl_AsIs), "Could not transfer STEP assembly");
        finishMaterials(writer.ChangeWriter().Model(), materials);
        writeModelSTEP(writer.ChangeWriter(), "assembly-raw.step");
        publishSTEP(output);
    }
    return result;
}

// STEP translators may reorder occurrences. Match solid centers, extents and
// volumes as a multiset; checking the sum alone cannot detect a lost transform.
void checkPlacements(const TopoDS_Shape &before, const TopoDS_Shape &after) {
    auto actual = signatures(after);
    for (const auto &s : signatures(before)) {
        const double tol = std::max(1e-5, 1e-6 * s.box.CornerMin().Distance(s.box.CornerMax()));
        auto match = std::find_if(actual.begin(), actual.end(), [&](const Signature &other) {
            return s.center.Distance(other.center) <= tol &&
                   std::abs(s.volume-other.volume) <= std::max(1e-5, s.volume * 1e-6) &&
                   s.box.CornerMin().Distance(other.box.CornerMin()) <= tol &&
                   s.box.CornerMax().Distance(other.box.CornerMax()) <= tol;
        });
        check(match != actual.end(), "STEP readback changed a component placement or volume");
        *match = actual.back();
        actual.pop_back();
    }
    check(actual.empty(), "Unexpected solids in STEP assembly");
}
} // namespace opensolid_desktop
