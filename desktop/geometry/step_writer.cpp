#include "step_writer.hpp"

#include <APIHeaderSection_MakeHeader.hxx>
#include <Interface_Static.hxx>
#include <STEPControl_Writer.hxx>
#include <StepData_Protocol.hxx>
#include <StepData_StepModel.hxx>
#include <StepData_StepWriter.hxx>

#include <fstream>
#include <stdexcept>

namespace opensolid_desktop {
// A rotated ellipse far from the origin can lose the coincidence of the
// seam vertex and the edge on STEP readback at OCCT's default precision.
// Preserve 16 significant digits even on large Cartesian coordinates.
void writeModelSTEP(STEPControl_Writer &writer, const char *path) {
    const auto model = writer.Model();
    if (model.IsNull()) throw std::runtime_error("Missing STEP model");
    const auto protocol = Handle(StepData_Protocol)::DownCast(model->Protocol());
    if (protocol.IsNull()) throw std::runtime_error("Missing STEP protocol");

    APIHeaderSection_MakeHeader header;
    header.Apply(model);
    StepData_StepWriter stream(model);
    // '#' keeps a decimal point on integral real values. SetFormat resets
    // the range and zero suppression (which assumes the default precision).
    // 16 digits + sign, dot, E, exponent sign and 3 digits fit OCCT 7.9's
    // 24-byte including-NUL real parameter buffer.
    stream.FloatWriter().SetFormat("%#.16G");
    stream.SendModel(protocol);
    std::ofstream out(path, std::ios::binary);
    out.exceptions(std::ios::failbit | std::ios::badbit);
    if (!stream.Print(out)) throw std::runtime_error("Could not write STEP model");
    out.close();
}

void savePartSTEP(const TopoDS_Shape &shape, const char *path) {
    STEPControl_Writer writer;
    Interface_Static::SetCVal("xstep.cascade.unit", "MM");
    Interface_Static::SetCVal("write.step.unit", "MM");
    if (writer.Transfer(shape, STEPControl_AsIs) != IFSelect_RetDone)
        throw std::runtime_error("STEP transfer failed");
    writeModelSTEP(writer, path);
}
} // namespace opensolid_desktop
