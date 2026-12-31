#include "step_writer.hpp"

#include <APIHeaderSection_MakeHeader.hxx>
#include <IGESControl_Controller.hxx>
#include <IGESControl_Writer.hxx>
#include <IGESData_IGESModel.hxx>
#include <IGESData_IGESWriter.hxx>
#include <IGESData_Protocol.hxx>
#include <IGESSelect_WorkLibrary.hxx>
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
// Also preserve short knot spans on high-degree G2 strips. A one-ulp change
// to a pole is amplified by the inverse square of the length of a span.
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
    // Inside this range an exponent has at most two digits, so a 17th
    // significant digit fits the same buffer (including -0.0001...).
    // This is sufficient for round-tripping an arbitrary binary64 pole.
    stream.FloatWriter().SetFormatForRange("%#.17G", 1e-99, 1e99);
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
    if (writer.Transfer(prepareSTEPShape(shape), STEPControl_AsIs) != IFSelect_RetDone)
        throw std::runtime_error("STEP transfer failed");
    writeModelSTEP(writer, path);
}

void savePartIGES(const TopoDS_Shape &shape, const char *path) {
    IGESControl_Controller::Init();
    Interface_Static::SetCVal("xstep.cascade.unit", "MM");
    Interface_Static::SetCVal("write.iges.unit", "MM");
    // Prefer manifold solid B-Rep, retaining the face transfer fallback.
    for (int mode : {1, 0}) {
        IGESControl_Writer writer("MM", mode);
        if (!writer.AddShape(shape)) continue;
        writer.ComputeModel();
        const auto model = writer.Model();
        if (model.IsNull() || !model->NbEntities()) continue;
        IGESData_IGESWriter stream(model);
        // Default IGES rounding can move neighbouring Bezier poles apart
        // at large coordinates. This writer has the same 24-byte bound.
        stream.FloatWriter().SetFormat("%#.16G");
        stream.SendModel(IGESSelect_WorkLibrary::DefineProtocol());
        std::ofstream out(path, std::ios::binary);
        out.exceptions(std::ios::failbit | std::ios::badbit);
        if (!stream.Print(out)) throw std::runtime_error("Could not write IGES model");
        out.close();
        return;
    }
    throw std::runtime_error("IGES transfer failed");
}
} // namespace opensolid_desktop
