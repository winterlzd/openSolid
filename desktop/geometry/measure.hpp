#pragma once

#include "assembly.hpp"
#include <TopoDS_Face.hxx>

namespace opensolid_desktop {
using FaceIntegral = double (*)(const TopoDS_Face &);
using SolidIntegral = double (*)(const TopoDS_Shape &);
void measureSelections(std::istream &in, std::ostream &out, const PartReader &load, FaceIntegral area, SolidIntegral volume);
} // namespace opensolid_desktop
