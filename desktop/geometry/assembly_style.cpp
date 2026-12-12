#include "assembly_style.hpp"

#include <Quantity_Color.hxx>
#include <StepBasic_DerivedUnitElement.hxx>
#include <StepBasic_SiUnitAndLengthUnit.hxx>
#include <StepBasic_SiUnitAndMassUnit.hxx>
#include <StepRepr_DescriptiveRepresentationItem.hxx>
#include <TopExp_Explorer.hxx>
#include <XCAFDoc_ShapeTool.hxx>
#include <XCAFDoc_ColorTool.hxx>
#include <XCAFDoc_DocumentTool.hxx>
#include <XCAFDoc_MaterialTool.hxx>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
template<class T> T read(std::istream &in) {
    T value;
    in.read(reinterpret_cast<char *>(&value), sizeof(value));
    return value;
}

Handle(TCollection_HAsciiString) ascii(const std::string &s) {
    return new TCollection_HAsciiString(s.c_str());
}

bool getColor(const TDF_Label &item, Quantity_Color &c) {
    return XCAFDoc_ColorTool::GetColor(item, XCAFDoc_ColorSurf, c) ||
           XCAFDoc_ColorTool::GetColor(item, XCAFDoc_ColorGen, c);
}
} // namespace

void ProductStyle::write(std::ostream &out) const {
    if (material.size() > 4096 || !std::isfinite(density) || density < 0)
        throw std::runtime_error("无效的装配材料信息");
    const auto size = static_cast<uint32_t>(material.size());
    out.write(reinterpret_cast<const char *>(&rgb), 4);
    out.write(reinterpret_cast<const char *>(&size), 4);
    out.write(material.data(), size);
    out.write(reinterpret_cast<const char *>(&density), sizeof(density));
}

// Use product labels for uniform component colors. Definitions differing
// only in a physical property already have separate labels in the plan.
MaterialNames applyStyles(std::istream &in, const Handle(TDocStd_Document) &doc,
                          const std::vector<TDF_Label> &parts) {
    MaterialNames names;
    if (in.peek() == std::char_traits<char>::eof()) return names;
    if (read<uint32_t>(in) != 0x31505041 || read<uint32_t>(in) != parts.size())
        throw std::runtime_error("Invalid APP1 property count");
    const auto colors = XCAFDoc_DocumentTool::ColorTool(doc->Main());
    const auto materials = XCAFDoc_DocumentTool::MaterialTool(doc->Main());
    for (const auto &item : parts) {
        const auto rgb = read<uint32_t>(in);
        if (rgb != 0xffffffffu) {
            if (rgb > 0xffffffu) throw std::runtime_error("Invalid sRGB color");
            Quantity_Color color(((rgb >> 16) & 255) / 255., ((rgb >> 8) & 255) / 255.,
                                 (rgb & 255) / 255., Quantity_TOC_sRGB);
            colors->SetColor(item, color, XCAFDoc_ColorGen);
        }
        const auto len = read<uint32_t>(in);
        if (len > 4096) throw std::runtime_error("Invalid STEP material length");
        std::string name(len, '\0');
        if (len) in.read(name.data(), len);
        const auto density = read<double>(in);
        if (!std::isfinite(density) || density < 0) throw std::runtime_error("Invalid STEP density");
        if (name.empty() && (density == 0 || density == 7850)) continue;
        // OCCT groups records by material name alone. Use distinct transfer
        // keys until the individual density records have been created.
        const std::string key = "openSolid_Material_" + std::to_string(names.size()+1);
        names.emplace(key, stepText(name.empty() ? "未指定材料" : name));
        materials->SetMaterial(item, ascii(key), ascii(""), density / 1000.,
                               ascii("density"), ascii("NUMERIC_MEASURE"));
    }
    if (in.peek() != std::char_traits<char>::eof()) throw std::runtime_error("Trailing STEP properties");
    return names;
}

void finishMaterials(const Handle(StepData_StepModel) &model, const MaterialNames &names) {
    if (names.empty()) return;
    auto pending = names;
    for (int i = 1; i <= model->NbEntities(); ++i) {
        const auto &entity = model->Value(i);
        const auto item = Handle(StepRepr_DescriptiveRepresentationItem)::DownCast(entity);
        if (!item.IsNull() && !item->Name().IsNull()) {
            auto it = pending.find(item->Name()->ToCString());
            if (it != pending.end()) {
                item->SetName(ascii(it->second));
                pending.erase(it);
            }
        }
        // STEPCAFControl_Writer 7.9.3 constructs g^3 cm^2 here. Density
        // requires g^1 cm^-3. Change the typed model before serialization.
        const auto element = Handle(StepBasic_DerivedUnitElement)::DownCast(entity);
        if (element.IsNull()) continue;
        const auto mass = Handle(StepBasic_SiUnitAndMassUnit)::DownCast(element->Unit());
        const auto length = Handle(StepBasic_SiUnitAndLengthUnit)::DownCast(element->Unit());
        if (!mass.IsNull() && mass->Name() == StepBasic_sunGram && element->Exponent() == 3.) {
            mass->UnSetPrefix();
            element->SetExponent(1.);
        }
        if (!length.IsNull() && length->HasPrefix() && length->Prefix() == StepBasic_spCenti &&
            length->Name() == StepBasic_sunMetre && element->Exponent() == 2.)
            element->SetExponent(-3.);
    }
    if (!pending.empty()) throw std::runtime_error("STEP 零件材料未完整写入");
}

// A multi-solid product can have separate styled items on each solid.
// Only promote such a color when every solid agrees.
static bool solidColor(const TDF_Label &item, Quantity_Color &result) {
    const auto tool = XCAFDoc_DocumentTool::ShapeTool(item.Root());
    const auto shape = XCAFDoc_ShapeTool::GetShape(item);
    bool any = false;
    for (TopExp_Explorer e(shape, TopAbs_SOLID); e.More(); e.Next()) {
        TDF_Label sub;
        Quantity_Color color;
        if (!tool->FindSubShape(item, e.Current(), sub) || !getColor(sub, color) ||
            (any && result != color)) return false;
        result = color;
        any = true;
    }
    return any;
}

ProductStyle styleOf(const TDF_Label &instance, const TDF_Label &definition, bool group,
                     const ProductMaterials &materials) {
    ProductStyle style;
    if (!group) {
        auto it = materials.find(definition);
        if (it != materials.end()) style = it->second;
    }
    Quantity_Color color;
    if (getColor(instance, color) || getColor(definition, color) ||
        (!group && solidColor(definition, color))) {
        const auto hex = Quantity_Color::ColorToHex(color, false);
        style.rgb = static_cast<uint32_t>(std::stoul(hex.ToCString(), nullptr, 16));
    }
    return style;
}
} // namespace opensolid_desktop
