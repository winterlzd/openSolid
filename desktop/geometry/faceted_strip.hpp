#pragma once

#include <Poly_Triangulation.hxx>
#include <vector>

class TopoDS_Shape;

namespace opensolid_desktop {
// Indexed like the original face traversal. Entries are optional, in world
// coordinates and private to the display operation, never stored on the B-Rep.
using DisplayStrips = std::vector<Handle(Poly_Triangulation)>;
DisplayStrips meshForDisplay(const TopoDS_Shape &shape, double deflection);
} // namespace opensolid_desktop
