#pragma once

#include <TopoDS_Shape.hxx>
#include <istream>

namespace opensolid_desktop {
// OSA1 contains self-contained OSG1 definitions followed by physical
// placements. XDE1 carries the product names and rigid hierarchy separately.
using PartReader = TopoDS_Shape (*)(std::istream &);
TopoDS_Shape assemble(std::istream &in, PartReader readPart, const char *output);
void checkPlacements(const TopoDS_Shape &before, const TopoDS_Shape &after);
} // namespace opensolid_desktop
