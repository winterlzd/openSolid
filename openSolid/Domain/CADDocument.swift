import Foundation
import CoreGraphics
import CoreText
import simd

enum ReferencePlane: String, CaseIterable, Identifiable, Codable {
    case front = "前视基准面"
    case top = "上视基准面"
    case right = "右视基准面"

    var id: String { rawValue }
}

enum SketchTool: String, CaseIterable, Identifiable, Codable {
    case select = "选择"
    case line = "直线"
    case rectangle = "矩形"
    case circle = "圆"
    case arc = "圆弧"
    case polygon = "多边形"
    case slot = "槽口"
    case ellipse = "椭圆"
    case point = "点"
    case spline = "样条曲线"
    case text = "文本"

    var id: String { rawValue }
    var symbol: String {
        switch self {
        case .select: "arrow.up.left"
        case .line: "line.diagonal"
        case .rectangle: "rectangle"
        case .circle: "circle"
        case .arc: "circle.dotted"
        case .polygon: "pentagon"
        case .slot: "capsule"
        case .ellipse: "oval"
        case .point: "mappin"
        case .spline: "scribble.variable"
        case .text: "textformat"
        }
    }
}

enum SketchDimensionAxis: String, CaseIterable, Codable, Identifiable {
    case horizontal = "水平尺寸"
    case vertical = "竖直尺寸"

    var id: String { rawValue }
}

struct SketchEntity: Codable, Identifiable, Equatable {
    var id = UUID()
    var tool: SketchTool
    var start: CGPoint
    var end: CGPoint
    var polygonSideCount: Int? = nil
    var relations: [SketchRelationKind]? = nil
    var isConstruction: Bool? = nil
    var rectangleCorners: [CGPoint]? = nil
    var polygonCircleMode: SketchPolygonCircleMode? = nil
    var drivingSize: Double? = nil
    var drivingWidth: Double? = nil
    var drivingHeight: Double? = nil
    var isInfinite: Bool? = nil
    var arcSweepRadians: Double? = nil
    var tangentAttachment: SketchArcAttachment? = nil
    var slotWidth: Double? = nil
    var slotCenterPointMode: Bool? = nil
    var slotArcCenter: CGPoint? = nil
    var slotArcSweepRadians: Double? = nil
    var ellipseMinorEnd: CGPoint? = nil
    var splinePoints: [CGPoint]? = nil
    var textContent: String? = nil
    var textSize: Double? = nil
    var filletInfo: SketchFilletMetadata? = nil

    var rectangleVertices: [CGPoint] {
        rectangleCorners ?? [start, CGPoint(x: end.x, y: start.y), end, CGPoint(x: start.x, y: end.y)]
    }

    var polygonVertices: [CGPoint] {
        guard tool == .polygon else { return [] }
        if let mode = polygonCircleMode {
            let count = min(40, max(3, polygonSideCount ?? 6))
            let radius = hypot(end.x-start.x,end.y-start.y)
            let vertexRadius = mode == .inscribed ? radius/cos(.pi/CGFloat(count)) : radius
            let angle = atan2(end.y-start.y,end.x-start.x)+(mode == .inscribed ? .pi/CGFloat(count) : 0)
            return (0..<count).map { index in
                let theta = angle+CGFloat(index)*2 * .pi/CGFloat(count)
                return CGPoint(x: start.x+vertexRadius*cos(theta),y: start.y+vertexRadius*sin(theta))
            }
        }
        let center = CGPoint(x: (start.x + end.x) * 0.5, y: (start.y + end.y) * 0.5)
        let radiusX = abs(end.x - start.x) * 0.5
        let radiusY = abs(end.y - start.y) * 0.5
        let sideCount = min(12, max(3, polygonSideCount ?? 5))
        return (0..<sideCount).map { index in
            let angle = -CGFloat.pi * 0.5 + CGFloat(index) * 2 * CGFloat.pi / CGFloat(sideCount)
            return CGPoint(x: center.x + radiusX * cos(angle), y: center.y + radiusY * sin(angle))
        }
    }
}

struct StoredSketch: Codable, Equatable, Identifiable {
    var id: UUID
    var plane: ReferencePlane
    var entities: [SketchEntity]
    var links: [SketchLink]?
    var dimensions: [SketchDimensionConstraint]? = nil
    var support: SketchSupport? = nil
    var supportRef: PersistentFaceRef? = nil
}

/// A planar support in world coordinates. Mesh faces are temporary references until
/// the kernel exposes stable face identifiers.
struct SketchSupport: Codable, Equatable {
    var origin: CADPoint3D
    var u: CADPoint3D
    var v: CADPoint3D
    var normal: CADPoint3D

    static func reference(_ plane:ReferencePlane) -> SketchSupport {
        let zero=CADPoint3D(x:0,y:0,z:0),x=CADPoint3D(x:1,y:0,z:0),y=CADPoint3D(x:0,y:1,z:0),z=CADPoint3D(x:0,y:0,z:1)
        switch plane {
        case .front: return SketchSupport(origin:zero,u:x,v:z,normal:y)
        case .top: return SketchSupport(origin:zero,u:x,v:y,normal:z)
        case .right: return SketchSupport(origin:zero,u:y,v:z,normal:x)
        }
    }

    func local(_ p: CADPoint3D) -> CGPoint {
        let d = CADPoint3D(x:p.x-origin.x,y:p.y-origin.y,z:p.z-origin.z)
        return CGPoint(x:d.x*u.x+d.y*u.y+d.z*u.z,y:d.x*v.x+d.y*v.y+d.z*v.z)
    }

    func sanitizedIfNeeded(tolerance: Double = 1e-6) -> SketchSupport {
        let uVec = SIMD3<Double>(u.x, u.y, u.z)
        let vVec = SIMD3<Double>(v.x, v.y, v.z)
        let nVec = SIMD3<Double>(normal.x, normal.y, normal.z)
        let allFinite = [origin.x, origin.y, origin.z, u.x, u.y, u.z, v.x, v.y, v.z, normal.x, normal.y, normal.z].allSatisfy(\.isFinite)
        if allFinite {
            let uLen = simd_length(uVec)
            let vLen = simd_length(vVec)
            let nLen = simd_length(nVec)
            if abs(uLen - 1.0) <= tolerance,
               abs(vLen - 1.0) <= tolerance,
               abs(nLen - 1.0) <= tolerance,
               abs(simd_dot(uVec, vVec)) <= tolerance,
               abs(simd_dot(uVec, nVec)) <= tolerance,
               abs(simd_dot(vVec, nVec)) <= tolerance {
                return self
            }
        }

        let safeOrigin = CADPoint3D(
            x: origin.x.isFinite ? origin.x : 0,
            y: origin.y.isFinite ? origin.y : 0,
            z: origin.z.isFinite ? origin.z : 0
        )
        let rawN: SIMD3<Double>
        if nVec.x.isFinite && nVec.y.isFinite && nVec.z.isFinite && simd_length(nVec) > 1e-12 {
            rawN = simd_normalize(nVec)
        } else if uVec.x.isFinite && uVec.y.isFinite && uVec.z.isFinite &&
                  vVec.x.isFinite && vVec.y.isFinite && vVec.z.isFinite &&
                  simd_length(simd_cross(uVec, vVec)) > 1e-12 {
            rawN = simd_normalize(simd_cross(uVec, vVec))
        } else {
            rawN = SIMD3<Double>(0, 0, 1)
        }

        let finiteU = (uVec.x.isFinite && uVec.y.isFinite && uVec.z.isFinite) ? uVec : .zero
        let uProj = finiteU - rawN * simd_dot(finiteU, rawN)
        let newU: SIMD3<Double>
        if simd_length(uProj) > 1e-9 {
            newU = simd_normalize(uProj)
        } else {
            let angle = atan2(rawN.x, rawN.y)
            let candidate = SIMD3<Double>(cos(angle), -sin(angle), 0)
            let ortho = candidate - rawN * simd_dot(candidate, rawN)
            if simd_length(ortho) > 1e-9 {
                newU = simd_normalize(ortho)
            } else {
                let axis = abs(rawN.x) < 0.9 ? SIMD3<Double>(1, 0, 0) : SIMD3<Double>(0, 1, 0)
                newU = simd_normalize(simd_cross(axis, rawN))
            }
        }

        let finiteV = (vVec.x.isFinite && vVec.y.isFinite && vVec.z.isFinite) ? vVec : .zero
        let origCross = simd_cross(finiteU, rawN)
        let handedness: Double = (simd_length(finiteV) > 1e-12 && simd_length(origCross) > 1e-12 && simd_dot(origCross, finiteV) < 0) ? -1.0 : 1.0
        let newV = simd_normalize(simd_cross(newU, rawN) * handedness)

        func cad(_ vec: SIMD3<Double>) -> CADPoint3D {
            CADPoint3D(x: vec.x, y: vec.y, z: vec.z)
        }
        return SketchSupport(origin: safeOrigin, u: cad(newU), v: cad(newV), normal: cad(rawN))
    }
}

struct ProfileFeatureStep: Codable, Equatable, Identifiable {
    var id=UUID()
    var extrusion:ExtrusionFeature? = nil
    var revolution:RevolutionFeature? = nil
    var isCut=false
    var sourceEntityID:UUID { extrusion?.sourceEntityID ?? revolution!.sourceEntityID }
}

struct CADDocument: Codable, Equatable {
    var formatVersion = 6
    var additionalFeatures:[ProfileFeatureStep]? = nil
    var sketchVisibility: [String:Bool]? = nil
    var bodyVisible: Bool? = nil
    var name = "零件1"
    var activeSketchID: UUID? = nil
    var storedSketches: [StoredSketch]? = nil
    var sketchSupport: SketchSupport? = nil
    var sketchSupportRef: PersistentFaceRef? = nil
    var sketchPlane: ReferencePlane?
    var entities: [SketchEntity] = []
    var sketchLinks: [SketchLink]? = nil
    var sketchDimensions: [SketchDimensionConstraint]? = nil
    var extrusion: ExtrusionFeature?
    var revolution: RevolutionFeature?
    var cutExtrusion: ExtrusionFeature?
    var cutRevolution: CutRevolutionFeature?
    var hole: HoleFeature? = nil
    var linearPattern: LinearPatternFeature?
    var featureHistory: [FeatureStep]? = nil
    var importedBodies: [ImportedBody]? = nil

    enum CodingKeys: String, CodingKey {
        case formatVersion
        case additionalFeatures
        case sketchVisibility
        case bodyVisible
        case name
        case activeSketchID
        case storedSketches
        case sketchSupport
        case sketchSupportRef
        case sketchPlane
        case entities
        case sketchLinks
        case sketchDimensions
        case extrusion
        case revolution
        case cutExtrusion
        case cutRevolution
        case hole
        case linearPattern
        case featureHistory
        case importedBodies
    }

    init() {}

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        formatVersion = try container.decodeIfPresent(Int.self, forKey: .formatVersion) ?? 1
        additionalFeatures = try container.decodeIfPresent([ProfileFeatureStep].self, forKey: .additionalFeatures)
        sketchVisibility = try container.decodeIfPresent([String: Bool].self, forKey: .sketchVisibility)
        bodyVisible = try container.decodeIfPresent(Bool.self, forKey: .bodyVisible)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? "零件1"
        activeSketchID = try container.decodeIfPresent(UUID.self, forKey: .activeSketchID)
        storedSketches = try container.decodeIfPresent([StoredSketch].self, forKey: .storedSketches)
        sketchSupport = try container.decodeIfPresent(SketchSupport.self, forKey: .sketchSupport)
        sketchSupportRef = try container.decodeIfPresent(PersistentFaceRef.self, forKey: .sketchSupportRef)
        sketchPlane = try container.decodeIfPresent(ReferencePlane.self, forKey: .sketchPlane)
        entities = try container.decodeIfPresent([SketchEntity].self, forKey: .entities) ?? []
        sketchLinks = try container.decodeIfPresent([SketchLink].self, forKey: .sketchLinks)
        sketchDimensions = try container.decodeIfPresent([SketchDimensionConstraint].self, forKey: .sketchDimensions)
        extrusion = try container.decodeIfPresent(ExtrusionFeature.self, forKey: .extrusion)
        revolution = try container.decodeIfPresent(RevolutionFeature.self, forKey: .revolution)
        cutExtrusion = try container.decodeIfPresent(ExtrusionFeature.self, forKey: .cutExtrusion)
        cutRevolution = try container.decodeIfPresent(CutRevolutionFeature.self, forKey: .cutRevolution)
        hole = try container.decodeIfPresent(HoleFeature.self, forKey: .hole)
        linearPattern = try container.decodeIfPresent(LinearPatternFeature.self, forKey: .linearPattern)
        featureHistory = try container.decodeIfPresent([FeatureStep].self, forKey: .featureHistory)
        importedBodies = try container.decodeIfPresent([ImportedBody].self, forKey: .importedBodies)
        if formatVersion <= 5 {
            sanitizeLegacySupports()
        }
    }

    private enum LegacyStepID {
        static let baseExtrusion = UUID(uuidString: "00000000-0000-4000-8000-000000000101")!
        static let baseRevolution = UUID(uuidString: "00000000-0000-4000-8000-000000000102")!
        static let cutExtrusion = UUID(uuidString: "00000000-0000-4000-8000-000000000103")!
        static let cutRevolution = UUID(uuidString: "00000000-0000-4000-8000-000000000104")!
        static let hole = UUID(uuidString: "00000000-0000-4000-8000-000000000105")!
        static let linearPattern = UUID(uuidString: "00000000-0000-4000-8000-000000000106")!
    }

    var effectiveFeatures: [FeatureStep] {
        if let featureHistory {
            return featureHistory
        }
        var steps: [FeatureStep] = []
        if let extrusion {
            steps.append(FeatureStep(id: LegacyStepID.baseExtrusion, kind: .bossExtrude, extrusion: extrusion))
        }
        if let revolution {
            steps.append(FeatureStep(id: LegacyStepID.baseRevolution, kind: .bossRevolve, revolution: revolution))
        }
        if let cutExtrusion {
            steps.append(FeatureStep(id: LegacyStepID.cutExtrusion, kind: .cutExtrude, extrusion: cutExtrusion))
        }
        if let cutRevolution {
            steps.append(
                FeatureStep(
                    id: LegacyStepID.cutRevolution,
                    kind: .cutRevolve,
                    revolution: RevolutionFeature(
                        sourceEntityID: cutRevolution.sourceEntityID,
                        axis: cutRevolution.axis,
                        parameters: cutRevolution.parameters
                    )
                )
            )
        }
        if let hole {
            steps.append(FeatureStep(id: LegacyStepID.hole, kind: .holeWizard, hole: hole))
        }
        if let linearPattern {
            steps.append(FeatureStep(id: LegacyStepID.linearPattern, kind: .linearPattern, linearPattern: linearPattern))
        }
        for step in additionalFeatures ?? [] {
            if let ext = step.extrusion {
                steps.append(FeatureStep(id: step.id, kind: step.isCut ? .cutExtrude : .bossExtrude, extrusion: ext))
            } else if let rev = step.revolution {
                steps.append(FeatureStep(id: step.id, kind: step.isCut ? .cutRevolve : .bossRevolve, revolution: rev))
            }
        }
        return steps
    }

    mutating func sanitizeLegacySupports() {
        sketchSupport = sketchSupport?.sanitizedIfNeeded()
        if var sketches = storedSketches {
            for index in sketches.indices {
                sketches[index].support = sketches[index].support?.sanitizedIfNeeded()
            }
            storedSketches = sketches
        }
        if var h = hole {
            h.support = h.support.sanitizedIfNeeded()
            hole = h
        }
        if var history = featureHistory {
            for index in history.indices {
                if var stepHole = history[index].hole {
                    stepHole.support = stepHole.support.sanitizedIfNeeded()
                    history[index].hole = stepHole
                }
            }
            featureHistory = history
        }
    }

    var sketches: [StoredSketch] {
        var result = storedSketches ?? []
        if let plane = sketchPlane {
            result.append(StoredSketch(id:activeSketchID ?? UUID(uuidString:"00000000-0000-0000-0000-000000000001")!,plane:plane,entities:entities,links:sketchLinks,dimensions:sketchDimensions,support:sketchSupport,supportRef:sketchSupportRef))
        }
        return result
    }

    func sketch(containing id: UUID) -> StoredSketch? {
        sketches.first { $0.entities.contains { $0.id == id } }
    }

    func isSketchVisible(_ id:UUID) -> Bool {
        if let value=sketchVisibility?[id.uuidString] { return value }
        let legacySources=[extrusion?.sourceEntityID,revolution?.sourceEntityID,cutExtrusion?.sourceEntityID,cutRevolution?.sourceEntityID].compactMap { $0 } + (additionalFeatures ?? []).map(\.sourceEntityID)
        let historySources = (featureHistory ?? []).compactMap(\.sketchID)
        let sources = Set(legacySources + historySources)
        return !(sketches.first { $0.id == id }?.entities.contains { sources.contains($0.id) } ?? false)
    }

    mutating func setSketchVisible(_ id:UUID,_ visible:Bool) {
        guard sketches.contains(where:{ $0.id == id }) else { return }
        if sketchVisibility == nil { sketchVisibility=[:] }
        sketchVisibility?[id.uuidString]=visible
    }

    mutating func setBodyVisible(_ visible:Bool) { bodyVisible=visible }

    mutating func setProfileFeature(extrusion newExtrusion:ExtrusionFeature?=nil,revolution newRevolution:RevolutionFeature?=nil,isCut:Bool,stepID:UUID?=nil) {
        let source=newExtrusion?.sourceEntityID ?? newRevolution!.sourceEntityID
        if let index=additionalFeatures?.firstIndex(where: { $0.sourceEntityID == source && $0.isCut == isCut }) {
            additionalFeatures?[index].extrusion=newExtrusion; additionalFeatures?[index].revolution=newRevolution
        } else if !isCut && (extrusion == nil && revolution == nil || extrusion?.sourceEntityID == source || revolution?.sourceEntityID == source) {
            extrusion=newExtrusion; revolution=newRevolution
        } else if isCut && (cutExtrusion?.sourceEntityID == source || cutRevolution?.sourceEntityID == source || cutExtrusion == nil && cutRevolution == nil && hole == nil && linearPattern == nil && (additionalFeatures ?? []).isEmpty) {
            cutExtrusion=newExtrusion
            cutRevolution=newRevolution.map { CutRevolutionFeature(sourceEntityID:$0.sourceEntityID,axis:$0.axis,parameters:$0.parameters) }
        } else {
            if additionalFeatures == nil { additionalFeatures=[] }
            additionalFeatures?.append(ProfileFeatureStep(id:stepID ?? UUID(),extrusion:newExtrusion,revolution:newRevolution,isCut:isCut))
        }
        if featureHistory != nil {
            let kind: FeatureStep.Kind = {
                if newExtrusion != nil { return isCut ? .cutExtrude : .bossExtrude }
                return isCut ? .cutRevolve : .bossRevolve
            }()
            if let stepID, let idx = featureHistory?.firstIndex(where: { $0.id == stepID }) {
                featureHistory?[idx].kind = kind
                featureHistory?[idx].extrusion = newExtrusion
                featureHistory?[idx].revolution = newRevolution
            } else if let idx = featureHistory?.firstIndex(where: { $0.sketchID == source && $0.isCut == isCut }) {
                featureHistory?[idx].kind = kind
                featureHistory?[idx].extrusion = newExtrusion
                featureHistory?[idx].revolution = newRevolution
            } else {
                featureHistory?.append(FeatureStep(id: stepID ?? UUID(), kind: kind, extrusion: newExtrusion, revolution: newRevolution))
            }
        }
    }

    mutating func createSketch(on plane: ReferencePlane, support: SketchSupport? = nil, supportRef: PersistentFaceRef? = nil) {
        storedSketches = sketches
        activeSketchID = UUID()
        sketchPlane = plane
        sketchSupport = support
        sketchSupportRef = supportRef
        entities = []
        sketchLinks = nil
        sketchDimensions = nil
    }

    mutating func activateSketch(_ id: UUID) {
        guard let target = sketches.first(where: { $0.id == id }) else { return }
        storedSketches = sketches.filter { $0.id != id }
        activeSketchID = target.id
        sketchPlane = target.plane
        sketchSupport = target.support
        sketchSupportRef = target.supportRef
        entities = target.entities
        sketchLinks = target.links
        sketchDimensions = target.dimensions
    }
}

struct ExtrusionFeature: Codable, Equatable {
    var sourceEntityID: UUID
    var depth: Double
    var parameters: ExtrusionParameters? = nil
}

enum RevolutionAxis: String, CaseIterable, Codable, Identifiable {
    case horizontal = "水平轴"
    case vertical = "竖直轴"

    var id: String { rawValue }
}

struct RevolutionFeature: Codable, Equatable {
    var sourceEntityID: UUID
    var axis: RevolutionAxis
    var parameters: RevolutionParameters? = nil
}

struct CutRevolutionFeature: Codable, Equatable {
    var sourceEntityID: UUID
    var axis: RevolutionAxis
    var parameters: RevolutionParameters? = nil
}

enum LinearPatternAxis: String, CaseIterable, Codable, Identifiable {
    case x = "X 方向"
    case y = "Y 方向"
    case z = "Z 方向"

    var id: String { rawValue }
}

struct LinearPatternFeature: Codable, Equatable {
    var instanceCount: Int
    var spacing: Double
    var axis: LinearPatternAxis
    var parameters: LinearPatternParameters? = nil
}

struct CADPoint3D: Codable, Equatable, Hashable {
    var x: Double
    var y: Double
    var z: Double
}

struct CADTriangle: Equatable {
    var a: CADPoint3D
    var b: CADPoint3D
    var c: CADPoint3D
    var normals: [CADPoint3D]? = nil
    var faceID: Int? = nil
}

struct ExtrusionMesh {
    var triangles: [CADTriangle]
    var edges: [(CADPoint3D, CADPoint3D)]
    var volume: Double
    var topologyVertices:[CADPoint3D]? = nil
    var edgeIDs:[UInt32]? = nil
}

enum SketchTextLayout {
    static func boundingSize(content: String?, textSize: Double?) -> CGSize {
        let displayText = (content?.isEmpty == false) ? content! : "草图文本"
        let targetHeight = CGFloat(max(1e-4, textSize ?? 0.25))
        let referenceFontSize: CGFloat = 100.0
        let font = CTFontCreateUIFontForLanguage(.system, referenceFontSize, nil)
            ?? CTFontCreateWithName("HelveticaNeue" as CFString, referenceFontSize, nil)
        let attrs = [kCTFontAttributeName: font] as CFDictionary
        let attrString = CFAttributedStringCreate(kCFAllocatorDefault, displayText as CFString, attrs)
        let fallbackWidth = displayText.unicodeScalars.reduce(CGFloat(0)) { partial, scalar in
            let isWide = scalar.value >= 0x1100
            return partial + targetHeight * (isWide ? 1.0 : 0.6)
        }
        guard let attrString else {
            return CGSize(width: max(targetHeight * 0.6, fallbackWidth), height: targetHeight)
        }
        let line = CTLineCreateWithAttributedString(attrString)
        var ascent: CGFloat = 0
        var descent: CGFloat = 0
        var leading: CGFloat = 0
        let typographicWidth = CGFloat(CTLineGetTypographicBounds(line, &ascent, &descent, &leading))
        let glyphBounds = CTLineGetBoundsWithOptions(line, .useGlyphPathBounds)
        let rawWidth = max(typographicWidth, glyphBounds.width)
        let rawHeight = max(ascent + descent, glyphBounds.height, referenceFontSize)
        let scale = targetHeight / referenceFontSize
        let width = rawWidth > 1e-4 ? rawWidth * scale : max(targetHeight * 0.6, fallbackWidth)
        let height = rawHeight > 1e-4 ? rawHeight * scale : targetHeight
        return CGSize(width: width, height: height)
    }

    static func boundingRect(for entity: SketchEntity) -> CGRect {
        let size = boundingSize(content: entity.textContent, textSize: entity.textSize)
        return CGRect(x: entity.start.x, y: entity.start.y, width: size.width, height: size.height)
    }
}

/// Sketch-space picking; tolerance is converted from logical screen points by the caller.
enum SketchPicking {
    struct Hit {
        var point: CGPoint
        var entityID: UUID?
    }

    static func hit(
        _ cursor: CGPoint,
        entities: [SketchEntity],
        tolerance: CGFloat,
        revealedCircleCenters: Set<UUID> = []
    ) -> Hit? {
        func distance(_ point: CGPoint) -> CGFloat { hypot(point.x-cursor.x, point.y-cursor.y) }
        var points: [Hit] = [Hit(point: .zero, entityID: nil)]
        var edges: [Hit] = []
        var lineSegments: [(CGPoint,CGPoint,UUID,Bool)] = []
        for entity in entities {
            var vertices: [CGPoint] = []
            var segments: [(CGPoint, CGPoint)] = []
            switch entity.tool {
            case .line:
                vertices = [entity.start, entity.end]
                segments = [(entity.start, entity.end)]
            case .rectangle:
                vertices = entity.rectangleVertices
            case .polygon:
                vertices = entity.polygonVertices
                if entity.polygonCircleMode != nil { points.append(Hit(point: entity.start, entityID: entity.id)) }
            case .ellipse:
                vertices=[entity.start,entity.end,entity.ellipseMinorEnd ?? entity.start]
                let boundary=SketchEllipseGeometry.boundary(entity)
                segments=boundary.indices.map { (boundary[$0],boundary[($0+1)%boundary.count]) }
            case .slot:
                let boundary = SketchSlotGeometry.boundary(entity)
                vertices = [entity.start,entity.end] + (entity.slotArcCenter.map { [$0] } ?? [])
                segments = boundary.indices.map { (boundary[$0],boundary[($0+1)%boundary.count]) }
            case .arc:
                vertices = [entity.start,entity.end,entity.arcEndPoint]
                let angle = atan2(cursor.y-entity.start.y,cursor.x-entity.start.x)
                if entity.arcContains(angle: angle) {
                    edges.append(Hit(point: CGPoint(x: entity.start.x+entity.arcRadius*cos(angle),y: entity.start.y+entity.arcRadius*sin(angle)),entityID: entity.id))
                }
                let arcPoints=entity.arcPoints
                segments=arcPoints.indices.dropLast().map { (arcPoints[$0],arcPoints[$0+1]) }
            case .circle:
                let radius = hypot(entity.end.x-entity.start.x, entity.end.y-entity.start.y)
                vertices = [CGPoint(x: entity.start.x+radius, y: entity.start.y), CGPoint(x: entity.start.x-radius, y: entity.start.y), CGPoint(x: entity.start.x, y: entity.start.y+radius), CGPoint(x: entity.start.x, y: entity.start.y-radius)]
                if revealedCircleCenters.contains(entity.id) { vertices.insert(entity.start, at: 0) }
                segments=(0..<64).map { index in
                    let a=CGFloat(index)*2 * .pi/64,b=CGFloat(index+1)*2 * .pi/64
                    return (CGPoint(x:entity.start.x+radius*cos(a),y:entity.start.y+radius*sin(a)),CGPoint(x:entity.start.x+radius*cos(b),y:entity.start.y+radius*sin(b)))
                }
                let length = distance(entity.start)
                if length > 0 {
                    edges.append(Hit(point: CGPoint(x: entity.start.x+(cursor.x-entity.start.x)*radius/length, y: entity.start.y+(cursor.y-entity.start.y)*radius/length), entityID: entity.id))
                }
            case .point:
                vertices = [entity.start]
            case .spline:
                let control=entity.splinePoints ?? [entity.start,entity.end]
                vertices=control
                let sampled=SketchSplineGeometry.sample(control)
                segments=sampled.indices.dropLast().map { (sampled[$0],sampled[$0+1]) }
            case .text:
                vertices=[entity.start]
                let rect = SketchTextLayout.boundingRect(for: entity)
                let clampedX = min(max(cursor.x, rect.minX), rect.maxX)
                let clampedY = min(max(cursor.y, rect.minY), rect.maxY)
                edges.append(Hit(point: CGPoint(x: clampedX, y: clampedY), entityID: entity.id))
            case .select: continue
            }
            if entity.tool == .rectangle || entity.tool == .polygon {
                segments = vertices.indices.map { (vertices[$0], vertices[($0+1)%vertices.count]) }
            }
            points += vertices.map { Hit(point: $0, entityID: entity.id) }
            for (a, b) in segments {
                lineSegments.append((a,b,entity.id,entity.tool == .line && entity.isInfinite == true))
                points.append(Hit(point: CGPoint(x: (a.x+b.x)/2, y: (a.y+b.y)/2), entityID: entity.id))
                let dx = b.x-a.x, dy = b.y-a.y
                let squared = dx*dx+dy*dy
                guard squared > 0 else { continue }
                let projection = ((cursor.x-a.x)*dx+(cursor.y-a.y)*dy)/squared
                let t = entity.tool == .line && entity.isInfinite == true ? projection : max(0,min(1,projection))
                edges.append(Hit(point: CGPoint(x: a.x+t*dx, y: a.y+t*dy), entityID: entity.id))
            }
        }
        // Add intersections from distinct entities as exact snap candidates. Infinite
        // lines remain unbounded; all other edges are clipped to their finite segment.
        if lineSegments.count <= 8000 {
            var comparisons=0
            for i in lineSegments.indices {
                if comparisons >= 250_000 { break }
                let first=lineSegments[i]
                for j in lineSegments.indices where j > i {
                    comparisons += 1
                    if comparisons > 250_000 { break }
                    let second=lineSegments[j]
                    guard first.2 != second.2 else { continue }
                    let r=CGPoint(x:first.1.x-first.0.x,y:first.1.y-first.0.y)
                    let s=CGPoint(x:second.1.x-second.0.x,y:second.1.y-second.0.y)
                    let determinant=r.x*s.y-r.y*s.x
                    guard abs(determinant)>1e-12 else { continue }
                    let q=CGPoint(x:second.0.x-first.0.x,y:second.0.y-first.0.y)
                    let t=(q.x*s.y-q.y*s.x)/determinant
                    let u=(q.x*r.y-q.y*r.x)/determinant
                    guard (first.3 || (t >= -1e-10 && t <= 1+1e-10)),
                          (second.3 || (u >= -1e-10 && u <= 1+1e-10)) else { continue }
                    points.append(Hit(point:CGPoint(x:first.0.x+t*r.x,y:first.0.y+t*r.y),entityID:first.2))
                }
            }
        }
        // Prefer exact vertices, centers and midpoints over projections onto edges.
        for candidates in [points, edges] {
            if let nearest = candidates.filter({ distance($0.point) <= tolerance }).min(by: {
                let delta = distance($0.point)-distance($1.point)
                if abs(delta) < 1e-10 { return $0.entityID != nil && $1.entityID == nil }
                return delta < 0
            }) {
                if nearest.entityID == nil,
                   let edge = edges.filter({ distance($0.point) <= distance(nearest.point)+1e-10 }).min(by: { distance($0.point) < distance($1.point) }) {
                    return Hit(point: nearest.point,entityID: edge.entityID)
                }
                return nearest
            }
        }
        return nil
    }
}


enum FeatureEndCondition: String, CaseIterable, Codable, Identifiable {
    case blind = "给定深度"
    case midplane = "两侧对称"
    case throughAll = "完全贯穿"
    var id: String { rawValue }
}

struct ExtrusionParameters: Codable, Equatable {
    var endCondition: FeatureEndCondition = .blind
    var reversed = false
    var startOffset = 0.0
    var secondDirection = false
    var secondDepth = 1.0
    var thinWall = false
    var wallThickness = 0.1
    var capEnds = false
    var capThickness = 0.1
    /// Legacy cuts start at the end of the base, while face sketches start at their support.
    var fromBaseEnd = false
    var isValid: Bool {
        startOffset.isFinite && secondDepth.isFinite && secondDepth > 0 &&
        wallThickness.isFinite && wallThickness > 0 && (!capEnds || (capThickness.isFinite && capThickness > 0)) &&
        !(endCondition != .blind && secondDirection)
    }
}

struct RevolutionParameters: Codable, Equatable {
    var angle = 360.0
    var reversed = false
    var secondDirection = false
    var secondAngle = 90.0
    var isValid: Bool {
        angle.isFinite && angle > 0 && angle <= 360 && secondAngle.isFinite && secondAngle > 0 &&
        (!secondDirection || angle+secondAngle <= 360)
    }
}

enum HoleType: String, CaseIterable, Codable, Identifiable {
    case simple = "直孔"
    case counterbore = "柱形沉头孔"
    case countersink = "锥形沉头孔"
    var id: String { rawValue }
}

struct HoleFeature: Codable, Equatable {
    var support: SketchSupport
    var positions: [CGPoint]
    var type: HoleType = .simple
    var diameter = 0.4
    var depth = 1.0
    var throughAll = true
    var reversed = true
    var headDiameter = 0.8
    var headDepth = 0.2
    var countersinkAngle = 90.0
    var supportRef: PersistentFaceRef? = nil
    var isValid: Bool {
        !positions.isEmpty && positions.allSatisfy { $0.x.isFinite && $0.y.isFinite } &&
        diameter.isFinite && diameter > 0 && depth.isFinite && depth > 0 &&
        (type == .simple || (headDiameter.isFinite && headDiameter > diameter && headDepth.isFinite && headDepth > 0 &&
         countersinkAngle.isFinite && countersinkAngle > 0 && countersinkAngle < 180))
    }
}


struct LinearPatternParameters: Codable, Equatable {
    var reversed = false
    var secondDirection = false
    var secondAxis: LinearPatternAxis = .y
    var secondCount = 2
    var secondSpacing = 1.0
    var secondReversed = false
    func isValid(primaryAxis:LinearPatternAxis,primaryCount:Int) -> Bool {
        !secondDirection || (secondAxis != primaryAxis && secondCount>=2 && secondCount<=50 &&
                            primaryCount*secondCount<=250 && secondSpacing.isFinite && secondSpacing>0)
    }
}
