#include "opensolid_geometry.h"

#include <BRepBuilderAPI_MakeSolid.hxx>
#include <BRepBuilderAPI_Sewing.hxx>
#include <BRepCheck_Analyzer.hxx>
#include <BRepTools.hxx>
#include <BRep_Builder.hxx>
#include <IFSelect_ReturnStatus.hxx>
#include <IGESControl_Controller.hxx>
#include <IGESControl_Reader.hxx>
#include <IGESControl_Writer.hxx>
#include <Interface_Static.hxx>
#include <STEPControl_Reader.hxx>
#include <STEPControl_StepModelType.hxx>
#include <STEPControl_Writer.hxx>
#include <ShapeFix_Shape.hxx>
#include <Standard_Failure.hxx>
#include <TopExp.hxx>
#include <TopExp_Explorer.hxx>
#include <TopTools_IndexedMapOfShape.hxx>
#include <TopoDS.hxx>
#include <TopoDS_Shape.hxx>
#include <TopoDS_Shell.hxx>

#include <algorithm>
#include <cmath>
#include <cstdlib>
#include <cstring>
#include <exception>
#include <sstream>
#include <stdexcept>
#include <string>

namespace opensolid_internal {

void setErrorMessage(char *buffer, size_t capacity, const char *message);
bool evaluateHistoryToShape(
    const OSHistoryStep *steps, size_t stepCount,
    const uint8_t * const *importedBreps, const size_t *importedBrepSizes,
    const uint8_t *importedUuids16, size_t importedCount,
    TopoDS_Shape &outShape,
    char *errorMessage, size_t errorCapacity, int32_t *failedStep = nullptr);
void tessellateImportedShape(
    const TopoDS_Shape &shape,
    double linearDeflection,
    const uint8_t *importedUuid16,
    OSGeometryMesh *outMesh,
    OSFaceDescriptor **outDescriptors,
    size_t *outDescriptorCount);

} // namespace opensolid_internal

namespace {

void configureSTEPUnits() {
    Interface_Static::SetCVal("xstep.cascade.unit", "MM");
    Interface_Static::SetCVal("write.step.unit", "MM");
}

void configureIGESUnits() {
    static bool initialized = false;
    if (!initialized) {
        IGESControl_Controller::Init();
        initialized = true;
    }
    Interface_Static::SetCVal("xstep.cascade.unit", "MM");
    Interface_Static::SetCVal("write.iges.unit", "MM");
}

int32_t countSubShapes(const TopoDS_Shape &shape, TopAbs_ShapeEnum type) {
    TopTools_IndexedMapOfShape map;
    TopExp::MapShapes(shape, type, map);
    return static_cast<int32_t>(map.Extent());
}

TopoDS_Shape cleanAndHealImportedShape(TopoDS_Shape shape) {
    if (shape.IsNull()) {
        throw std::runtime_error("导入的 CAD 文件不包含任何几何实体。");
    }
    if (countSubShapes(shape, TopAbs_FACE) == 0) {
        throw std::runtime_error("导入的 CAD 文件中未找到有效曲面或实体面。");
    }

    BRepTools::Clean(shape);

    if (countSubShapes(shape, TopAbs_SOLID) == 0) {
        if (countSubShapes(shape, TopAbs_SHELL) == 0) {
            BRepBuilderAPI_Sewing sewer(1e-4);
            sewer.Add(shape);
            sewer.Perform();
            const TopoDS_Shape sewed = sewer.SewedShape();
            if (!sewed.IsNull() && countSubShapes(sewed, TopAbs_FACE) > 0) {
                shape = sewed;
            }
        }
        BRepBuilderAPI_MakeSolid solidMaker;
        int32_t closedShells = 0;
        for (TopExp_Explorer exp(shape, TopAbs_SHELL); exp.More(); exp.Next()) {
            const TopoDS_Shell shell = TopoDS::Shell(exp.Current());
            if (shell.Closed()) {
                solidMaker.Add(shell);
                ++closedShells;
            }
        }
        if (closedShells > 0) {
            solidMaker.Build();
            if (solidMaker.IsDone() && !solidMaker.Shape().IsNull()) {
                shape = solidMaker.Shape();
            }
        }
    }

    if (!BRepCheck_Analyzer(shape, Standard_True).IsValid()) {
        ShapeFix_Shape fixer(shape);
        fixer.Perform();
        const TopoDS_Shape fixed = fixer.Shape();
        if (!fixed.IsNull()) {
            shape = fixed;
        }
    }

    BRepTools::Clean(shape);
    return shape;
}

void populateImportedResult(const TopoDS_Shape &shape, double linearDeflection, OSImportedBRepResult *output) {
    std::ostringstream oss(std::ios::binary);
    BRepTools::Write(shape, oss);
    const std::string brepStr = oss.str();
    if (brepStr.empty()) {
        throw std::runtime_error("无法序列化导入的 B-Rep 几何数据。");
    }

    auto *brepBuf = static_cast<uint8_t *>(std::malloc(brepStr.size()));
    if (!brepBuf) throw std::bad_alloc();
    std::memcpy(brepBuf, brepStr.data(), brepStr.size());

    output->brep_data = brepBuf;
    output->brep_size = brepStr.size();
    output->solid_count = countSubShapes(shape, TopAbs_SOLID);
    output->shell_count = countSubShapes(shape, TopAbs_SHELL);

    opensolid_internal::tessellateImportedShape(
        shape, linearDeflection, nullptr,
        &output->mesh, &output->face_descriptors, &output->face_descriptor_count
    );
    if (output->mesh.vertex_count == 0 || output->mesh.index_count == 0) {
        throw std::runtime_error("导入的 CAD 实体无法生成有效的显示三角网格。");
    }
}

} // namespace

extern "C" int32_t os_geometry_import_step(
    const char *path, double linear_deflection,
    OSImportedBRepResult *output, char *error_message, size_t error_capacity) {
    if (!output) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "输出结构体为空");
        return 1;
    }
    *output = {};
    try {
        if (!path || path[0] == '\0') throw std::invalid_argument("STEP 文件路径为空");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0.0) {
            throw std::invalid_argument("网格精度参数无效");
        }
        configureSTEPUnits();

        STEPControl_Reader reader;
        const IFSelect_ReturnStatus status = reader.ReadFile(path);
        if (status != IFSelect_RetDone) {
            throw std::runtime_error("无法读取 STEP 文件，请检查文件是否损坏或路径有效。");
        }
        reader.SetSystemLengthUnit(1.0); // 1.0 = MM when xstep.cascade.unit is MM
        const Standard_Integer transferred = reader.TransferRoots();
        if (transferred <= 0) {
            throw std::runtime_error("STEP 文件中没有可转换的根节点实体。");
        }
        TopoDS_Shape shape = cleanAndHealImportedShape(reader.OneShape());
        populateImportedResult(shape, linear_deflection, output);
        return 0;
    } catch (const Standard_Failure &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.what());
    } catch (...) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "STEP 导入发生未知错误");
    }
    os_geometry_imported_free(output);
    return 1;
}

extern "C" int32_t os_geometry_import_iges(
    const char *path, double linear_deflection,
    OSImportedBRepResult *output, char *error_message, size_t error_capacity) {
    if (!output) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "输出结构体为空");
        return 1;
    }
    *output = {};
    try {
        if (!path || path[0] == '\0') throw std::invalid_argument("IGES 文件路径为空");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0.0) {
            throw std::invalid_argument("网格精度参数无效");
        }
        configureIGESUnits();

        IGESControl_Reader reader;
        const IFSelect_ReturnStatus status = reader.ReadFile(path);
        if (status != IFSelect_RetDone) {
            throw std::runtime_error("无法读取 IGES 文件，请检查文件是否损坏或路径有效。");
        }
        const Standard_Integer transferred = reader.TransferRoots();
        if (transferred <= 0) {
            throw std::runtime_error("IGES 文件中没有可转换的实体几何。");
        }
        TopoDS_Shape shape = cleanAndHealImportedShape(reader.OneShape());
        populateImportedResult(shape, linear_deflection, output);
        return 0;
    } catch (const Standard_Failure &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.what());
    } catch (...) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "IGES 导入发生未知错误");
    }
    os_geometry_imported_free(output);
    return 1;
}

extern "C" int32_t os_geometry_export_step(
    const OSHistoryStep *steps, size_t step_count,
    const uint8_t * const *imported_breps, const size_t *imported_brep_sizes,
    const uint8_t *imported_uuids_16, size_t imported_count,
    const char *path, char *error_message, size_t error_capacity) {
    try {
        if (!path || path[0] == '\0') throw std::invalid_argument("STEP 导出路径为空");
        if (step_count == 0 && imported_count == 0) {
            throw std::invalid_argument("STEP/IGES 导出需要精确 B-Rep 实体；当前文档仅包含三角网格，请导出为 STL/OBJ/3MF。");
        }

        TopoDS_Shape shape;
        if (!opensolid_internal::evaluateHistoryToShape(
                steps, step_count, imported_breps, imported_brep_sizes, imported_uuids_16, imported_count,
                shape, error_message, error_capacity)) {
            return 1;
        }

        configureSTEPUnits();
        STEPControl_Writer writer;
        const IFSelect_ReturnStatus transferStatus = writer.Transfer(shape, STEPControl_AsIs);
        if (transferStatus != IFSelect_RetDone) {
            throw std::runtime_error("无法将 B-Rep 实体转换为 STEP 模型。");
        }
        const IFSelect_ReturnStatus writeStatus = writer.Write(path);
        if (writeStatus != IFSelect_RetDone) {
            throw std::runtime_error("写入 STEP 文件失败，请检查目标目录写入权限。");
        }
        return 0;
    } catch (const Standard_Failure &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.what());
    } catch (...) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "STEP 导出发生未知错误");
    }
    return 1;
}

extern "C" int32_t os_geometry_export_iges(
    const OSHistoryStep *steps, size_t step_count,
    const uint8_t * const *imported_breps, const size_t *imported_brep_sizes,
    const uint8_t *imported_uuids_16, size_t imported_count,
    const char *path, char *error_message, size_t error_capacity) {
    try {
        if (!path || path[0] == '\0') throw std::invalid_argument("IGES 导出路径为空");
        if (step_count == 0 && imported_count == 0) {
            throw std::invalid_argument("STEP/IGES 导出需要精确 B-Rep 实体；当前文档仅包含三角网格，请导出为 STL/OBJ/3MF。");
        }

        TopoDS_Shape shape;
        if (!opensolid_internal::evaluateHistoryToShape(
                steps, step_count, imported_breps, imported_brep_sizes, imported_uuids_16, imported_count,
                shape, error_message, error_capacity)) {
            return 1;
        }

        configureIGESUnits();
        IGESControl_Writer writer("MM", 1);
        if (!writer.AddShape(shape)) {
            IGESControl_Writer faceWriter("MM", 0);
            if (!faceWriter.AddShape(shape)) {
                throw std::runtime_error("无法将 B-Rep 实体转换为 IGES 模型。");
            }
            faceWriter.ComputeModel();
            if (!faceWriter.Write(path)) {
                throw std::runtime_error("写入 IGES 文件失败，请检查目标目录写入权限。");
            }
            return 0;
        }
        writer.ComputeModel();
        if (!writer.Write(path)) {
            throw std::runtime_error("写入 IGES 文件失败，请检查目标目录写入权限。");
        }
        return 0;
    } catch (const Standard_Failure &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.what());
    } catch (...) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "IGES 导出发生未知错误");
    }
    return 1;
}

extern "C" int32_t os_geometry_tessellate_brep(
    const uint8_t *brep_bytes, size_t brep_len, double linear_deflection,
    OSGeometryMesh *output, char *error_message, size_t error_capacity) {
    if (!output) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "网格输出为空");
        return 1;
    }
    *output = {};
    try {
        if (!brep_bytes || brep_len == 0) throw std::invalid_argument("B-Rep 字节缓冲区为空");
        if (!std::isfinite(linear_deflection) || linear_deflection <= 0.0) {
            throw std::invalid_argument("网格精度参数无效");
        }
        std::string buf(reinterpret_cast<const char *>(brep_bytes), brep_len);
        std::istringstream iss(buf, std::ios::binary);
        TopoDS_Shape shape;
        BRep_Builder builder;
        BRepTools::Read(shape, iss, builder);
        if (shape.IsNull()) throw std::runtime_error("无法读取 B-Rep 实体数据");

        opensolid_internal::tessellateImportedShape(shape, linear_deflection, nullptr, output, nullptr, nullptr);
        if (output->vertex_count == 0 || output->index_count == 0) {
            throw std::runtime_error("B-Rep 实体没有可显示的三角网格");
        }
        return 0;
    } catch (const Standard_Failure &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.GetMessageString());
    } catch (const std::exception &failure) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, failure.what());
    } catch (...) {
        opensolid_internal::setErrorMessage(error_message, error_capacity, "B-Rep 网格化未知错误");
    }
    os_geometry_mesh_free(output);
    return 1;
}

extern "C" void os_geometry_imported_free(OSImportedBRepResult *result) {
    if (!result) return;
    os_geometry_mesh_free(&result->mesh);
    std::free(result->face_descriptors);
    std::free(result->brep_data);
    *result = {};
}
