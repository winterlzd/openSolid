import AppKit
import CoreGraphics
import Foundation
import UniformTypeIdentifiers

enum CADExportFormat: String, CaseIterable, Identifiable, Sendable {
    case step
    case iges
    case stlBinary
    case stlASCII
    case obj
    case threeMF

    var id: String { rawValue }

    var menuTitle: String {
        switch self {
        case .step: return "STEP (.step)"
        case .iges: return "IGES (.iges)"
        case .stlBinary: return "STL (二进制)"
        case .stlASCII: return "STL (ASCII)"
        case .obj: return "OBJ (.obj)"
        case .threeMF: return "3MF (.3mf)"
        }
    }

    var fileExtension: String {
        switch self {
        case .step: return "step"
        case .iges: return "iges"
        case .stlBinary, .stlASCII: return "stl"
        case .obj: return "obj"
        case .threeMF: return "3mf"
        }
    }

    var utType: UTType {
        CADExchangeService.contentType(forExtension: fileExtension)
    }

    func suggestedFilename(baseName: String) -> String {
        let trimmed = baseName.trimmingCharacters(in: .whitespacesAndNewlines)
        let stem = trimmed.isEmpty ? "零件1" : trimmed
        return "\(stem).\(fileExtension)"
    }
}

enum CADExchangeService {
    static let importExtensions: [String] = ["step", "stp", "iges", "igs", "stl", "obj", "3mf", "sldprt", "sldasm"]

    static func contentType(forExtension ext: String) -> UTType {
        UTType(filenameExtension: ext)
            ?? UTType(filenameExtension: ext, conformingTo: .data)
            ?? .data
    }

    static var importableContentTypes: [UTType] {
        var types: [UTType] = []
        var seen = Set<String>()
        for ext in importExtensions {
            let type = contentType(forExtension: ext)
            if seen.insert(type.identifier).inserted {
                types.append(type)
            }
        }
        return types.isEmpty ? [.data] : types
    }

    static func contentTypes(for format: CADExportFormat) -> [UTType] {
        switch format {
        case .step:
            return deduplicatedTypes(["step", "stp"])
        case .iges:
            return deduplicatedTypes(["iges", "igs"])
        case .stlBinary, .stlASCII:
            return deduplicatedTypes(["stl"])
        case .obj:
            return deduplicatedTypes(["obj"])
        case .threeMF:
            return deduplicatedTypes(["3mf"])
        }
    }

    private static func deduplicatedTypes(_ extensions: [String]) -> [UTType] {
        var types: [UTType] = []
        var seen = Set<String>()
        for ext in extensions {
            let type = contentType(forExtension: ext)
            if seen.insert(type.identifier).inserted {
                types.append(type)
            }
        }
        return types.isEmpty ? [.data] : types
    }

    static func importFile(at url: URL, geometryService: GeometryService = .shared) throws -> ImportedBody {
        let accessing = url.startAccessingSecurityScopedResource()
        defer {
            if accessing {
                url.stopAccessingSecurityScopedResource()
            }
        }

        let ext = url.pathExtension.lowercased()
        let baseName = url.deletingPathExtension().lastPathComponent
        let displayName = baseName.isEmpty ? url.lastPathComponent : baseName

        switch ext {
        case "step", "stp":
            let outcome = try geometryService.importSTEP(at: url)
            let meshData = try ImportedMeshBuilder.fromExtrusionMesh(outcome.mesh)
            var warnings: [String] = []
            if outcome.solidCount == 0 && outcome.shellCount > 0 {
                warnings.append("导入的 STEP 模型包含开放壳体（\(outcome.shellCount) 个），未封闭为实体。")
            }
            return ImportedBody(
                name: displayName.isEmpty ? "导入 STEP 实体" : displayName,
                sourceFormat: .step,
                visible: true,
                brepData: outcome.brepData,
                meshData: meshData,
                warnings: warnings
            )

        case "iges", "igs":
            let outcome = try geometryService.importIGES(at: url)
            let meshData = try ImportedMeshBuilder.fromExtrusionMesh(outcome.mesh)
            var warnings: [String] = []
            if outcome.solidCount == 0 && outcome.shellCount > 0 {
                warnings.append("导入的 IGES 模型包含开放曲面/壳体（\(outcome.shellCount) 个），未封闭为实体。")
            }
            return ImportedBody(
                name: displayName.isEmpty ? "导入 IGES 实体" : displayName,
                sourceFormat: .iges,
                visible: true,
                brepData: outcome.brepData,
                meshData: meshData,
                warnings: warnings
            )

        case "stl":
            return try STLCodec.importFile(at: url)

        case "obj":
            return try OBJCodec.importFile(at: url)

        case "3mf":
            return try ThreeMFCodec.importFile(at: url)

        case "sldprt", "sldasm":
            return try SolidWorksCFBFImporter.importFile(at: url)

        default:
            throw CADFormatImportError.unsupportedFormat("不支持的文件格式“.\(ext)”。支持 STEP、IGES、STL、OBJ、3MF 与 SolidWorks（.sldprt/.sldasm）。")
        }
    }

    static func exportDocument(
        _ document: CADDocument,
        format: CADExportFormat,
        to url: URL,
        geometryService: GeometryService = .shared
    ) throws {
        let accessing = url.startAccessingSecurityScopedResource()
        defer {
            if accessing {
                url.stopAccessingSecurityScopedResource()
            }
        }

        switch format {
        case .step:
            let brepDocument = brepExportDocument(from: document)
            try geometryService.exportSTEP(document: brepDocument, to: url)

        case .iges:
            let brepDocument = brepExportDocument(from: document)
            try geometryService.exportIGES(document: brepDocument, to: url)

        case .stlBinary:
            let mesh = try combinedVisibleMesh(for: document, geometryService: geometryService)
            let data = try STLCodec.exportBinary(mesh, headerText: "openSolid \(document.name)")
            try data.write(to: url, options: .atomic)

        case .stlASCII:
            let mesh = try combinedVisibleMesh(for: document, geometryService: geometryService)
            let data = try STLCodec.exportASCII(mesh, solidName: document.name)
            try data.write(to: url, options: .atomic)

        case .obj:
            let mesh = try combinedVisibleMesh(for: document, geometryService: geometryService)
            let data = try OBJCodec.exportOBJ(mesh, objectName: document.name)
            try data.write(to: url, options: .atomic)

        case .threeMF:
            let mesh = try combinedVisibleMesh(for: document, geometryService: geometryService)
            let data = try ThreeMFCodec.exportThreeMF(mesh, objectName: document.name)
            try data.write(to: url, options: .atomic)
        }
    }

    static func combinedVisibleMesh(
        for document: CADDocument,
        geometryService: GeometryService = .shared
    ) throws -> ImportedMeshData {
        var meshParts: [ImportedMeshData] = []

        if document.bodyVisible != false {
            let brepDoc = brepExportDocument(from: document)
            if !brepDoc.effectiveFeatures.filter({ !$0.isSuppressed }).isEmpty ||
                (brepDoc.importedBodies ?? []).contains(where: { $0.visible && $0.brepData != nil }) {
                if let brepMesh = try geometryService.buildExtrusion(document: brepDoc), !brepMesh.triangles.isEmpty {
                    meshParts.append(try ImportedMeshBuilder.fromExtrusionMesh(brepMesh))
                }
            }
        } else {
            for body in document.importedBodies ?? [] where body.visible && body.brepData != nil {
                if let mesh = body.meshData {
                    meshParts.append(mesh)
                } else if let brepData = body.brepData {
                    let extMesh = try geometryService.tessellateBRep(brepData)
                    meshParts.append(try ImportedMeshBuilder.fromExtrusionMesh(extMesh))
                }
            }
        }

        for body in document.importedBodies ?? [] where body.visible && body.brepData == nil {
            if let mesh = body.meshData, !mesh.indices.isEmpty, !mesh.positions.isEmpty {
                meshParts.append(mesh)
            }
        }

        guard !meshParts.isEmpty else {
            throw CADFormatImportError.invalidGeometry("当前文档没有可导出的可见三维实体或网格。")
        }

        if meshParts.count == 1 {
            return meshParts[0]
        }

        var positions: [Float] = []
        var normals: [Float] = []
        var indices: [UInt32] = []
        var allHaveNormals = true

        for part in meshParts {
            let baseVertex = UInt32(positions.count / 3)
            positions.append(contentsOf: part.positions)
            if part.normals.count == part.positions.count {
                normals.append(contentsOf: part.normals)
            } else {
                allHaveNormals = false
            }
            for idx in part.indices {
                indices.append(baseVertex + idx)
            }
        }

        return try ImportedMeshBuilder.build(
            positions: positions,
            normals: allHaveNormals && normals.count == positions.count ? normals : nil,
            indices: indices
        )
    }

    private static func brepExportDocument(from document: CADDocument) -> CADDocument {
        var copy = document
        if copy.bodyVisible == false {
            copy.featureHistory = []
            copy.extrusion = nil
            copy.revolution = nil
            copy.cutExtrusion = nil
            copy.cutRevolution = nil
            copy.hole = nil
            copy.linearPattern = nil
            copy.additionalFeatures = nil
        }
        return copy
    }
}
