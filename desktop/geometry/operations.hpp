#pragma once

#include <TopoDS_Shape.hxx>
#include <vector>

namespace opensolid_desktop {
// Codes beyond OSHistoryStep's shared ABI are private to the desktop worker.
constexpr int blindHoles = 6;
TopoDS_Shape apply(const TopoDS_Shape &base, int kind, const std::vector<double> &parameters);
} // namespace opensolid_desktop
