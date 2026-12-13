#pragma once

#include <StepData_StepModel.hxx>
#include <TDF_Label.hxx>
#include <TDocStd_Document.hxx>
#include <cstdint>
#include <istream>
#include <map>
#include <ostream>
#include <string>
#include <vector>
#include <unordered_map>

class STEPCAFControl_Reader;

namespace opensolid_desktop {
std::string stepText(const std::string &name);
struct ProductStyle {
    uint32_t rgb = 0xffffffffu; // sRGB, separate sentinel for unset vs black
    std::string material;
    double density = 0; // kg/m^3, zero when unspecified
    void write(std::ostream &out) const;
};
using MaterialNames = std::map<std::string, std::string>;
MaterialNames applyStyles(std::istream &in, const Handle(TDocStd_Document) &doc,
                          const std::vector<TDF_Label> &parts);
void finishMaterials(const Handle(StepData_StepModel) &model, const MaterialNames &names);
using ProductMaterials = std::unordered_map<TDF_Label, ProductStyle>;
ProductMaterials readMaterials(const STEPCAFControl_Reader &reader);
ProductStyle styleOf(const TDF_Label &instance, const TDF_Label &definition, bool group,
                     const ProductMaterials &materials);
} // namespace opensolid_desktop
