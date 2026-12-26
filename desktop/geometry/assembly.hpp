#pragma once

#include <TopoDS_Shape.hxx>
#include <cstdint>
#include <functional>
#include <istream>
#include <ostream>
#include <vector>

namespace opensolid_desktop {
// OSA1 contains self-contained OSG1 definitions followed by physical
// placements. XDE1 carries the product names and rigid hierarchy separately.
using PartReader = std::function<TopoDS_Shape(std::istream &)>;
TopoDS_Shape assemble(std::istream &in, PartReader readPart, const char *output,
                      std::vector<uint32_t> &occurrences);
std::vector<TopoDS_Shape> readPlacedProducts(std::istream &in, const PartReader &readPart);
void checkAssembly(std::istream &in, std::ostream &out, const PartReader &readPart);
using PartWriter = void (*)(const TopoDS_Shape &, std::ostream &);
void importAssembly(std::ostream &out, PartWriter writePart);
void checkPlacements(const TopoDS_Shape &before, const TopoDS_Shape &after);
} // namespace opensolid_desktop
