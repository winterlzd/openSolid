#include "assembly_style.hpp"

#include <STEPCAFControl_Reader.hxx>
#include <STEPConstruct_UnitContext.hxx>
#include <StepBasic_DerivedUnit.hxx>
#include <StepBasic_DerivedUnitElement.hxx>
#include <StepBasic_MeasureWithUnit.hxx>
#include <StepBasic_ProductDefinition.hxx>
#include <StepBasic_SiUnit.hxx>
#include <StepRepr_DescriptiveRepresentationItem.hxx>
#include <StepRepr_MeasureRepresentationItem.hxx>
#include <StepRepr_PropertyDefinition.hxx>
#include <StepRepr_PropertyDefinitionRepresentation.hxx>
#include <StepRepr_Representation.hxx>
#include <TransferBRep.hxx>
#include <Transfer_TransientProcess.hxx>
#include <XSControl_TransferReader.hxx>
#include <XSControl_WorkSession.hxx>
#include <cmath>
#include <stdexcept>

namespace opensolid_desktop {
namespace {
std::string key(const Handle(TCollection_HAsciiString) &s) {
    if (s.IsNull()) return {};
    std::string v(s->ToCString());
    for (char &c : v) {
        if (c >= 'A' && c <= 'Z') c += 'a' - 'A';
        if (c == '_') c = ' ';
    }
    return v;
}

// Density must be dimensionally mass/volume. OCCT 7.9.3's default
// material reader ignores SI mass prefixes and takes any scalar property
// as the density (including unrelated inspection or load properties).
double densityKgM3(const Handle(StepBasic_MeasureWithUnit) &measure) {
    const char *error = "STEP 密度需要明确的质量/体积 SI 单位";
    if (measure.IsNull()) throw std::runtime_error(error);
    const auto unit = measure->UnitComponent().DerivedUnit();
    if (unit.IsNull() || unit->NbElements() != 2) throw std::runtime_error(error);
    double grams = 0, metres = 0;
    for (int j = 1; j <= 2; ++j) {
        const auto el = unit->ElementsValue(j);
        if (el.IsNull()) throw std::runtime_error(error);
        const auto si = Handle(StepBasic_SiUnit)::DownCast(el->Unit());
        if (si.IsNull()) throw std::runtime_error(error);
        const auto scale = si->HasPrefix() ? STEPConstruct_UnitContext::ConvertSiPrefix(si->Prefix()) : 1.;
        if (si->Name() == StepBasic_sunGram && el->Exponent() == 1.) grams = scale;
        if (si->Name() == StepBasic_sunMetre && el->Exponent() == -3.) metres = scale;
    }
    if (!(grams > 0 && metres > 0)) throw std::runtime_error(error);
    // SI prefixes are powers of ten. Combine exponents first to avoid
    // turning an integer density such as 7850 into a separate BOM key.
    const long power = std::lround(std::log10(grams)) - 3 - 3*std::lround(std::log10(metres));
    const double factor = std::pow(10., std::abs(power));
    double rho = measure->ValueComponent();
    rho = power < 0 ? rho / factor : rho * factor;
    const auto nearest = std::round(rho);
    if (nearest > 0 && std::abs(rho-nearest) <= 4e-16 * rho) rho = nearest;
    if (!std::isfinite(rho) || rho <= 0) throw std::runtime_error("STEP 材料密度必须为有限正数");
    return rho;
}
} // namespace

// Resolve properties directly on their owning product, rather than
// attaching to the first solid. This also covers multi-solid components.
ProductMaterials readMaterials(const STEPCAFControl_Reader &reader) {
    ProductMaterials result;
    const auto model = reader.Reader().StepModel();
    const auto tp = reader.Reader().WS()->TransferReader()->TransientProcess();
    for (int i = 1; i <= model->NbEntities(); ++i) {
        const auto link = Handle(StepRepr_PropertyDefinitionRepresentation)::DownCast(model->Value(i));
        if (link.IsNull()) continue;
        const auto prop = link->Definition().PropertyDefinition();
        const auto repr = link->UsedRepresentation();
        if (prop.IsNull() || repr.IsNull()) continue;
        const auto product = prop->Definition().ProductDefinition();
        if (product.IsNull()) continue;
        const auto binder = tp->Find(product);
        if (binder.IsNull()) continue;
        const auto shape = TransferBRep::ShapeResult(tp, binder);
        TDF_Label label;
        if (shape.IsNull() || !reader.GetShapeLabelMap().Find(shape, label)) continue;
        const auto field = key(repr->Name());
        const auto category = key(prop->Name());
        for (int j = 1; j <= repr->NbItems(); ++j) {
            const auto item = repr->ItemsValue(j);
            if (item.IsNull()) continue;
            const auto text = Handle(StepRepr_DescriptiveRepresentationItem)::DownCast(item);
            if (!text.IsNull() && (field == "material name" || field == "material" ||
                                  category == "material name" || category == "material")) {
                auto name = text->Name();
                if (name.IsNull() || name->IsEmpty() || key(name) == "material name") name = text->Description();
                if (name.IsNull() || name->IsEmpty()) continue;
                auto &material = result[label].material;
                if (!material.empty() && material != name->ToCString())
                    throw std::runtime_error("STEP 零件存在冲突的材料名称");
                material = name->ToCString();
            }
            const auto scalar = Handle(StepRepr_MeasureRepresentationItem)::DownCast(item);
            if (!scalar.IsNull() && (field == "density" || field == "mass density" ||
                                     category == "density" || key(item->Name()) == "density")) {
                const auto rho = densityKgM3(scalar->Measure());
                auto &density = result[label].density;
                if (density && std::abs(rho-density) > rho*1e-9)
                    throw std::runtime_error("STEP 零件存在冲突的材料密度");
                density = rho;
            }
        }
    }
    return result;
}
} // namespace opensolid_desktop
