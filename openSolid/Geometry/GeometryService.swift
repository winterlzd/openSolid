import Foundation
import CoreGraphics
import Darwin

private struct CGeometryMesh {
    var positions: UnsafeMutablePointer<Double>?
    var normals: UnsafeMutablePointer<Double>?
    var indices: UnsafeMutablePointer<UInt32>?
    var vertexCount: Int
    var indexCount: Int
    var edgePositions: UnsafeMutablePointer<Double>?
    var edgeVertexCount: Int
    var volume: Double
    var vertexPositions: UnsafeMutablePointer<Double>?
    var topologyVertexCount: Int
    var edgeIDs: UnsafeMutablePointer<UInt32>?
    var triangleFaceIDs: UnsafeMutablePointer<UInt32>?
}

private typealias UUID16 = (
    UInt8, UInt8, UInt8, UInt8, UInt8, UInt8, UInt8, UInt8,
    UInt8, UInt8, UInt8, UInt8, UInt8, UInt8, UInt8, UInt8
)

private struct CChar256 {
    var b0: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b1: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b2: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b3: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b4: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b5: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b6: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b7: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b8: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b9: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b10: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b11: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b12: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b13: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b14: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var b15: (CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar, CChar) = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
}

private struct COSFaceRefInput {
    var featureUUID: UUID16 = (0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)
    var role: Int32 = 99
    var subIndex: Int32 = 0
}

private struct COSFaceDescriptor {
    var faceID: UInt32
    var featureUUID: UUID16
    var role: Int32
    var subIndex: Int32
    var splitCount: Int32
    var isPlanar: Int32
    var origin: (Double, Double, Double)
    var u: (Double, Double, Double)
    var v: (Double, Double, Double)
    var normal: (Double, Double, Double)
    var centroid: (Double, Double, Double)
    var area: Double
}

private struct COSFeatureStepStatus {
    var featureUUID: UUID16
    var statusCode: Int32
    var errorMessage: CChar256
}

private struct COSHistoryStep {
    var featureUUID: UUID16
    var kind: Int32
    var suppressed: Int32
    var hasSupportRef: Int32
    var supportRef: COSFaceRefInput
    var params: UnsafePointer<Double>?
    var paramCount: Int
    var holeParams: UnsafePointer<Double>?
    var holeParamCount: Int
    var patternParams: UnsafePointer<Double>?
    var patternParamCount: Int
}

private struct COSFeatureEvaluationResult {
    var mesh: CGeometryMesh = CGeometryMesh(
        positions: nil, normals: nil, indices: nil, vertexCount: 0, indexCount: 0,
        edgePositions: nil, edgeVertexCount: 0, volume: 0, vertexPositions: nil,
        topologyVertexCount: 0, edgeIDs: nil, triangleFaceIDs: nil
    )
    var faceDescriptors: UnsafeMutablePointer<COSFaceDescriptor>?
    var faceDescriptorCount: Int = 0
    var stepStatuses: UnsafeMutablePointer<COSFeatureStepStatus>?
    var stepCount: Int = 0
    var failedFeatureIndex: Int32 = -1
}

private struct COSImportedBRepResult {
    var mesh: CGeometryMesh = CGeometryMesh(
        positions: nil, normals: nil, indices: nil, vertexCount: 0, indexCount: 0,
        edgePositions: nil, edgeVertexCount: 0, volume: 0, vertexPositions: nil,
        topologyVertexCount: 0, edgeIDs: nil, triangleFaceIDs: nil
    )
    var faceDescriptors: UnsafeMutablePointer<COSFaceDescriptor>?
    var faceDescriptorCount: Int = 0
    var brepData: UnsafeMutablePointer<UInt8>?
    var brepSize: Int = 0
    var solidCount: Int32 = 0
    var shellCount: Int32 = 0
}

private typealias BuildFeaturesFunction = @convention(c) (
    UnsafePointer<Double>?, Int, UnsafePointer<Double>?, Int, Int32, Double,
    UnsafeMutableRawPointer?, UnsafeMutablePointer<CChar>?, Int
) -> Int32
private typealias FreeMeshFunction = @convention(c) (UnsafeMutableRawPointer?) -> Void

private typealias EvaluateHistoryFunction = @convention(c) (
    UnsafeRawPointer?, Int,
    UnsafeRawPointer?, UnsafePointer<Int>?,
    UnsafePointer<UInt8>?, Int,
    Double,
    UnsafeMutableRawPointer?, UnsafeMutablePointer<CChar>?, Int
) -> Int32
private typealias FreeEvaluationFunction = @convention(c) (UnsafeMutableRawPointer?) -> Void

private typealias ImportBRepFunction = @convention(c) (
    UnsafePointer<CChar>?, Double,
    UnsafeMutableRawPointer?, UnsafeMutablePointer<CChar>?, Int
) -> Int32
private typealias ExportBRepFunction = @convention(c) (
    UnsafeRawPointer?, Int,
    UnsafeRawPointer?, UnsafePointer<Int>?,
    UnsafePointer<UInt8>?, Int,
    UnsafePointer<CChar>?, UnsafeMutablePointer<CChar>?, Int
) -> Int32
private typealias TessellateBRepFunction = @convention(c) (
    UnsafePointer<UInt8>?, Int, Double,
    UnsafeMutableRawPointer?, UnsafeMutablePointer<CChar>?, Int
) -> Int32
private typealias FreeImportedFunction = @convention(c) (UnsafeMutableRawPointer?) -> Void

struct HistoryEvaluationOutcome {
    var mesh: ExtrusionMesh?
    var faceDescriptors: [FaceDescriptorSnapshot]
    var diagnostics: [FeatureBuildDiagnostic]
    var updatedSupports: [UUID: SketchSupport]
    var supportStatuses: [UUID: SupportResolutionStatus]
    var failedFeatureIndex: Int?
}

struct ImportedBRepOutcome {
    var mesh: ExtrusionMesh
    var faceDescriptors: [FaceDescriptorSnapshot]
    var brepData: Data
    var solidCount: Int
    var shellCount: Int
}

enum GeometryServiceError: LocalizedError {
    case libraryUnavailable(String)
    case invalidProfile
    case kernelFailure(String)
    case malformedMesh

    var errorDescription: String? {
        switch self {
        case .libraryUnavailable(let detail): "OCCT 几何内核未加载：\(detail)"
        case .invalidProfile: "请选择有效的闭合矩形、圆形、多边形、槽口、椭圆或闭合复合轮廓，并检查特征依赖与参数。"
        case .kernelFailure(let detail): detail.isEmpty ? "OCCT 几何计算失败。" : detail
        case .malformedMesh: "OCCT 返回的三角网格数据无效。"
        }
    }
}

/// Swift-facing geometry boundary. OCCT types and ownership remain inside the C++ dylib.
final class GeometryService {
    static let shared = GeometryService()

    private let libraryHandle: UnsafeMutableRawPointer?
    private let buildFeaturesFunction: BuildFeaturesFunction?
    private let freeMeshFunction: FreeMeshFunction?
    private let evaluateHistoryFunction: EvaluateHistoryFunction?
    private let freeEvaluationFunction: FreeEvaluationFunction?
    private let importSTEPFunction: ImportBRepFunction?
    private let importIGESFunction: ImportBRepFunction?
    private let exportSTEPFunction: ExportBRepFunction?
    private let exportIGESFunction: ExportBRepFunction?
    private let tessellateBRepFunction: TessellateBRepFunction?
    private let freeImportedFunction: FreeImportedFunction?
    let availabilityError: String?
    private var cachedDocument: CADDocument?
    private var cachedMesh: ExtrusionMesh?

    private init() {
        let libraryURL = Bundle.main.privateFrameworksURL?.appendingPathComponent("libOpenSolidGeometry.dylib")
        if let libraryURL, let handle = dlopen(libraryURL.path, RTLD_NOW | RTLD_LOCAL) {
            libraryHandle = handle
            if let featureSymbol = dlsym(handle, "os_geometry_build_features"),
               let freeSymbol = dlsym(handle, "os_geometry_mesh_free") {
                buildFeaturesFunction = unsafeBitCast(featureSymbol, to: BuildFeaturesFunction.self)
                freeMeshFunction = unsafeBitCast(freeSymbol, to: FreeMeshFunction.self)
                evaluateHistoryFunction = dlsym(handle, "os_geometry_evaluate_history").map { unsafeBitCast($0, to: EvaluateHistoryFunction.self) }
                freeEvaluationFunction = dlsym(handle, "os_geometry_evaluation_free").map { unsafeBitCast($0, to: FreeEvaluationFunction.self) }
                importSTEPFunction = dlsym(handle, "os_geometry_import_step").map { unsafeBitCast($0, to: ImportBRepFunction.self) }
                importIGESFunction = dlsym(handle, "os_geometry_import_iges").map { unsafeBitCast($0, to: ImportBRepFunction.self) }
                exportSTEPFunction = dlsym(handle, "os_geometry_export_step").map { unsafeBitCast($0, to: ExportBRepFunction.self) }
                exportIGESFunction = dlsym(handle, "os_geometry_export_iges").map { unsafeBitCast($0, to: ExportBRepFunction.self) }
                tessellateBRepFunction = dlsym(handle, "os_geometry_tessellate_brep").map { unsafeBitCast($0, to: TessellateBRepFunction.self) }
                freeImportedFunction = dlsym(handle, "os_geometry_imported_free").map { unsafeBitCast($0, to: FreeImportedFunction.self) }
                availabilityError = nil
            } else {
                buildFeaturesFunction = nil
                freeMeshFunction = nil
                evaluateHistoryFunction = nil
                freeEvaluationFunction = nil
                importSTEPFunction = nil
                importIGESFunction = nil
                exportSTEPFunction = nil
                exportIGESFunction = nil
                tessellateBRepFunction = nil
                freeImportedFunction = nil
                availabilityError = Self.loaderError("几何桥接缺少参数化特征接口，请使用最新安装包。")
            }
        } else {
            libraryHandle = nil
            buildFeaturesFunction = nil
            freeMeshFunction = nil
            evaluateHistoryFunction = nil
            freeEvaluationFunction = nil
            importSTEPFunction = nil
            importIGESFunction = nil
            exportSTEPFunction = nil
            exportIGESFunction = nil
            tessellateBRepFunction = nil
            freeImportedFunction = nil
            availabilityError = Self.loaderError("找不到 OCCT 运行库。")
        }
    }

    func buildExtrusion(document: CADDocument) throws -> ExtrusionMesh? {
        if document == cachedDocument { return cachedMesh }

        let hasVisibleImportedBRep = (document.importedBodies ?? []).contains { $0.visible && $0.brepData != nil }
        if document.featureHistory != nil || hasVisibleImportedBRep {
            let outcome = try evaluateHistory(for: document)
            if let failedIdx = outcome.failedFeatureIndex {
                let msg = outcome.diagnostics.indices.contains(failedIdx)
                    ? outcome.diagnostics[failedIdx].message
                    : "特征历史重建失败。"
                throw GeometryServiceError.kernelFailure(msg)
            }
            cachedDocument = document
            cachedMesh = outcome.mesh
            return outcome.mesh
        }

        guard !(document.revolution != nil && document.extrusion != nil) else { throw GeometryServiceError.invalidProfile }
        let sourceID = document.revolution?.sourceEntityID ?? document.extrusion?.sourceEntityID
        if sourceID == nil && (document.hole != nil || document.cutExtrusion != nil || document.cutRevolution != nil || document.linearPattern != nil) {
            throw GeometryServiceError.invalidProfile
        }
        guard let sourceID,
              let sourceSketch = document.sketch(containing: sourceID),
              let entity = sourceSketch.entities.first(where: { $0.id == sourceID }) else { return nil }

        guard let freeMeshFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "请先构建并打包 OCCT 几何内核。")
        }

        let baseParameters = try featureParameters(entity: entity, sketch: sourceSketch, extrusion: document.extrusion, revolution: document.revolution)
        var modifier: [Double] = []
        var modifierKind: Int32 = 0
        let modifications = [document.cutExtrusion != nil, document.cutRevolution != nil, document.linearPattern != nil, document.hole != nil].filter { $0 }.count
        guard modifications <= 1 else { throw GeometryServiceError.invalidProfile }

        if let cut = document.cutExtrusion {
            guard let sketch = document.sketch(containing: cut.sourceEntityID),
                  let profile = sketch.entities.first(where: { $0.id == cut.sourceEntityID }) else { throw GeometryServiceError.invalidProfile }
            modifier = try featureParameters(entity: profile, sketch: sketch, extrusion: cut, revolution: nil, isCut: true)
            modifierKind = 1
        } else if let cut = document.cutRevolution {
            guard let sketch = document.sketch(containing: cut.sourceEntityID),
                  let profile = sketch.entities.first(where: { $0.id == cut.sourceEntityID }) else { throw GeometryServiceError.invalidProfile }
            modifier = try featureParameters(entity: profile, sketch: sketch, extrusion: nil, revolution: RevolutionFeature(sourceEntityID: cut.sourceEntityID, axis: cut.axis, parameters: cut.parameters), isCut: true)
            modifierKind = 1
        } else if let pattern = document.linearPattern {
            let parameters = pattern.parameters ?? LinearPatternParameters()
            guard parameters.isValid(primaryAxis: pattern.axis, primaryCount: pattern.instanceCount) else {
                throw GeometryServiceError.kernelFailure("第二阵列方向必须不同，实例总数不能超过 250。")
            }
            modifier = [
                Double(pattern.axis.kernelValue), Double(pattern.instanceCount), pattern.spacing, parameters.reversed ? -1 : 1,
                Double(parameters.secondAxis.kernelValue), Double(parameters.secondDirection ? parameters.secondCount : 1), parameters.secondSpacing, parameters.secondReversed ? -1 : 1
            ]
            modifierKind = 2
        } else if let hole = document.hole {
            guard hole.isValid else { throw GeometryServiceError.kernelFailure("孔类型、尺寸或位置无效。") }
            for position in hole.positions {
                let profile = SketchEntity(tool: .circle, start: position, end: CGPoint(x: position.x + hole.diameter / 2, y: position.y))
                let sketch = StoredSketch(id: UUID(), plane: .front, entities: [profile], links: nil, dimensions: nil, support: hole.support)
                let parameters = ExtrusionParameters(endCondition: hole.throughAll ? .throughAll : .blind, reversed: hole.reversed)
                modifier += try featureParameters(entity: profile, sketch: sketch, extrusion: ExtrusionFeature(sourceEntityID: profile.id, depth: hole.depth, parameters: parameters), revolution: nil, isCut: true)
                modifier += [hole.type == .simple ? 0 : (hole.type == .counterbore ? 1 : 2), hole.headDiameter, hole.headDepth, hole.countersinkAngle]
            }
            modifierKind = 3
        }
        if let steps = document.additionalFeatures, !steps.isEmpty {
            var sequence: [Double] = []
            if modifierKind != 0 { sequence += [Double(modifierKind), Double(modifier.count)] + modifier }
            for step in steps {
                guard let sketch = document.sketch(containing: step.sourceEntityID),
                      let profile = sketch.entities.first(where: { $0.id == step.sourceEntityID }) else { throw GeometryServiceError.invalidProfile }
                let parameters = try featureParameters(entity: profile, sketch: sketch, extrusion: step.extrusion, revolution: step.revolution, isCut: step.isCut)
                sequence += [step.isCut ? 1 : 5, Double(parameters.count)] + parameters
            }
            modifier = sequence
            modifierKind = 4
        }
        guard let buildFeaturesFunction else {
            throw GeometryServiceError.libraryUnavailable("几何桥接缺少参数化特征接口，请使用最新安装包。")
        }

        var cMesh = CGeometryMesh(
            positions: nil, normals: nil, indices: nil, vertexCount: 0, indexCount: 0,
            edgePositions: nil, edgeVertexCount: 0, volume: 0, vertexPositions: nil, topologyVertexCount: 0, edgeIDs: nil, triangleFaceIDs: nil
        )
        var errorBuffer = [CChar](repeating: 0, count: 512)
        let status = baseParameters.withUnsafeBufferPointer { baseBuffer in
            modifier.withUnsafeBufferPointer { modifierBuffer in
                withUnsafeMutablePointer(to: &cMesh) { meshPointer in
                    errorBuffer.withUnsafeMutableBufferPointer { errorPointer in
                        buildFeaturesFunction(baseBuffer.baseAddress, baseBuffer.count, modifierBuffer.baseAddress, modifierBuffer.count, modifierKind, 0.01, UnsafeMutableRawPointer(meshPointer), errorPointer.baseAddress, errorPointer.count)
                    }
                }
            }
        }
        defer {
            withUnsafeMutablePointer(to: &cMesh) { meshPointer in
                freeMeshFunction(UnsafeMutableRawPointer(meshPointer))
            }
        }

        guard status == 0 else {
            throw GeometryServiceError.kernelFailure(Self.stringFromBuffer(errorBuffer))
        }
        let mesh = try Self.convertMesh(cMesh)
        cachedDocument = document
        cachedMesh = mesh
        return mesh
    }

    func evaluateHistory(for document: CADDocument, linearDeflection: Double = 0.01) throws -> HistoryEvaluationOutcome {
        guard let evaluateHistoryFunction, let freeEvaluationFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少特征历史接口，请使用最新安装包。")
        }

        let steps = document.effectiveFeatures
        let visibleBreps = (document.importedBodies ?? []).filter { $0.visible && $0.brepData != nil }
        if steps.isEmpty && visibleBreps.isEmpty {
            return HistoryEvaluationOutcome(
                mesh: nil,
                faceDescriptors: [],
                diagnostics: [],
                updatedSupports: [:],
                supportStatuses: [:],
                failedFeatureIndex: nil
            )
        }

        let preparedSteps = try prepareHistorySteps(steps, in: document)
        var result = COSFeatureEvaluationResult()
        var errorBuffer = [CChar](repeating: 0, count: 512)

        let status = withPreparedCArgs(steps: preparedSteps, importedBodies: visibleBreps) { cSteps, stepCount, brepPtrs, brepSizes, uuidBytes, importedCount in
            withUnsafeMutablePointer(to: &result) { resPtr in
                errorBuffer.withUnsafeMutableBufferPointer { errPtr in
                    evaluateHistoryFunction(
                        UnsafeRawPointer(cSteps), stepCount,
                        UnsafeRawPointer(brepPtrs), brepSizes, uuidBytes, importedCount,
                        linearDeflection,
                        UnsafeMutableRawPointer(resPtr), errPtr.baseAddress, errPtr.count
                    )
                }
            }
        }
        defer {
            withUnsafeMutablePointer(to: &result) { resPtr in
                freeEvaluationFunction(UnsafeMutableRawPointer(resPtr))
            }
        }

        guard status == 0 else {
            throw GeometryServiceError.kernelFailure(Self.stringFromBuffer(errorBuffer))
        }

        let mesh: ExtrusionMesh? = (result.mesh.vertexCount > 0 && result.mesh.indexCount > 0)
            ? try Self.convertMesh(result.mesh)
            : nil
        let descriptors = Self.convertFaceDescriptors(result.faceDescriptors, count: result.faceDescriptorCount)
        let failedIndex: Int? = result.failedFeatureIndex >= 0 ? Int(result.failedFeatureIndex) : nil

        var diagnostics: [FeatureBuildDiagnostic] = []
        if let statusPtr = result.stepStatuses, result.stepCount > 0 {
            diagnostics.reserveCapacity(result.stepCount)
            for idx in 0..<result.stepCount {
                let cStat = statusPtr[idx]
                let stepID = UUID(uuid: cStat.featureUUID)
                let msg = Self.stringFromCChar256(cStat.errorMessage)
                let reqFeatureID = idx < steps.count
                    ? FeatureHistoryOrdering.requiredParentFeatureID(for: steps[idx], sketches: document.sketches)
                    : nil
                let supportStatus: SupportResolutionStatus?
                switch cStat.statusCode {
                case 2:
                    supportStatus = .missing(featureID: reqFeatureID ?? stepID, reason: msg)
                case 3:
                    supportStatus = .split(featureID: reqFeatureID ?? stepID, count: 2)
                case 4:
                    supportStatus = .nonPlanar(featureID: reqFeatureID ?? stepID)
                default:
                    supportStatus = nil
                }
                diagnostics.append(FeatureBuildDiagnostic(
                    featureID: stepID,
                    stepIndex: idx,
                    statusCode: cStat.statusCode,
                    message: msg,
                    supportStatus: supportStatus
                ))
            }
        }

        var earliestActiveStepForSketch: [UUID: Int] = [:]
        for (idx, step) in steps.enumerated() where !step.isSuppressed {
            guard let sketchID = step.sketchID,
                  let sketch = document.sketch(containing: sketchID) else { continue }
            if earliestActiveStepForSketch[sketch.id] == nil {
                earliestActiveStepForSketch[sketch.id] = idx
            }
        }

        var updatedSupports: [UUID: SketchSupport] = [:]
        var supportStatuses: [UUID: SupportResolutionStatus] = [:]
        for sketch in document.sketches {
            if let ref = sketch.supportRef, let origSupport = sketch.support {
                if let stepIdx = earliestActiveStepForSketch[sketch.id],
                   failedIndex == nil || stepIdx <= failedIndex!,
                   diagnostics.indices.contains(stepIdx) {
                    let diag = diagnostics[stepIdx]
                    switch diag.statusCode {
                    case 0, 5:
                        supportStatuses[sketch.id] = .resolved
                        if case .success(let updated) = resolveSketchSupport(ref: ref, originalSupport: origSupport, descriptors: descriptors) {
                            updatedSupports[sketch.id] = updated
                        } else if var planarMatch = descriptors.first(where: {
                            $0.featureID == ref.featureID && $0.role == ref.role && $0.subIndex == ref.subIndex && $0.isPlanar
                        }) {
                            planarMatch.splitCount = 1
                            if case .success(let updated) = resolveSketchSupport(ref: ref, originalSupport: origSupport, descriptors: [planarMatch]) {
                                updatedSupports[sketch.id] = updated
                            }
                        } else if stepIdx > 0,
                                  let prefixDescriptors = try? evaluatePrefixFaceDescriptors(
                                      preparedSteps: Array(preparedSteps.prefix(stepIdx)),
                                      importedBodies: visibleBreps,
                                      linearDeflection: linearDeflection
                                  ),
                                  case .success(let updated) = resolveSketchSupport(ref: ref, originalSupport: origSupport, descriptors: prefixDescriptors) {
                            updatedSupports[sketch.id] = updated
                        }
                    case 2, 3, 4:
                        supportStatuses[sketch.id] = diag.supportStatus ?? .missing(featureID: ref.featureID, reason: diag.message)
                    default:
                        switch resolveSketchSupport(ref: ref, originalSupport: origSupport, descriptors: descriptors) {
                        case .success(let updated):
                            updatedSupports[sketch.id] = updated
                            supportStatuses[sketch.id] = .resolved
                        case .failure(let status):
                            supportStatuses[sketch.id] = status
                        }
                    }
                } else {
                    switch resolveSketchSupport(ref: ref, originalSupport: origSupport, descriptors: descriptors) {
                    case .success(let updated):
                        updatedSupports[sketch.id] = updated
                        supportStatuses[sketch.id] = .resolved
                    case .failure(let status):
                        supportStatuses[sketch.id] = status
                    }
                }
            } else if sketch.support != nil {
                supportStatuses[sketch.id] = .staticLegacy
            }
        }

        return HistoryEvaluationOutcome(
            mesh: mesh,
            faceDescriptors: descriptors,
            diagnostics: diagnostics,
            updatedSupports: updatedSupports,
            supportStatuses: supportStatuses,
            failedFeatureIndex: failedIndex
        )
    }

    func importSTEP(at url: URL, linearDeflection: Double = 0.01) throws -> ImportedBRepOutcome {
        guard let importSTEPFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少 STEP 导入接口，请使用最新安装包。")
        }
        return try importBRep(at: url, linearDeflection: linearDeflection, using: importSTEPFunction)
    }

    func importIGES(at url: URL, linearDeflection: Double = 0.01) throws -> ImportedBRepOutcome {
        guard let importIGESFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少 IGES 导入接口，请使用最新安装包。")
        }
        return try importBRep(at: url, linearDeflection: linearDeflection, using: importIGESFunction)
    }

    func exportSTEP(document: CADDocument, to url: URL) throws {
        guard let exportSTEPFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少 STEP 导出接口，请使用最新安装包。")
        }
        try exportBRep(document: document, to: url, using: exportSTEPFunction)
    }

    func exportIGES(document: CADDocument, to url: URL) throws {
        guard let exportIGESFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少 IGES 导出接口，请使用最新安装包。")
        }
        try exportBRep(document: document, to: url, using: exportIGESFunction)
    }

    func tessellateBRep(_ data: Data, linearDeflection: Double = 0.01) throws -> ExtrusionMesh {
        guard let tessellateBRepFunction, let freeMeshFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少 B-Rep 网格化接口，请使用最新安装包。")
        }
        var cMesh = CGeometryMesh(
            positions: nil, normals: nil, indices: nil, vertexCount: 0, indexCount: 0,
            edgePositions: nil, edgeVertexCount: 0, volume: 0, vertexPositions: nil, topologyVertexCount: 0, edgeIDs: nil, triangleFaceIDs: nil
        )
        var errorBuffer = [CChar](repeating: 0, count: 512)
        let status = data.withUnsafeBytes { rawBuffer -> Int32 in
            let bytePtr = rawBuffer.bindMemory(to: UInt8.self).baseAddress
            return withUnsafeMutablePointer(to: &cMesh) { meshPtr in
                errorBuffer.withUnsafeMutableBufferPointer { errPtr in
                    tessellateBRepFunction(bytePtr, data.count, linearDeflection, UnsafeMutableRawPointer(meshPtr), errPtr.baseAddress, errPtr.count)
                }
            }
        }
        defer {
            withUnsafeMutablePointer(to: &cMesh) { meshPtr in
                freeMeshFunction(UnsafeMutableRawPointer(meshPtr))
            }
        }
        guard status == 0 else {
            throw GeometryServiceError.kernelFailure(Self.stringFromBuffer(errorBuffer))
        }
        return try Self.convertMesh(cMesh)
    }

    private func evaluatePrefixFaceDescriptors(
        preparedSteps: [PreparedHistoryStep],
        importedBodies: [ImportedBody],
        linearDeflection: Double
    ) throws -> [FaceDescriptorSnapshot] {
        guard let evaluateHistoryFunction, let freeEvaluationFunction else {
            return []
        }
        var result = COSFeatureEvaluationResult()
        var errorBuffer = [CChar](repeating: 0, count: 512)
        let status = withPreparedCArgs(steps: preparedSteps, importedBodies: importedBodies) { cSteps, stepCount, brepPtrs, brepSizes, uuidBytes, importedCount in
            withUnsafeMutablePointer(to: &result) { resPtr in
                errorBuffer.withUnsafeMutableBufferPointer { errPtr in
                    evaluateHistoryFunction(
                        UnsafeRawPointer(cSteps), stepCount,
                        UnsafeRawPointer(brepPtrs), brepSizes, uuidBytes, importedCount,
                        max(linearDeflection, 0.1),
                        UnsafeMutableRawPointer(resPtr), errPtr.baseAddress, errPtr.count
                    )
                }
            }
        }
        defer {
            withUnsafeMutablePointer(to: &result) { resPtr in
                freeEvaluationFunction(UnsafeMutableRawPointer(resPtr))
            }
        }
        guard status == 0 else { return [] }
        return Self.convertFaceDescriptors(result.faceDescriptors, count: result.faceDescriptorCount)
    }

    // MARK: - Private Import/Export Helpers

    private func importBRep(at url: URL, linearDeflection: Double, using fn: ImportBRepFunction) throws -> ImportedBRepOutcome {
        guard let freeImportedFunction else {
            throw GeometryServiceError.libraryUnavailable(availabilityError ?? "几何桥接缺少释放接口。")
        }
        var result = COSImportedBRepResult()
        var errorBuffer = [CChar](repeating: 0, count: 512)
        let status = url.path.withCString { cPath in
            withUnsafeMutablePointer(to: &result) { resPtr in
                errorBuffer.withUnsafeMutableBufferPointer { errPtr in
                    fn(cPath, linearDeflection, UnsafeMutableRawPointer(resPtr), errPtr.baseAddress, errPtr.count)
                }
            }
        }
        defer {
            withUnsafeMutablePointer(to: &result) { resPtr in
                freeImportedFunction(UnsafeMutableRawPointer(resPtr))
            }
        }
        guard status == 0 else {
            throw GeometryServiceError.kernelFailure(Self.stringFromBuffer(errorBuffer))
        }
        guard let brepPtr = result.brepData, result.brepSize > 0 else {
            throw GeometryServiceError.kernelFailure("未获得有效的 B-Rep 几何数据。")
        }
        let brepData = Data(bytes: brepPtr, count: result.brepSize)
        let mesh = try Self.convertMesh(result.mesh)
        let descriptors = Self.convertFaceDescriptors(result.faceDescriptors, count: result.faceDescriptorCount)
        return ImportedBRepOutcome(
            mesh: mesh,
            faceDescriptors: descriptors,
            brepData: brepData,
            solidCount: Int(result.solidCount),
            shellCount: Int(result.shellCount)
        )
    }

    private func exportBRep(document: CADDocument, to url: URL, using fn: ExportBRepFunction) throws {
        let steps = document.effectiveFeatures
        let visibleBreps = (document.importedBodies ?? []).filter { $0.visible && $0.brepData != nil }
        let preparedSteps = try prepareHistorySteps(steps, in: document)
        var errorBuffer = [CChar](repeating: 0, count: 512)
        let status = withPreparedCArgs(steps: preparedSteps, importedBodies: visibleBreps) { cSteps, stepCount, brepPtrs, brepSizes, uuidBytes, importedCount in
            url.path.withCString { cPath in
                errorBuffer.withUnsafeMutableBufferPointer { errPtr in
                    fn(UnsafeRawPointer(cSteps), stepCount, UnsafeRawPointer(brepPtrs), brepSizes, uuidBytes, importedCount, cPath, errPtr.baseAddress, errPtr.count)
                }
            }
        }
        guard status == 0 else {
            throw GeometryServiceError.kernelFailure(Self.stringFromBuffer(errorBuffer))
        }
    }

    // MARK: - History Step Preparation

    private struct PreparedHistoryStep {
        var featureUUID: UUID16
        var kind: Int32
        var suppressed: Int32
        var hasSupportRef: Int32
        var supportRef: COSFaceRefInput
        var params: [Double]
        var holeParams: [Double]
        var patternParams: [Double]
    }

    private func prepareHistorySteps(_ steps: [FeatureStep], in document: CADDocument) throws -> [PreparedHistoryStep] {
        var prepared: [PreparedHistoryStep] = []
        prepared.reserveCapacity(steps.count)

        for step in steps {
            let uuidTuple = step.id.uuid
            if step.isSuppressed {
                prepared.append(PreparedHistoryStep(
                    featureUUID: uuidTuple,
                    kind: step.kind.kernelValue,
                    suppressed: 1,
                    hasSupportRef: 0,
                    supportRef: COSFaceRefInput(),
                    params: [],
                    holeParams: [],
                    patternParams: []
                ))
                continue
            }

            switch step.kind {
            case .bossExtrude, .bossRevolve, .cutExtrude, .cutRevolve:
                guard let sourceID = step.sketchID,
                      let sketch = document.sketch(containing: sourceID),
                      let entity = sketch.entities.first(where: { $0.id == sourceID }) else {
                    throw GeometryServiceError.invalidProfile
                }
                let params = try featureParameters(
                    entity: entity,
                    sketch: sketch,
                    extrusion: step.extrusion,
                    revolution: step.revolution,
                    isCut: step.isCut
                )
                let (hasRef, refInput) = Self.faceRefInput(for: sketch.supportRef)
                prepared.append(PreparedHistoryStep(
                    featureUUID: uuidTuple,
                    kind: step.kind.kernelValue,
                    suppressed: 0,
                    hasSupportRef: hasRef,
                    supportRef: refInput,
                    params: params,
                    holeParams: [],
                    patternParams: []
                ))

            case .holeWizard:
                guard let hole = step.hole, hole.isValid else {
                    throw GeometryServiceError.kernelFailure("孔类型、尺寸或位置无效。")
                }
                var holeParams: [Double] = []
                for position in hole.positions {
                    let profile = SketchEntity(tool: .circle, start: position, end: CGPoint(x: position.x + hole.diameter / 2, y: position.y))
                    let sketch = StoredSketch(id: UUID(), plane: .front, entities: [profile], links: nil, dimensions: nil, support: hole.support)
                    let extParams = ExtrusionParameters(endCondition: hole.throughAll ? .throughAll : .blind, reversed: hole.reversed)
                    holeParams += try featureParameters(
                        entity: profile,
                        sketch: sketch,
                        extrusion: ExtrusionFeature(sourceEntityID: profile.id, depth: hole.depth, parameters: extParams),
                        revolution: nil,
                        isCut: true
                    )
                    holeParams += [
                        hole.type == .simple ? 0 : (hole.type == .counterbore ? 1 : 2),
                        hole.headDiameter,
                        hole.headDepth,
                        hole.countersinkAngle
                    ]
                }
                let (hasRef, refInput) = Self.faceRefInput(for: hole.supportRef)
                prepared.append(PreparedHistoryStep(
                    featureUUID: uuidTuple,
                    kind: step.kind.kernelValue,
                    suppressed: 0,
                    hasSupportRef: hasRef,
                    supportRef: refInput,
                    params: [],
                    holeParams: holeParams,
                    patternParams: []
                ))

            case .linearPattern:
                guard let pattern = step.linearPattern else {
                    throw GeometryServiceError.invalidProfile
                }
                let parameters = pattern.parameters ?? LinearPatternParameters()
                guard parameters.isValid(primaryAxis: pattern.axis, primaryCount: pattern.instanceCount) else {
                    throw GeometryServiceError.kernelFailure("第二阵列方向必须不同，实例总数不能超过 250。")
                }
                let patternParams: [Double] = [
                    Double(pattern.axis.kernelValue), Double(pattern.instanceCount), pattern.spacing, parameters.reversed ? -1 : 1,
                    Double(parameters.secondAxis.kernelValue), Double(parameters.secondDirection ? parameters.secondCount : 1), parameters.secondSpacing, parameters.secondReversed ? -1 : 1
                ]
                prepared.append(PreparedHistoryStep(
                    featureUUID: uuidTuple,
                    kind: step.kind.kernelValue,
                    suppressed: 0,
                    hasSupportRef: 0,
                    supportRef: COSFaceRefInput(),
                    params: [],
                    holeParams: [],
                    patternParams: patternParams
                ))
            }
        }
        return prepared
    }

    private func withPreparedCArgs<R>(
        steps: [PreparedHistoryStep],
        importedBodies: [ImportedBody],
        body: (
            UnsafePointer<COSHistoryStep>?, Int,
            UnsafePointer<UnsafePointer<UInt8>?>?, UnsafePointer<Int>?,
            UnsafePointer<UInt8>?, Int
        ) throws -> R
    ) rethrows -> R {
        func recurseStep(
            _ index: Int,
            accumulated: inout [COSHistoryStep]
        ) throws -> R {
            if index == steps.count {
                return try withImportedArgs(importedBodies) { brepPtrs, brepSizes, uuidBytes, importedCount in
                    try accumulated.withUnsafeBufferPointer { stepsBuf in
                        try body(stepsBuf.baseAddress, accumulated.count, brepPtrs, brepSizes, uuidBytes, importedCount)
                    }
                }
            }
            let step = steps[index]
            return try step.params.withUnsafeBufferPointer { paramsBuf in
                try step.holeParams.withUnsafeBufferPointer { holeBuf in
                    try step.patternParams.withUnsafeBufferPointer { patternBuf in
                        accumulated.append(COSHistoryStep(
                            featureUUID: step.featureUUID,
                            kind: step.kind,
                            suppressed: step.suppressed,
                            hasSupportRef: step.hasSupportRef,
                            supportRef: step.supportRef,
                            params: step.params.isEmpty ? nil : paramsBuf.baseAddress,
                            paramCount: step.params.count,
                            holeParams: step.holeParams.isEmpty ? nil : holeBuf.baseAddress,
                            holeParamCount: step.holeParams.count,
                            patternParams: step.patternParams.isEmpty ? nil : patternBuf.baseAddress,
                            patternParamCount: step.patternParams.count
                        ))
                        return try recurseStep(index + 1, accumulated: &accumulated)
                    }
                }
            }
        }

        var accumulated: [COSHistoryStep] = []
        accumulated.reserveCapacity(steps.count)
        return try recurseStep(0, accumulated: &accumulated)
    }

    private func withImportedArgs<R>(
        _ bodies: [ImportedBody],
        body: (UnsafePointer<UnsafePointer<UInt8>?>?, UnsafePointer<Int>?, UnsafePointer<UInt8>?, Int) throws -> R
    ) rethrows -> R {
        let validBodies = bodies.compactMap { b -> (Data, UUID)? in
            guard let data = b.brepData, !data.isEmpty else { return nil }
            return (data, b.id)
        }
        if validBodies.isEmpty {
            return try body(nil, nil, nil, 0)
        }

        var uuidBytes: [UInt8] = []
        uuidBytes.reserveCapacity(validBodies.count * 16)
        var sizes: [Int] = []
        sizes.reserveCapacity(validBodies.count)
        for (data, id) in validBodies {
            sizes.append(data.count)
            Swift.withUnsafeBytes(of: id.uuid) { raw in
                uuidBytes.append(contentsOf: raw)
            }
        }

        func recurseData(
            _ index: Int,
            ptrs: inout [UnsafePointer<UInt8>?]
        ) throws -> R {
            if index == validBodies.count {
                return try ptrs.withUnsafeBufferPointer { ptrsBuf in
                    try sizes.withUnsafeBufferPointer { sizesBuf in
                        try uuidBytes.withUnsafeBufferPointer { uuidBuf in
                            try body(ptrsBuf.baseAddress, sizesBuf.baseAddress, uuidBuf.baseAddress, validBodies.count)
                        }
                    }
                }
            }
            return try validBodies[index].0.withUnsafeBytes { raw in
                ptrs.append(raw.bindMemory(to: UInt8.self).baseAddress)
                return try recurseData(index + 1, ptrs: &ptrs)
            }
        }

        var ptrs: [UnsafePointer<UInt8>?] = []
        ptrs.reserveCapacity(validBodies.count)
        return try recurseData(0, ptrs: &ptrs)
    }

    private static func faceRefInput(for ref: PersistentFaceRef?) -> (Int32, COSFaceRefInput) {
        guard let ref else { return (0, COSFaceRefInput()) }
        return (1, COSFaceRefInput(featureUUID: ref.featureID.uuid, role: ref.role.rawValue, subIndex: Int32(ref.subIndex)))
    }

    private static func loaderError(_ fallback: String) -> String {
        guard let message = dlerror() else { return fallback }
        return String(cString: message)
    }

    private static func stringFromBuffer(_ buffer: [CChar]) -> String {
        buffer.withUnsafeBufferPointer { buf -> String in
            guard let base = buf.baseAddress else { return "" }
            return String(cString: base)
        }
    }

    private static func stringFromCChar256(_ chars: CChar256) -> String {
        withUnsafeBytes(of: chars) { raw -> String in
            guard let base = raw.bindMemory(to: CChar.self).baseAddress else { return "" }
            return String(cString: base)
        }
    }

    private static func convertFaceDescriptors(_ ptr: UnsafePointer<COSFaceDescriptor>?, count: Int) -> [FaceDescriptorSnapshot] {
        guard let ptr, count > 0 else { return [] }
        var result: [FaceDescriptorSnapshot] = []
        result.reserveCapacity(count)
        for i in 0..<count {
            let d = ptr[i]
            result.append(FaceDescriptorSnapshot(
                faceID: d.faceID,
                featureID: UUID(uuid: d.featureUUID),
                role: TopologicalFaceRole(rawValue: d.role) ?? .unknown,
                subIndex: Int(d.subIndex),
                splitCount: Int(d.splitCount),
                isPlanar: d.isPlanar != 0,
                origin: CADPoint3D(x: d.origin.0, y: d.origin.1, z: d.origin.2),
                u: CADPoint3D(x: d.u.0, y: d.u.1, z: d.u.2),
                v: CADPoint3D(x: d.v.0, y: d.v.1, z: d.v.2),
                normal: CADPoint3D(x: d.normal.0, y: d.normal.1, z: d.normal.2),
                centroid: CADPoint3D(x: d.centroid.0, y: d.centroid.1, z: d.centroid.2),
                area: d.area
            ))
        }
        return result
    }

    private static func convertMesh(_ cMesh: CGeometryMesh) throws -> ExtrusionMesh {
        guard
            cMesh.vertexCount > 0,
            cMesh.indexCount > 0,
            cMesh.indexCount.isMultiple(of: 3),
            let positions = cMesh.positions,
            let normals = cMesh.normals,
            let indices = cMesh.indices,
            let edgePositions = cMesh.edgePositions
        else { throw GeometryServiceError.malformedMesh }

        let coordinates = Array(UnsafeBufferPointer(start: positions, count: cMesh.vertexCount * 3))
        let normalCoordinates = Array(UnsafeBufferPointer(start: normals, count: cMesh.vertexCount * 3))
        let triangleIndices = Array(UnsafeBufferPointer(start: indices, count: cMesh.indexCount))
        let edgeCoordinates = Array(UnsafeBufferPointer(start: edgePositions, count: cMesh.edgeVertexCount * 3))

        guard triangleIndices.allSatisfy({ Int($0) < cMesh.vertexCount }) else {
            throw GeometryServiceError.malformedMesh
        }

        let triangles = stride(from: 0, to: triangleIndices.count, by: 3).map { offset -> CADTriangle in
            func point(_ index: UInt32) -> CADPoint3D {
                let start = Int(index) * 3
                return CADPoint3D(x: coordinates[start], y: coordinates[start + 1], z: coordinates[start + 2])
            }
            let normalPoints = (0..<3).map { corner -> CADPoint3D in
                let i = Int(triangleIndices[offset + corner]) * 3
                return CADPoint3D(x: normalCoordinates[i], y: normalCoordinates[i + 1], z: normalCoordinates[i + 2])
            }
            return CADTriangle(
                a: point(triangleIndices[offset]),
                b: point(triangleIndices[offset + 1]),
                c: point(triangleIndices[offset + 2]),
                normals: normalPoints,
                faceID: cMesh.triangleFaceIDs.map { Int($0[offset / 3]) }
            )
        }
        let edges = stride(from: 0, to: edgeCoordinates.count - edgeCoordinates.count % 6, by: 6).map { offset in
            (
                CADPoint3D(x: edgeCoordinates[offset], y: edgeCoordinates[offset + 1], z: edgeCoordinates[offset + 2]),
                CADPoint3D(x: edgeCoordinates[offset + 3], y: edgeCoordinates[offset + 4], z: edgeCoordinates[offset + 5])
            )
        }
        let topologyVertices = (0..<cMesh.topologyVertexCount).compactMap { index -> CADPoint3D? in
            guard let values = cMesh.vertexPositions else { return nil }
            return CADPoint3D(x: values[index * 3], y: values[index * 3 + 1], z: values[index * 3 + 2])
        }
        let edgeIDs = cMesh.edgeIDs.map { Array(UnsafeBufferPointer(start: $0, count: edges.count)) }
        return ExtrusionMesh(triangles: triangles, edges: edges, volume: cMesh.volume, topologyVertices: topologyVertices, edgeIDs: edgeIDs)
    }

    private func featureParameters(entity: SketchEntity, sketch: StoredSketch, extrusion: ExtrusionFeature?, revolution: RevolutionFeature?, isCut: Bool = false) throws -> [Double] {
        guard extrusion != nil || revolution != nil else { throw GeometryServiceError.invalidProfile }
        let e = extrusion?.parameters ?? ExtrusionParameters(reversed: isCut, fromBaseEnd: isCut && extrusion != nil && sketch.support == nil)
        let r = revolution?.parameters ?? RevolutionParameters()
        if let extrusion {
            guard extrusion.depth.isFinite, extrusion.depth > 0, e.isValid, isCut || e.endCondition != .throughAll else {
                throw GeometryServiceError.kernelFailure("拉伸深度、第二方向或薄壁参数无效。")
            }
        }
        guard r.isValid else { throw GeometryServiceError.kernelFailure("旋转角度总和必须大于 0 且不超过 360°。") }

        let (profile, extraPayload) = try encodeProfile(for: entity, in: sketch)
        if e.thinWall && (profile == 5 || profile == 6 || profile == 7 || profile == 8) {
            throw GeometryServiceError.kernelFailure("当前轮廓类型暂不支持薄壁特征。")
        }

        var p = [Double](repeating: 0, count: 33)
        p[0] = revolution == nil ? 0 : 1
        p[1] = Double(sketch.plane.kernelValue)
        p[2] = Double(profile)
        p[3] = entity.tool == .slot ? (entity.slotWidth ?? 0) : Double(entity.polygonSideCount ?? 5)
        p[4] = Double(entity.start.x)
        p[5] = Double(entity.start.y)
        p[6] = Double(entity.end.x)
        p[7] = Double(entity.end.y)
        p[8] = extrusion?.depth ?? 1
        p[9] = e.secondDirection ? e.secondDepth : 0
        p[10] = e.startOffset
        p[11] = (revolution == nil ? e.reversed : r.reversed) ? 1 : 0
        p[12] = e.endCondition == .midplane ? 1 : 0
        p[13] = Double(revolution?.axis.kernelValue ?? 1)
        p[14] = r.angle
        p[15] = r.secondDirection ? r.secondAngle : 0
        p[16] = e.thinWall ? e.wallThickness : 0
        p[17] = e.thinWall && e.capEnds ? e.capThickness : 0
        p[18] = e.endCondition == .throughAll ? 1 : 0
        p[19] = e.fromBaseEnd ? 1 : 0
        if let support = sketch.support {
            p[20] = 1
            p.replaceSubrange(21...32, with: [
                support.origin.x, support.origin.y, support.origin.z,
                support.u.x, support.u.y, support.u.z,
                support.v.x, support.v.y, support.v.z,
                support.normal.x, support.normal.y, support.normal.z
            ])
        }
        p += extraPayload
        return p
    }

    private func encodeProfile(for entity: SketchEntity, in sketch: StoredSketch) throws -> (Int32, [Double]) {
        guard entity.isConstruction != true else { throw GeometryServiceError.invalidProfile }
        switch entity.tool {
        case .rectangle:
            if let corners = entity.rectangleCorners {
                guard corners.count == 4 else { throw GeometryServiceError.invalidProfile }
                var extra: [Double] = []
                extra.reserveCapacity(8)
                for pt in corners {
                    extra.append(Double(pt.x))
                    extra.append(Double(pt.y))
                }
                return (6, extra)
            }
            return (0, [])

        case .circle:
            return (1, [])

        case .polygon:
            let code: Int32 = entity.polygonCircleMode == .inscribed ? 4 : (entity.polygonCircleMode == .circumscribed ? 3 : 2)
            return (code, [])

        case .slot:
            guard let width = entity.slotWidth, width.isFinite, width > 0,
                  entity.slotArcCenter != nil || hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y) > 0.00001 else {
                throw GeometryServiceError.invalidProfile
            }
            return (5, [Double(entity.slotArcCenter?.x ?? 0), Double(entity.slotArcCenter?.y ?? 0), entity.slotArcSweepRadians ?? 0])

        case .ellipse:
            guard let minorEnd = entity.ellipseMinorEnd else {
                throw GeometryServiceError.invalidProfile
            }
            let majorR = Double(hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y))
            let minorR = Double(hypot(minorEnd.x - entity.start.x, minorEnd.y - entity.start.y))
            guard majorR > 1e-8, minorR > 1e-8, majorR.isFinite, minorR.isFinite else {
                throw GeometryServiceError.invalidProfile
            }
            return (7, [Double(minorEnd.x), Double(minorEnd.y), majorR, minorR])

        case .line, .arc:
            switch SketchLoopValidator.contour(seedEntityID: entity.id, in: sketch.entities) {
            case .success(let contour):
                return (8, Self.encodeCompositeContour(contour))
            case .failure(let diagnostic):
                throw GeometryServiceError.kernelFailure(diagnostic.errorDescription ?? "无法构成闭合轮廓。")
            }

        case .point, .spline, .text, .select:
            throw GeometryServiceError.invalidProfile
        }
    }

    private static func encodeCompositeContour(_ contour: SketchProfileContour) -> [Double] {
        let allLoops = [contour.outerLoop] + contour.innerLoops
        var payload: [Double] = [Double(allLoops.count)]
        for loop in allLoops {
            payload.append(Double(loop.count))
            for seg in loop {
                switch seg {
                case .line(let start, let end):
                    payload.append(contentsOf: [0.0, Double(start.x), Double(start.y), Double(end.x), Double(end.y), 0.0, 0.0])
                case .arc(_, let radius, _, let sweep):
                    let s = seg.startPoint
                    let e = seg.endPoint
                    payload.append(contentsOf: [1.0, Double(s.x), Double(s.y), Double(e.x), Double(e.y), radius, sweep])
                }
            }
        }
        return payload
    }
}

private extension FeatureStep.Kind {
    var kernelValue: Int32 {
        switch self {
        case .bossExtrude: 0
        case .bossRevolve: 1
        case .cutExtrude: 2
        case .cutRevolve: 3
        case .holeWizard: 4
        case .linearPattern: 5
        }
    }
}

private extension ReferencePlane {
    var kernelValue: Int32 {
        switch self {
        case .front: 0
        case .top: 1
        case .right: 2
        }
    }
}

private extension RevolutionAxis {
    var kernelValue: Int32 {
        switch self {
        case .horizontal: 0
        case .vertical: 1
        }
    }
}

private extension LinearPatternAxis {
    var kernelValue: Int32 {
        switch self {
        case .x: 0
        case .y: 1
        case .z: 2
        }
    }
}
