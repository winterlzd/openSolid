#pragma once

class STEPControl_Writer;
class TopoDS_Shape;

namespace opensolid_desktop {
void savePartIGES(const TopoDS_Shape &shape, const char *path);
void savePartSTEP(const TopoDS_Shape &shape, const char *path);
void writeModelSTEP(STEPControl_Writer &writer, const char *path);
} // namespace opensolid_desktop
