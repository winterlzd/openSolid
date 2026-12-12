// A small, single-job process. The caller creates a private working directory
// with ASCII file names. OCCT may write progress to stdout, never to the IPC
// stream. No OS handles, pointers or executable instructions cross this boundary.
#include "opensolid_geometry.h"
#include "operations.hpp"

#include <BRepTools.hxx>

#include <BRepAdaptor_Curve2d.hxx>
#include <BRepAdaptor_Surface.hxx>
#include <TopoDS_Edge.hxx>
#include <TopoDS_Face.hxx>
#include <math_Function.hxx>
#include <math_KronrodSingleIntegration.hxx>
#include <gp_Vec2d.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepGProp.hxx>
#include <GProp_GProps.hxx>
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
#include <vector>

// The same private entry point as GeometryDataExchange.cpp. Compile these
// sources into the process, without modifying the Swift app's dynamic ABI.
namespace opensolid_internal {
bool evaluateHistoryToShape(const OSHistoryStep *, size_t, const uint8_t *const *,
                            const size_t *, const uint8_t *, size_t, TopoDS_Shape &, char *, size_t);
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
    std::vector<uint8_t> brep;
    const uint8_t *base = nullptr;
    size_t size = 0;
    uint8_t baseID[16] = {1};

    void load() {
        std::ifstream in("request.bin", std::ios::binary);
        in.exceptions(std::ios::badbit | std::ios::failbit);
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
        uint32_t remaining = maxParameters;
        for (uint32_t i = 0; i < count; ++i) {
            auto &s = steps[i];
            in.read(reinterpret_cast<char *>(s.feature_uuid), 16);
            s.kind = read<int32_t>(in);
            const auto n = read<uint32_t>(in);
            require(n <= remaining && n > 0, "History payload exceeds limit");
            remaining -= n;
            auto &v = values[i];
            v.resize(n);
            in.read(reinterpret_cast<char *>(v.data()), n * sizeof(double));
            for (double d : v) require(std::isfinite(d) && std::abs(d) < 1.e10, "Invalid feature parameter");
            if (s.kind >= 0 && s.kind <= 3) {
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
        require(in.peek() == std::char_traits<char>::eof(), "Unexpected trailing data");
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

    TopoDS_Shape evaluate() const {
        TopoDS_Shape shape;
        size_t i = 0;
        do {
            const size_t begin = i;
            while (i < steps.size() && steps[i].kind < opensolid_desktop::blindHoles) ++i;
            if (i != begin || (begin == 0 && size != 0)) {
                std::string bytes;
                const uint8_t *input = base;
                size_t length = size;
                if (!shape.IsNull()) {
                    bytes = serialize(shape);
                    input = reinterpret_cast<const uint8_t *>(bytes.data());
                    length = bytes.size();
                }
                char error[1024]{};
                const auto *first = i == begin ? nullptr : steps.data()+begin;
                TopoDS_Shape next;
                require(opensolid_internal::evaluateHistoryToShape(first, i-begin, &input, &length,
                        baseID, length ? 1 : 0, next, error, sizeof error), error);
                shape = next;
            }
            while (i < steps.size() && steps[i].kind >= opensolid_desktop::blindHoles) {
                shape = opensolid_desktop::apply(shape, steps[i].kind, values[i]);
                ++i;
            }
        } while (i < steps.size());
        return shape;
    }

    void save(const TopoDS_Shape &shape, bool iges, const char *path) const {
        const auto bytes = serialize(shape);
        const auto *data = reinterpret_cast<const uint8_t *>(bytes.data());
        const size_t length = bytes.size();
        char error[1024]{};
        auto writer = iges ? os_geometry_export_iges : os_geometry_export_step;
        const int status = writer(nullptr, 0, &data, &length, baseID, 1, path, error, sizeof error);
        require(status == 0, error);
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
    uint32_t solids, shells, faces, edges, vertices, planes, cylinders;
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

Metrics describe(const TopoDS_Shape &shape, std::ostream &out) {
    require(!shape.IsNull() && BRepCheck_Analyzer(shape, Standard_True).IsValid(),
            "B-Rep validation failed");
    Metrics m{};
    m.solids = countShapes(shape, TopAbs_SOLID);
    m.shells = countShapes(shape, TopAbs_SHELL);
    m.edges = countShapes(shape, TopAbs_EDGE);
    m.vertices = countShapes(shape, TopAbs_VERTEX);
    require(m.solids > 0 && !TopExp_Explorer(shape, TopAbs_FACE, TopAbs_SOLID).More(),
            "Only closed solid models are supported");
    GProp_GProps volume;
    BRepGProp::VolumeProperties(shape, volume, 1e-9, Standard_True);
    m.volume = std::abs(volume.Mass());
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next()) {
        ++m.faces;
        const auto &face = TopoDS::Face(it.Current());
        const BRepAdaptor_Surface surface(face);
        const auto type = surface.GetType();
        m.area += faceArea(face, surface);
        if (type == GeomAbs_Plane) ++m.planes;
        if (type == GeomAbs_Cylinder) ++m.cylinders;
    }
    require(std::isfinite(m.volume) && m.volume > 1e-9 && std::isfinite(m.area) && m.area > 0,
            "Empty or invalid volume or area");
    write(out, m.volume); write(out, m.area);
    for (auto value : {m.solids, m.shells, m.faces, m.edges, m.vertices, m.planes, m.cylinders}) write(out, value);
    return m;
}

// Imported display meshes are derived from the B-Rep. Preserve exact analytic
// information for planar and cylindrical selections, in face traversal order.
void display(const OSImportedBRepResult &data, const TopoDS_Shape &shape, std::ostream &out) {
    const auto &m = data.mesh;
    require(m.index_count && m.index_count % 3 == 0 && m.index_count / 3 <= maxTriangles &&
            m.positions && m.indices && m.triangle_face_ids, "Invalid or oversized display mesh");
    write(out, static_cast<uint32_t>(m.index_count / 3));
    uint32_t id = 0;
    for (TopExp_Explorer it(shape, TopAbs_FACE); it.More(); it.Next(), ++id) {
        require(id < data.face_descriptor_count && data.face_descriptors[id].face_id == id,
                "Inconsistent imported face index");
        const auto &f = data.face_descriptors[id];
        BRepAdaptor_Surface surface(TopoDS::Face(it.Current()));
        uint32_t kind = 0;
        gp_Pnt origin;
        gp_Dir axis(0, 0, 1);
        double r = 0;
        if (f.is_planar) {
            kind = 1;
            origin.SetCoord(f.origin[0], f.origin[1], f.origin[2]);
            if (surface.GetType() == GeomAbs_Plane)
                axis = opensolid_desktop::planeNormal(surface.Plane(), TopoDS::Face(it.Current()));
            else axis.SetCoord(f.normal[0], f.normal[1], f.normal[2]);
        } else if (surface.GetType() == GeomAbs_Cylinder) {
            kind = 2;
            const auto cylinder = surface.Cylinder();
            origin = cylinder.Location();
            axis = cylinder.Axis().Direction();
            r = cylinder.Radius();
        }
        write(out, kind);
        for (auto value : {origin.X(), origin.Y(), origin.Z(), axis.X(), axis.Y(), axis.Z(), r}) write(out, value);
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
    write(out, static_cast<uint32_t>(data.brep_size));
    out.write(reinterpret_cast<const char *>(data.brep_data), data.brep_size);
}

void execute(const std::string &mode) {
    const bool iges = mode == "export-iges" || mode == "import-iges";
    std::ofstream out("result.bin", std::ios::binary);
    out.exceptions(std::ios::failbit | std::ios::badbit);
    out.write("OSM1", 4);
    if (mode == "import-step" || mode == "import-iges") {
        Import imported;
        const auto shape = imported.load(iges, iges ? "input.iges" : "input.step");
        describe(shape, out);
        display(imported.data, shape, out);
    } else {
        require(mode == "inspect" || mode == "export-step" || mode == "export-iges", "Invalid command");
        History job;
        job.load();
        const auto shape = job.evaluate();
        const auto before = describe(shape, out);
        if (mode != "inspect") {
            const char *path = iges ? "output.iges" : "output.step";
            job.save(shape, iges, path);
            Import check;
            const auto after = describe(check.load(iges, path), out);
            require(before.solids == after.solids &&
                    std::abs(before.volume - after.volume) <= std::max(1e-5, before.volume * 1e-6),
                    "Round trip changed solid count or volume");
        }
    }
    out.close();
}
} // namespace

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
