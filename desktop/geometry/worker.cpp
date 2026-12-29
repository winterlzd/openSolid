// A small, single-job process. The caller creates a private working directory
// with ASCII file names. OCCT may write progress to stdout, never to the IPC
// stream. No OS handles, pointers or executable instructions cross this boundary.
#include "opensolid_geometry.h"
#include "operations.hpp"
#include "analytic_support.hpp"
#include "assembly.hpp"
#include "measure.hpp"
#include "step_writer.hpp"

#include <BRepTools.hxx>
#include <BRepAdaptor_Curve2d.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <Geom_BSplineSurface.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Face.hxx>
#include <math_Function.hxx>
#include <math_KronrodSingleIntegration.hxx>
#include <gp_Vec2d.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepAlgoAPI_Check.hxx>
#include <BRepAlgoAPI_Cut.hxx>
#include <BOPAlgo_CheckResult.hxx>
#include <BOPAlgo_PaveFiller.hxx>
#include <TopTools_ListOfShape.hxx>
#include <BRepGProp.hxx>
#include <BRepGProp_Face.hxx>
#include <BRepGProp_Domain.hxx>
#include <BRepGProp_VinertGK.hxx>
#include <BRepCheck_Shell.hxx>
#include <BRepBndLib.hxx>
#include <Bnd_Box.hxx>
#include <GProp_GProps.hxx>
#include <OSD_Parallel.hxx>
#include <Standard_Failure.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Shape.hxx>

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <fstream>
#include <iostream>
#include <sstream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

// The same private entry point as GeometryDataExchange.cpp. Compile these
// sources into the process, without modifying the Swift app's dynamic ABI.
namespace opensolid_internal {
TopoDS_Shape readExchangeShape(const char *, bool);
void tessellateImportedShape(const TopoDS_Shape &, double, const uint8_t *, OSGeometryMesh *, OSFaceDescriptor **, size_t *);
bool evaluateHistoryToShape(const OSHistoryStep *, size_t, const uint8_t *const *,
                            const size_t *, const uint8_t *, size_t, TopoDS_Shape &, char *, size_t, int32_t *);
}

namespace {
constexpr uint32_t maxSteps = 2048;
constexpr uint32_t maxParameters = 1 << 20;
constexpr uint32_t maxBrep = 128 << 20;
constexpr uint32_t maxTriangles = 1000000;
constexpr double deflection = 0.025; // mm, only for the display cache

template<class T> T read(std::istream &stream) {
    T value{};
    stream.read(reinterpret_cast<char *>(&value), sizeof value);
    return value;
}
template<class T> void write(std::ostream &stream, T value) {
    stream.write(reinterpret_cast<const char *>(&value), sizeof value);
}
void require(bool condition, const char *message) {
    if (!condition) throw std::runtime_error(message);
}

struct History {
    std::vector<OSHistoryStep> steps;
    std::vector<std::vector<double>> values;
    std::vector<TopoDS_Shape> sheets;
    std::vector<uint8_t> brep;
    const uint8_t *base = nullptr;
    size_t size = 0;
    uint8_t baseID[16] = {1};

    void load(std::istream &in) {
        require(read<uint32_t>(in) == 0x3147534f, "Invalid OSG1 request");
        const auto count = read<uint32_t>(in);
        size = read<uint32_t>(in);
        require(count <= maxSteps && size <= maxBrep && (count || size), "Invalid model size");
        if (size) {
            brep.resize(size);
            in.read(reinterpret_cast<char *>(brep.data()), size);
            base = brep.data();
        }
        steps.resize(count);
        values.resize(count);
        sheets.resize(count);
        uint32_t sheetBudget = 1u << 24;
        uint32_t remaining = maxParameters;
        for (uint32_t i = 0; i < count; ++i) {
            auto &s = steps[i];
            in.read(reinterpret_cast<char *>(s.feature_uuid), 16);
            s.kind = read<int32_t>(in);
            const auto word = read<uint32_t>(in);
            const auto n = word & 0x7fffffffu;
            if (word != n) {
                require(s.kind == opensolid_desktop::surfaceBody && n <= sheetBudget,
                        "Invalid streamed sheet or sheet budget exceeded");
                sheetBudget -= n;
                sheets[i] = opensolid_desktop::readSplineSheet(in,n);
                continue;
            }
            require(n <= remaining && n > 0, "History payload exceeds limit");
            remaining -= n;
            auto &v = values[i];
            v.resize(n);
            in.read(reinterpret_cast<char *>(v.data()), n * sizeof(double));
            for (double d : v) require(std::isfinite(d) && std::abs(d) < 1.e10, "Invalid feature parameter");
            if ((s.kind >= 0 && s.kind <= 3) || s.kind == opensolid_desktop::independentExtrude ||
                    s.kind == opensolid_desktop::independentRevolve) {
                require(n >= 33 && v[0] == s.kind % 2, "Invalid profile type");
                s.params = v.data();
                s.param_count = n;
            } else if (s.kind == 4) {
                require(n % 37 == 0, "Invalid hole parameters");
                s.hole_params = v.data();
                s.hole_param_count = n;
            } else if (s.kind == 5) {
                require(n == 3 || n == 8, "Invalid pattern parameters");
                s.pattern_params = v.data();
                s.pattern_param_count = n;
            } else if (s.kind < opensolid_desktop::blindHoles || s.kind > opensolid_desktop::lastKind) {
                throw std::runtime_error("Unknown feature type");
            }
        }
    }

    // Cross the shared history ABI only at operation boundaries. Intermediate
    // models remain exact B-Reps, with neither a STEP round trip nor triangles.
    static std::string serialize(const TopoDS_Shape &shape) {
        std::ostringstream stream;
        BRepTools::Write(shape, stream, Standard_False, Standard_False, TopTools_FormatVersion_CURRENT);
        const auto count = static_cast<std::streamoff>(stream.tellp());
        require(stream.good() && count > 0 && count <= maxBrep,
                "Intermediate B-Rep exceeds limit");
        return stream.str();
    }

    TopoDS_Shape evaluate(int32_t *failed = nullptr) const {
        TopoDS_Shape solid, importedSheets;
        std::vector<TopoDS_Shape> surfaces;
        auto shared = [&](const OSHistoryStep *first, size_t count, const uint8_t *input, size_t length, size_t offset = 0) {
            char error[1024]{};
            TopoDS_Shape next;
            int32_t local = -1;
            if (!opensolid_internal::evaluateHistoryToShape(first, count, &input, &length,
                    baseID, length ? 1 : 0, next, error, sizeof error, &local)) {
                if (failed && local >= 0) *failed = static_cast<int32_t>(offset) + local;
                throw std::runtime_error(error);
            }
            return next;
        };
        if (size) {
            solid=shared(nullptr,0,base,size);
            if (steps.empty()) return solid;
            importedSheets=opensolid_desktop::splitFreeSheets(solid);
        }
        const bool placed = !steps.empty() && steps.back().kind==opensolid_desktop::outputFrame;
        const size_t end = steps.size()-(placed?1:0);
        size_t i=0;
        while (i<end) {
            const size_t begin=i;
            while (i<end && steps[i].kind<opensolid_desktop::blindHoles) ++i;
            if (i>begin) {
                std::string bytes;
                if (!solid.IsNull()) bytes=serialize(solid);
                solid=shared(steps.data()+begin,i-begin,reinterpret_cast<const uint8_t *>(bytes.data()),bytes.size(),begin);
                continue;
            }
            if (failed) *failed = static_cast<int32_t>(i);
            const int kind=steps[i].kind;
            if (kind==opensolid_desktop::independentExtrude || kind==opensolid_desktop::independentRevolve) {
                // Build this boss without the previous shape. A compound preserves
                // contact faces, unlike a fuse of adjacent solid bodies.
                auto one=steps[i];
                one.kind=kind-opensolid_desktop::independentExtrude;
                const auto body=shared(&one,1,nullptr,0,i);
                solid=solid.IsNull() ? body : opensolid_desktop::group({solid,body});
            } else if (kind==opensolid_desktop::surfaceBody) {
                if (!sheets[i].IsNull()) surfaces.push_back(sheets[i]);
                else {
                    surfaces.push_back(opensolid_desktop::openSurface(importedSheets,values[i]));
                    if (values[i].front()==0) importedSheets.Nullify();
                }
            } else {
                require(kind!=opensolid_desktop::outputFrame, "Output frame must be the last step");
                solid=opensolid_desktop::apply(solid,kind,values[i]);
            }
            if (failed) *failed = -1;
            ++i;
        }
        std::vector<TopoDS_Shape> shapes;
        if (!solid.IsNull()) {
            // Only a rebuilt knit solid owns the new section geometry.
            // Never rewrite an imported checkpoint on a read or sheet edit.
            if (std::any_of(steps.begin(),steps.end(),[](const OSHistoryStep &step){
                    return step.kind==opensolid_desktop::knitSolidBody;
                })) opensolid_desktop::refinePeriodicCuts(solid);
            shapes.push_back(solid);
        }
        if (!importedSheets.IsNull()) shapes.push_back(importedSheets);
        shapes.insert(shapes.end(),surfaces.begin(),surfaces.end());
        const auto shape=opensolid_desktop::group(shapes);
        if (placed) return opensolid_desktop::apply(shape,steps.back().kind,values.back());
        return shape;
    }

    void save(const TopoDS_Shape &shape, bool iges, const char *path) const {
        if (iges) opensolid_desktop::savePartIGES(shape, path);
        else opensolid_desktop::savePartSTEP(shape, path);
    }
};

struct Import {
    OSImportedBRepResult data{};
    ~Import() { os_geometry_imported_free(&data); }

    TopoDS_Shape load(bool iges, const char *path) {
        char error[1024]{};
        auto reader = iges ? os_geometry_import_iges : os_geometry_import_step;
        const int status = reader(path, deflection, &data, error, sizeof error);
        require(status == 0, error);
        require(data.brep_size && data.brep_size <= maxBrep, "Invalid or oversized imported B-Rep");
        History imported;
        imported.base = data.brep_data;
        imported.size = data.brep_size;
        return imported.evaluate();
    }
};

uint32_t countShapes(const TopoDS_Shape &shape, TopAbs_ShapeEnum kind) {
    TopTools_IndexedMapOfShape unique;
    TopExp::MapShapes(shape, kind, unique);
    return static_cast<uint32_t>(unique.Extent());
}

struct Metrics {
    double volume, area;
    uint32_t solids, shells, faces, edges, vertices, planes, cylinders, surfaceFaces;
    double surfaceArea;
};
// In OCCT 7.9.3 the adaptive surface rule can under-resolve the U
// integral on a periodic linear extrusion, even at a 1e-9 tolerance. For
// S(u,v) = C(u) + v D the Jacobian J = |C'(u) x D| is independent of v.
// Green's theorem gives area = -integral_boundary (v - v0) J(u) du.
// Integrate the oriented pcurves, including holes and partial trims. This
// uses the B-Rep directly and does not depend on the display tessellation.
class ExtrusionBoundary final : public math_Function {
    const BRepAdaptor_Surface &surface;
    const BRepAdaptor_Curve2d &curve;
    const double originV;
public:
    ExtrusionBoundary(const BRepAdaptor_Surface &s, const BRepAdaptor_Curve2d &c)
        : surface(s), curve(c), originV((s.FirstVParameter() + s.LastVParameter()) * 0.5) {}
    Standard_Boolean Value(double t, double &result) override {
        gp_Pnt2d uv;
        gp_Vec2d tangent;
        curve.D1(t, uv, tangent);
        gp_Pnt point;
        gp_Vec du, dv;
        surface.D1(uv.X(), uv.Y(), point, du, dv);
        result = (originV - uv.Y()) * tangent.X() * du.Crossed(dv).Magnitude();
        return std::isfinite(result);
    }
};

double faceArea(const TopoDS_Face &input, const BRepAdaptor_Surface &surface) {
    if (surface.GetType() == GeomAbs_OffsetSurface || surface.GetType() == GeomAbs_BSplineSurface)
        return opensolid_desktop::patchArea(input);
    if (surface.GetType() == GeomAbs_Cylinder || surface.GetType() == GeomAbs_Cone) {
        double area;
        if (opensolid_desktop::trimmedPatchArea(input,area)) return area;
    }
    if (surface.GetType() != GeomAbs_SurfaceOfExtrusion) {
        GProp_GProps props;
        BRepGProp::SurfaceProperties(input, props, 1e-9);
        return props.Mass();
    }
    const TopoDS_Face face = TopoDS::Face(input.Oriented(TopAbs_FORWARD));
    double area = 0;
    for (TopExp_Explorer it(face, TopAbs_EDGE); it.More(); it.Next()) {
        const auto &edge = TopoDS::Edge(it.Current());
        if (edge.Orientation() != TopAbs_FORWARD && edge.Orientation() != TopAbs_REVERSED) continue;
        BRepAdaptor_Curve2d curve(edge, face);
        ExtrusionBoundary integrand(surface, curve);
        const int intervals = curve.NbIntervals(GeomAbs_C1);
        TColStd_Array1OfReal knots(1, intervals + 1);
        curve.Intervals(knots, GeomAbs_C1);
        for (int i = 1; i <= intervals; ++i) {
            if (knots(i) >= knots(i + 1)) continue;
            math_KronrodSingleIntegration integral(integrand, knots(i), knots(i+1), 31, 1e-10, 64);
            require(integral.IsDone() && std::isfinite(integral.Value()), "Extrusion area integration failed");
            area += edge.Orientation() == TopAbs_FORWARD ? integral.Value() : -integral.Value();
        }
    }
    require(std::isfinite(area) && std::abs(area) > 0, "Invalid extrusion surface area");
    return std::abs(area);
}

TopTools_IndexedMapOfShape freeFaces(const TopoDS_Shape &shape) {
    TopTools_IndexedMapOfShape faces;
    for (TopExp_Explorer it(shape,TopAbs_FACE,TopAbs_SOLID);it.More();it.Next())
        faces.Add(it.Current());
    return faces;
}

// Unit-density moments in the definition's coordinate system. Recenter
// integration near the product so a distant modeling origin does not erase
// the central inertia. Integrate the first and second moments along with
// volume. An adaptive rule driven by volume alone can converge prematurely
// on a periodic elliptical surface.
using Moments = std::array<double, 10>;
void checkClosedShells(const TopoDS_Shape &solid) {
    for (TopExp_Explorer it(solid, TopAbs_SHELL); it.More(); it.Next()) {
        BRepCheck_Shell shell(TopoDS::Shell(it.Current()));
        require(shell.Closed(Standard_False) == BRepCheck_NoError, "Open shell in solid");
    }
}

// The writer needs a valid source B-Rep, but no mass, face areas or display
// mesh. Check each distinct assembly definition once, before XDE places it.
void checkExportShape(const TopoDS_Shape &shape) {
    require(!shape.IsNull(), "Missing B-Rep");
    const auto faces = countShapes(shape, TopAbs_FACE);
    require(faces && BRepCheck_Analyzer(shape, Standard_True, faces >= 256).IsValid(),
            "B-Rep validation failed");
    Bnd_Box bounds;
    BRepBndLib::Add(shape, bounds, Standard_False);
    require(!bounds.IsVoid() && !bounds.IsOpen(), "Invalid export bounds");
    for (TopExp_Explorer it(shape, TopAbs_SOLID); it.More(); it.Next()) {
        require(TopExp_Explorer(it.Current(), TopAbs_FACE).More(), "Empty solid");
        checkClosedShells(it.Current());
    }
}

Moments moments(const TopoDS_Shape &solid) {
    Bnd_Box bounds;
    BRepBndLib::Add(solid, bounds, Standard_False);
    require(!bounds.IsVoid() && !bounds.IsOpen(), "Invalid bounds in mass properties");
    const gp_XYZ origin = (bounds.CornerMin().XYZ() + bounds.CornerMax().XYZ()) * 0.5;
    gp_Trsf shift;
    shift.SetTranslation(gp_Vec(origin).Reversed());
    const auto local = solid.Moved(TopLoc_Location(shift));
    checkClosedShells(local);
    Moments wall{};
    if (opensolid_desktop::offsetWallMoments(local,wall)) {
        wall[1]+=origin.X(); wall[2]+=origin.Y(); wall[3]+=origin.Z();
        return wall;
    }
    // Use a common point near, but deliberately off, the symmetry planes.
    // Zero odd moments on a complete period otherwise force OCCT's relative
    // error integrator to subdivide to its iteration limit.
    const auto size = bounds.CornerMax().XYZ() - bounds.CornerMin().XYZ();
    const gp_Pnt pivot(size.X() * .13, size.Y() * .09, size.Z() * -.17);
    GProp_GProps volume(pivot);
    BRepGProp_Face surface(Standard_True);
    BRepGProp_VinertGK part;
    part.SetLocation(pivot);
    for (TopExp_Explorer it(local, TopAbs_FACE); it.More(); it.Next()) {
        const auto &face = TopoDS::Face(it.Current());
        if (face.Orientation() != TopAbs_FORWARD && face.Orientation() != TopAbs_REVERSED) continue;
        if (opensolid_desktop::addPatchMoments(face,pivot,volume)) continue;
        surface.Load(face);
        BRepGProp_Domain domain(face);
        const auto error = face.NbChildren()
            ? part.Perform(surface, domain, 1e-9, Standard_True, Standard_True)
            : part.Perform(surface, 1e-9, Standard_True, Standard_True);
        require(error >= 0., "Solid moment integration failed");
        volume.Add(part);
    }
    require(std::abs(volume.Mass()) > 0, "No solid volume for mass properties");
    const gp_XYZ center = volume.CentreOfMass().XYZ() + origin;
    const auto tensor = volume.MatrixOfInertia() * std::copysign(1., volume.Mass());
    return {std::abs(volume.Mass()), center.X(), center.Y(), center.Z(),
            tensor(1,1), tensor(2,2), tensor(3,3), tensor(1,2), tensor(1,3), tensor(2,3)};
}

Metrics inspectShape(const TopoDS_Shape &shape, std::vector<Moments> *mass,
                     std::vector<double> *areas = nullptr) {
    require(!shape.IsNull(), "Missing B-Rep");
    std::vector<TopoDS_Face> faces;
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next())
        faces.push_back(TopoDS::Face(it.Current()));
    const bool parallel = faces.size() >= 256;
    require(BRepCheck_Analyzer(shape, Standard_True, parallel).IsValid(),
            "B-Rep validation failed");
    Metrics m{};
    m.solids = countShapes(shape, TopAbs_SOLID);
    m.shells = countShapes(shape, TopAbs_SHELL);
    m.edges = countShapes(shape, TopAbs_EDGE);
    m.vertices = countShapes(shape, TopAbs_VERTEX);
    const auto sheets = freeFaces(shape);
    if (m.solids) {
        TopoDS_Shape solid = shape;
        opensolid_desktop::splitFreeSheets(solid);
        // Inspection, import and readback must use the same integration
        // rule. VolumeProperties alone can miss a complete revolution's
        // contribution even at a requested relative tolerance of 1e-9.
        const auto props = moments(solid);
        m.volume = props[0];
        if (mass) mass->push_back(props);
    }
    // Integrate each trimmed face independently. Reduce in traversal order so
    // rounding and the area/owner/color indices are independent of scheduling.
    std::vector<double> scratch;
    auto &values = areas ? *areas : scratch;
    values.resize(faces.size());
    std::vector<GeomAbs_SurfaceType> types(faces.size());
    OSD_Parallel::For(0, static_cast<int>(faces.size()), [&](int i) {
        const BRepAdaptor_Surface surface(faces[i]);
        types[i] = surface.GetType();
        values[i] = faceArea(faces[i], surface);
    }, !parallel);
    m.faces = static_cast<uint32_t>(faces.size());
    for (size_t i = 0; i < faces.size(); ++i) {
        const auto &face = faces[i];
        const auto type = types[i];
        const double area = values[i];
        m.area += area;
        if (sheets.Contains(face)) { ++m.surfaceFaces; m.surfaceArea+=area; }
        if (type == GeomAbs_Plane) ++m.planes;
        if (type == GeomAbs_Cylinder) ++m.cylinders;
    }
    require(std::isfinite(m.volume) && (m.solids==0 || m.volume > 1e-9) && std::isfinite(m.area) && m.area > 0,
            "Empty or invalid volume or area");
    return m;
}

void writeMetrics(const Metrics &m, std::ostream &out, bool header) {
    if (header) out.write(m.surfaceFaces ? "OSM2" : "OSM1",4);
    write(out, m.volume); write(out, m.area);
    for (auto value : {m.solids, m.shells, m.faces, m.edges, m.vertices, m.planes, m.cylinders}) write(out, value);
    if (m.surfaceFaces) { write(out,m.surfaceFaces); write(out,m.surfaceArea); }
}

Metrics describe(const TopoDS_Shape &shape, std::ostream &out, bool header=true,
                 std::vector<Moments> *mass = nullptr, std::vector<double> *areas = nullptr) {
    auto metrics = inspectShape(shape, mass, areas);
    writeMetrics(metrics, out, header);
    return metrics;
}

// Every XDE occurrence is a rigid placement of one already validated
// definition. Volume, area and topology are invariant under that placement.
// Integrating the entire compound again scales with instance count and
// loses precision on small faces far from the assembly's common pivot.
// Retain the XDE solid-count check and the independent STEP readback.
Metrics assemblyMetrics(const std::vector<Metrics> &definitions,
                        const std::vector<uint32_t> &occurrences) {
    Metrics total{};
    for (auto index : occurrences) {
        const auto &part = definitions.at(index);
        require(part.solids, "Each physical assembly definition needs a solid");
        for (auto field : {&Metrics::solids, &Metrics::shells, &Metrics::faces, &Metrics::edges,
                           &Metrics::vertices, &Metrics::planes, &Metrics::cylinders, &Metrics::surfaceFaces}) {
            auto &n = total.*field;
            require(part.*field <= UINT32_MAX - n, "Assembly topology count overflow");
            n += part.*field;
        }
        total.volume += part.volume;
        total.area += part.area;
        total.surfaceArea += part.surfaceArea;
    }
    require(total.solids && std::isfinite(total.volume) && std::isfinite(total.area) &&
            std::isfinite(total.surfaceArea),
            "Invalid assembly measures");
    return total;
}

// Optional ODB1 table between the triangle count and the face descriptors.
// A shared or touching boundary must not cause independent solids to weld.
// Use occurrence traversal, not a unique face map: a topological face may
// occur once in each adjacent solid with opposite orientations.
void displayBodies(const TopoDS_Shape &shape, const TopTools_IndexedMapOfShape &sheets,
                   std::ostream &out, const std::vector<double> &areas) {
    const auto solids=countShapes(shape,TopAbs_SOLID);
    if (solids<2) return;
    // Walk both occurrence orders together. Skip free sheets in the area
    // table, preserving repeated faces and the orientation checks below.
    TopExp_Explorer faces(shape, TopAbs_FACE);
    std::vector<uint32_t> owners(areas.size());
    size_t n=0;
    auto skipSheets = [&] {
        while (faces.More() && sheets.Contains(faces.Current())) {
            ++n;
            faces.Next();
        }
    };
    out.write("ODB1",4);
    uint32_t index=0;
    for (TopExp_Explorer body(shape,TopAbs_SOLID);body.More();body.Next()) {
        ++index;
        const auto volume=moments(body.Current())[0];
        double area=0;
        for (TopExp_Explorer it(body.Current(),TopAbs_FACE);it.More();it.Next()) {
            skipSheets();
            require(faces.More() && n<areas.size() && faces.Current().IsEqual(it.Current()),
                    "Inconsistent multi-body face occurrence");
            owners[n]=index;
            area+=areas[n++];
            faces.Next();
        }
        require(std::isfinite(volume) && volume>0 && std::isfinite(area) && area>0,
                "Invalid solid in multi-body display");
        write(out,volume);
        write(out,area);
    }
    require(index==solids,"Inconsistent solid occurrence count");
    skipSheets();
    require(!faces.More() && n==owners.size(),"Incomplete solid face coverage");
    for (auto owner : owners) write(out,owner);
}

// OAF1 keeps the per-face areas from describe() in the same occurrence
// order, including repeated shapes. No descriptor uses triangle fitting.
void display(const OSImportedBRepResult &data, const TopoDS_Shape &shape, std::ostream &out,
             const std::vector<double> &areas, std::string_view archive = {}) {
    const auto &m = data.mesh;
    require(m.index_count && m.index_count % 3 == 0 && m.index_count / 3 <= maxTriangles &&
            m.positions && m.indices && m.triangle_face_ids, "Invalid or oversized display mesh");
    write(out, static_cast<uint32_t>(m.index_count / 3));
    const auto sheets = freeFaces(shape);
    require(areas.size() == data.face_descriptor_count, "Missing face area measurements");
    out.write("OAF1",4);
    displayBodies(shape,sheets,out,areas);
    if (data.face_rgb) {
        out.write("OSC1", 4);
        for (size_t i = 0; i < data.face_descriptor_count; ++i) write(out, data.face_rgb[i]);
    }
    // ONS2 adds both expanded knot vectors to multi-span support records.
    // Single-span records stay byte-compatible with ONS1.
    std::ostringstream nets(std::ios::binary);
    bool multi=false;
    uint32_t ordinal=0;
    for (TopExp_Explorer it(shape,TopAbs_FACE);it.More();it.Next(),++ordinal) {
        if (sheets.Contains(it.Current())) continue;
        BRepAdaptor_Surface s(TopoDS::Face(it.Current()),false);
        if (s.GetType()!=GeomAbs_BSplineSurface ||
            (s.IsVPeriodic() && s.IsUPeriodic()) || s.NbUPoles()+int(s.IsUPeriodic())>16 || s.NbVPoles()+int(s.IsVPeriodic())>16) continue;
        const auto b=s.BSpline();
        // Canonical cut at the native seam. Degree-fold seam knots need
        // only the repeated first column to recover the clamped chart.
        const int wrap=b->IsUPeriodic()?1:0,nu=b->NbUPoles()+wrap;
        const int wrapV=b->IsVPeriodic()?1:0,nv=b->NbVPoles()+wrapV;
        // Unclamped splines have no canonical corner frame in this format.
        if (b->UMultiplicity(1)!=b->UDegree()+1-wrap || b->UMultiplicity(b->NbUKnots())!=b->UDegree()+1-wrap ||
            b->VMultiplicity(1)!=b->VDegree()+1-wrapV || b->VMultiplicity(b->NbVKnots())!=b->VDegree()+1-wrapV) continue;
        const bool extended=b->NbUKnots()>2 || b->NbVKnots()>2;
        const int extra=extended ? 8+8*(nu+nv+b->UDegree()+b->VDegree()+2) : 0;
        if (nets.tellp()>16*1024*1024-12-32*nu*nv-extra) {nets.str("");break;}
        write(nets,ordinal);
        write(nets,uint32_t(nu)|(extended?0x80000000u:0u));write(nets,uint32_t(nv));
        for(int row=1;row<=nv;++row) for(int col=1;col<=nu;++col) {
            const int j=row>b->NbVPoles()?1:row;
            const int i=col>b->NbUPoles()?1:col;
            const auto p=b->Pole(i,j);
            for(double x:{p.X(),p.Y(),p.Z(),b->Weight(i,j)}) write(nets,x);
        }
        if(extended) {
            multi=true;
            write(nets,uint32_t(b->UDegree()));write(nets,uint32_t(b->VDegree()));
            if(wrap) write(nets,b->UKnot(1));
            for(int i=1;i<=b->NbUKnots();++i) for(int j=0;j<b->UMultiplicity(i);++j) write(nets,b->UKnot(i));
            if(wrap) write(nets,b->UKnot(b->NbUKnots()));
            if(wrapV) write(nets,b->VKnot(1));
            for(int i=1;i<=b->NbVKnots();++i) for(int j=0;j<b->VMultiplicity(i);++j) write(nets,b->VKnot(i));
            if(wrapV) write(nets,b->VKnot(b->NbVKnots()));
        }
    }
    if(nets.tellp()>0) {
        out.write(multi?"ONS2":"ONS1",4);write(out,uint32_t(nets.tellp()));out<<nets.str();
    }
    uint32_t id = 0;
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next(), ++id) {
        require(id < data.face_descriptor_count && data.face_descriptors[id].face_id == id,
                "Inconsistent imported face index");
        const auto &f = data.face_descriptors[id];
        BRepAdaptor_Surface surface(TopoDS::Face(it.Current()));
        auto support = opensolid_desktop::analyticSupport(surface);
        if (support.kind == 1) {
            support.axis = opensolid_desktop::planeNormal(surface.Plane(), TopoDS::Face(it.Current()));
        } else if (!support.kind && f.is_planar) {
            support.kind = 1;
            support.origin.SetCoord(f.origin[0], f.origin[1], f.origin[2]);
            support.axis.SetCoord(f.normal[0], f.normal[1], f.normal[2]);
        }
        uint32_t kind = support.kind;
        const auto &origin = support.origin;
        const auto &axis = support.axis;
        if (sheets.Contains(it.Current())) kind |= 0x100;
        write(out, kind);
        for (auto value : {origin.X(), origin.Y(), origin.Z(), axis.X(), axis.Y(), axis.Z(), support.radius, support.detail, areas[id]}) write(out, value);
    }
    require(id == data.face_descriptor_count, "Missing face descriptor");
    for (size_t i = 0; i < m.index_count; i += 3) {
        write(out, m.triangle_face_ids[i / 3]);
        for (int k = 0; k < 3; ++k) {
            const size_t index = m.indices[i + k];
            require(index < m.vertex_count, "Out-of-range mesh index");
            out.write(reinterpret_cast<const char *>(m.positions + 3 * index), 3 * sizeof(double));
        }
    }
    if (archive.empty()) archive = {reinterpret_cast<const char *>(data.brep_data), data.brep_size};
    write(out, static_cast<uint32_t>(archive.size()));
    out.write(archive.data(), static_cast<std::streamsize>(archive.size()));
}

// A volume or inertia comparison alone accepts e.g. a pair of shifted
// through holes. Evaluate both histories independently in the same world
// frame and subtract in BOTH directions. Never send tessellation data.
void difference(const TopoDS_Shape &a, const TopoDS_Shape &b,
                const BOPAlgo_PaveFiller &intersections, std::ostream &out) {
    TopTools_ListOfShape args, tools;
    args.Append(a);
    tools.Append(b);
    BRepAlgoAPI_Cut cut(intersections);
    cut.SetNonDestructive(Standard_True);
    cut.SetFuzzyValue(intersections.FuzzyValue());
    cut.SetArguments(args);
    cut.SetTools(tools);
    cut.Build();
    require(cut.IsDone() && !cut.HasErrors() && !cut.Shape().IsNull(),
            "精确差集计算失败，无法确认零件一致性");
    const auto remainder = cut.Shape();
    require(BRepCheck_Analyzer(remainder).IsValid() && freeFaces(remainder).IsEmpty(),
            "精确差集包含无效或开放几何");
    const auto solids = countShapes(remainder, TopAbs_SOLID);
    write(out, solids);
    if (solids) {
        const auto props = moments(remainder);
        require(props[0] > 0 && std::isfinite(props[0]), "差集体积无效");
        for (int i = 0; i < 4; ++i) write(out, props[i]);
    } else {
        require(!TopExp_Explorer(remainder,TopAbs_FACE).More(), "差集包含未闭合的面");
    }
}

void compareParts(std::istream &in, std::ostream &out) {
    History candidate, reference;
    candidate.load(in);
    reference.load(in);
    require(in.peek() == std::char_traits<char>::eof(), "Unexpected trailing comparison data");
    const auto a = candidate.evaluate(), b = reference.evaluate();
    auto check = [&out](const TopoDS_Shape &s, bool header) {
        const auto m = describe(s, out, header);
        require(m.solids == 1 && !m.surfaceFaces, "几何比较要求两个零件各有一个封闭实体，且无独立曲面");
        BRepAlgoAPI_Check test(s, Standard_False, Standard_True);
        for (const auto &fault : test.Result())
            require(fault.GetCheckStatus() != BOPAlgo_SelfIntersect, "无法比较自交几何");
        require(!test.HasErrors() && test.IsValid(),
                header ? "候选零件的自交检查未能完成" : "参考零件的自交检查未能完成");
    };
    check(a,true);
    check(b,false);
    // Both cuts need the same expensive face/edge intersections. Keep
    // the operands immutable and build two independent Boolean results
    // from one job-local data structure, in opposite argument order.
    TopTools_ListOfShape operands;
    operands.Append(b);
    operands.Append(a);
    BOPAlgo_PaveFiller intersections;
    intersections.SetArguments(operands);
    intersections.SetNonDestructive(Standard_True);
    intersections.SetFuzzyValue(1.e-6);
    intersections.Perform();
    require(!intersections.HasErrors(), "零件相交计算失败，无法确认几何一致性");
    out.write("ODF1",4);
    difference(b,a,intersections,out);
    difference(a,b,intersections,out);
}

void execute(const std::string &mode) {
    const bool iges = mode == "export-iges" || mode == "write-iges" || mode == "import-iges";
    std::ofstream out("result.bin", std::ios::binary);
    out.exceptions(std::ios::failbit | std::ios::badbit);
    if (mode == "import-assembly") {
        opensolid_desktop::importAssembly(out, [](const TopoDS_Shape &part, std::ostream &stream) {
            std::vector<double> areas;
            const auto metrics = describe(part, stream, true, nullptr, &areas);
            require(metrics.solids && !metrics.surfaceFaces, "Expected closed STEP assembly part");
            const auto brep = History::serialize(part);
            Import cache;
            opensolid_internal::tessellateImportedShape(part, deflection, nullptr, &cache.data.mesh,
                &cache.data.face_descriptors, &cache.data.face_descriptor_count);
            display(cache.data, part, stream, areas, brep);
        });
    } else if (mode == "import-step" || mode == "import-iges") {
        Import imported;
        const auto shape = imported.load(iges, iges ? "input.iges" : "input.step");
        std::vector<double> areas;
        describe(shape, out, true, nullptr, &areas);
        display(imported.data, shape, out, areas);
    } else {
        const bool writeOnly = mode == "write-step" || mode == "write-iges" || mode == "write-assembly";
        const bool assembly = mode == "inspect-assembly" || mode == "export-assembly" || mode == "write-assembly";
        require(writeOnly || assembly || mode == "measure" || mode == "check-assembly" || mode == "compare" || mode == "rebuild-part" || mode == "inspect" || mode == "export-step" || mode == "export-iges", "Invalid command");
        std::ifstream in("request.bin", std::ios::binary | std::ios::ate);
        in.exceptions(std::ios::badbit | std::ios::failbit);
        require(in.tellg() <= (224 << 20), "Request exceeds limit");
        in.seekg(0);
        if (mode == "measure") {
            opensolid_desktop::measureSelections(in, out, [](std::istream &request) {
                History part;
                part.load(request);
                require(part.steps.empty() && part.size, "Measurement needs a B-Rep checkpoint");
                return part.evaluate();
            }, [](const TopoDS_Face &f) { return faceArea(f, BRepAdaptor_Surface(f)); },
               [](const TopoDS_Shape &s) { return moments(s)[0]; });
            out.close();
            return;
        }
        if (mode == "check-assembly") {
            opensolid_desktop::checkAssembly(in, out, [](std::istream &request) {
                History part;
                part.load(request);
                return part.evaluate();
            });
            out.close();
            return;
        }
        if (mode == "compare") {
            compareParts(in,out);
            out.close();
            return;
        }
        History job;
        TopoDS_Shape shape;
        std::vector<Moments> products;
        std::vector<double> materialTable;
        std::vector<Metrics> definitions;
        std::vector<uint32_t> occurrences;
        if (assembly) {
            shape = opensolid_desktop::assemble(in, [&products, &definitions, writeOnly](std::istream &request) {
                History part;
                part.load(request);
                auto product = part.evaluate();
                if (writeOnly) checkExportShape(product);
                else definitions.push_back(inspectShape(product, &products));
                return product;
            }, mode == "inspect-assembly" ? nullptr : "output.step", occurrences);
        } else {
            job.load(in);
            // OMB1 is an optional body matching table after the part history.
            // It never enters the geometry cache or the exported document.
            if (in.peek() != std::char_traits<char>::eof()) {
                require(!writeOnly && mode != "rebuild-part", "Unexpected trailing data");
                require(read<uint32_t>(in) == 0x31424d4f, "Expected OMB1 body supports");
                const auto n = read<uint32_t>(in);
                require(n > 0 && n <= (1u<<20), "Invalid body matching table size");
                materialTable.resize(n);
                in.read(reinterpret_cast<char *>(materialTable.data()), n*sizeof(double));
                require(in.good(), "Truncated body matching table");
                for (double d : materialTable)
                    require(std::isfinite(d) && std::abs(d) < 1.e10, "Invalid body support");
                require(in.peek() == std::char_traits<char>::eof(), "Unexpected trailing data");
            }
            int32_t failed = -1;
            try {
                shape = job.evaluate(&failed);
            } catch (...) {
                if (failed >= 0) std::cerr << "[step=" << failed << "] ";
                throw;
            }
            if (mode == "rebuild-part") {
                // Use the same shape for validation, exact metrics, editable
                // history checkpoints and the display adapter. No STEP round trip.
                std::vector<double> areas;
                describe(shape, out, true, nullptr, &areas);
                const auto brep = History::serialize(shape);
                Import cache;
                opensolid_internal::tessellateImportedShape(shape, deflection, nullptr, &cache.data.mesh,
                    &cache.data.face_descriptors, &cache.data.face_descriptor_count);
                display(cache.data, shape, out, areas, brep);
                out.close();
                return;
            }
        }
        const char *path = iges ? "output.iges" : "output.step";
        if (writeOnly) {
            if (!assembly) {
                checkExportShape(shape);
                job.save(shape, iges, path);
            }
            // Acknowledge only after the writer successfully closed its file.
            // This response intentionally carries no measurement records.
            out.write("OSW1", 4);
            out.close();
            return;
        }
        const auto before = assembly ? assemblyMetrics(definitions, occurrences)
                                     : inspectShape(shape, materialTable.empty() ? &products : nullptr);
        writeMetrics(before, out, true);
        if (!materialTable.empty()) {
            for (const auto &solid : opensolid_desktop::materialBodies(shape, materialTable))
                products.push_back(moments(solid));
        }
        if (mode != "inspect" && mode != "inspect-assembly") {
            if (!assembly) job.save(shape, iges, path);
            // Keep the importer's size limit, B-Rep replay and independent
            // property checks. A verified export has no viewport consumer.
            const auto bytes = History::serialize(opensolid_internal::readExchangeShape(path, iges));
            History check;
            check.base = reinterpret_cast<const uint8_t *>(bytes.data());
            check.size = bytes.size();
            const auto verified = check.evaluate();
            const auto after = describe(verified, out, false);
            if (assembly) {
                require(std::abs(before.area-after.area) <= std::max(1e-5, before.area * 1e-5),
                        "STEP readback changed the assembly area");
                opensolid_desktop::checkPlacements(shape, verified);
            }
            require((before.surfaceFaces==0)==(after.surfaceFaces==0) &&
                    std::abs(before.surfaceArea-after.surfaceArea)<=std::max(1e-5,before.surfaceArea*1e-5),
                    "Round trip changed free surface area");
            require(before.solids == after.solids &&
                    std::abs(before.volume - after.volume) <= std::max(1e-5, before.volume * 1e-6),
                    "Round trip changed solid count or volume");
        }
        // One record per definition or matched body. Go applies world poses
        // and each product's density, including repeated occurrences.
        if (!products.empty()) {
            out.write("OMG1", 4);
            write(out, static_cast<uint32_t>(products.size()));
            for (const auto &product : products)
                for (const double v : product) write(out, v);
        }
    }
    out.close();
}
} // namespace

gp_Pnt opensolid_desktop::exactCenter(const TopoDS_Shape &shape) {
    const auto props = moments(shape);
    return gp_Pnt(props[1], props[2], props[3]);
}

double opensolid_desktop::solidVolume(const TopoDS_Shape &shape) {
    return moments(shape)[0];
}

double opensolid_desktop::sheetArea(const TopoDS_Shape &shape) {
    double sum = 0;
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next()) {
        const auto &face = TopoDS::Face(it.Current());
        sum += faceArea(face, BRepAdaptor_Surface(face));
    }
    require(std::isfinite(sum) && sum > 0, "曲面面积无效");
    return sum;
}

int main(int argc, char **argv) {
    static_assert(sizeof(double) == 8, "IEEE-754 binary64 required");
    if (argc == 2 && std::string(argv[1]) == "--version") {
        std::cout << "openSolid OSG1 " << os_geometry_version() << '\n';
        return 0;
    }
    try {
        require(argc == 2, "One operation required");
        execute(argv[1]);
        return 0;
    } catch (const Standard_Failure &error) {
        std::cerr << (error.GetMessageString() ? error.GetMessageString() : "OCCT failure");
    } catch (const std::exception &error) {
        std::cerr << error.what();
    } catch (...) {
        std::cerr << "Unknown OCCT failure";
    }
    return 1;
}
