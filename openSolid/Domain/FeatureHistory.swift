import Foundation
import CoreGraphics
import simd

enum TopologicalFaceRole: Int32, Codable, Equatable, Hashable, CaseIterable {
    case startCap = 0
    case endCap = 1
    case sideWall = 2
    case revolveStart = 3
    case revolveEnd = 4
    case revolveWall = 5
    case holeWall = 6
    case holeHead = 7
    case importedFace = 8
    case unknown = 99
}

struct PersistentFaceRef: Codable, Equatable, Hashable {
    var featureID: UUID
    var role: TopologicalFaceRole
    var subIndex: Int
    var expectedNormal: CADPoint3D
    var expectedCentroid: CADPoint3D
    var expectedArea: Double
}

enum SupportResolutionStatus: Error, LocalizedError, Equatable {
    case resolved
    case staticLegacy
    case missing(featureID: UUID, reason: String)
    case split(featureID: UUID, count: Int)
    case nonPlanar(featureID: UUID)

    var isResolved: Bool {
        switch self {
        case .resolved, .staticLegacy:
            return true
        case .missing, .split, .nonPlanar:
            return false
        }
    }

    var errorMessage: String? {
        switch self {
        case .resolved, .staticLegacy:
            return nil
        case .missing(_, let reason):
            if reason.isEmpty {
                return "草图支撑面已丢失，请检查前序特征或重新指定支撑面。"
            }
            return "草图支撑面已丢失：\(reason)"
        case .split(_, let count):
            return "草图支撑面已被后续特征分裂为 \(count) 个不连通区域，请重新指定支撑面。"
        case .nonPlanar:
            return "草图支撑面在重建后已不再是平面，无法在其上更新草图。"
        }
    }

    var errorDescription: String? {
        errorMessage
    }
}

struct FaceDescriptorSnapshot: Codable, Equatable {
    var faceID: UInt32
    var featureID: UUID
    var role: TopologicalFaceRole
    var subIndex: Int
    var splitCount: Int
    var isPlanar: Bool
    var origin: CADPoint3D
    var u: CADPoint3D
    var v: CADPoint3D
    var normal: CADPoint3D
    var centroid: CADPoint3D
    var area: Double
}

struct FeatureStep: Codable, Identifiable, Equatable {
    enum Kind: String, Codable, CaseIterable {
        case bossExtrude
        case bossRevolve
        case cutExtrude
        case cutRevolve
        case holeWizard
        case linearPattern

        var localizedTitle: String {
            switch self {
            case .bossExtrude: return "拉伸凸台"
            case .bossRevolve: return "旋转凸台"
            case .cutExtrude: return "拉伸切除"
            case .cutRevolve: return "旋转切除"
            case .holeWizard: return "异型孔向导"
            case .linearPattern: return "线性阵列"
            }
        }

        var isCut: Bool {
            self == .cutExtrude || self == .cutRevolve
        }
    }

    var id: UUID = UUID()
    var name: String? = nil
    var kind: Kind
    var isSuppressed: Bool = false
    var extrusion: ExtrusionFeature? = nil
    var revolution: RevolutionFeature? = nil
    var hole: HoleFeature? = nil
    var linearPattern: LinearPatternFeature? = nil

    var sketchID: UUID? {
        extrusion?.sourceEntityID ?? revolution?.sourceEntityID
    }

    var displayName: String {
        if let name, !name.isEmpty {
            return name
        }
        return kind.localizedTitle
    }

    var isCut: Bool {
        kind.isCut
    }
}

struct FeatureBuildDiagnostic: Equatable {
    var featureID: UUID
    var stepIndex: Int
    var statusCode: Int32
    var message: String
    var supportStatus: SupportResolutionStatus? = nil
}

enum FeatureDependencyIssue: Error, LocalizedError, Equatable {
    case invalidIndex
    case precedesSupportFeature(stepID: UUID, requiredFeatureID: UUID)

    var errorDescription: String? {
        switch self {
        case .invalidIndex:
            return "特征顺序索引无效。"
        case .precedesSupportFeature:
            return "不能将特征移动到其草图或孔支撑面所在特征之前。"
        }
    }
}

enum FeatureHistoryOrdering {
    static func requiredParentFeatureID(for step: FeatureStep, sketches: [StoredSketch]) -> UUID? {
        if let holeRef = step.hole?.supportRef {
            return holeRef.featureID
        }
        if let sketchID = step.sketchID,
           let sketch = sketches.first(where: { $0.entities.contains { $0.id == sketchID } }),
           let supportRef = sketch.supportRef {
            return supportRef.featureID
        }
        return nil
    }

    static func validateOrdering(_ steps: [FeatureStep], sketches: [StoredSketch]) -> FeatureDependencyIssue? {
        var indexByID: [UUID: Int] = [:]
        for (index, step) in steps.enumerated() {
            indexByID[step.id] = index
        }
        for (index, step) in steps.enumerated() {
            guard let requiredID = requiredParentFeatureID(for: step, sketches: sketches) else { continue }
            guard let parentIndex = indexByID[requiredID], parentIndex < index else {
                return .precedesSupportFeature(stepID: step.id, requiredFeatureID: requiredID)
            }
        }
        return nil
    }

    static func canReorder(
        _ steps: [FeatureStep],
        from sourceIndex: Int,
        to destinationIndex: Int,
        sketches: [StoredSketch]
    ) -> Result<[FeatureStep], FeatureDependencyIssue> {
        guard steps.indices.contains(sourceIndex),
              destinationIndex >= 0,
              destinationIndex < steps.count else {
            return .failure(.invalidIndex)
        }
        var reordered = steps
        let moved = reordered.remove(at: sourceIndex)
        reordered.insert(moved, at: destinationIndex)
        if let issue = validateOrdering(reordered, sketches: sketches) {
            return .failure(issue)
        }
        return .success(reordered)
    }

    static func dependentStepIDs(
        of featureID: UUID,
        in steps: [FeatureStep],
        sketches: [StoredSketch]
    ) -> [UUID] {
        steps.compactMap { step in
            requiredParentFeatureID(for: step, sketches: sketches) == featureID ? step.id : nil
        }
    }
}

func resolveSketchSupport(
    ref: PersistentFaceRef,
    originalSupport: SketchSupport,
    descriptors: [FaceDescriptorSnapshot]
) -> Result<SketchSupport, SupportResolutionStatus> {
    let matches = descriptors.filter {
        $0.featureID == ref.featureID && $0.role == ref.role && $0.subIndex == ref.subIndex
    }
    guard !matches.isEmpty else {
        return .failure(.missing(featureID: ref.featureID, reason: "未找到对应特征与拓扑角色的支撑面。"))
    }
    let splitCount = max(matches.count, matches.map(\.splitCount).max() ?? 1)
    guard matches.count == 1 && splitCount == 1 else {
        return .failure(.split(featureID: ref.featureID, count: splitCount))
    }
    let descriptor = matches[0]
    guard descriptor.isPlanar else {
        return .failure(.nonPlanar(featureID: ref.featureID))
    }

    let rawNormal = SIMD3<Double>(descriptor.normal.x, descriptor.normal.y, descriptor.normal.z)
    let normalLength = simd_length(rawNormal)
    guard normalLength > 1e-12,
          rawNormal.x.isFinite, rawNormal.y.isFinite, rawNormal.z.isFinite else {
        return .failure(.nonPlanar(featureID: ref.featureID))
    }
    var n = rawNormal / normalLength

    let origN = SIMD3<Double>(originalSupport.normal.x, originalSupport.normal.y, originalSupport.normal.z)
    if simd_length(origN) > 1e-12, simd_dot(n, origN) < 0 {
        n = -n
    }

    let faceOrigin = SIMD3<Double>(descriptor.origin.x, descriptor.origin.y, descriptor.origin.z)
    let origin = n * simd_dot(n, faceOrigin)

    let origU = SIMD3<Double>(originalSupport.u.x, originalSupport.u.y, originalSupport.u.z)
    let origV = SIMD3<Double>(originalSupport.v.x, originalSupport.v.y, originalSupport.v.z)

    let projectedU = origU - n * simd_dot(origU, n)
    let u: SIMD3<Double>
    if simd_length(projectedU) > 1e-9 {
        u = simd_normalize(projectedU)
    } else {
        let angle = atan2(n.x, n.y)
        let candidate = SIMD3<Double>(cos(angle), -sin(angle), 0)
        let ortho = candidate - n * simd_dot(candidate, n)
        if simd_length(ortho) > 1e-9 {
            u = simd_normalize(ortho)
        } else {
            let axis = abs(n.x) < 0.9 ? SIMD3<Double>(1, 0, 0) : SIMD3<Double>(0, 1, 0)
            u = simd_normalize(simd_cross(axis, n))
        }
    }

    let origCross = simd_cross(origU, origN)
    let handedness: Double = (simd_length(origV) > 1e-12 && simd_length(origCross) > 1e-12 && simd_dot(origCross, origV) < 0) ? -1.0 : 1.0
    let vRaw = simd_cross(u, n) * handedness
    let v = simd_normalize(vRaw)

    func cad(_ vec: SIMD3<Double>) -> CADPoint3D {
        CADPoint3D(x: vec.x, y: vec.y, z: vec.z)
    }

    return .success(SketchSupport(origin: cad(origin), u: cad(u), v: cad(v), normal: cad(n)))
}
