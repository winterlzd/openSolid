#pragma once

class STEPControl_Writer;
class TopoDS_Shape;

namespace opensolid_desktop {
void savePartSTEP(const TopoDS_Shape &shape, const char *path);
void writeModelSTEP(STEPControl_Writer &writer, const char *path);
} // namespace opensolid_desktop
