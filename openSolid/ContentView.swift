import SwiftUI
import Observation
import UniformTypeIdentifiers
import AppKit

private enum CADTheme {
    static let chrome = Color(red: 0.18, green: 0.19, blue: 0.21)
    static let chromeRaised = Color(red: 0.23, green: 0.24, blue: 0.26)
    static let chromeSelected = Color(red: 0.31, green: 0.33, blue: 0.36)
    static let divider = Color.white.opacity(0.12)
    static let accent = Color(red: 0.20, green: 0.56, blue: 0.88)
    static let treeText = Color.primary.opacity(0.85)
    static let sidebarWidth: CGFloat = 244
    static let taskTabWidth: CGFloat = 29
    static let ribbonHeight: CGFloat = 111
    static let studyHeight: CGFloat = 232
}

private enum CommandTab: String, CaseIterable, Identifiable {
    case features = "特征"
    case sketch = "草图"
    case sketchInk = "草图笔迹"
    case surfaces = "曲面"
    case markup = "注释"
    case evaluate = "评估"
    case mbd = "MBD 尺寸"
    case lifecycle = "生命周期与协作"
    case addons = "附加模块"
    case sheetMetal = "钣金"
    case structureSystem = "结构系统"
    case weldments = "焊件"
    case moldTools = "模具工具"
    case meshModeling = "网格建模"
    case dataMigration = "数据迁移"
    case directEditing = "直接编辑"
    case renderTools = "渲染工具"
    case analysisPreparation = "分析准备"
    case commandPredictor = "命令预测器"

    var id: String { rawValue }
}

private enum ManagerTab: String, CaseIterable, Identifiable {
    case featureTree = "特征树"
    case property = "属性管理器"
    case configuration = "配置"
    case display = "显示"

    var id: String { rawValue }
    var symbol: String {
        switch self {
        case .featureTree: "cube.transparent"
        case .property: "list.bullet.rectangle"
        case .configuration: "point.3.connected.trianglepath.dotted"
        case .display: "paintpalette"
        }
    }
}

private struct ToolbarAction: Identifiable {
    let symbol: String
    let title: String
    var id: String { symbol }
}

private struct TreeRow: Identifiable {
    let title: String
    let symbol: String
    var entityID: UUID? = nil
    var isSketchRoot = false
    var sketchID: UUID? = nil
    var featureStepID: UUID? = nil
    var importedBodyID: UUID? = nil
    var isSuppressed = false
    var isHidden = false
    var errorMessage: String? = nil
    var warningMessage: String? = nil
    var id: String {
        if let featureStepID { return "step-\(featureStepID.uuidString)" }
        if let importedBodyID { return "import-\(importedBodyID.uuidString)" }
        if let sketchID { return "sketch-\(sketchID.uuidString)" }
        if let entityID { return "entity-\(entityID.uuidString)" }
        return title
    }
}

private enum WorkspaceSelectionItem: Hashable {
    case sketchEntity(UUID)
    case sketchPoint(SketchPointReference)
    case solidFace(Int)
    case solidEdge(Int)
    case solidVertex(Int)

    var sketchEntityID: UUID? {
        switch self {
        case .sketchEntity(let id): return id
        case .sketchPoint(let point): return point.entityID
        default: return nil
        }
    }

    var dimensionReference: SketchDimensionReference? {
        switch self {
        case .sketchEntity(let id):
            return SketchDimensionReference(entityID: id)
        case .sketchPoint(let point):
            return SketchDimensionReference(entityID: point.entityID, point: point.position)
        default:
            return nil
        }
    }
}

private struct SketchRelationOption: Identifiable {
    let kind: SketchLink.Kind
    let label: String
    let link: SketchLink
    var id: String {
        "\(kind.rawValue)-\(link.first.entityID)-\(link.first.position.rawValue)-\(link.second.entityID)-\(link.second.position.rawValue)"
    }
}

@MainActor
@Observable
private final class WorkspaceModel {
    var commandTab: CommandTab = .features
    var visibleCommandTabs: [CommandTab] = [.features, .sketch, .sketchInk, .surfaces, .markup, .evaluate, .mbd, .lifecycle, .dataMigration, .addons]
    var managerTab: ManagerTab = .featureTree
    var isChoosingPlane = false
    var selectedPlane: ReferencePlane?
    var highlightedPlane: ReferencePlane?
    var isEditingSketch = false
    var isEditingHoleWizard = false
    var holeDraft: HoleFeature?
    var holePositionsTab = false
    var viewportSize = CGSize(width:1000,height:700)
    var isCreatingHole = false
    var isMotionStudy = false
    var isTaskPaneOpen = false
    var showOrigin = true
    var displayStyle: ViewportDisplayStyle = .shaded
    var selectedTreeItem = "原点"
    var featurePreviewStepID=UUID()
    var selectedNormalSketchID: UUID?
    var selectedSolidFace: SketchSupport?
    var selectedSolidFaceID:Int?
    var selectedSolidSupportRef: PersistentFaceRef?
    var editingFeatureStepID: UUID?
    var isShowingExchangeAlert = false
    var exchangeAlertTitle = ""
    var exchangeAlertMessage = ""
    @ObservationIgnored private var cachedEvalDocument: CADDocument?
    @ObservationIgnored private var cachedEvalOutcome: HistoryEvaluationOutcome?
    var selectionItems: [WorkspaceSelectionItem] = []
    var isPickingRevolutionAxis = false
    var studyProgress = 0.0
    var sidebarWidth = CADTheme.sidebarWidth
    // Window-local: keep the auxiliary tree open when switching property sessions.
    var isAuxiliaryFeatureTreeExpanded = false
    var studyHeight = CADTheme.studyHeight
    var camera = ViewportCamera()
    var document = CADDocument()
    var sketchTool: SketchTool = .select {
        didSet {
            if sketchTool != .select {
                sketchCornerMode = nil
                cornerFirstEntityID = nil
                cornerFirstClickPoint = nil
            }
        }
    }
    var sketchTextContent = "草图文本"
    var sketchTextSize = 0.25
    var sketchLineMethod: SketchLineMethod = .segment
    var sketchForConstruction = false
    var sketchInfiniteLength = false
    var sketchArcMethod: SketchArcMethod = .center
    var sketchSlotMethod: SketchSlotMethod = .straight
    var sketchCircleMethod: SketchCircleMethod = .center
    var sketchRectangleMethod: SketchRectangleMethod = .corner
    var selectedEntityID: UUID?
    var relationTargetID: UUID?
    var relationAxisEntityID: UUID?
    var relationFirstPoint: SketchPointReference.Position = .start
    var relationSecondPoint: SketchPointReference.Position = .start
    var sketchSelectionPoint = CGPoint.zero
    var isEditingDimension = false
    var dimensionIsAngle = false
    var dimensionSelections: [SketchDimensionReference] = []
    var dimensionDraft: SketchDimensionConstraint?
    var dimensionEditorPoint = CGPoint.zero
    var dimensionEditorActive = false
    var isManagingRelations = false
    var sketchDimensionAxis: SketchDimensionAxis = .horizontal
    var sketchDimensionValue = 1.0
    var sketchOffsetDistance: Double = 0.2
    var sketchPolygonSideCount = 6
    var sketchPolygonCircleMode: SketchPolygonCircleMode = .inscribed
    var sketchPatternCount = 3
    var sketchPatternSpacing: Double = 0.5
    var sketchPatternAlongY = false
    var sketchCornerMode: String?
    var sketchCornerSize = 0.2
    var cornerFirstEntityID: UUID?
    var cornerFirstClickPoint: CGPoint?
    var pendingSketchBeforeCreation: CADDocument?
    var pendingSketchUndoCount = 0
    var undoStack: [CADDocument] = []
    var redoStack: [CADDocument] = []
    var documentURL: URL?
    var notice: String?
    var isEditingExtrusion = false
    var isEditingRevolution = false
    var isEditingCutExtrusion = false
    var isEditingCutRevolution = false
    var isEditingLinearPattern = false
    var extrusionSourceID: UUID?
    var extrusionDepth = 1.0
    var extrusionParameters = ExtrusionParameters()
    var revolutionSourceID: UUID?
    var revolutionAxis: RevolutionAxis = .vertical
    var revolutionParameters = RevolutionParameters()
    var cutExtrusionSourceID: UUID?
    var cutExtrusionDepth = 1.0
    var cutExtrusionParameters = ExtrusionParameters(reversed:true,fromBaseEnd:true)
    var cutRevolutionSourceID: UUID?
    var cutRevolutionAxis: RevolutionAxis = .vertical
    var cutRevolutionParameters = RevolutionParameters()
    var patternInstanceCount = 3
    var showFeaturePreview = true
    var patternParameters = LinearPatternParameters()
    var patternSpacing = 5.0
    var patternAxis: LinearPatternAxis = .x

    init() {
        if let storedTabs = UserDefaults.standard.stringArray(forKey: "openSolid.visibleCommandTabs") {
            let restored = storedTabs.compactMap(CommandTab.init(rawValue:))
            if !restored.isEmpty { visibleCommandTabs = restored }
        }
        if let error = GeometryService.shared.availabilityError {
            notice = "几何内核不可用：\(error)"
        }
    }

    func startSketch() {
        if isEditingFeatureCommand { cancelCurrentTool() }
        pendingSketchBeforeCreation = document
        pendingSketchUndoCount = undoStack.count
        isCreatingHole = false
        commandTab = .sketch
        managerTab = .property
        sketchTool = .select
        sketchCornerMode = nil
        cornerFirstEntityID = nil
        cornerFirstClickPoint = nil
        selectedEntityID = nil
        isChoosingPlane = true
        isEditingSketch = false
        selectedPlane = nil
        highlightedPlane = nil
        if let face = selectedSolidFace, document.bodyVisible != false {
            let ref = selectedSolidSupportRef ?? faceRef(for: selectedSolidFaceID, in: document)
            select(.front, support: face, supportRef: ref)
            selectedSolidFace = nil
            selectedSolidFaceID = nil
            selectedSolidSupportRef = nil
        } else { camera.reset() }
    }

    func startHoleWizard(editingExisting: Bool = false) {
        guard editingExisting || canStartHoleWizard else { return }
        if editingExisting, let holeStep = document.effectiveFeatures.last(where: { $0.kind == .holeWizard }) {
            editFeatureStep(holeStep.id)
            return
        }
        let existingSupport: SketchSupport = {
            if let source = document.extrusion?.sourceEntityID ?? document.revolution?.sourceEntityID,
               let sketch = document.sketch(containing: source) {
                var s = sketch.support ?? SketchSupport.reference(sketch.plane)
                if let extrusion = document.extrusion {
                    let parameters = extrusion.parameters ?? ExtrusionParameters()
                    let distance = parameters.startOffset + (parameters.reversed ? -1 : 1) * (parameters.endCondition == .midplane ? extrusion.depth / 2 : extrusion.depth)
                    s.origin.x += s.normal.x * distance
                    s.origin.y += s.normal.y * distance
                    s.origin.z += s.normal.z * distance
                }
                return s
            }
            return .reference(.front)
        }()
        cancelCurrentTool()
        showFeaturePreview = true
        if editingExisting, let hole = document.hole {
            holeDraft = hole
        } else {
            holeDraft = HoleFeature(support: existingSupport, positions: [], reversed: !(document.extrusion?.parameters?.reversed ?? false))
        }
        isEditingHoleWizard = true
        holePositionsTab = false
        managerTab = .property
        commandTab = .features
        notice = "设置孔类型与尺寸，然后切换到位置，在实体平面上单击放置孔。"
    }

    func placeHole(at screen: CGPoint, in size: CGSize) {
        guard isEditingHoleWizard, holePositionsTab, var hole = holeDraft,
              let baseMesh = baseSolidMeshForHolePreview(),
              let support = camera.face(at: screen, in: size, mesh: baseMesh) else {
            notice = "请在实体平面上放置孔。"
            return
        }
        let pickedFaceID = camera.faceID(at: screen, in: size, mesh: baseMesh)
        let transform = camera.sketchTransform(plane: .front, support: support, in: size)
        guard abs(transform.a * transform.d - transform.b * transform.c) > 1e-5 else { return }
        let virtual = screen.applying(transform.inverted())
        let scale = max(min(size.width, size.height) * 0.39 * camera.zoom, 1)
        let point = CGPoint(x: (virtual.x - size.width / 2 - camera.pan.x) / scale, y: (size.height / 2 + camera.pan.y - virtual.y) / scale)
        if !hole.positions.isEmpty {
            let samePlane = abs(support.normal.x * hole.support.normal.x + support.normal.y * hole.support.normal.y + support.normal.z * hole.support.normal.z) > 1 - 1e-6 &&
                abs((support.origin.x - hole.support.origin.x) * hole.support.normal.x + (support.origin.y - hole.support.origin.y) * hole.support.normal.y + (support.origin.z - hole.support.origin.z) * hole.support.normal.z) < 1e-5
            guard samePlane else { notice = "同一孔特征的孔位置需位于同一平面。"; return }
            let world = CADPoint3D(x: support.origin.x + point.x * support.u.x + point.y * support.v.x, y: support.origin.y + point.x * support.u.y + point.y * support.v.y, z: support.origin.z + point.x * support.u.z + point.y * support.v.z)
            let local = hole.support.local(world)
            guard !hole.positions.contains(where: { hypot($0.x - local.x, $0.y - local.y) < 1e-6 }) else { return }
            hole.positions.append(local)
        } else {
            hole.support = support
            hole.supportRef = faceRef(for: pickedFaceID, in: document)
            hole.positions = [point]
            if !baseMesh.triangles.isEmpty {
                let points = baseMesh.triangles.flatMap { [$0.a, $0.b, $0.c] }
                let center = CADPoint3D(x: ((points.map(\.x).min() ?? 0) + (points.map(\.x).max() ?? 0)) / 2, y: ((points.map(\.y).min() ?? 0) + (points.map(\.y).max() ?? 0)) / 2, z: ((points.map(\.z).min() ?? 0) + (points.map(\.z).max() ?? 0)) / 2)
                hole.reversed = (center.x - support.origin.x) * support.normal.x + (center.y - support.origin.y) * support.normal.y + (center.z - support.origin.z) * support.normal.z < 0
            }
        }
        holeDraft = hole
    }

    private func baseSolidMeshForHolePreview() -> ExtrusionMesh? {
        if let editingFeatureStepID, document.featureHistory != nil {
            var docBeforeStep = document
            if let idx = docBeforeStep.featureHistory?.firstIndex(where: { $0.id == editingFeatureStepID }) {
                docBeforeStep.featureHistory = Array(docBeforeStep.featureHistory![..<idx])
                return try? GeometryService.shared.evaluateHistory(for: docBeforeStep).mesh
            }
        }
        return try? GeometryService.shared.buildExtrusion(document: document)
    }

    func holePositionValue(_ index: Int, x: Bool) -> Double {
        guard let hole = holeDraft, hole.positions.indices.contains(index) else { return 0 }
        return Double(x ? hole.positions[index].x : hole.positions[index].y)
    }

    func setHolePosition(_ index: Int, x: Bool, value: Double) {
        guard holeDraft?.positions.indices.contains(index) == true else { return }
        if x { holeDraft?.positions[index].x = CGFloat(value) } else { holeDraft?.positions[index].y = CGFloat(value) }
    }

    func finishHoleWizard() {
        guard isEditingHoleWizard, let hole = holeDraft, hole.isValid else {
            notice = "请设置有效尺寸并至少放置一个孔。"
            return
        }
        var candidate = document
        if let stepID = editingFeatureStepID {
            if candidate.featureHistory == nil {
                candidate.featureHistory = candidate.effectiveFeatures
            }
            if let idx = candidate.featureHistory?.firstIndex(where: { $0.id == stepID }) {
                candidate.featureHistory?[idx].hole = hole
            } else {
                candidate.featureHistory?.append(FeatureStep(id: stepID, kind: .holeWizard, hole: hole))
            }
            if candidate.hole != nil { candidate.hole = hole }
        } else if candidate.featureHistory != nil ||
                  candidate.hole != nil ||
                  candidate.cutExtrusion != nil ||
                  candidate.cutRevolution != nil ||
                  candidate.linearPattern != nil ||
                  (candidate.additionalFeatures?.isEmpty == false) {
            if candidate.featureHistory == nil {
                candidate.featureHistory = candidate.effectiveFeatures
            }
            candidate.featureHistory?.append(FeatureStep(kind: .holeWizard, hole: hole))
            if candidate.hole == nil { candidate.hole = hole }
        } else {
            candidate.hole = hole
        }
        let validated: CADDocument
        do {
            validated = try validateFeatureCommit(candidate).0
        } catch {
            notice = "孔向导未应用：\(error.localizedDescription)"
            return
        }
        if validated != document {
            recordDocumentEdit()
            document = validated
        }
        isEditingHoleWizard = false
        holeDraft = nil
        editingFeatureStepID = nil
        managerTab = .featureTree
        selectedTreeItem = "孔向导1"
        notice = "已创建 \(hole.positions.count) 个\(hole.type.rawValue)。"
    }

    func select(_ plane: ReferencePlane, support: SketchSupport? = nil, supportRef: PersistentFaceRef? = nil) {
        guard isChoosingPlane else { return }
        selectedPlane = plane
        highlightedPlane = plane
        isChoosingPlane = false
        isEditingSketch = true
        recordDocumentEdit()
        document.createSketch(on: plane, support: support, supportRef: supportRef)
        sketchTool = .select
        selectedTreeItem = plane.rawValue
        if let support { camera.align(to: support) } else { camera.align(to: plane) }
    }

    var canUndo: Bool { !undoStack.isEmpty }
    var canRedo: Bool { !redoStack.isEmpty }
    var hasSelectedSketchEntity: Bool { isEditingSketch && selectedSketchEntity != nil }
    var canEditDimension: Bool {
        isEditingSketch && !isEditingFeatureCommand
    }
    var hasSolidBody: Bool {
        !document.effectiveFeatures.filter { !$0.isSuppressed }.isEmpty ||
        (document.importedBodies ?? []).contains { $0.visible && $0.brepData != nil }
    }
    var canMeasureSelection: Bool { selectedSketchEntity != nil || hasSolidBody || !visibleImportedMeshBodies.isEmpty }
    var canShowMassProperties: Bool { hasSolidBody || !visibleImportedMeshBodies.isEmpty }
    var canTrimSelectedSketchEntity: Bool {
        guard isEditingSketch else { return false }
        guard let entity = selectedSketchEntity, entity.tool == .line,
              entity.isInfinite != true, entity.drivingSize == nil, !(entity.relations ?? []).contains(.fixed) else { return false }
        return document.entities.contains { $0.id != entity.id && ($0.tool == .line || $0.tool == .rectangle) }
    }
    func isProfileEntity(_ entity: SketchEntity, in entities: [SketchEntity]) -> Bool {
        guard entity.isConstruction != true else { return false }
        switch entity.tool {
        case .rectangle:
            let v = entity.rectangleVertices
            guard v.count == 4 else { return false }
            let e1 = hypot(v[1].x - v[0].x, v[1].y - v[0].y)
            let e2 = hypot(v[3].x - v[0].x, v[3].y - v[0].y)
            let cross = abs((v[1].x - v[0].x) * (v[3].y - v[0].y) - (v[1].y - v[0].y) * (v[3].x - v[0].x))
            return e1 > 0.005 && e2 > 0.005 && cross > 1e-5
        case .circle:
            return hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y) > 0.005
        case .ellipse:
            let major = hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
            let minor = SketchEllipseGeometry.minorRadius(entity)
            return major > 0.005 && minor > 0.005
        case .slot:
            guard (entity.slotWidth ?? 0) > 0.005 else { return false }
            if let center = entity.slotArcCenter, let sweep = entity.slotArcSweepRadians {
                return abs(sweep) > 1e-4 && hypot(entity.start.x - center.x, entity.start.y - center.y) > (entity.slotWidth ?? 0) / 2
            }
            return hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y) > 0.005
        case .polygon:
            if entity.polygonCircleMode != nil { return hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y) > 0.005 }
            return abs(entity.end.x - entity.start.x) > 0.005 && abs(entity.end.y - entity.start.y) > 0.005
        case .line, .arc:
            guard entity.isInfinite != true else { return false }
            if case .success = SketchLoopValidator.contour(seedEntityID: entity.id, in: entities) {
                return true
            }
            return false
        case .point, .spline, .text, .select:
            return false
        }
    }
    var extrudableSketchEntity: SketchEntity? {
        if let selectedEntityID,
           let selected = document.entities.first(where: { $0.id == selectedEntityID }),
           selected.isConstruction != true {
            if [.rectangle, .circle, .polygon, .slot, .ellipse].contains(selected.tool) { return selected }
            if (selected.tool == .line && selected.isInfinite != true) || selected.tool == .arc { return selected }
        }
        return document.entities.last(where: { isProfileEntity($0, in: document.entities) })
    }
    var canExtrude: Bool {
        guard let entity = extrudableSketchEntity else { return false }
        return isProfileEntity(entity, in: document.entities)
    }
    var canRevolve: Bool {
        guard let entity = extrudableSketchEntity, isProfileEntity(entity, in: document.entities) else { return false }
        return supportsRevolution(entity, around: .vertical) || supportsRevolution(entity, around: .horizontal)
    }
    func excludedBaseProfileEntityIDs(forCut isCut: Bool = true) -> Set<UUID> {
        guard isCut, let baseSourceID = document.extrusion?.sourceEntityID ?? document.revolution?.sourceEntityID else {
            return []
        }
        if let sketch = document.sketch(containing: baseSourceID),
           let entity = sketch.entities.first(where: { $0.id == baseSourceID }),
           (entity.tool == .line || entity.tool == .arc),
           case .success(let contour) = SketchLoopValidator.contour(seedEntityID: baseSourceID, in: sketch.entities) {
            return contour.entityIDs
        }
        return [baseSourceID]
    }
    var cuttableSketchEntity: SketchEntity? {
        let excluded = excludedBaseProfileEntityIDs()
        if let selectedEntityID,
           !excluded.contains(selectedEntityID),
           let selected = document.entities.first(where: { $0.id == selectedEntityID }),
           selected.isConstruction != true {
            if [.rectangle, .circle, .polygon, .slot, .ellipse].contains(selected.tool) { return selected }
            if (selected.tool == .line && selected.isInfinite != true) || selected.tool == .arc { return selected }
        }
        return document.entities.last(where: { !excluded.contains($0.id) && isProfileEntity($0, in: document.entities) })
    }
    var activeSketchMatchesBase: Bool {
        guard let source = document.extrusion?.sourceEntityID, let sketch = document.sketch(containing: source) else { return false }
        return sketch.plane == document.sketchPlane && sketch.support == document.sketchSupport
    }
    var canCutExtrude: Bool {
        guard hasSolidBody, let entity = cuttableSketchEntity else { return false }
        return isProfileEntity(entity, in: document.entities)
    }
    var canCutRevolve: Bool {
        guard hasSolidBody, let entity = cuttableSketchEntity, isProfileEntity(entity, in: document.entities) else { return false }
        return supportsRevolution(entity, around: .vertical) || supportsRevolution(entity, around: .horizontal)
    }
    var canStartHoleWizard: Bool { hasSolidBody }
    var canLinearPattern: Bool { hasSolidBody }
    var canFinishLinearPattern: Bool {
        patternInstanceCount >= 2 && patternInstanceCount <= 50 && patternSpacing.isFinite && patternSpacing > 0 && patternParameters.isValid(primaryAxis: patternAxis, primaryCount: patternInstanceCount)
    }
    var featureParametersValid: Bool {
        if isEditingHoleWizard { return holeDraft?.isValid == true }
        if isEditingLinearPattern { return canFinishLinearPattern }
        if isEditingExtrusion { return extrusionSourceID != nil && extrusionDepth.isFinite && extrusionDepth > 0 && extrusionParameters.isValid }
        if isEditingCutExtrusion { return cutExtrusionSourceID != nil && cutExtrusionDepth.isFinite && cutExtrusionDepth > 0 && cutExtrusionParameters.isValid }
        if isEditingRevolution { return revolutionSourceID != nil && revolutionParameters.isValid }
        if isEditingCutRevolution { return cutRevolutionSourceID != nil && cutRevolutionParameters.isValid }
        return true
    }
    var isEditingFeatureCommand: Bool {
        isEditingExtrusion || isEditingRevolution || isEditingCutExtrusion || isEditingCutRevolution || isEditingLinearPattern || isEditingHoleWizard
    }
    var visibleImportedMeshBodies: [ExtrusionMesh] {
        (document.importedBodies ?? [])
            .filter { $0.visible && $0.brepData == nil }
            .compactMap { $0.meshData?.toExtrusionMesh() }
    }
    var visibleBRepMesh: ExtrusionMesh? {
        if document.bodyVisible == false {
            let hasVisibleBreps = (document.importedBodies ?? []).contains { $0.visible && $0.brepData != nil }
            guard hasVisibleBreps else { return nil }
            var brepOnly = document
            brepOnly.featureHistory = []
            brepOnly.extrusion = nil
            brepOnly.revolution = nil
            brepOnly.cutExtrusion = nil
            brepOnly.cutRevolution = nil
            brepOnly.hole = nil
            brepOnly.linearPattern = nil
            brepOnly.additionalFeatures = nil
            return try? GeometryService.shared.evaluateHistory(for: brepOnly).mesh
        }
        return extrusionMesh
    }
    var visibleBodyMesh: ExtrusionMesh? { visibleBRepMesh }
    var allVisibleMeshes: [ExtrusionMesh] {
        var result: [ExtrusionMesh] = []
        if let body = visibleBRepMesh { result.append(body) }
        result.append(contentsOf: visibleImportedMeshBodies)
        return result
    }
    var shouldShowSketchInViewport: Bool {
        isEditingSketch || (!isEditingFeatureCommand && document.effectiveFeatures.isEmpty && !document.entities.isEmpty)
    }

    func historyOutcome(for doc: CADDocument) -> HistoryEvaluationOutcome? {
        if let cachedEvalDocument, cachedEvalDocument == doc {
            return cachedEvalOutcome
        }
        let outcome = try? GeometryService.shared.evaluateHistory(for: doc)
        cachedEvalDocument = doc
        cachedEvalOutcome = outcome
        return outcome
    }

    func faceRef(for faceID: Int?, in doc: CADDocument) -> PersistentFaceRef? {
        guard let faceID,
              let outcome = historyOutcome(for: doc),
              let descriptor = outcome.faceDescriptors.first(where: { Int($0.faceID) == faceID }),
              descriptor.isPlanar,
              descriptor.role != .unknown else { return nil }
        return PersistentFaceRef(
            featureID: descriptor.featureID,
            role: descriptor.role,
            subIndex: descriptor.subIndex,
            expectedNormal: descriptor.normal,
            expectedCentroid: descriptor.centroid,
            expectedArea: descriptor.area
        )
    }

    func supportStatus(for sketchID: UUID) -> SupportResolutionStatus? {
        historyOutcome(for: document)?.supportStatuses[sketchID]
    }

    func diagnostic(for stepID: UUID) -> FeatureBuildDiagnostic? {
        historyOutcome(for: document)?.diagnostics.first(where: { $0.featureID == stepID })
    }

    private func buildFeatureStepForPreview(kind: FeatureStep.Kind) -> FeatureStep? {
        switch kind {
        case .bossExtrude:
            guard let id = extrusionSourceID else { return nil }
            return FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: id, depth: extrusionDepth, parameters: extrusionParameters))
        case .bossRevolve:
            guard let id = revolutionSourceID else { return nil }
            return FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .bossRevolve, revolution: RevolutionFeature(sourceEntityID: id, axis: revolutionAxis, parameters: revolutionParameters))
        case .cutExtrude:
            guard let id = cutExtrusionSourceID else { return nil }
            return FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .cutExtrude, extrusion: ExtrusionFeature(sourceEntityID: id, depth: cutExtrusionDepth, parameters: cutExtrusionParameters))
        case .cutRevolve:
            guard let id = cutRevolutionSourceID else { return nil }
            return FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .cutRevolve, revolution: RevolutionFeature(sourceEntityID: id, axis: cutRevolutionAxis, parameters: cutRevolutionParameters))
        case .holeWizard:
            guard let holeDraft, holeDraft.isValid else { return nil }
            return FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .holeWizard, hole: holeDraft)
        case .linearPattern:
            return FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .linearPattern, linearPattern: LinearPatternFeature(instanceCount: patternInstanceCount, spacing: patternSpacing, axis: patternAxis, parameters: patternParameters))
        }
    }

    private func applyPreviewStep(_ step: FeatureStep, to snapshot: inout CADDocument) {
        if snapshot.featureHistory != nil || editingFeatureStepID != nil {
            if snapshot.featureHistory == nil {
                snapshot.featureHistory = snapshot.effectiveFeatures
            }
            if let editID = editingFeatureStepID,
               let idx = snapshot.featureHistory?.firstIndex(where: { $0.id == editID }) {
                var updated = step
                updated.isSuppressed = snapshot.featureHistory![idx].isSuppressed
                snapshot.featureHistory?[idx] = updated
            } else {
                snapshot.featureHistory?.append(step)
            }
        } else {
            switch step.kind {
            case .bossExtrude:
                if let ext = step.extrusion {
                    if snapshot.hole != nil || snapshot.linearPattern != nil {
                        snapshot.featureHistory = snapshot.effectiveFeatures
                        snapshot.featureHistory?.append(step)
                    } else {
                        snapshot.setProfileFeature(extrusion: ext, isCut: false, stepID: step.id)
                    }
                }
            case .bossRevolve:
                if let rev = step.revolution {
                    if snapshot.hole != nil || snapshot.linearPattern != nil {
                        snapshot.featureHistory = snapshot.effectiveFeatures
                        snapshot.featureHistory?.append(step)
                    } else {
                        snapshot.setProfileFeature(revolution: rev, isCut: false, stepID: step.id)
                    }
                }
            case .cutExtrude:
                if let ext = step.extrusion {
                    if snapshot.hole != nil || snapshot.linearPattern != nil {
                        snapshot.featureHistory = snapshot.effectiveFeatures
                        snapshot.featureHistory?.append(step)
                    } else {
                        snapshot.setProfileFeature(extrusion: ext, isCut: true, stepID: step.id)
                    }
                }
            case .cutRevolve:
                if let rev = step.revolution {
                    if snapshot.hole != nil || snapshot.linearPattern != nil {
                        snapshot.featureHistory = snapshot.effectiveFeatures
                        snapshot.featureHistory?.append(step)
                    } else {
                        snapshot.setProfileFeature(revolution: rev, isCut: true, stepID: step.id)
                    }
                }
            case .holeWizard:
                if snapshot.hole != nil || snapshot.cutExtrusion != nil || snapshot.cutRevolution != nil || snapshot.linearPattern != nil || (snapshot.additionalFeatures?.isEmpty == false) {
                    snapshot.featureHistory = snapshot.effectiveFeatures
                    snapshot.featureHistory?.append(step)
                } else {
                    snapshot.hole = step.hole
                }
            case .linearPattern:
                if snapshot.linearPattern != nil || snapshot.hole != nil || snapshot.cutExtrusion != nil || snapshot.cutRevolution != nil || (snapshot.additionalFeatures?.isEmpty == false) {
                    snapshot.featureHistory = snapshot.effectiveFeatures
                    snapshot.featureHistory?.append(step)
                } else {
                    snapshot.linearPattern = step.linearPattern
                }
            }
        }
    }

    var renderDocument: CADDocument {
        var snapshot = document
        if isEditingExtrusion, let step = buildFeatureStepForPreview(kind: .bossExtrude) {
            applyPreviewStep(step, to: &snapshot)
        }
        if isEditingRevolution, let step = buildFeatureStepForPreview(kind: .bossRevolve) {
            applyPreviewStep(step, to: &snapshot)
        }
        if isEditingCutExtrusion, let step = buildFeatureStepForPreview(kind: .cutExtrude) {
            applyPreviewStep(step, to: &snapshot)
        }
        if isEditingCutRevolution, let step = buildFeatureStepForPreview(kind: .cutRevolve) {
            applyPreviewStep(step, to: &snapshot)
        }
        if isEditingLinearPattern, let step = buildFeatureStepForPreview(kind: .linearPattern) {
            applyPreviewStep(step, to: &snapshot)
        }
        if isEditingHoleWizard, let step = buildFeatureStepForPreview(kind: .holeWizard) {
            applyPreviewStep(step, to: &snapshot)
        }
        return showFeaturePreview ? snapshot : document
    }
    var extrusionMesh: ExtrusionMesh? {
        do {
            if let mesh = try GeometryService.shared.buildExtrusion(document: renderDocument) {
                return mesh
            }
        } catch {
            if let docMesh = try? GeometryService.shared.buildExtrusion(document: document) {
                return docMesh
            }
            return historyOutcome(for: document)?.mesh
        }
        return historyOutcome(for: document)?.mesh
    }

    var featurePreviewError: String? {
        guard isEditingFeatureCommand, showFeaturePreview else { return nil }
        if isEditingHoleWizard && holeDraft?.positions.isEmpty == true { return nil }
        guard featureParametersValid else { return "请选择轮廓／位置并输入有效参数。" }
        do {
            _ = try validateFeatureCommit(renderDocument)
            return nil
        } catch {
            return error.localizedDescription
        }
    }

    private func prepareFeatureSession() {
        featurePreviewStepID = UUID()
        editingFeatureStepID = nil
        isPickingRevolutionAxis = false
        isEditingExtrusion = false; isEditingRevolution = false; isEditingCutExtrusion = false
        isEditingCutRevolution = false; isEditingLinearPattern = false; isEditingHoleWizard = false
        holeDraft = nil; pendingSketchBeforeCreation = nil; showFeaturePreview = true; sketchCornerMode = nil
        cornerFirstEntityID = nil; cornerFirstClickPoint = nil
    }

    private var dragDocument: CADDocument?
    private var dragEntityID: UUID?
    private var dragHandle: SketchEditing.Handle = .body
    private var pendingDragLink: SketchLink?

    private func dragSourcePoint(
        entity:SketchEntity,
        handle:SketchEditing.Handle
    )->SketchPointReference.Position? {
        switch handle {
        case .start:
            if entity.tool == .line || entity.tool == .point || entity.tool == .circle || entity.tool == .arc {
                return .start
            }
        case .end:
            if entity.tool == .line { return .end }
        default:
            break
        }
        return nil
    }

    private func pointPosition(
        _ reference:SketchPointReference,
        in entities:[SketchEntity]
    )->CGPoint? {
        guard let entity=entities.first(where:{$0.id == reference.entityID}) else { return nil }
        return reference.position == .start ? entity.start : entity.end
    }

    private func applyingSnapPoint(
        _ target:CGPoint,
        to entity:SketchEntity,
        position:SketchPointReference.Position
    )->SketchEntity {
        var result=entity
        if position == .start {
            if entity.tool == .circle || entity.tool == .arc {
                let dx=target.x-entity.start.x,dy=target.y-entity.start.y
                result.start=target
                result.end=CGPoint(x:entity.end.x+dx,y:entity.end.y+dy)
            } else {
                result.start=target
                if entity.tool == .point { result.end=target }
            }
        } else {
            result.end=target
        }
        return result
    }

    private func closestPointOnLine(
        _ point:CGPoint,
        line:SketchEntity
    )->CGPoint? {
        guard line.tool == .line else { return nil }
        let dx=line.end.x-line.start.x,dy=line.end.y-line.start.y
        let lengthSquared=dx*dx+dy*dy
        guard lengthSquared>1e-12 else { return nil }
        let raw=((point.x-line.start.x)*dx+(point.y-line.start.y)*dy)/lengthSquared
        let t=line.isInfinite == true ? raw : max(0,min(1,raw))
        return CGPoint(x:line.start.x+t*dx,y:line.start.y+t*dy)
    }

    private func autoPointSnap(
        source:SketchPointReference,
        proposed:SketchEntity,
        entities:[SketchEntity],
        tolerance:CGFloat,
        revealedCircleCenters:Set<UUID>
    )->(SketchEntity,SketchLink)? {
        guard let sourcePoint=pointPosition(source,in:entities.map {
            $0.id == proposed.id ? proposed : $0
        }) else { return nil }
        var pointCandidates:[(CGFloat,CGPoint,SketchPointReference)]=[]
        for entity in entities where entity.id != proposed.id {
            func add(_ point:CGPoint,_ position:SketchPointReference.Position) {
                let distance=hypot(sourcePoint.x-point.x,sourcePoint.y-point.y)
                if distance<=tolerance {
                    pointCandidates.append((
                        distance,
                        point,
                        SketchPointReference(entityID:entity.id,position:position)
                    ))
                }
            }
            switch entity.tool {
            case .line:
                add(entity.start,.start); add(entity.end,.end)
            case .point:
                add(entity.start,.start)
            case .circle:
                if revealedCircleCenters.contains(entity.id) { add(entity.start,.start) }
            case .arc:
                add(entity.start,.start)
            default:
                break
            }
        }
        if let nearest=pointCandidates.min(by:{$0.0<$1.0}) {
            return (
                applyingSnapPoint(nearest.1,to:proposed,position:source.position),
                SketchLink(kind:.coincident,first:source,second:nearest.2)
            )
        }

        var lineCandidates:[(CGFloat,CGPoint,SketchEntity)]=[]
        for entity in entities where entity.id != proposed.id && entity.tool == .line {
            guard let point=closestPointOnLine(sourcePoint,line:entity) else { continue }
            let distance=hypot(sourcePoint.x-point.x,sourcePoint.y-point.y)
            if distance<=tolerance { lineCandidates.append((distance,point,entity)) }
        }
        if let nearest=lineCandidates.min(by:{$0.0<$1.0}) {
            return (
                applyingSnapPoint(nearest.1,to:proposed,position:source.position),
                SketchLink(
                    kind:.pointOnLine,
                    first:source,
                    second:SketchPointReference(entityID:nearest.2.id,position:.start)
                )
            )
        }

        var circleCandidates:[(CGFloat,CGPoint,SketchEntity)]=[]
        for entity in entities where entity.id != proposed.id && entity.tool == .circle {
            let radius=hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y)
            let dx=sourcePoint.x-entity.start.x,dy=sourcePoint.y-entity.start.y
            let length=hypot(dx,dy)
            guard length>1e-12 else { continue }
            let boundary=CGPoint(
                x:entity.start.x+dx*radius/length,
                y:entity.start.y+dy*radius/length
            )
            let distance=abs(length-radius)
            if distance<=tolerance { circleCandidates.append((distance,boundary,entity)) }
        }
        if let nearest=circleCandidates.min(by:{$0.0<$1.0}) {
            return (
                applyingSnapPoint(nearest.1,to:proposed,position:source.position),
                SketchLink(
                    kind:.pointOnCircle,
                    first:source,
                    second:SketchPointReference(entityID:nearest.2.id,position:.start)
                )
            )
        }
        return nil
    }

    private func tangentSnap(
        original:SketchEntity,
        proposed:SketchEntity,
        handle:SketchEditing.Handle,
        entities:[SketchEntity],
        tolerance:CGFloat
    )->(SketchEntity,SketchLink)? {
        func round(_ entity:SketchEntity)->Bool { entity.tool == .circle || entity.tool == .arc }
        func tangentContactIsOnGeometry(line:SketchEntity,roundEntity:SketchEntity)->Bool {
            let dx=line.end.x-line.start.x,dy=line.end.y-line.start.y
            let lengthSquared=dx*dx+dy*dy
            guard lengthSquared>1e-12 else { return false }
            let raw=((roundEntity.start.x-line.start.x)*dx+(roundEntity.start.y-line.start.y)*dy)/lengthSquared
            if line.isInfinite != true && (raw < -1e-8 || raw > 1+1e-8) { return false }
            let foot=CGPoint(x:line.start.x+raw*dx,y:line.start.y+raw*dy)
            if roundEntity.tool == .arc {
                let angle=atan2(foot.y-roundEntity.start.y,foot.x-roundEntity.start.x)
                return roundEntity.arcContains(angle:angle)
            }
            return true
        }
        func link(_ first:SketchEntity,_ second:SketchEntity)->SketchLink {
            SketchLink(
                kind:.tangent,
                first:SketchPointReference(entityID:first.id,position:.start),
                second:SketchPointReference(entityID:second.id,position:.start)
            )
        }
        if round(proposed) {
            if proposed.tool == .arc,proposed.tangentAttachment != nil { return nil }
            let radius=hypot(proposed.end.x-proposed.start.x,proposed.end.y-proposed.start.y)
            guard radius>1e-8 else { return nil }
            var candidates:[(CGFloat,SketchEntity,SketchEntity)]=[]
            for lineEntity in entities where lineEntity.id != proposed.id && lineEntity.tool == .line {
                let dx=lineEntity.end.x-lineEntity.start.x,dy=lineEntity.end.y-lineEntity.start.y
                let length=hypot(dx,dy)
                guard length>1e-8 else { continue }
                let nx = -dy/length, ny = dx/length
                let signed=(proposed.start.x-lineEntity.start.x)*nx+(proposed.start.y-lineEntity.start.y)*ny
                let delta=abs(abs(signed)-radius)
                guard delta<=tolerance else { continue }
                var snapped=proposed
                if handle == .radius {
                    let direction=CGPoint(x:proposed.end.x-proposed.start.x,y:proposed.end.y-proposed.start.y)
                    let current=hypot(direction.x,direction.y)
                    guard current>1e-8 else { continue }
                    let targetRadius=abs(signed)
                    snapped.end=CGPoint(
                        x:proposed.start.x+direction.x*targetRadius/current,
                        y:proposed.start.y+direction.y*targetRadius/current
                    )
                } else if handle == .start {
                    let targetSigned=signed >= 0 ? radius : -radius
                    let shift=targetSigned-signed
                    snapped.start=CGPoint(x:proposed.start.x+nx*shift,y:proposed.start.y+ny*shift)
                    snapped.end=CGPoint(x:proposed.end.x+nx*shift,y:proposed.end.y+ny*shift)
                } else {
                    continue
                }
                guard tangentContactIsOnGeometry(line:lineEntity,roundEntity:snapped) else { continue }
                candidates.append((delta,snapped,lineEntity))
            }
            if let nearest=candidates.min(by:{$0.0<$1.0}) {
                return (nearest.1,link(nearest.1,nearest.2))
            }
        }

        if proposed.tool == .line {
            var candidates:[(CGFloat,SketchEntity,SketchEntity)]=[]
            for roundEntity in entities where roundEntity.id != proposed.id && round(roundEntity) {
                if roundEntity.tool == .arc,roundEntity.tangentAttachment != nil { continue }
                let radius=hypot(roundEntity.end.x-roundEntity.start.x,roundEntity.end.y-roundEntity.start.y)
                guard radius>1e-8 else { continue }
                var snapped=proposed
                if handle == .body {
                    let dx=proposed.end.x-proposed.start.x,dy=proposed.end.y-proposed.start.y
                    let length=hypot(dx,dy)
                    guard length>1e-8 else { continue }
                    let nx = -dy/length, ny = dx/length
                    let signed=(roundEntity.start.x-proposed.start.x)*nx+(roundEntity.start.y-proposed.start.y)*ny
                    let delta=abs(abs(signed)-radius)
                    guard delta<=tolerance else { continue }
                    let targetSigned=signed >= 0 ? radius : -radius
                    let shift=signed-targetSigned
                    snapped.start=CGPoint(x:proposed.start.x+nx*shift,y:proposed.start.y+ny*shift)
                    snapped.end=CGPoint(x:proposed.end.x+nx*shift,y:proposed.end.y+ny*shift)
                    guard tangentContactIsOnGeometry(line:snapped,roundEntity:roundEntity) else { continue }
                    candidates.append((delta,snapped,roundEntity))
                } else if handle == .start || handle == .end {
                    let fixed=handle == .start ? proposed.end : proposed.start
                    let moving=handle == .start ? proposed.start : proposed.end
                    let vx=roundEntity.start.x-fixed.x,vy=roundEntity.start.y-fixed.y
                    let distance=hypot(vx,vy)
                    guard distance>radius+1e-8 else { continue }
                    let ux=vx/distance,uy=vy/distance
                    let angle=asin(min(1,max(-1,radius/distance)))
                    let directions=[
                        CGPoint(x:ux*cos(angle)-uy*sin(angle),y:ux*sin(angle)+uy*cos(angle)),
                        CGPoint(x:ux*cos(-angle)-uy*sin(-angle),y:ux*sin(-angle)+uy*cos(-angle))
                    ]
                    let drag=CGPoint(x:moving.x-fixed.x,y:moving.y-fixed.y)
                    let dragLength=hypot(drag.x,drag.y)
                    guard dragLength>1e-8 else { continue }
                    let dragUnit=CGPoint(x:drag.x/dragLength,y:drag.y/dragLength)
                    let direction=directions.max {
                        $0.x*dragUnit.x+$0.y*dragUnit.y < $1.x*dragUnit.x+$1.y*dragUnit.y
                    }!
                    let candidateMoving=CGPoint(
                        x:fixed.x+direction.x*dragLength,
                        y:fixed.y+direction.y*dragLength
                    )
                    let delta=hypot(candidateMoving.x-moving.x,candidateMoving.y-moving.y)
                    guard delta<=tolerance else { continue }
                    if handle == .start { snapped.start=candidateMoving }
                    else { snapped.end=candidateMoving }
                    guard tangentContactIsOnGeometry(line:snapped,roundEntity:roundEntity) else { continue }
                    candidates.append((delta,snapped,roundEntity))
                }
            }
            if let nearest=candidates.min(by:{$0.0<$1.0}) {
                return (nearest.1,link(nearest.1,nearest.2))
            }
        }
        return nil
    }

    private func lineBodyPointSnap(
        proposed:SketchEntity,
        entities:[SketchEntity],
        tolerance:CGFloat,
        revealedCircleCenters:Set<UUID>
    )->(SketchEntity,SketchLink)? {
        guard proposed.tool == .line else { return nil }
        let dx=proposed.end.x-proposed.start.x,dy=proposed.end.y-proposed.start.y
        let lengthSquared=dx*dx+dy*dy
        guard lengthSquared>1e-12 else { return nil }
        var candidates:[(CGFloat,SketchEntity,SketchPointReference)]=[]
        for entity in entities where entity.id != proposed.id {
            var points:[(CGPoint,SketchPointReference.Position)]=[]
            switch entity.tool {
            case .line:
                points=[(entity.start,.start),(entity.end,.end)]
            case .point:
                points=[(entity.start,.start)]
            case .circle:
                if revealedCircleCenters.contains(entity.id) { points=[(entity.start,.start)] }
            case .arc:
                points=[(entity.start,.start)]
            default:
                break
            }
            for (point,position) in points {
                let raw=((point.x-proposed.start.x)*dx+(point.y-proposed.start.y)*dy)/lengthSquared
                if proposed.isInfinite != true && (raw < 0 || raw > 1) { continue }
                let projection=CGPoint(x:proposed.start.x+raw*dx,y:proposed.start.y+raw*dy)
                let distance=hypot(point.x-projection.x,point.y-projection.y)
                guard distance<=tolerance else { continue }
                let shift=CGPoint(x:point.x-projection.x,y:point.y-projection.y)
                var snapped=proposed
                snapped.start=CGPoint(x:proposed.start.x+shift.x,y:proposed.start.y+shift.y)
                snapped.end=CGPoint(x:proposed.end.x+shift.x,y:proposed.end.y+shift.y)
                candidates.append((
                    distance,
                    snapped,
                    SketchPointReference(entityID:entity.id,position:position)
                ))
            }
        }
        guard let nearest=candidates.min(by:{$0.0<$1.0}) else { return nil }
        return (
            nearest.1,
            SketchLink(
                kind:.pointOnLine,
                first:nearest.2,
                second:SketchPointReference(entityID:proposed.id,position:.start)
            )
        )
    }

    func previewSketchDrag(
        from start: CGPoint,
        to end: CGPoint,
        tolerance: CGFloat,
        revealedCircleCenters: Set<UUID> = []
    ) {
        guard sketchTool == .select, isEditingSketch else { return }
        if dragDocument == nil {
            guard let id = SketchPicking.hit(
                start,
                entities: document.entities,
                tolerance: tolerance,
                revealedCircleCenters: revealedCircleCenters
            )?.entityID else { return }
            dragDocument = document
            dragEntityID = id
            pendingDragLink=nil
            if let entity = document.entities.first(where: { $0.id == id }) {
                dragHandle = SketchEditing.handle(at: start, entity: entity, tolerance: tolerance)
            }
            selectedEntityID = id
            selectedTreeItem = sketchEntityTreeTitle(id) ?? "草图"
        }
        guard let original = dragDocument?.entities.first(where: { $0.id == dragEntityID }),
              let index = document.entities.firstIndex(where: { $0.id == dragEntityID }) else { return }
        guard let snapshot = dragDocument else { return }
        var proposed = snapshot.entities
        let rawDragged=SketchEditing.drag(original,handle:dragHandle,from:start,to:end)
        var dragged=rawDragged
        var autoLink:SketchLink?
        if let position=dragSourcePoint(entity:original,handle:dragHandle) {
            let source=SketchPointReference(entityID:original.id,position:position)
            if let snapped=autoPointSnap(
                source:source,
                proposed:dragged,
                entities:snapshot.entities,
                tolerance:tolerance,
                revealedCircleCenters:revealedCircleCenters
            ) {
                dragged=snapped.0
                autoLink=snapped.1
            }
        }
        if autoLink == nil,dragHandle == .body,
           let snapped=lineBodyPointSnap(
                proposed:dragged,
                entities:snapshot.entities,
                tolerance:tolerance,
                revealedCircleCenters:revealedCircleCenters
           ) {
            dragged=snapped.0
            autoLink=snapped.1
        }
        if autoLink == nil,
           let tangent=tangentSnap(
                original:original,
                proposed:dragged,
                handle:dragHandle,
                entities:snapshot.entities,
                tolerance:tolerance
           ) {
            dragged=tangent.0
            autoLink=tangent.1
        }
        proposed[index]=dragged
        var links=snapshot.sketchLinks ?? []
        if let autoLink,!links.contains(where:{sameLink($0,autoLink)}) { links.append(autoLink) }
        if let solved = SketchRelationSolver.solve(
            original: snapshot.entities,
            proposed: proposed,
            links: links,
            dimensions: snapshot.sketchDimensions ?? [],
            drivingID: dragEntityID
        ) {
            document.entities = solved
            pendingDragLink=autoLink
        } else if autoLink != nil {
            proposed[index]=rawDragged
            if let solved=SketchRelationSolver.solve(
                original:snapshot.entities,
                proposed:proposed,
                links:snapshot.sketchLinks ?? [],
                dimensions:snapshot.sketchDimensions ?? [],
                drivingID:dragEntityID
            ) {
                document.entities=solved
                pendingDragLink=nil
            } else {
                notice="关系存在冲突，无法完成本次拖动。"
            }
        } else { notice = "关系存在冲突，无法完成本次拖动。" }
    }

    func finishSketchDrag() {
        if let original = dragDocument, original != document || pendingDragLink != nil {
            var candidate=document
            if let pendingDragLink {
                var links=candidate.sketchLinks ?? []
                if !links.contains(where:{sameLink($0,pendingDragLink)}) { links.append(pendingDragLink) }
                candidate.sketchLinks=links
                if let solved=SketchRelationSolver.solve(
                    original:candidate.entities,
                    proposed:candidate.entities,
                    links:links,
                    dimensions:candidate.sketchDimensions ?? [],
                    drivingID:dragEntityID
                ) {
                    candidate.entities=solved
                } else {
                    candidate=original
                }
            }
            if candidate != original,validateSketchRebuild(candidate) {
                undoStack.append(original)
                redoStack.removeAll()
                document=candidate
                if let pendingDragLink {
                    notice=pendingDragLink.kind == .pointOnLine
                        ? "已自动添加重合关系。"
                        : "已自动添加\(pendingDragLink.kind.rawValue)关系。"
                }
            } else {
                document = original
            }
        }
        dragDocument = nil
        dragEntityID = nil
        pendingDragLink=nil
    }

    var selectedSketchEntity: SketchEntity? {
        document.entities.first { $0.id == selectedEntityID }
    }

    var selectedSketchItems: [WorkspaceSelectionItem] {
        selectionItems.filter { $0.sketchEntityID != nil }
    }

    func isSketchEntitySelected(_ id: UUID) -> Bool {
        selectionItems.contains { $0.sketchEntityID == id }
    }

    func isSketchPointSelected(_ reference: SketchPointReference) -> Bool {
        selectionItems.contains(.sketchPoint(reference))
    }

    func isSolidFaceSelected(_ id: Int) -> Bool { selectionItems.contains(.solidFace(id)) }
    func isSolidEdgeSelected(_ id: Int) -> Bool { selectionItems.contains(.solidEdge(id)) }
    func isSolidVertexSelected(_ index: Int) -> Bool { selectionItems.contains(.solidVertex(index)) }
    var selectedCircleCenterIDs:Set<UUID> {
        Set(selectionItems.compactMap { item in
            guard case .sketchPoint(let point)=item,point.position == .start,
                  document.entities.first(where:{$0.id == point.entityID})?.tool == .circle else { return nil }
            return point.entityID
        })
    }

    private func sketchEntity(for item:WorkspaceSelectionItem)->SketchEntity? {
        guard let id=item.sketchEntityID else { return nil }
        return document.entities.first(where:{$0.id == id})
    }

    private func explicitPoint(for item:WorkspaceSelectionItem)->SketchPointReference? {
        if case .sketchPoint(let point)=item { return point }
        return nil
    }

    private func selectedSketchPair()->(WorkspaceSelectionItem,WorkspaceSelectionItem)? {
        let items=selectionItems.filter { $0.sketchEntityID != nil }
        guard items.count >= 2 else { return nil }
        return (items[0],items[1])
    }

    private func selectedPairLink(_ kind:SketchLink.Kind)->SketchLink? {
        guard let (firstItem,secondItem)=selectedSketchPair(),
              let firstEntity=sketchEntity(for:firstItem),
              let secondEntity=sketchEntity(for:secondItem),
              firstEntity.id != secondEntity.id else { return nil }
        let firstPoint=explicitPoint(for:firstItem)
        let secondPoint=explicitPoint(for:secondItem)
        let firstWhole = firstPoint == nil
        let secondWhole = secondPoint == nil

        func pointLine(
            point:SketchPointReference?,
            lineEntity:SketchEntity,
            pointIsFirst:Bool
        )->SketchLink? {
            guard let point,lineEntity.tool == .line else { return nil }
            return SketchLink(
                kind:kind,
                first:point,
                second:SketchPointReference(entityID:lineEntity.id,position:.start)
            )
        }

        switch kind {
        case .coincident,.horizontal,.vertical:
            guard let firstPoint,let secondPoint else { return nil }
            return SketchLink(kind:kind,first:firstPoint,second:secondPoint)
        case .pointOnLine,.midpoint:
            if firstPoint != nil,secondWhole {
                return pointLine(point:firstPoint,lineEntity:secondEntity,pointIsFirst:true)
            }
            if secondPoint != nil,firstWhole {
                return pointLine(point:secondPoint,lineEntity:firstEntity,pointIsFirst:false)
            }
            return nil
        case .pointOnCircle:
            if let firstPoint,secondWhole,secondEntity.tool == .circle {
                return SketchLink(
                    kind:kind,
                    first:firstPoint,
                    second:SketchPointReference(entityID:secondEntity.id,position:.start)
                )
            }
            if let secondPoint,firstWhole,firstEntity.tool == .circle {
                return SketchLink(
                    kind:kind,
                    first:secondPoint,
                    second:SketchPointReference(entityID:firstEntity.id,position:.start)
                )
            }
            return nil
        case .parallel,.collinear,.perpendicular,.equal,.concentric,.tangent,.internalTangent:
            guard firstWhole,secondWhole,
                  SketchNonlinearSolver.supports(kind,first:firstEntity,second:secondEntity) else { return nil }
            return SketchLink(
                kind:kind,
                first:SketchPointReference(entityID:firstEntity.id,position:.start),
                second:SketchPointReference(entityID:secondEntity.id,position:.start)
            )
        case .symmetry:
            guard let firstPoint,let secondPoint else { return nil }
            return SketchLink(
                kind:kind,
                first:firstPoint,
                second:secondPoint,
                axisEntityID:relationAxisEntityID
            )
        }
    }

    var availableSelectedPairRelations:[SketchRelationOption] {
        guard let (firstItem,secondItem)=selectedSketchPair(),
              let firstEntity=sketchEntity(for:firstItem),
              let secondEntity=sketchEntity(for:secondItem) else { return [] }
        let firstPoint=explicitPoint(for:firstItem)
        let secondPoint=explicitPoint(for:secondItem)
        let firstWhole=firstPoint == nil
        let secondWhole=secondPoint == nil
        let round:(SketchEntity)->Bool = { $0.tool == .circle || $0.tool == .arc }
        var kinds:[SketchLink.Kind]=[]
        if firstPoint != nil && secondPoint != nil {
            kinds=[.coincident,.horizontal,.vertical,.symmetry]
        } else if (firstPoint != nil && secondWhole && secondEntity.tool == .line) ||
                    (secondPoint != nil && firstWhole && firstEntity.tool == .line) {
            kinds=[.pointOnLine,.midpoint]
        } else if (firstPoint != nil && secondWhole && secondEntity.tool == .circle) ||
                    (secondPoint != nil && firstWhole && firstEntity.tool == .circle) {
            kinds=[.pointOnCircle]
        } else if firstWhole && secondWhole && firstEntity.tool == .line && secondEntity.tool == .line {
            kinds=[.parallel,.collinear,.perpendicular,.equal]
        } else if firstWhole && secondWhole && round(firstEntity) && round(secondEntity) {
            kinds=[.concentric,.equal,.tangent,.internalTangent]
        } else if firstWhole && secondWhole &&
                    ((firstEntity.tool == .line && round(secondEntity)) ||
                     (secondEntity.tool == .line && round(firstEntity))) {
            kinds=[.tangent]
        }
        return kinds.compactMap { kind in
            if kind == .midpoint {
                let line = firstEntity.tool == .line ? firstEntity : secondEntity
                guard line.isInfinite != true else { return nil }
            }
            if kind == .equal,
               firstEntity.tool == .line && secondEntity.tool == .line,
               (firstEntity.isInfinite == true || secondEntity.isInfinite == true) {
                return nil
            }
            guard let link=selectedPairLink(kind) else { return nil }
            let label = kind == .pointOnLine ? "重合" :
                        kind == .pointOnCircle ? "重合" : kind.rawValue
            return SketchRelationOption(kind:kind,label:label,link:link)
        }
    }

    private func sameLink(_ lhs:SketchLink,_ rhs:SketchLink)->Bool {
        guard lhs.kind == rhs.kind else { return false }
        if lhs.first == rhs.first && lhs.second == rhs.second { return true }
        return lhs.kind.isSymmetric && lhs.first == rhs.second && lhs.second == rhs.first
    }

    func selectedPairHasLink(_ link:SketchLink)->Bool {
        (document.sketchLinks ?? []).contains { sameLink($0,link) }
    }

    var selectedPairLinks:[SketchLink] {
        (document.sketchLinks ?? []).filter { existing in
            guard let expected=selectedPairLink(existing.kind) else { return false }
            return sameLink(existing,expected)
        }
    }

    var selectedPairGeometricRelations:[String] {
        availableSelectedPairRelations.compactMap { option in
            guard !selectedPairHasLink(option.link) else { return nil }
            var links=document.sketchLinks ?? []
            links.append(option.link)
            guard let solved=SketchRelationSolver.solve(
                original:document.entities,
                proposed:document.entities,
                links:links,
                dimensions:document.sketchDimensions ?? [],
                drivingID:nil
            ) else { return nil }
            let unchanged=zip(solved,document.entities).allSatisfy {
                hypot($0.start.x-$1.start.x,$0.start.y-$1.start.y)<1e-6 &&
                hypot($0.end.x-$1.end.x,$0.end.y-$1.end.y)<1e-6
            }
            return unchanged ? "\(option.label)（几何满足，未约束）" : nil
        }
    }

    func clearWorkspaceSelection() {
        selectionItems.removeAll()
        selectedEntityID = nil
        relationTargetID = nil
        selectedSolidFace = nil
        selectedSolidFaceID = nil
    }

    private func syncLegacySelectionState() {
        let sketchReferences = selectionItems.compactMap(\.dimensionReference)
        selectedEntityID = sketchReferences.first?.entityID

        var first = sketchReferences.first
        var second = sketchReferences.dropFirst().first
        if let a = first, let b = second, a.point == nil, b.point != nil {
            first = b
            second = a
        }
        relationTargetID = second?.entityID
        relationFirstPoint = first?.point ?? .start
        relationSecondPoint = second?.point ?? .start

        selectedSolidFaceID = selectionItems.reversed().compactMap {
            if case .solidFace(let id) = $0 { return id }
            return nil
        }.first
    }

    func applyWorkspaceSelection(_ item: WorkspaceSelectionItem, additive: Bool) {
        if additive {
            if let index = selectionItems.firstIndex(of: item) { selectionItems.remove(at: index) }
            else { selectionItems.append(item) }
        } else {
            selectionItems = [item]
        }
        syncLegacySelectionState()

        if selectionItems.count >= 2 {
            isManagingRelations = true
            isEditingDimension = false
            managerTab = .property
        } else if isManagingRelations && selectionItems.isEmpty {
            isManagingRelations = false
        }
    }

    func sketchSelectionItem(
        at cursor: CGPoint,
        tolerance: CGFloat,
        revealedCircleCenters: Set<UUID> = []
    ) -> WorkspaceSelectionItem? {
        guard let hit = SketchPicking.hit(
                cursor,
                entities: document.entities,
                tolerance: tolerance,
                revealedCircleCenters: revealedCircleCenters
              ),
              let id = hit.entityID,
              let entity = document.entities.first(where: { $0.id == id }) else { return nil }

        func near(_ point: CGPoint) -> Bool { hypot(cursor.x-point.x,cursor.y-point.y) <= tolerance }
        switch entity.tool {
        case .line:
            if near(entity.start) { return .sketchPoint(SketchPointReference(entityID:id,position:.start)) }
            if near(entity.end) { return .sketchPoint(SketchPointReference(entityID:id,position:.end)) }
        case .point:
            return .sketchPoint(SketchPointReference(entityID:id,position:.start))
        case .circle:
            if near(entity.start) { return .sketchPoint(SketchPointReference(entityID:id,position:.start)) }
        default:
            break
        }
        return .sketchEntity(id)
    }

    func addSketchLink(_ kind: SketchLink.Kind) {
        if let pairLink=selectedPairLink(kind) {
            addSketchLink(pairLink)
            return
        }
        guard let id = selectedEntityID, let target = relationTargetID, id != target else { return }
        var axisEntityID: UUID? = nil
        if kind == .symmetry {
            guard let axis = relationAxisEntityID else {
                notice = "对称关系需要选择对称轴（一条直线）。"
                return
            }
            axisEntityID = axis
        }
        let link = SketchLink(kind: kind,
            first: SketchPointReference(entityID: id,position: relationFirstPoint),
            second: SketchPointReference(entityID: target,position: relationSecondPoint),
            axisEntityID: axisEntityID)
        addSketchLink(link)
    }

    func addSketchLink(_ link:SketchLink) {
        var links = document.sketchLinks ?? []
        guard !links.contains(where:{ sameLink($0,link) }) else { return }
        links.append(link)
        guard let solved = SketchRelationSolver.solve(
            original: document.entities,
            proposed: document.entities,
            links: links,
            dimensions: document.sketchDimensions ?? [],
            drivingID: link.second.entityID
        ) else {
            notice = "关系无效或与固定关系冲突。"
            return
        }
        var candidate = document
        candidate.entities = solved
        candidate.sketchLinks = links
        guard validateSketchRebuild(candidate) else { return }
        recordDocumentEdit()
        document = candidate
    }

    func deleteSketchLink(_ id: UUID) {
        recordDocumentEdit()
        document.sketchLinks?.removeAll { $0.id == id }
    }

    func deleteSketchDimension(_ id:UUID) {
        guard document.sketchDimensions?.contains(where:{$0.id == id}) == true else { return }
        var candidate=document
        candidate.sketchDimensions?.removeAll { $0.id == id }
        guard let solved=SketchRelationSolver.solve(
            original:document.entities,
            proposed:document.entities,
            links:candidate.sketchLinks ?? [],
            dimensions:candidate.sketchDimensions ?? [],
            drivingID:nil
        ) else { return }
        candidate.entities=solved
        recordDocumentEdit()
        document=candidate
    }

    @discardableResult
    private func commitSketchEntityEdit(at index: Int, entity: SketchEntity) -> Bool {
        var proposed = document.entities
        proposed[index] = entity
        guard let solved = SketchRelationSolver.solve(
            original: document.entities,
            proposed: proposed,
            links: document.sketchLinks ?? [],
            dimensions: document.sketchDimensions ?? [],
            drivingID: entity.id
        ) else {
            notice = "参数与已有关系冲突，未修改草图。"
            return false
        }
        guard solved != document.entities else { return true }
        var candidate = document
        candidate.entities = solved
        guard let validated = validatedSketchRebuildDocument(candidate) else { return false }
        recordDocumentEdit()
        document = validated
        return true
    }

    @discardableResult
    private func updateFilletArcRadius(arcID: UUID, newRadius: Double) -> Bool {
        guard let index = document.entities.firstIndex(where: { $0.id == arcID && $0.tool == .arc }),
              let filletInfo = document.entities[index].filletInfo else { return false }
        guard newRadius.isFinite, newRadius > 1e-6 else {
            notice = "圆角半径必须大于零。"
            return false
        }
        guard let (updatedEntities, updatedMeta) = SketchCornerGeometry.updateFilletRadius(
            arcID: arcID,
            newRadius: newRadius,
            filletInfo: filletInfo,
            in: document.entities
        ) else {
            notice = "圆角半径过大或与邻边约束冲突，无法修改。"
            return false
        }
        var proposed = updatedEntities
        if let arcIdx = proposed.firstIndex(where: { $0.id == arcID }) {
            proposed[arcIdx].filletInfo = updatedMeta
        }
        guard let solved = SketchRelationSolver.solve(
            original: proposed,
            proposed: proposed,
            links: document.sketchLinks ?? [],
            dimensions: document.sketchDimensions ?? [],
            drivingID: arcID
        ) else {
            notice = "圆角半径与已有关系冲突，未修改草图。"
            return false
        }
        var candidate = document
        candidate.entities = solved
        guard let validated = validatedSketchRebuildDocument(candidate) else { return false }
        recordDocumentEdit()
        document = validated
        return true
    }

    private func propagateUpdatedSupports(into doc: inout CADDocument, from outcome: HistoryEvaluationOutcome) {
        if let activeID = doc.activeSketchID ?? (doc.sketchPlane != nil ? UUID(uuidString: "00000000-0000-0000-0000-000000000001") : nil),
           let updated = outcome.updatedSupports[activeID] {
            doc.sketchSupport = updated
        }
        if var stored = doc.storedSketches {
            for idx in stored.indices {
                if let updated = outcome.updatedSupports[stored[idx].id] {
                    stored[idx].support = updated
                }
            }
            doc.storedSketches = stored
        }
        if var h = doc.hole, let ref = h.supportRef,
           case .success(let updatedHoleSupport) = resolveSketchSupport(ref: ref, originalSupport: h.support, descriptors: outcome.faceDescriptors) {
            h.support = updatedHoleSupport
            doc.hole = h
        }
        if var history = doc.featureHistory {
            for idx in history.indices {
                if var h = history[idx].hole, let ref = h.supportRef,
                   case .success(let updatedHoleSupport) = resolveSketchSupport(ref: ref, originalSupport: h.support, descriptors: outcome.faceDescriptors) {
                    h.support = updatedHoleSupport
                    history[idx].hole = h
                }
            }
            doc.featureHistory = history
        }
    }

    func validateFeatureCommit(_ candidate: CADDocument) throws -> (CADDocument, HistoryEvaluationOutcome) {
        let activeFeatures = candidate.effectiveFeatures.filter { !$0.isSuppressed }
        let hasVisibleBreps = (candidate.importedBodies ?? []).contains { $0.visible && $0.brepData != nil }
        let outcome = try GeometryService.shared.evaluateHistory(for: candidate)
        if let failedIdx = outcome.failedFeatureIndex {
            let msg = outcome.diagnostics.indices.contains(failedIdx) && !outcome.diagnostics[failedIdx].message.isEmpty
                ? outcome.diagnostics[failedIdx].message
                : "特征历史重建失败。"
            throw GeometryServiceError.kernelFailure(msg)
        }
        for (_, status) in outcome.supportStatuses where !status.isResolved {
            throw GeometryServiceError.kernelFailure(status.errorMessage ?? "草图支撑面在重建后已失效。")
        }
        if (!activeFeatures.isEmpty || hasVisibleBreps) && outcome.mesh == nil {
            throw GeometryServiceError.invalidProfile
        }
        var resolved = candidate
        propagateUpdatedSupports(into: &resolved, from: outcome)
        return (resolved, outcome)
    }

    private func validatedSketchRebuildDocument(_ candidate: CADDocument) -> CADDocument? {
        let hasFeatures = !candidate.effectiveFeatures.isEmpty ||
                          (candidate.importedBodies ?? []).contains { $0.visible && $0.brepData != nil }
        guard hasFeatures else { return candidate }
        do {
            return try validateFeatureCommit(candidate).0
        } catch {
            notice = "草图修改未应用：\(error.localizedDescription)"
            return nil
        }
    }

    @discardableResult
    private func validateSketchRebuild(_ candidate: CADDocument) -> Bool {
        validatedSketchRebuildDocument(candidate) != nil
    }

    func setSketchRelation(_ relation: SketchRelationKind, enabled: Bool) {
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID }) else { return }
        var entity = document.entities[index]
        guard relation == .fixed || entity.tool == .line || entity.tool == .circle || entity.tool == .point || entity.tool == .arc else { return }
        guard !enabled || relation == .fixed || !(entity.relations ?? []).contains(.fixed) else { return }
        var relations = entity.relations ?? []
        relations.removeAll { $0 == relation }
        if enabled {
            if entity.tool == .line {
                if relation == .horizontal { relations.removeAll { $0 == .vertical } }
                if relation == .vertical { relations.removeAll { $0 == .horizontal } }
            }
            relations.append(relation)
        }
        entity.relations = relations
        if enabled && relation == .fixed {
            entity.drivingSize = nil
            entity.drivingWidth = nil
            entity.drivingHeight = nil
        }
        commitSketchEntityEdit(at: index,entity: SketchEditing.enforce(entity))
    }

    func setPolygonOptions(sides: Int? = nil, mode: SketchPolygonCircleMode? = nil) {
        if let sides { sketchPolygonSideCount = min(40,max(3,sides)) }
        if let mode { sketchPolygonCircleMode = mode }
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID && $0.tool == .polygon }),
              !(document.entities[index].relations ?? []).contains(.fixed) else { return }
        var entity = document.entities[index]
        if entity.polygonCircleMode == nil {
            let center = CGPoint(x: (entity.start.x+entity.end.x)/2,y: (entity.start.y+entity.end.y)/2)
            let radius = max(abs(entity.end.x-entity.start.x),abs(entity.end.y-entity.start.y))/2
            entity.start = center
            entity.end = CGPoint(x: center.x,y: center.y-radius)
            entity.polygonCircleMode = .circumscribed
        }
        if let sides { entity.polygonSideCount = min(40,max(3,sides)) }
        if let mode { entity.polygonCircleMode = mode }
        guard entity != document.entities[index] else { return }
        commitSketchEntityEdit(at: index,entity: entity)
    }

    func removeTangentAttachment() {
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID }), document.entities[index].tangentAttachment != nil else { return }
        recordDocumentEdit()
        document.entities[index].tangentAttachment = nil
    }

    func setDrivingSize(_ enabled: Bool) {
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID }),
              (document.entities[index].tool == .line && document.entities[index].isInfinite != true) || document.entities[index].tool == .circle || document.entities[index].tool == .arc else { return }
        var entity = document.entities[index]
        if entity.tool == .arc {
            entity.drivingSize = enabled ? Double(entity.arcRadius) : nil
        } else {
            entity.drivingSize = enabled ? Double(hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y)) : nil
        }
        commitSketchEntityEdit(at: index,entity: entity)
    }

    func removeRectangleDrivingDimension(_ axis: SketchDimensionAxis, entityID: UUID? = nil) {
        guard let index = document.entities.firstIndex(where: { $0.id == (entityID ?? selectedEntityID) && $0.tool == .rectangle }) else { return }
        var entity = document.entities[index]
        if axis == .horizontal { entity.drivingWidth = nil }
        else { entity.drivingHeight = nil }
        commitSketchEntityEdit(at: index, entity: entity)
    }

    func setSketchParameter(_ parameter: SketchParameter, value: Double) {
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID }) else { return }
        let existing = document.entities[index]
        if existing.tool == .arc, parameter == .radius, existing.filletInfo != nil {
            updateFilletArcRadius(arcID: existing.id, newRadius: value)
            return
        }
        guard var updated = parameter.applying(value, to: existing),
              updated != existing else { return }
        if updated.drivingSize != nil && ((updated.tool == .line && parameter == .length) || (updated.tool == .circle && parameter == .radius) || (updated.tool == .arc && parameter == .radius)) {
            updated.drivingSize = value
        }
        if updated.tool == .rectangle && parameter == .width && updated.drivingWidth != nil { updated.drivingWidth = value }
        if updated.tool == .rectangle && parameter == .height && updated.drivingHeight != nil { updated.drivingHeight = value }
        commitSketchEntityEdit(at: index, entity: updated)
    }

    func setSketchTextProperties(content: String? = nil, size: Double? = nil) {
        guard let index=document.entities.firstIndex(where:{$0.id==selectedEntityID && $0.tool == .text}) else {
            if let content { sketchTextContent=content }
            if let size { sketchTextSize=max(0.05,min(10,size)) }
            return
        }
        var entity=document.entities[index]
        if let content { entity.textContent=content }
        if let size { entity.textSize=max(0.05,min(10,size)) }
        guard entity != document.entities[index] else { return }
        recordDocumentEdit()
        document.entities[index]=entity
    }

    func setInfiniteLine(_ enabled: Bool) {
        sketchInfiniteLength = enabled
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID && $0.tool == .line }) else { return }
        var entity = document.entities[index]
        guard enabled || entity.isInfinite != true else {
            notice = "无限直线不能直接转换为有限线，请新建有限线或撤销转换。"
            return
        }
        entity.isInfinite = enabled
        if enabled { entity.drivingSize = nil }
        commitSketchEntityEdit(at: index,entity: entity)
    }

    func setConstruction(_ enabled: Bool) {
        guard let index = document.entities.firstIndex(where: { $0.id == selectedEntityID }) else { return }
        if enabled && [document.extrusion?.sourceEntityID, document.revolution?.sourceEntityID,
                       document.cutExtrusion?.sourceEntityID, document.cutRevolution?.sourceEntityID].contains(document.entities[index].id) {
            notice = "该轮廓已用于建模特征，请先删除引用它的特征。"
            return
        }
        recordDocumentEdit()
        document.entities[index].isConstruction = enabled
    }

    func addSketchEntity(_ entity: SketchEntity) {
        undoStack.append(document)
        redoStack.removeAll()
        document.entities.append(entity)
        selectedEntityID = entity.id
        selectedTreeItem = sketchEntityTreeTitle(entity.id) ?? "草图"
    }

    func exitSketchCornerMode() {
        sketchCornerMode = nil
        cornerFirstEntityID = nil
        cornerFirstClickPoint = nil
        notice = "已退出圆角／倒角工具。"
    }

    private enum CornerLookupResult {
        case ready(firstIndex: Int, secondIndex: Int, corner: CGPoint, firstHint: CGPoint?, secondHint: CGPoint?)
        case selectFirst(UUID)
        case missingSecond
        case sameLine
        case parallelOrCollinear
        case nonIntersecting
        case noHit
    }

    private func lookupSketchCorner(at cursor: CGPoint, scale: CGFloat) -> CornerLookupResult {
        let tol = 14 / max(scale, 1)
        let lineEntities = document.entities.filter { $0.tool == .line && $0.isInfinite != true && $0.isConstruction != true }

        if let firstID = cornerFirstEntityID,
           let firstIndex = document.entities.firstIndex(where: { $0.id == firstID && $0.tool == .line && $0.isInfinite != true && $0.isConstruction != true }) {
            guard let secondID = SketchPicking.hit(cursor, entities: lineEntities, tolerance: tol)?.entityID else {
                return .missingSecond
            }
            if secondID == firstID {
                return .sameLine
            }
            guard let secondIndex = document.entities.firstIndex(where: { $0.id == secondID && $0.tool == .line && $0.isInfinite != true && $0.isConstruction != true }) else {
                return .missingSecond
            }
            let a = document.entities[firstIndex]
            let b = document.entities[secondIndex]
            let r = CGPoint(x: a.end.x - a.start.x, y: a.end.y - a.start.y)
            let s = CGPoint(x: b.end.x - b.start.x, y: b.end.y - b.start.y)
            let rLen = hypot(r.x, r.y)
            let sLen = hypot(s.x, s.y)
            guard rLen > 1e-8, sLen > 1e-8 else { return .nonIntersecting }
            let den = r.x * s.y - r.y * s.x
            guard abs(den) > 1e-6 * rLen * sLen else { return .parallelOrCollinear }
            let q = CGPoint(x: b.start.x - a.start.x, y: b.start.y - a.start.y)
            let t = (q.x * s.y - q.y * s.x) / den
            let u = (q.x * r.y - q.y * r.x) / den
            guard t >= -1e-7, t <= 1 + 1e-7, u >= -1e-7, u <= 1 + 1e-7 else {
                return .nonIntersecting
            }
            let corner = CGPoint(x: a.start.x + t * r.x, y: a.start.y + t * r.y)
            return .ready(firstIndex: firstIndex, secondIndex: secondIndex, corner: corner, firstHint: cornerFirstClickPoint, secondHint: cursor)
        }

        var nearestCorner: (Int, Int, CGPoint, CGFloat)?
        for i in document.entities.indices where document.entities[i].tool == .line && document.entities[i].isInfinite != true && document.entities[i].isConstruction != true {
            let a = document.entities[i]
            let r = CGPoint(x: a.end.x - a.start.x, y: a.end.y - a.start.y)
            let rLen = hypot(r.x, r.y)
            guard rLen > 1e-8 else { continue }
            for j in document.entities.indices where j > i && document.entities[j].tool == .line && document.entities[j].isInfinite != true && document.entities[j].isConstruction != true {
                let b = document.entities[j]
                let s = CGPoint(x: b.end.x - b.start.x, y: b.end.y - b.start.y)
                let sLen = hypot(s.x, s.y)
                guard sLen > 1e-8 else { continue }
                let den = r.x * s.y - r.y * s.x
                guard abs(den) > 1e-6 * rLen * sLen else { continue }
                let q = CGPoint(x: b.start.x - a.start.x, y: b.start.y - a.start.y)
                let t = (q.x * s.y - q.y * s.x) / den
                let u = (q.x * r.y - q.y * r.x) / den
                guard t >= -1e-7, t <= 1 + 1e-7, u >= -1e-7, u <= 1 + 1e-7 else { continue }
                let corner = CGPoint(x: a.start.x + t * r.x, y: a.start.y + t * r.y)
                let dist = hypot(corner.x - cursor.x, corner.y - cursor.y)
                if dist <= tol, nearestCorner == nil || dist < nearestCorner!.3 {
                    nearestCorner = (i, j, corner, dist)
                }
            }
        }
        if let (i, j, corner, _) = nearestCorner {
            return .ready(firstIndex: i, secondIndex: j, corner: corner, firstHint: nil, secondHint: nil)
        }
        if let clickedID = SketchPicking.hit(cursor, entities: lineEntities, tolerance: tol)?.entityID {
            return .selectFirst(clickedID)
        }
        return .noHit
    }

    func cornerPreview(at cursor: CGPoint, scale: CGFloat) -> (first: SketchEntity, second: SketchEntity, connector: SketchEntity)? {
        guard let mode = sketchCornerMode else { return nil }
        guard case .ready(let i, let j, let corner, let firstHint, let secondHint) = lookupSketchCorner(at: cursor, scale: scale) else {
            return nil
        }
        let first = document.entities[i]
        let second = document.entities[j]
        let validation = SketchCornerGeometry.validateCornerConstraints(
            first: first,
            second: second,
            corner: corner,
            firstHint: firstHint,
            secondHint: secondHint,
            entities: document.entities,
            links: document.sketchLinks ?? [],
            dimensions: document.sketchDimensions ?? []
        )
        guard validation.isAllowed else { return nil }
        return SketchCornerGeometry.create(
            first: first,
            second: second,
            corner: corner,
            size: CGFloat(sketchCornerSize),
            fillet: mode == "圆角",
            firstHint: firstHint,
            secondHint: secondHint
        )
    }

    func applySketchCorner(at point: CGPoint, scale: CGFloat) {
        guard let mode = sketchCornerMode else { return }
        switch lookupSketchCorner(at: point, scale: scale) {
        case .selectFirst(let clickedID):
            cornerFirstEntityID = clickedID
            cornerFirstClickPoint = point
            selectedEntityID = clickedID
            notice = "已选择第一条邻边，请选择第二条相交邻边。"

        case .missingSecond:
            notice = "请点击第二条相交的有限实线。"

        case .sameLine:
            cornerFirstClickPoint = point
            notice = "请选择与第一条不同的第二条相交实线。"

        case .parallelOrCollinear:
            notice = "所选两条直线平行或共线，无法创建\(mode)。"

        case .nonIntersecting:
            notice = "所选两条直线不相交，无法创建\(mode)。"

        case .noHit:
            notice = "请单击有限实线拐点，或依次选择两条相交有限实线。"

        case .ready(let i, let j, let corner, let firstHint, let secondHint):
            let first = document.entities[i]
            let second = document.entities[j]
            let validation = SketchCornerGeometry.validateCornerConstraints(
                first: first,
                second: second,
                corner: corner,
                firstHint: firstHint,
                secondHint: secondHint,
                entities: document.entities,
                links: document.sketchLinks ?? [],
                dimensions: document.sketchDimensions ?? []
            )
            if let conflict = validation.conflict {
                notice = conflict.message
                return
            }
            guard let result = SketchCornerGeometry.create(
                first: first,
                second: second,
                corner: corner,
                size: CGFloat(sketchCornerSize),
                fillet: mode == "圆角",
                firstHint: firstHint,
                secondHint: secondHint
            ) else {
                notice = "圆角／倒角尺寸过大或邻边长度不足。"
                return
            }
            var candidate = document
            if !validation.consumedLinkIDs.isEmpty {
                candidate.sketchLinks?.removeAll { validation.consumedLinkIDs.contains($0.id) }
            }
            candidate.entities[i] = result.0
            candidate.entities[j] = result.1
            var connector = result.2
            connector.isConstruction = sketchForConstruction
            if mode == "圆角" && connector.tool == .arc {
                connector.filletInfo = SketchFilletMetadata(
                    firstLineID: first.id,
                    secondLineID: second.id,
                    cornerPoint: corner,
                    radius: sketchCornerSize
                )
            }
            candidate.entities.append(connector)
            guard let validated = validatedSketchRebuildDocument(candidate) else { return }
            recordDocumentEdit()
            document = validated
            cornerFirstEntityID = nil
            cornerFirstClickPoint = nil
            selectedEntityID = connector.id
            notice = "已创建草图\(mode)；可继续选择拐点，或点击属性面板 ✕ 退出。"
        }
    }

    func selectSketchEntity(
        at point: CGPoint,
        size: CGSize,
        scale: CGFloat,
        center: CGPoint,
        additive: Bool = false,
        revealedCircleCenters: Set<UUID> = []
    ) {
        let cursor = CGPoint(x: (point.x - center.x) / scale, y: (center.y - point.y) / scale)
        sketchSelectionPoint = cursor
        if let item = sketchSelectionItem(
            at: cursor,
            tolerance: 10 / scale,
            revealedCircleCenters: revealedCircleCenters
        ) {
            applyWorkspaceSelection(item, additive: additive)
        } else if !additive {
            clearWorkspaceSelection()
        }
        selectedTreeItem = selectedEntityID.flatMap { sketchEntityTreeTitle($0) } ?? "草图"
    }

    func deleteSelectedEntity() {
        guard let selectedEntityID, document.entities.contains(where: { $0.id == selectedEntityID }) else { return }
        undoStack.append(document)
        redoStack.removeAll()
        for index in document.entities.indices {
            if document.entities[index].tangentAttachment?.sourceEntityID == selectedEntityID {
                document.entities[index].tangentAttachment = nil
            }
            if let fillet = document.entities[index].filletInfo,
               fillet.firstLineID == selectedEntityID || fillet.secondLineID == selectedEntityID {
                document.entities[index].filletInfo = nil
            }
        }
        if cornerFirstEntityID == selectedEntityID {
            cornerFirstEntityID = nil
            cornerFirstClickPoint = nil
        }
        document.entities.removeAll { $0.id == selectedEntityID }
        document.sketchLinks?.removeAll { $0.first.entityID == selectedEntityID || $0.second.entityID == selectedEntityID }
        document.sketchDimensions?.removeAll { $0.references(selectedEntityID) }
        document.featureHistory?.removeAll { $0.sketchID == selectedEntityID }
        if document.extrusion?.sourceEntityID == selectedEntityID {
            document.extrusion = nil
            document.hole = nil
            document.linearPattern = nil
            document.cutExtrusion = nil
            document.cutRevolution = nil
        } else if document.revolution?.sourceEntityID == selectedEntityID {
            document.revolution = nil
            document.hole = nil
        } else if document.cutExtrusion?.sourceEntityID == selectedEntityID {
            document.cutExtrusion = nil
        } else if document.cutRevolution?.sourceEntityID == selectedEntityID {
            document.cutRevolution = nil
        }
        self.selectedEntityID = nil
        selectionItems.removeAll { $0.sketchEntityID == selectedEntityID }
        selectedTreeItem = "草图"
    }

    func trimSelectedSketchEntity() {
        guard isEditingSketch,
              let selectedID = selectedEntityID,
              let index = document.entities.firstIndex(where: { $0.id == selectedID }),
              document.entities[index].tool == .line else {
            notice = "修剪目前适用于与其他直线或矩形边相交的直线。"
            return
        }
        let selected = document.entities[index]
        guard selected.isInfinite != true, selected.drivingSize == nil, !(selected.relations ?? []).contains(.fixed) else {
            notice = "修剪前请先删除长度尺寸或固定关系。"
            return
        }
        let direction = CGPoint(x: selected.end.x - selected.start.x, y: selected.end.y - selected.start.y)
        let lengthSquared = direction.x * direction.x + direction.y * direction.y
        guard lengthSquared > 1e-12 else { return }
        let clickT = min(1, max(0, ((sketchSelectionPoint.x - selected.start.x) * direction.x + (sketchSelectionPoint.y - selected.start.y) * direction.y) / lengthSquared))
        var intersections: [(point: CGPoint, t: CGFloat)] = []
        for (otherIndex, entity) in document.entities.enumerated() where otherIndex != index {
            for segment in sketchSegments(for: entity) {
                guard let hit = segmentIntersection(selected.start, selected.end, segment.0, segment.1) else { continue }
                intersections.append((hit.point, hit.firstT))
            }
        }
        guard let intersection = intersections.min(by: { abs($0.t - clickT) < abs($1.t - clickT) }) else {
            notice = "所选直线没有与其他直线或矩形边相交。"
            return
        }
        var trimmed = selected
        if clickT < intersection.t { trimmed.start = intersection.point }
        else { trimmed.end = intersection.point }
        guard commitSketchEntityEdit(at: index,entity: trimmed) else { return }
        selectedEntityID = selected.id
        notice = "已修剪所选直线。"
    }

    func offsetSelectedSketchEntity() {
        guard isEditingSketch else { return }
        guard let entity = selectedSketchEntity else {
            notice = "请先选择要偏移的草图实体。"
            return
        }
        guard entity.rectangleCorners == nil else {
            notice = "旋转矩形与平行四边形的等距偏移正在补充。"
            return
        }
        let distance = CGFloat(max(0.01, sketchOffsetDistance))
        var copy = entity
        copy.id = UUID()
        copy.tangentAttachment = nil
        switch entity.tool {
        case .line:
            let dx = entity.end.x - entity.start.x
            let dy = entity.end.y - entity.start.y
            let length = hypot(dx, dy)
            guard length > 1e-8 else { return }
            var nx = -dy / length
            var ny = dx / length
            let midX = (entity.start.x + entity.end.x) * 0.5
            let midY = (entity.start.y + entity.end.y) * 0.5
            if midX * nx + midY * ny < 0 { nx = -nx; ny = -ny }
            let ox = nx * distance
            let oy = ny * distance
            copy.start = CGPoint(x: entity.start.x + ox, y: entity.start.y + oy)
            copy.end = CGPoint(x: entity.end.x + ox, y: entity.end.y + oy)
        case .polygon where entity.polygonCircleMode != nil:
            let radius = hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y)
            let increment = entity.polygonCircleMode == .inscribed ? distance : distance/cos(.pi/CGFloat(entity.polygonSideCount ?? 6))
            let factor = (radius+increment)/max(radius,1e-8)
            copy.end = CGPoint(x: entity.start.x+(entity.end.x-entity.start.x)*factor,y: entity.start.y+(entity.end.y-entity.start.y)*factor)
        case .rectangle, .polygon:
            copy.start = CGPoint(x: min(entity.start.x, entity.end.x) - distance, y: min(entity.start.y, entity.end.y) - distance)
            copy.end = CGPoint(x: max(entity.start.x, entity.end.x) + distance, y: max(entity.start.y, entity.end.y) + distance)
        case .slot:
            if let center=entity.slotArcCenter {
                let pathRadius=hypot(entity.start.x-center.x,entity.start.y-center.y)
                guard CGFloat(entity.slotWidth ?? 0)/2+distance < pathRadius else {
                    notice = "圆弧槽偏移量不能超过内侧圆弧半径。"
                    return
                }
            }
            copy.slotWidth = Double(CGFloat(entity.slotWidth ?? 0) + 2*distance)
        case .ellipse:
            notice = "椭圆的等距偏移需要椭圆曲线拟合，当前尚未实现。"
            return
        case .point:
            notice = "草图点没有可偏移的边界。"
            return
        case .spline, .text:
            notice = "当前草图实体不支持偏移。"
            return
        case .circle, .arc:
            let radius = hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
            let dx = entity.end.x - entity.start.x
            let dy = entity.end.y - entity.start.y
            let scale = (radius + distance) / max(radius, 1e-8)
            copy.end = CGPoint(x: entity.start.x + dx * scale, y: entity.start.y + dy * scale)
        case .select:
            return
        }
        if copy.drivingSize != nil {
            copy.drivingSize = Double(hypot(copy.end.x-copy.start.x,copy.end.y-copy.start.y))
        }
        if copy.drivingWidth != nil { copy.drivingWidth = SketchParameter.width.value(in: copy) }
        if copy.drivingHeight != nil { copy.drivingHeight = SketchParameter.height.value(in: copy) }
        recordDocumentEdit()
        document.entities.append(copy)
        if entity.tool == .circle || entity.tool == .arc {
            let concentric=SketchLink(
                kind:.concentric,
                first:SketchPointReference(entityID:entity.id,position:.start),
                second:SketchPointReference(entityID:copy.id,position:.start)
            )
            document.sketchLinks=(document.sketchLinks ?? [])+[concentric]
        }
        selectionItems=[.sketchEntity(copy.id)]
        syncLegacySelectionState()
        selectedTreeItem = sketchEntityTreeTitle(copy.id) ?? "草图"
        notice = "已按 \(String(format: "%.2f", Double(distance))) 偏移实体。"
    }

    func mirrorSelectedSketchEntity(horizontal: Bool = false) {
        guard isEditingSketch else { return }
        guard let entity = selectedSketchEntity else {
            notice = "请先选择要镜像的草图实体。"
            return
        }
        var copy = entity
        copy.id = UUID()
        copy.tangentAttachment = nil
        if horizontal {
            copy.start.y = -entity.start.y
            copy.end.y = -entity.end.y
        } else {
            copy.start.x = -entity.start.x
            copy.end.x = -entity.end.x
        }
        if entity.tool == .arc { copy.arcSweepRadians = -Double(entity.arcSweep) }
        if entity.tool == .slot, let center=entity.slotArcCenter {
            copy.slotArcCenter = horizontal ? CGPoint(x:center.x,y:-center.y) : CGPoint(x:-center.x,y:center.y)
            copy.slotArcSweepRadians = -(entity.slotArcSweepRadians ?? 0)
        }
        copy.ellipseMinorEnd = entity.ellipseMinorEnd.map { horizontal ? CGPoint(x:$0.x,y:-$0.y) : CGPoint(x:-$0.x,y:$0.y) }
        copy.rectangleCorners = entity.rectangleCorners?.map {
            horizontal ? CGPoint(x: $0.x,y: -$0.y) : CGPoint(x: -$0.x,y: $0.y)
        }
        recordDocumentEdit()
        document.entities.append(copy)
        selectedEntityID = copy.id
        selectedTreeItem = sketchEntityTreeTitle(copy.id) ?? "草图"
        notice = horizontal ? "已围绕草图水平中心轴镜像。" : "已围绕草图竖直中心轴镜像。"
    }

    func patternSelectedSketchEntity() {
        guard isEditingSketch else { return }
        guard let entity = selectedSketchEntity else {
            notice = "请先选择要线性阵列的草图实体。"
            return
        }
        let count = min(10, max(2, sketchPatternCount))
        let spacing = CGFloat(max(0.01, sketchPatternSpacing))
        var copies: [SketchEntity] = []
        for instance in 1..<count {
            var copy = entity
            copy.id = UUID()
            copy.tangentAttachment = nil
            let offset = CGFloat(instance) * spacing
            if sketchPatternAlongY {
                copy.start.y += offset
                copy.end.y += offset
            } else {
                copy.start.x += offset
                copy.end.x += offset
            }
            if let center=entity.slotArcCenter { copy.slotArcCenter=CGPoint(x:center.x+(sketchPatternAlongY ? 0 : offset),y:center.y+(sketchPatternAlongY ? offset : 0)) }
            copy.rectangleCorners = entity.rectangleCorners?.map {
                CGPoint(x: $0.x+(sketchPatternAlongY ? 0 : offset),y: $0.y+(sketchPatternAlongY ? offset : 0))
            }
            if let minor=entity.ellipseMinorEnd { copy.ellipseMinorEnd=CGPoint(x:minor.x+(sketchPatternAlongY ? 0 : offset),y:minor.y+(sketchPatternAlongY ? offset : 0)) }
            copies.append(copy)
        }
        recordDocumentEdit()
        document.entities.append(contentsOf: copies)
        let lastCopyID = copies.last?.id ?? entity.id
        selectedEntityID = lastCopyID
        selectedTreeItem = sketchEntityTreeTitle(lastCopyID) ?? "草图"
        notice = "已沿 \(sketchPatternAlongY ? "Y" : "X") 方向阵列，共 \(count) 个实例。"
    }

    func measureSelection() {
        guard let entity = selectedSketchEntity else {
            showMassProperties()
            return
        }
        switch entity.tool {
        case .line:
            if entity.isInfinite == true { notice = "无限直线，角度：\(String(format: "%.3f", SketchParameter.angle.value(in: entity)))°"; return }
            notice = "直线长度：\(String(format: "%.3f", Double(hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y))))"
        case .rectangle:
            let width = SketchParameter.width.value(in: entity)
            let height = SketchParameter.height.value(in: entity)
            notice = "矩形：宽 \(String(format: "%.3f", Double(width))) × 高 \(String(format: "%.3f", Double(height)))"
        case .circle, .arc:
            let diameter = 2 * hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
            notice = "圆直径：\(String(format: "%.3f", Double(diameter)))"
        case .ellipse:
            notice = "椭圆：主轴半径 \(String(format:"%.3f",SketchParameter.radius.value(in:entity)))，次轴半径 \(String(format:"%.3f",SketchParameter.minorRadius.value(in:entity)))"
        case .slot:
            notice = "槽口：总长 \(String(format: "%.3f", SketchParameter.length.value(in: entity)))，宽 \(String(format: "%.3f", entity.slotWidth ?? 0))"
        case .polygon:
            let vertices = entity.polygonVertices
            let width = (vertices.map(\.x).max() ?? 0)-(vertices.map(\.x).min() ?? 0)
            let height = (vertices.map(\.y).max() ?? 0)-(vertices.map(\.y).min() ?? 0)
            notice = "\(entity.polygonSideCount ?? 5) 边形范围：宽 \(String(format: "%.3f", Double(width))) × 高 \(String(format: "%.3f", Double(height)))"
        case .point:
            notice = "草图点：X \(String(format: "%.3f", Double(entity.start.x)))，Y \(String(format: "%.3f", Double(entity.start.y)))"
        case .spline:
            let points=SketchSplineGeometry.sample(entity.splinePoints ?? [])
            let length=zip(points,points.dropFirst()).reduce(CGFloat.zero) { $0+hypot($1.0.x-$1.1.x,$1.0.y-$1.1.y) }
            notice = "样条曲线长度：\(String(format:"%.3f",Double(length)))"
        case .text:
            notice = "草图文本：\(entity.textContent ?? "")"
        case .select:
            notice = "请选择一个草图实体进行测量。"
        }
    }

    func startDimensionEdit() {
        guard canEditDimension else { return }
        isManagingRelations = false
        isEditingDimension = true
        sketchTool = .select
        dimensionSelections.removeAll()
        dimensionDraft = nil
        dimensionEditorActive = false
        sketchDimensionAxis = .horizontal
        dimensionIsAngle = false
        if let entity=selectedSketchEntity,
           entity.isInfinite != true,
           [.line,.circle,.arc,.rectangle,.polygon,.slot,.ellipse].contains(entity.tool),
           !(entity.relations ?? []).contains(.fixed) {
            let reference=SketchDimensionReference(entityID:entity.id)
            dimensionSelections=[reference]
            selectionItems=[.sketchEntity(entity.id)]
            syncLegacySelectionState()
            loadSingleDimensionValue(entity)
            notice = "已选择\(entity.tool.rawValue)；单击空白处放置尺寸，或继续选择第二个对象。"
        } else {
            selectionItems.removeAll()
            selectedEntityID=nil
            relationTargetID=nil
            notice = "智能尺寸：选择直线、圆、圆弧、点或端点；可继续选择第二个对象。"
        }
        managerTab = .property
        commandTab = .sketch
    }

    private func loadSingleDimensionValue(_ entity:SketchEntity) {
        switch entity.tool {
        case .line:
            sketchDimensionValue=SketchParameter.length.value(in:entity)
        case .circle:
            sketchDimensionValue=SketchParameter.radius.value(in:entity)
        case .arc:
            sketchDimensionValue=Double(entity.arcRadius)
        case .rectangle:
            sketchDimensionValue=SketchParameter.width.value(in:entity)
        case .ellipse:
            sketchDimensionValue=SketchParameter.majorRadius.value(in:entity)
        case .slot:
            sketchDimensionValue=SketchParameter.length.value(in:entity)
        case .polygon:
            sketchDimensionValue=entity.polygonCircleMode != nil
                ? SketchParameter.radius.value(in:entity)
                : SketchParameter.diameter.value(in:entity)/2
        default:
            break
        }
    }

    private func dimensionPoint(_ reference:SketchDimensionReference)->CGPoint? {
        guard let position=reference.point,
              let entity=document.entities.first(where:{$0.id == reference.entityID}) else { return nil }
        switch entity.tool {
        case .line:
            return position == .start ? entity.start : entity.end
        case .point,.circle:
            return position == .start ? entity.start : nil
        default:
            return nil
        }
    }

    private func dimensionLine(_ reference:SketchDimensionReference)->SketchEntity? {
        guard reference.point == nil,
              let entity=document.entities.first(where:{$0.id == reference.entityID}),
              entity.tool == .line, entity.isInfinite != true else { return nil }
        return entity
    }

    private func inferredPointDimensionKind(_ first:CGPoint,_ second:CGPoint,placement:CGPoint)->SketchDimensionConstraint.Kind {
        let dx=second.x-first.x,dy=second.y-first.y
        if abs(dy) < 1e-8 { return .horizontal }
        if abs(dx) < 1e-8 { return .vertical }
        let length=max(hypot(dx,dy),1e-12)
        let middle=CGPoint(x:(first.x+second.x)/2,y:(first.y+second.y)/2)
        let ux=dx/length,uy=dy/length
        let vx=placement.x-middle.x,vy=placement.y-middle.y
        let scores:[(SketchDimensionConstraint.Kind,CGFloat)]=[
            (.distance,abs(vx*ux+vy*uy)),
            (.horizontal,abs(placement.x-middle.x)),
            (.vertical,abs(placement.y-middle.y))
        ]
        return scores.min(by:{$0.1<$1.1})?.0 ?? .distance
    }

    private func makeDimensionConstraint(
        first: SketchDimensionReference,
        second: SketchDimensionReference,
        placement: CGPoint
    ) -> SketchDimensionConstraint? {
        if let a = dimensionPoint(first), let b = dimensionPoint(second) {
            let kind = inferredPointDimensionKind(a, b, placement: placement)
            let value: Double
            switch kind {
            case .distance: value = Double(hypot(b.x - a.x, b.y - a.y))
            case .horizontal: value = Double(abs(b.x - a.x))
            case .vertical: value = Double(abs(b.y - a.y))
            case .angle: value = Double(atan2(b.y - a.y, b.x - a.x) * 180 / .pi)
            }
            guard kind == .angle || value > 1e-8 else { return nil }
            return SketchDimensionConstraint(first: first, second: second, kind: kind, value: value, labelPosition: placement)
        }
        if let point = dimensionPoint(first), let line = dimensionLine(second) {
            let dx = line.end.x - line.start.x, dy = line.end.y - line.start.y, length = hypot(dx, dy)
            guard length > 1e-8 else { return nil }
            let value = Double(abs(dx * (point.y - line.start.y) - dy * (point.x - line.start.x)) / length)
            guard value > 1e-8 else { return nil }
            return SketchDimensionConstraint(first: first, second: second, kind: .distance, value: value, labelPosition: placement)
        }
        if dimensionLine(first) != nil, dimensionPoint(second) != nil {
            return makeDimensionConstraint(first: second, second: first, placement: placement).map {
                SketchDimensionConstraint(first: first, second: second, kind: $0.kind, value: $0.value, labelPosition: placement)
            }
        }
        if let a = dimensionLine(first), let b = dimensionLine(second) {
            let adx = a.end.x - a.start.x, ady = a.end.y - a.start.y
            let bdx = b.end.x - b.start.x, bdy = b.end.y - b.start.y
            let al = hypot(adx, ady), bl = hypot(bdx, bdy)
            guard al > 1e-8, bl > 1e-8 else { return nil }
            if abs(adx * bdy - ady * bdx) / (al * bl) < 0.015 {
                let value = Double(abs(bdx * (a.start.y - b.start.y) - bdy * (a.start.x - b.start.x)) / bl)
                guard value > 1e-8 else { return nil }
                return SketchDimensionConstraint(first: first, second: second, kind: .distance, value: value, labelPosition: placement)
            } else {
                let angleA = atan2(ady, adx)
                let angleB = atan2(bdy, bdx)
                var deg = Double((angleB - angleA) * 180 / .pi)
                while deg > 180 { deg -= 360 }
                while deg < -180 { deg += 360 }
                return SketchDimensionConstraint(first: first, second: second, kind: .angle, value: deg, labelPosition: placement)
            }
        }
        return nil
    }

    func updateDimensionPlacement(_ placement:CGPoint) {
        guard isEditingDimension,!dimensionEditorActive else { return }
        if dimensionSelections.count == 1,
           let reference=dimensionSelections.first,
           reference.point == nil,
           let line=dimensionLine(reference) {
            let first=SketchDimensionReference(entityID:line.id,point:.start)
            let second=SketchDimensionReference(entityID:line.id,point:.end)
            dimensionDraft=makeDimensionConstraint(first:first,second:second,placement:placement)
        } else if dimensionSelections.count == 2 {
            dimensionDraft=makeDimensionConstraint(first:dimensionSelections[0],second:dimensionSelections[1],placement:placement)
        }
        if let dimensionDraft {
            sketchDimensionValue = dimensionDraft.value
            dimensionIsAngle = dimensionDraft.kind == .angle
        }
    }

    func handleDimensionClick(at placement:CGPoint,screenPoint:CGPoint,tolerance:CGFloat) {
        guard isEditingDimension else { return }
        if dimensionEditorActive {
            notice="先确认或取消当前尺寸。"
            return
        }
        if let item=sketchSelectionItem(at:placement,tolerance:tolerance),
           let reference=item.dimensionReference {
            if dimensionSelections.contains(reference) {
                dimensionSelections.removeAll { $0 == reference }
            } else if dimensionSelections.count < 2 {
                if reference.point == nil,
                   let entity=document.entities.first(where:{$0.id == reference.entityID}),
                   ![.line,.circle,.arc].contains(entity.tool) {
                    notice="该对象暂不支持交互式智能尺寸；请使用属性面板参数。"
                    return
                }
                dimensionSelections.append(reference)
            } else {
                dimensionSelections=[reference]
            }
            selectionItems=dimensionSelections.map { ref in
                ref.point.map { .sketchPoint(SketchPointReference(entityID:ref.entityID,position:$0)) } ?? .sketchEntity(ref.entityID)
            }
            syncLegacySelectionState()
            isManagingRelations=false
            dimensionDraft=nil
            if dimensionSelections.count == 1,
               let entity=document.entities.first(where:{$0.id == reference.entityID}),
               reference.point == nil {
                loadSingleDimensionValue(entity)
            }
            updateDimensionPlacement(placement)
            notice=dimensionSelections.count == 1
                ? "已选择第一个对象；可选择第二个对象，或在空白处放置尺寸。"
                : "已选择两个对象；移动鼠标选择尺寸方向，再单击空白处放置。"
            return
        }

        updateDimensionPlacement(placement)
        if let draft=dimensionDraft {
            sketchDimensionValue=draft.value
            dimensionIsAngle = draft.kind == .angle
            dimensionEditorPoint=screenPoint
            dimensionEditorActive=true
            notice="输入尺寸值，按回车或属性管理器确认。"
            return
        }
        if dimensionSelections.count == 1,
           let reference=dimensionSelections.first,
           reference.point == nil,
           let entity=document.entities.first(where:{$0.id == reference.entityID}),
           [.circle,.arc,.rectangle,.polygon,.slot,.ellipse].contains(entity.tool) {
            loadSingleDimensionValue(entity)
            dimensionEditorPoint=screenPoint
            dimensionEditorActive=true
            return
        }
        notice=dimensionSelections.isEmpty ? "请先选择要标注的草图对象。" : "该组合需要再选择一个兼容的点或直线。"
    }

    func dimensionPreview(for entity: SketchEntity) -> SketchEntity {
        guard isEditingDimension, dimensionDraft == nil, entity.id == selectedEntityID,
              sketchDimensionValue.isFinite, sketchDimensionValue > 0 || (dimensionIsAngle && entity.tool == .line) else { return entity }
        var preview = entity
        let value = CGFloat(sketchDimensionValue)
        switch preview.tool {
        case .line:
            if dimensionIsAngle {
                // Angular dimension: set line angle in degrees
                let length = hypot(preview.end.x - preview.start.x, preview.end.y - preview.start.y)
                guard length > 1e-8 else { return entity }
                let angle = value * .pi / 180
                preview.end = CGPoint(x: preview.start.x + length * cos(angle), y: preview.start.y + length * sin(angle))
            } else {
                let dx = preview.end.x - preview.start.x
                let dy = preview.end.y - preview.start.y
                let length = hypot(dx, dy)
                guard length > 1e-8 else { return entity }
                preview.end = CGPoint(x: preview.start.x + dx * value / length, y: preview.start.y + dy * value / length)
            }
        case .rectangle:
            let parameter: SketchParameter = sketchDimensionAxis == .horizontal ? .width : .height
            if let changed = parameter.applying(sketchDimensionValue, to: preview) { preview = changed }
        case .polygon:
            if preview.polygonCircleMode != nil {
                // Polygon with circle mode: adjust radius
                let currentRadius = hypot(preview.end.x - preview.start.x, preview.end.y - preview.start.y)
                guard currentRadius > 1e-8 else { return entity }
                let factor = value / currentRadius
                preview.end = CGPoint(x: preview.start.x + (preview.end.x - preview.start.x) * factor,
                                     y: preview.start.y + (preview.end.y - preview.start.y) * factor)
            } else {
                // Axis-aligned polygon: scale uniformly from center
                let parameter: SketchParameter = sketchDimensionAxis == .horizontal ? .width : .height
                if let changed = parameter.applying(sketchDimensionValue * 2, to: preview) { preview = changed }
            }
        case .slot:
            if let updated = SketchParameter.length.applying(Double(value), to: preview) { preview = updated }
        case .ellipse:
            if let updated = SketchParameter.majorRadius.applying(Double(value), to: preview) { preview = updated }
        case .arc:
            let currentRadius = preview.arcRadius
            guard currentRadius > 1e-8 else { return entity }
            let factor = value / currentRadius
            preview.end = CGPoint(x: preview.start.x + (preview.end.x - preview.start.x) * factor,
                                 y: preview.start.y + (preview.end.y - preview.start.y) * factor)
        case .point, .spline, .text:
            return entity
        case .circle:
            let dx = preview.end.x - preview.start.x
            let dy = preview.end.y - preview.start.y
            let radius = hypot(dx, dy)
            if radius > 1e-8 {
                preview.end = CGPoint(x: preview.start.x + dx * value / radius, y: preview.start.y + dy * value / radius)
            } else {
                preview.end = CGPoint(x: preview.start.x + value, y: preview.start.y)
            }
        case .select:
            return entity
        }
        return preview
    }

    func finishDimensionEdit() {
        guard isEditingDimension,sketchDimensionValue.isFinite else {
            notice = "尺寸必须是有效数值。"
            return
        }
        if var dimension = dimensionDraft {
            if dimension.kind == .angle {
                guard sketchDimensionValue.isFinite, abs(sketchDimensionValue) <= 360 else {
                    notice = "角度必须在 -360° 到 360° 之间。"
                    return
                }
            } else {
                guard sketchDimensionValue > 1e-8 else {
                    notice = "尺寸必须大于零。"
                    return
                }
            }
            dimension.value = sketchDimensionValue
            var dimensions = document.sketchDimensions ?? []
            dimensions.removeAll {
                $0.kind == dimension.kind &&
                (($0.first == dimension.first && $0.second == dimension.second) ||
                 ($0.first == dimension.second && $0.second == dimension.first))
            }
            dimensions.append(dimension)
            guard let solved = SketchRelationSolver.solve(
                original: document.entities,
                proposed: document.entities,
                links: document.sketchLinks ?? [],
                dimensions: dimensions,
                drivingID: dimension.second.entityID
            ) else {
                notice = "该尺寸与现有关系或驱动尺寸冲突。"
                return
            }
            var candidate = document
            candidate.entities = solved
            candidate.sketchDimensions = dimensions
            guard let validated = validatedSketchRebuildDocument(candidate) else { return }
            recordDocumentEdit()
            document = validated
            let label = dimension.kind.rawValue
            isEditingDimension = false
            dimensionSelections.removeAll()
            dimensionDraft = nil
            dimensionEditorActive = false
            notice = "已添加\(label)：\(String(format: "%.3f", sketchDimensionValue))。"
            return
        }
        guard let selectedEntityID,
              let index = document.entities.firstIndex(where: { $0.id == selectedEntityID }) else {
            notice="请先选择可标注的草图实体。"
            return
        }
        var entity = document.entities[index]
        if entity.tool == .arc && entity.filletInfo != nil {
            guard updateFilletArcRadius(arcID: entity.id, newRadius: sketchDimensionValue) else { return }
            isEditingDimension = false
            dimensionSelections.removeAll()
            dimensionDraft = nil
            dimensionEditorActive = false
            notice = "已更新圆角半径：\(String(format: "%.3f", sketchDimensionValue))。"
            return
        }
        let value = CGFloat(sketchDimensionValue)
        switch entity.tool {
        case .line:
            if dimensionIsAngle {
                guard value.isFinite else {
                    notice = "角度必须是有效数值。"
                    return
                }
                let length = hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
                guard length > 1e-8 else {
                    notice = "零长度直线无法设置角度。"
                    return
                }
                let angle = value * .pi / 180
                entity.end = CGPoint(x: entity.start.x + length * cos(angle), y: entity.start.y + length * sin(angle))
            } else {
                guard value > 0 else {
                    notice = "长度必须大于零。"
                    return
                }
                let dx = entity.end.x - entity.start.x
                let dy = entity.end.y - entity.start.y
                let currentLength = hypot(dx, dy)
                guard currentLength > 1e-8 else {
                    notice = "零长度直线无法设置长度。"
                    return
                }
                let scale = value / currentLength
                entity.end = CGPoint(x: entity.start.x + dx * scale, y: entity.start.y + dy * scale)
            }
        case .rectangle:
            let parameter: SketchParameter = sketchDimensionAxis == .horizontal ? .width : .height
            guard let changed = parameter.applying(sketchDimensionValue, to: entity) else { return }
            entity = changed
        case .polygon:
            if entity.polygonCircleMode != nil {
                let currentRadius = hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
                guard currentRadius > 1e-8 else { return }
                let factor = value / currentRadius
                entity.end = CGPoint(x: entity.start.x + (entity.end.x - entity.start.x) * factor,
                                    y: entity.start.y + (entity.end.y - entity.start.y) * factor)
            } else {
                let parameter: SketchParameter = sketchDimensionAxis == .horizontal ? .width : .height
                guard let changed = parameter.applying(sketchDimensionValue * 2, to: entity) else { return }
                entity = changed
            }
        case .slot:
            guard let updated = SketchParameter.length.applying(Double(value), to: entity) else { return }
            entity = updated
        case .ellipse:
            guard let updated = SketchParameter.majorRadius.applying(Double(value), to: entity) else { return }
            entity = updated
        case .arc:
            let currentRadius = entity.arcRadius
            guard currentRadius > 1e-8 else { return }
            let factor = value / currentRadius
            entity.end = CGPoint(x: entity.start.x + (entity.end.x - entity.start.x) * factor,
                                y: entity.start.y + (entity.end.y - entity.start.y) * factor)
        case .circle:
            let dx = entity.end.x - entity.start.x
            let dy = entity.end.y - entity.start.y
            let currentRadius = hypot(dx, dy)
            if currentRadius > 1e-8 {
                let scale = value / currentRadius
                entity.end = CGPoint(x: entity.start.x + dx * scale, y: entity.start.y + dy * scale)
            } else {
                entity.end = CGPoint(x: entity.start.x + value, y: entity.start.y)
            }
        case .point, .spline, .text:
            return
        case .select:
            return
        }
        // Set driving dimensions for applicable entity types (not for angle dimensions)
        if !dimensionIsAngle && (entity.tool == .line || entity.tool == .circle || entity.tool == .arc) {
            entity.drivingSize = sketchDimensionValue
        }
        if entity.tool == .rectangle {
            if sketchDimensionAxis == .horizontal { entity.drivingWidth = sketchDimensionValue }
            else { entity.drivingHeight = sketchDimensionValue }
        }
        guard commitSketchEntityEdit(at: index,entity: entity) else { return }
        isEditingDimension = false
        dimensionSelections.removeAll()
        dimensionDraft=nil
        dimensionEditorActive=false
        notice = dimensionIsAngle ? "已更新直线角度：\(String(format: "%.3f", sketchDimensionValue))°。" : "已更新草图尺寸：\(String(format: "%.3f", sketchDimensionValue))。"
    }

    func cancelDimensionEdit() {
        guard isEditingDimension else { return }
        isEditingDimension = false
        dimensionSelections.removeAll()
        dimensionDraft=nil
        dimensionEditorActive=false
        managerTab = .property
        commandTab = .sketch
    }

    func showMassProperties() {
        guard hasSolidBody || !visibleImportedMeshBodies.isEmpty else {
            notice = "当前模型没有可计算质量属性的实体。"
            return
        }
        do {
            if hasSolidBody, let mesh = try GeometryService.shared.buildExtrusion(document: document) {
                let importedVol = visibleImportedMeshBodies.reduce(0.0) { $0 + $1.volume }
                notice = "实体体积：\(String(format: "%.3f", mesh.volume + importedVol)) 模型单位³"
            } else {
                let importedVol = visibleImportedMeshBodies.reduce(0.0) { $0 + $1.volume }
                notice = "网格体积：\(String(format: "%.3f", importedVol)) 模型单位³"
            }
        } catch {
            notice = "质量属性计算失败：\(error.localizedDescription)"
        }
    }

    func sketchEntityTreeTitle(_ entityID: UUID) -> String? {
        guard let index = document.entities.firstIndex(where: { $0.id == entityID }) else { return nil }
        let entity = document.entities[index]
        let ordinal = document.entities[...index].filter { $0.tool == entity.tool }.count
        return "草图实体 · \(entity.tool.rawValue)\(ordinal)"
    }

    var sketchAnalysis: SketchAnalysisResult {
        SketchRelationSolver.analyze(
            entities: document.entities,
            links: document.sketchLinks ?? [],
            dimensions: document.sketchDimensions ?? []
        )
    }

    private func supportsRevolution(_ entity: SketchEntity, around axis: RevolutionAxis) -> Bool {
        switch entity.tool {
        case .rectangle, .polygon:
            let vertices = entity.tool == .polygon ? entity.polygonVertices : entity.rectangleVertices
            let coordinates = vertices.map { axis == .vertical ? $0.x : $0.y }
            let minimum = coordinates.min() ?? 0
            let maximum = coordinates.max() ?? 0
            return minimum > 0.005 || maximum < -0.005
        case .circle:
            let radius = hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
            let axisDistance = abs(axis == .vertical ? entity.start.x : entity.start.y)
            return radius > 0.005 && axisDistance > radius + 0.005
        case .ellipse:
            let major = hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y)
            let minor = SketchEllipseGeometry.minorRadius(entity)
            let maxR = max(major, minor)
            let axisDistance = abs(axis == .vertical ? entity.start.x : entity.start.y)
            return major > 0.005 && minor > 0.005 && axisDistance > maxR + 0.005
        case .slot:
            let half = CGFloat((entity.slotWidth ?? 0) * 0.5)
            guard half > 0.0025 else { return false }
            if let center = entity.slotArcCenter, let sweep = entity.slotArcSweepRadians {
                let pathR = hypot(entity.start.x - center.x, entity.start.y - center.y)
                let centerCoord = axis == .vertical ? center.x : center.y
                return abs(sweep) > 1e-4 && abs(centerCoord) > pathR + half + 0.005
            }
            let a = axis == .vertical ? entity.start.x : entity.start.y
            let b = axis == .vertical ? entity.end.x : entity.end.y
            let minVal = min(a, b) - half
            let maxVal = max(a, b) + half
            return minVal > 0.005 || maxVal < -0.005
        case .line, .arc:
            guard entity.isInfinite != true,
                  case .success(let contour) = SketchLoopValidator.contour(seedEntityID: entity.id, in: document.entities) else {
                return false
            }
            var minVal = CGFloat.infinity
            var maxVal = -CGFloat.infinity
            for seg in contour.outerLoop {
                let c0 = axis == .vertical ? seg.startPoint.x : seg.startPoint.y
                let c1 = axis == .vertical ? seg.endPoint.x : seg.endPoint.y
                minVal = min(minVal, min(c0, c1))
                maxVal = max(maxVal, max(c0, c1))
                if case .arc(let center, let radius, let startAngle, let sweep) = seg {
                    for k in 1..<8 {
                        let th = startAngle + sweep * Double(k) / 8.0
                        let coord = axis == .vertical ? center.x + CGFloat(radius * cos(th)) : center.y + CGFloat(radius * sin(th))
                        minVal = min(minVal, coord)
                        maxVal = max(maxVal, coord)
                    }
                }
            }
            return minVal > 0.005 || maxVal < -0.005
        case .point, .spline, .text, .select:
            return false
        }
    }

    private func defaultRevolutionAxis(for entity: SketchEntity) -> RevolutionAxis {
        if supportsRevolution(entity, around: .vertical) { return .vertical }
        if supportsRevolution(entity, around: .horizontal) { return .horizontal }
        return .vertical
    }

    func activateSketch(_ id: UUID) { selectNormalSketch(id) }

    func selectNormalSketch(_ id:UUID,entityID:UUID?=nil,additive:Bool=false) {
        if additive, let selectedNormalSketchID, selectedNormalSketchID != id {
            // Relations are sketch-local; do not keep stale sketch picks after
            // activating a different sketch.
            selectionItems.removeAll { $0.sketchEntityID != nil }
        }
        document.activateSketch(id)
        selectedNormalSketchID=id
        if let entityID {
            applyWorkspaceSelection(.sketchEntity(entityID),additive:additive)
        } else if !additive {
            clearWorkspaceSelection()
        }
        if !additive { selectedSolidFace=nil; selectedSolidFaceID=nil }
        selectedTreeItem="草图"
        if isEditingExtrusion { extrusionSourceID=extrudableSketchEntity?.id }
        if isEditingRevolution { revolutionSourceID=extrudableSketchEntity?.id; if let source=extrudableSketchEntity { revolutionAxis=defaultRevolutionAxis(for:source) } }
        if isEditingCutExtrusion { cutExtrusionSourceID=cuttableSketchEntity?.id; cutExtrusionParameters.fromBaseEnd=activeSketchMatchesBase && document.sketchSupport == nil }
        if isEditingCutRevolution { cutRevolutionSourceID=cuttableSketchEntity?.id; if let source=cuttableSketchEntity { cutRevolutionAxis=defaultRevolutionAxis(for:source) } }
    }

    func editProfileStep(_ id: UUID) {
        editFeatureStep(id)
    }

    func editFeatureStep(_ id: UUID) {
        guard let step = document.effectiveFeatures.first(where: { $0.id == id }) else { return }
        switch step.kind {
        case .bossExtrude, .cutExtrude:
            guard let sourceID = step.extrusion?.sourceEntityID,
                  let sketch = document.sketch(containing: sourceID) else { return }
            document.activateSketch(sketch.id)
            selectedNormalSketchID = sketch.id
            selectedEntityID = sourceID
            beginProfileSelection(step.isCut ? 2 : 0)
            editingFeatureStepID = step.id
            selectNormalSketch(sketch.id, entityID: sourceID)
            if let e = step.extrusion {
                if step.isCut {
                    cutExtrusionDepth = e.depth
                    cutExtrusionParameters = e.parameters ?? ExtrusionParameters(reversed: true)
                } else {
                    extrusionDepth = e.depth
                    extrusionParameters = e.parameters ?? ExtrusionParameters()
                }
            }
        case .bossRevolve, .cutRevolve:
            guard let sourceID = step.revolution?.sourceEntityID,
                  let sketch = document.sketch(containing: sourceID) else { return }
            document.activateSketch(sketch.id)
            selectedNormalSketchID = sketch.id
            selectedEntityID = sourceID
            beginProfileSelection(step.isCut ? 3 : 1)
            editingFeatureStepID = step.id
            selectNormalSketch(sketch.id, entityID: sourceID)
            if let r = step.revolution {
                if step.isCut {
                    cutRevolutionAxis = r.axis
                    cutRevolutionParameters = r.parameters ?? RevolutionParameters()
                } else {
                    revolutionAxis = r.axis
                    revolutionParameters = r.parameters ?? RevolutionParameters()
                }
            }
        case .holeWizard:
            guard let hole = step.hole else { return }
            cancelCurrentTool()
            showFeaturePreview = true
            editingFeatureStepID = step.id
            holeDraft = hole
            isEditingHoleWizard = true
            holePositionsTab = false
            managerTab = .property
            commandTab = .features
            notice = "正在编辑 \(step.displayName)。"
        case .linearPattern:
            guard let pattern = step.linearPattern else { return }
            cancelCurrentTool()
            showFeaturePreview = true
            editingFeatureStepID = step.id
            patternInstanceCount = pattern.instanceCount
            patternSpacing = pattern.spacing
            patternAxis = pattern.axis
            patternParameters = pattern.parameters ?? LinearPatternParameters()
            isEditingLinearPattern = true
            managerTab = .property
            commandTab = .features
            notice = "正在编辑 \(step.displayName)。"
        }
    }

    func setFeatureSuppressed(_ id: UUID, _ suppressed: Bool) {
        var candidate = document
        if candidate.featureHistory == nil {
            candidate.featureHistory = candidate.effectiveFeatures
        }
        guard let idx = candidate.featureHistory?.firstIndex(where: { $0.id == id }) else { return }
        candidate.featureHistory?[idx].isSuppressed = suppressed
        recordDocumentEdit()
        document = candidate
        if let outcome = historyOutcome(for: document), let failedIdx = outcome.failedFeatureIndex {
            let msg = outcome.diagnostics.indices.contains(failedIdx) ? outcome.diagnostics[failedIdx].message : "下游特征依赖的支撑面已失效。"
            notice = "已\(suppressed ? "压缩" : "解除压缩")特征；警告：\(msg)"
        } else {
            notice = "已\(suppressed ? "压缩" : "解除压缩")特征。"
        }
    }

    func deleteFeatureStep(_ id: UUID) {
        var candidate = document
        if candidate.featureHistory == nil {
            candidate.featureHistory = candidate.effectiveFeatures
        }
        guard let idx = candidate.featureHistory?.firstIndex(where: { $0.id == id }) else { return }
        let removed = candidate.featureHistory!.remove(at: idx)
        // Clear matching legacy slot if present.
        if candidate.extrusion?.sourceEntityID == removed.sketchID && !removed.isCut { candidate.extrusion = nil }
        if candidate.revolution?.sourceEntityID == removed.sketchID && !removed.isCut { candidate.revolution = nil }
        if candidate.cutExtrusion?.sourceEntityID == removed.sketchID && removed.isCut { candidate.cutExtrusion = nil }
        if candidate.cutRevolution?.sourceEntityID == removed.sketchID && removed.isCut { candidate.cutRevolution = nil }
        if removed.kind == .holeWizard { candidate.hole = candidate.featureHistory?.first(where: { $0.kind == .holeWizard })?.hole }
        if removed.kind == .linearPattern { candidate.linearPattern = candidate.featureHistory?.first(where: { $0.kind == .linearPattern })?.linearPattern }
        candidate.additionalFeatures?.removeAll { $0.id == id }
        recordDocumentEdit()
        document = candidate
        if let outcome = historyOutcome(for: document), let failedIdx = outcome.failedFeatureIndex {
            let msg = outcome.diagnostics.indices.contains(failedIdx) ? outcome.diagnostics[failedIdx].message : "下游特征依赖的支撑面已失效。"
            notice = "已删除特征；警告：\(msg)"
        } else {
            notice = "已删除特征：\(removed.displayName)。"
        }
    }

    func moveFeatureStep(_ id: UUID, delta: Int) {
        let steps = document.effectiveFeatures
        guard let sourceIndex = steps.firstIndex(where: { $0.id == id }) else { return }
        let destIndex = sourceIndex + delta
        switch FeatureHistoryOrdering.canReorder(steps, from: sourceIndex, to: destIndex, sketches: document.sketches) {
        case .failure(let issue):
            notice = issue.localizedDescription
        case .success(let reordered):
            var candidate = document
            candidate.featureHistory = reordered
            do {
                let (validated, _) = try validateFeatureCommit(candidate)
                recordDocumentEdit()
                document = validated
                notice = "已调整特征顺序。"
            } catch {
                notice = "无法调整顺序：\(error.localizedDescription)"
            }
        }
    }

    func deleteSketch(_ id: UUID) {
        guard let sketch = document.sketches.first(where: { $0.id == id }) else { return }
        let sketchEntityIDs = Set(sketch.entities.map(\.id))
        let usedByFeature = document.effectiveFeatures.contains { step in
            guard let sourceID = step.sketchID else { return false }
            return sketchEntityIDs.contains(sourceID)
        }
        guard !usedByFeature else {
            notice = "该草图已被建模特征引用，请先删除对应特征后再删除草图。"
            return
        }
        recordDocumentEdit()
        if document.activeSketchID == id || (document.sketchPlane != nil && document.activeSketchID == nil && document.sketches.last?.id == id) {
            document.sketchPlane = nil
            document.sketchSupport = nil
            document.sketchSupportRef = nil
            document.entities = []
            document.sketchLinks = nil
            document.sketchDimensions = nil
            document.activeSketchID = nil
            if isEditingSketch { finishSketch() }
        } else {
            document.storedSketches?.removeAll { $0.id == id }
        }
        document.sketchVisibility?.removeValue(forKey: id.uuidString)
        if selectedNormalSketchID == id { selectedNormalSketchID = nil }
        notice = "已删除草图。"
    }

    func setImportedBodyVisible(_ id: UUID, _ visible: Bool) {
        guard var bodies = document.importedBodies,
              let idx = bodies.firstIndex(where: { $0.id == id }) else { return }
        recordDocumentEdit()
        bodies[idx].visible = visible
        document.importedBodies = bodies
        notice = visible ? "已显示导入实体：\(bodies[idx].name)" : "已隐藏导入实体：\(bodies[idx].name)"
    }

    func deleteImportedBody(_ id: UUID) {
        guard var bodies = document.importedBodies,
              let idx = bodies.firstIndex(where: { $0.id == id }) else { return }
        let name = bodies[idx].name
        recordDocumentEdit()
        bodies.remove(at: idx)
        document.importedBodies = bodies.isEmpty ? nil : bodies
        notice = "已删除导入实体：\(name)"
    }

    func importModel() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = CADExchangeService.importableContentTypes
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        importModel(from: url)
    }

    func importModel(from url: URL) {
        do {
            let body = try CADExchangeService.importFile(at: url)
            recordDocumentEdit()
            var bodies = document.importedBodies ?? []
            bodies.append(body)
            document.importedBodies = bodies
            selectedTreeItem = body.name
            camera.fit(meshes: allVisibleMeshes, in: viewportSize)
            if !body.warnings.isEmpty {
                let warningText = body.warnings.joined(separator: "\n")
                notice = "已导入 \(body.name)（\(body.sourceFormat.rawValue)），包含注意事项。"
                exchangeAlertTitle = "导入提示（\(body.sourceFormat.rawValue)）"
                exchangeAlertMessage = warningText
                isShowingExchangeAlert = true
            } else {
                notice = "已导入：\(body.name)（\(body.sourceFormat.rawValue)）"
            }
        } catch {
            notice = "导入失败：\(error.localizedDescription)"
            exchangeAlertTitle = "导入失败"
            exchangeAlertMessage = error.localizedDescription
            isShowingExchangeAlert = true
        }
    }

    func exportModel(_ format: CADExportFormat) {
        let panel = NSSavePanel()
        panel.allowedContentTypes = CADExchangeService.contentTypes(for: format)
        panel.nameFieldStringValue = format.suggestedFilename(baseName: document.name)
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let url = panel.url else { return }
        exportModel(format, to: url)
    }

    func exportModel(_ format: CADExportFormat, to url: URL) {
        do {
            try CADExchangeService.exportDocument(document, format: format, to: url)
            notice = "已导出（\(format.menuTitle)）：\(url.lastPathComponent)"
        } catch {
            notice = "导出失败：\(error.localizedDescription)"
            exchangeAlertTitle = "导出失败"
            exchangeAlertMessage = error.localizedDescription
            isShowingExchangeAlert = true
        }
    }

    func setSketchVisible(_ id:UUID,_ visible:Bool) {
        let entityIDs=Set(document.sketches.first(where:{$0.id == id})?.entities.map(\.id) ?? [])
        recordDocumentEdit(); document.setSketchVisible(id,visible)
        if !visible {
            selectionItems.removeAll { item in
                item.sketchEntityID.map(entityIDs.contains) == true
            }
            syncLegacySelectionState()
            if selectedNormalSketchID == id { selectedNormalSketchID=nil }
        }
    }
    func setBodyVisible(_ visible:Bool) {
        recordDocumentEdit(); document.setBodyVisible(visible)
        if !visible {
            selectionItems.removeAll { item in
                switch item {
                case .solidFace,.solidEdge,.solidVertex: return true
                default: return false
                }
            }
            syncLegacySelectionState()
            selectedSolidFace=nil
        }
    }

    /// Clear only normal-view selection.  This deliberately does not cancel a
    /// feature or sketch session: an empty click in the viewport must not throw
    /// away parameters the user is currently editing.
    func clearNormalSelection() {
        guard !isChoosingPlane, !isEditingSketch, !isEditingFeatureCommand else { return }
        selectedNormalSketchID=nil
        clearWorkspaceSelection()
        selectedTreeItem=document.extrusion != nil || document.revolution != nil ? "零件1" : "原点"
    }

    private func beginProfileSelection(_ kind:Int) {
        prepareFeatureSession()
        isPickingRevolutionAxis=false
        isEditingSketch=false; isChoosingPlane=false
        isEditingExtrusion=kind == 0; isEditingRevolution=kind == 1
        isEditingCutExtrusion=kind == 2; isEditingCutRevolution=kind == 3
        extrusionSourceID=nil; revolutionSourceID=nil; cutExtrusionSourceID=nil; cutRevolutionSourceID=nil
        managerTab = .property; commandTab = .features
        notice="请选择普通视图或特征树中的草图轮廓。"
    }

    func enterSketchEditing(selecting entityID: UUID? = nil) {
        guard document.sketchPlane != nil else { return }
        selectedPlane = document.sketchPlane
        isChoosingPlane = false
        isEditingSketch = true
        managerTab = .property
        commandTab = .sketch
        if let entityID {
            selectionItems=[.sketchEntity(entityID)]
            syncLegacySelectionState()
        } else if !selectedSketchItems.isEmpty {
            syncLegacySelectionState()
        } else {
            selectedEntityID=nil
        }
        selectedTreeItem = entityID.flatMap { sketchEntityTreeTitle($0) } ?? "草图"
        if let support = document.sketchSupport { camera.align(to:support) }
        else if let plane = document.sketchPlane { camera.align(to: plane) }
    }

    func manageRelations() {
        if isEditingFeatureCommand { cancelCurrentTool() }
        guard let sketchID = selectedNormalSketchID ?? document.activeSketchID ?? document.sketches.last?.id else {
            notice = "请先创建或选择草图。"
            return
        }
        if document.activeSketchID != sketchID { document.activateSketch(sketchID) }
        if !isEditingSketch { enterSketchEditing() }
        sketchTool = .select
        isEditingDimension = false
        isManagingRelations = true
        managerTab = .property
        commandTab = .sketch
    }

    func selectReferencePlaneFromTree(_ plane: ReferencePlane) {
        if isChoosingPlane {
            select(plane)
            return
        }
        highlightedPlane = plane
        selectedTreeItem = plane.rawValue
        camera.align(to: plane)
    }

    private func recordDocumentEdit() {
        undoStack.append(document)
        redoStack.removeAll()
    }

    private func sketchSegments(for entity: SketchEntity) -> [(CGPoint, CGPoint)] {
        switch entity.tool {
        case .line:
            return [(entity.start, entity.end)]
        case .rectangle:
            let vertices = entity.rectangleVertices
            return vertices.indices.map { (vertices[$0], vertices[($0+1)%vertices.count]) }
        case .polygon:
            let vertices = entity.polygonVertices
            return vertices.indices.map { (vertices[$0], vertices[($0 + 1) % vertices.count]) }
        case .circle, .arc, .slot, .ellipse, .point, .text, .select:
            return []
        case .spline:
            let points=SketchSplineGeometry.sample(entity.splinePoints ?? [])
            return zip(points,points.dropFirst()).map { ($0.0,$0.1) }
        }
    }

    private func segmentIntersection(_ a: CGPoint, _ b: CGPoint, _ c: CGPoint, _ d: CGPoint) -> (point: CGPoint, firstT: CGFloat)? {
        let rx = b.x - a.x, ry = b.y - a.y
        let sx = d.x - c.x, sy = d.y - c.y
        let denominator = rx * sy - ry * sx
        guard abs(denominator) > 1e-8 else { return nil }
        let qpx = c.x - a.x, qpy = c.y - a.y
        let t = (qpx * sy - qpy * sx) / denominator
        let u = (qpx * ry - qpy * rx) / denominator
        guard t >= 0, t <= 1, u >= 0, u <= 1 else { return nil }
        return (CGPoint(x: a.x + t * rx, y: a.y + t * ry), t)
    }

    func undo() {
        guard let previous = undoStack.popLast() else { return }
        redoStack.append(document)
        document = previous
        pendingSketchBeforeCreation=nil
        if isEditingSketch { if document.sketchPlane != nil { enterSketchEditing() } else { cancelCurrentTool() } }
        selectedNormalSketchID=nil
        clearWorkspaceSelection()
        dimensionSelections.removeAll(); dimensionDraft=nil; dimensionEditorActive=false
    }

    func redo() {
        guard let next = redoStack.popLast() else { return }
        undoStack.append(document)
        document = next
        pendingSketchBeforeCreation=nil
        if isEditingSketch { enterSketchEditing() }
        selectedNormalSketchID=nil
        clearWorkspaceSelection()
        dimensionSelections.removeAll(); dimensionDraft=nil; dimensionEditorActive=false
    }

    func startExtrusion(editingExisting: Bool = false) {
        if !editingExisting && !isEditingSketch && selectedNormalSketchID == nil { beginProfileSelection(0); return }
        if editingExisting, document.featureHistory != nil,
           let step = document.featureHistory?.first(where: { $0.kind == .bossExtrude }) {
            editFeatureStep(step.id)
            return
        }
        if editingExisting, let id = document.extrusion?.sourceEntityID, let sketch = document.sketch(containing: id) { document.activateSketch(sketch.id) }
        let source: SketchEntity
        if editingExisting {
            guard let feature = document.extrusion,
                  let existing = document.entities.first(where: { $0.id == feature.sourceEntityID }) else { return }
            source = existing
        } else {
            guard canExtrude, let selected = extrudableSketchEntity else { beginProfileSelection(0); return }
            source = selected
        }
        prepareFeatureSession()
        extrusionSourceID = source.id
        extrusionDepth = document.extrusion?.depth ?? 1.0
        extrusionParameters = document.extrusion?.parameters ?? ExtrusionParameters()
        var preview = document
        let previewStep = FeatureStep(id: featurePreviewStepID, kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: source.id, depth: extrusionDepth, parameters: extrusionParameters))
        applyPreviewStep(previewStep, to: &preview)
        do {
            _ = try validateFeatureCommit(preview)
        } catch {
            notice = "无法创建拉伸：\(error.localizedDescription)"
            extrusionSourceID = nil
            return
        }
        isChoosingPlane = false
        isEditingSketch = false
        isEditingDimension = false
        isEditingExtrusion = true
        managerTab = .property
        commandTab = .features
    }

    func startRevolution(editingExisting: Bool = false) {
        if !editingExisting && !isEditingSketch && selectedNormalSketchID == nil { beginProfileSelection(1); return }
        if editingExisting, document.featureHistory != nil,
           let step = document.featureHistory?.first(where: { $0.kind == .bossRevolve }) {
            editFeatureStep(step.id)
            return
        }
        if editingExisting, let id = document.revolution?.sourceEntityID, let sketch = document.sketch(containing: id) { document.activateSketch(sketch.id) }
        let source: SketchEntity
        if editingExisting {
            guard let feature = document.revolution,
                  let existing = document.entities.first(where: { $0.id == feature.sourceEntityID }) else { return }
            source = existing
            revolutionAxis = feature.axis
        } else {
            guard canRevolve, let selected = extrudableSketchEntity else { beginProfileSelection(1); return }
            source = selected
            revolutionAxis = defaultRevolutionAxis(for: source)
        }
        prepareFeatureSession()
        revolutionParameters = document.revolution?.parameters ?? RevolutionParameters()
        revolutionSourceID = source.id
        isChoosingPlane = false
        isEditingSketch = false
        isEditingDimension = false
        isEditingExtrusion = false
        isEditingRevolution = true
        isPickingRevolutionAxis = false
        managerTab = .property
        commandTab = .features
    }

    func finishRevolution() {
        guard isEditingRevolution, let revolutionSourceID else { return }
        let feature = RevolutionFeature(sourceEntityID: revolutionSourceID, axis: revolutionAxis, parameters: revolutionParameters)
        let step = FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .bossRevolve, revolution: feature)
        var candidate = document
        applyPreviewStep(step, to: &candidate)
        let validated: CADDocument
        do {
            validated = try validateFeatureCommit(candidate).0
        } catch {
            notice = "旋转凸台未应用：\(error.localizedDescription)"
            return
        }
        if document != validated {
            undoStack.append(document)
            redoStack.removeAll()
            document = validated
        }
        isEditingRevolution = false
        self.revolutionSourceID = nil
        editingFeatureStepID = nil
        selectedNormalSketchID = nil; selectedEntityID = nil
        managerTab = .featureTree
        commandTab = .features
        selectedTreeItem = "旋转凸台1"
    }

    func startCutExtrusion(editingExisting: Bool = false) {
        if !editingExisting && !isEditingSketch && selectedNormalSketchID == nil { beginProfileSelection(2); return }
        if editingExisting, document.featureHistory != nil,
           let step = document.featureHistory?.first(where: { $0.kind == .cutExtrude }) {
            editFeatureStep(step.id)
            return
        }
        if editingExisting, let id = document.cutExtrusion?.sourceEntityID, let sketch = document.sketch(containing: id) { document.activateSketch(sketch.id) }
        guard hasSolidBody else { notice = "请先创建实体。"; return }
        let source: SketchEntity
        if editingExisting {
            guard let feature = document.cutExtrusion,
                  let existing = document.entities.first(where: { $0.id == feature.sourceEntityID }) else { return }
            source = existing
            cutExtrusionDepth = feature.depth
        } else {
            guard canCutExtrude, let selected = cuttableSketchEntity else { beginProfileSelection(2); return }
            source = selected
            cutExtrusionDepth = min(document.extrusion?.depth ?? 1.0, 1.0)
        }
        prepareFeatureSession()
        cutExtrusionParameters = document.cutExtrusion?.parameters ?? ExtrusionParameters(reversed: true, fromBaseEnd: activeSketchMatchesBase && document.sketchSupport == nil)
        if document.cutExtrusion == nil && document.sketchSupport != nil { cutExtrusionParameters.reversed = true }
        cutExtrusionSourceID = source.id
        isEditingExtrusion = false
        isEditingRevolution = false
        isEditingCutRevolution = false
        isChoosingPlane = false
        isEditingSketch = false
        isEditingDimension = false
        isEditingCutExtrusion = true
        managerTab = .property
        commandTab = .features
    }

    func startCutRevolution(editingExisting: Bool = false) {
        if !editingExisting && !isEditingSketch && selectedNormalSketchID == nil { beginProfileSelection(3); return }
        if editingExisting, document.featureHistory != nil,
           let step = document.featureHistory?.first(where: { $0.kind == .cutRevolve }) {
            editFeatureStep(step.id)
            return
        }
        if editingExisting, let id = document.cutRevolution?.sourceEntityID, let sketch = document.sketch(containing: id) { document.activateSketch(sketch.id) }
        guard hasSolidBody else { notice = "请先创建实体。"; return }
        let source: SketchEntity
        if editingExisting {
            guard let feature = document.cutRevolution,
                  let existing = document.entities.first(where: { $0.id == feature.sourceEntityID }) else { return }
            source = existing
            cutRevolutionAxis = feature.axis
        } else {
            guard canCutRevolve, let selected = cuttableSketchEntity else { beginProfileSelection(3); return }
            source = selected
            cutRevolutionAxis = defaultRevolutionAxis(for: source)
        }
        prepareFeatureSession()
        cutRevolutionParameters = document.cutRevolution?.parameters ?? RevolutionParameters()
        cutRevolutionSourceID = source.id
        isEditingExtrusion = false
        isEditingRevolution = false
        isEditingCutExtrusion = false
        isChoosingPlane = false
        isEditingSketch = false
        isEditingDimension = false
        isEditingCutRevolution = true
        managerTab = .property
        commandTab = .features
    }

    func startLinearPattern(editingExisting: Bool = false) {
        guard hasSolidBody else { notice = "请先创建实体。"; return }
        if editingExisting, document.featureHistory != nil,
           let step = document.featureHistory?.last(where: { $0.kind == .linearPattern }) {
            editFeatureStep(step.id)
            return
        }
        prepareFeatureSession()
        patternParameters = document.linearPattern?.parameters ?? LinearPatternParameters()
        if editingExisting {
            guard let pattern = document.linearPattern else { return }
            patternInstanceCount = pattern.instanceCount
            patternSpacing = pattern.spacing
            patternAxis = pattern.axis
        } else {
            guard canLinearPattern else { return }
            patternInstanceCount = 3
            patternSpacing = max(1.0, document.extrusion?.depth ?? 1.0)
            patternAxis = .x
        }
        var preview = document
        let step = FeatureStep(id: featurePreviewStepID, kind: .linearPattern, linearPattern: LinearPatternFeature(instanceCount: patternInstanceCount, spacing: patternSpacing, axis: patternAxis, parameters: patternParameters))
        applyPreviewStep(step, to: &preview)
        do {
            _ = try validateFeatureCommit(preview)
        } catch {
            notice = "无法创建线性阵列：\(error.localizedDescription)"
            return
        }
        isEditingExtrusion = false
        isEditingRevolution = false
        isEditingCutExtrusion = false
        isEditingCutRevolution = false
        isChoosingPlane = false
        isEditingSketch = false
        isEditingDimension = false
        isEditingLinearPattern = true
        managerTab = .property
        commandTab = .features
    }

    func finishExtrusion() {
        guard isEditingExtrusion, let extrusionSourceID else { return }
        let feature = ExtrusionFeature(sourceEntityID: extrusionSourceID, depth: extrusionDepth, parameters: extrusionParameters)
        let step = FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .bossExtrude, extrusion: feature)
        var candidate = document
        applyPreviewStep(step, to: &candidate)
        let validated: CADDocument
        do {
            validated = try validateFeatureCommit(candidate).0
        } catch {
            notice = "拉伸未应用：\(error.localizedDescription)"
            return
        }
        if document != validated {
            undoStack.append(document)
            redoStack.removeAll()
            document = validated
        }
        isEditingExtrusion = false
        self.extrusionSourceID = nil
        editingFeatureStepID = nil
        selectedNormalSketchID = nil; selectedEntityID = nil
        managerTab = .featureTree
        commandTab = .features
        selectedTreeItem = "凸台-拉伸1"
    }

    func finishCutExtrusion() {
        guard isEditingCutExtrusion, let cutExtrusionSourceID else { return }
        let feature = ExtrusionFeature(sourceEntityID: cutExtrusionSourceID, depth: cutExtrusionDepth, parameters: cutExtrusionParameters)
        let step = FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .cutExtrude, extrusion: feature)
        var candidate = document
        applyPreviewStep(step, to: &candidate)
        let validated: CADDocument
        do {
            validated = try validateFeatureCommit(candidate).0
        } catch {
            notice = "拉伸切除未应用：\(error.localizedDescription)"
            return
        }
        if document != validated {
            undoStack.append(document)
            redoStack.removeAll()
            document = validated
        }
        isEditingCutExtrusion = false
        self.cutExtrusionSourceID = nil
        editingFeatureStepID = nil
        selectedNormalSketchID = nil; selectedEntityID = nil
        managerTab = .featureTree
        commandTab = .features
        selectedTreeItem = "拉伸切除1"
    }

    func finishCutRevolution() {
        guard isEditingCutRevolution, let cutRevolutionSourceID else { return }
        let feature = CutRevolutionFeature(sourceEntityID: cutRevolutionSourceID, axis: cutRevolutionAxis, parameters: cutRevolutionParameters)
        let step = FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .cutRevolve, revolution: RevolutionFeature(sourceEntityID: feature.sourceEntityID, axis: feature.axis, parameters: feature.parameters))
        var candidate = document
        applyPreviewStep(step, to: &candidate)
        let validated: CADDocument
        do {
            validated = try validateFeatureCommit(candidate).0
        } catch {
            notice = "旋转切除未应用：\(error.localizedDescription)"
            return
        }
        if document != validated {
            undoStack.append(document)
            redoStack.removeAll()
            document = validated
        }
        isEditingCutRevolution = false
        self.cutRevolutionSourceID = nil
        editingFeatureStepID = nil
        selectedNormalSketchID = nil; selectedEntityID = nil
        managerTab = .featureTree
        commandTab = .features
        selectedTreeItem = "旋转切除1"
    }

    func finishLinearPattern() {
        guard isEditingLinearPattern else { return }
        guard canFinishLinearPattern else {
            notice = "阵列间距必须是大于 0 的有限数值，实例数量需在 2 到 50 之间。"
            return
        }
        let feature = LinearPatternFeature(instanceCount: patternInstanceCount, spacing: patternSpacing, axis: patternAxis, parameters: patternParameters)
        let step = FeatureStep(id: editingFeatureStepID ?? featurePreviewStepID, kind: .linearPattern, linearPattern: feature)
        var candidate = document
        applyPreviewStep(step, to: &candidate)
        let validated: CADDocument
        do {
            validated = try validateFeatureCommit(candidate).0
        } catch {
            notice = "线性阵列未应用：\(error.localizedDescription)"
            return
        }
        if document != validated {
            undoStack.append(document)
            redoStack.removeAll()
            document = validated
        }
        isEditingLinearPattern = false
        editingFeatureStepID = nil
        managerTab = .featureTree
        commandTab = .features
        selectedTreeItem = "线性阵列1"
    }

    func finishSketch() {
        pendingSketchBeforeCreation = nil
        sketchCornerMode = nil
        cornerFirstEntityID = nil
        cornerFirstClickPoint = nil
        isCreatingHole = false
        isEditingDimension = false
        isManagingRelations = false
        isChoosingPlane = false
        isEditingSketch = false
        sketchTool = .select
        selectedNormalSketchID = nil
        clearWorkspaceSelection()
        dimensionSelections.removeAll(); dimensionDraft = nil; dimensionEditorActive = false
        managerTab = .featureTree
        commandTab = .features
        camera.reset()
    }

    func newDocument() {
        isEditingHoleWizard = false; holeDraft = nil
        editingFeatureStepID = nil
        pendingSketchBeforeCreation = nil
        document = CADDocument()
        selectedNormalSketchID = nil; selectedSolidFace = nil; selectedSolidFaceID = nil; selectedSolidSupportRef = nil
        documentURL = nil
        isCreatingHole = false
        undoStack.removeAll()
        redoStack.removeAll()
        selectedEntityID = nil
        isEditingExtrusion = false
        isEditingRevolution = false
        extrusionSourceID = nil
        revolutionSourceID = nil
        isEditingCutExtrusion = false
        cutExtrusionSourceID = nil
        isEditingCutRevolution = false
        cutRevolutionSourceID = nil
        isEditingLinearPattern = false
        patternInstanceCount = 3
        patternSpacing = 5.0
        patternAxis = .x
        finishSketch()
        notice = "已新建零件"
    }

    func saveDocument() {
        if let documentURL {
            writeDocument(to: documentURL)
        } else {
            saveDocumentAs()
        }
    }

    func saveDocumentAs() {
        let panel = NSSavePanel()
        panel.allowedContentTypes = [.json]
        panel.nameFieldStringValue = documentURL?.lastPathComponent ?? "\(document.name).opensolid.json"
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let url = panel.url else { return }
        writeDocument(to: url)
    }

    private func writeDocument(to url: URL) {
        do {
            document.formatVersion = 6
            document.name = url.deletingPathExtension().deletingPathExtension().lastPathComponent
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            try encoder.encode(document).write(to: url, options: .atomic)
            documentURL = url
            notice = "已保存：\(url.lastPathComponent)"
        } catch { notice = "保存失败：\(error.localizedDescription)" }
    }

    func openDocument() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.json]
        panel.allowsMultipleSelection = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            let loaded = try JSONDecoder().decode(CADDocument.self, from: Data(contentsOf: url))
            guard (1...6).contains(loaded.formatVersion) else { throw DocumentError.unsupportedVersion }
            for sketch in loaded.sketches {
                guard let solved = SketchRelationSolver.solve(
                    original: sketch.entities,
                    proposed: sketch.entities,
                    links: sketch.links ?? [],
                    dimensions: sketch.dimensions ?? [],
                    drivingID: nil
                ),
                      zip(solved, sketch.entities).allSatisfy({ hypot($0.start.x - $1.start.x, $0.start.y - $1.start.y) < 1e-8 && hypot($0.end.x - $1.end.x, $0.end.y - $1.end.y) < 1e-8 && ($0.tool != .arc || abs($0.arcSweep - $1.arcSweep) < 1e-8) }) else {
                    throw GeometryServiceError.invalidProfile
                }
            }
            var hasBrokenRefOrDiagnostic = false
            if !loaded.effectiveFeatures.isEmpty || (loaded.importedBodies ?? []).contains(where: { $0.visible && $0.brepData != nil }) {
                if let outcome = try? GeometryService.shared.evaluateHistory(for: loaded) {
                    if outcome.failedFeatureIndex != nil || outcome.supportStatuses.values.contains(where: { !$0.isResolved }) {
                        hasBrokenRefOrDiagnostic = true
                    }
                }
            }
            pendingSketchBeforeCreation = nil
            editingFeatureStepID = nil
            isEditingHoleWizard = false; holeDraft = nil
            document = loaded
            documentURL = url
            undoStack.removeAll()
            redoStack.removeAll()
            selectedEntityID = nil
            isCreatingHole = false
            isChoosingPlane = false
            isEditingSketch = false
            isEditingDimension = false
            isEditingExtrusion = false
            isEditingRevolution = false
            isEditingCutExtrusion = false
            isEditingCutRevolution = false
            isEditingLinearPattern = false
            extrusionSourceID = nil
            revolutionSourceID = nil
            cutExtrusionSourceID = nil
            cutRevolutionSourceID = nil
            selectedPlane = nil
            highlightedPlane = nil
            commandTab = .features
            managerTab = .featureTree
            if let lastStep = loaded.effectiveFeatures.last {
                selectedTreeItem = lastStep.displayName
            } else if let firstImport = loaded.importedBodies?.first {
                selectedTreeItem = firstImport.name
            } else {
                selectedTreeItem = loaded.entities.isEmpty ? "原点" : "草图"
            }
            camera.fit(meshes: allVisibleMeshes, in: viewportSize)
            notice = hasBrokenRefOrDiagnostic
                ? "已打开（存在失效支撑面或特征错误，请检查特征树）：\(url.lastPathComponent)"
                : "已打开：\(url.lastPathComponent)"
        } catch { notice = "打开失败：\(error.localizedDescription)" }
    }

    private enum DocumentError: Error { case unsupportedVersion }

    private func segmentDistance(_ point: CGPoint, _ start: CGPoint, _ end: CGPoint) -> CGFloat {
        let dx = end.x - start.x
        let dy = end.y - start.y
        let lengthSquared = dx * dx + dy * dy
        guard lengthSquared > 0 else { return hypot(point.x - start.x, point.y - start.y) }
        let t = min(1, max(0, ((point.x - start.x) * dx + (point.y - start.y) * dy) / lengthSquared))
        let projection = CGPoint(x: start.x + t * dx, y: start.y + t * dy)
        return hypot(point.x - projection.x, point.y - projection.y)
    }

    func cancelCurrentTool() {
        isEditingHoleWizard = false; holeDraft = nil
        editingFeatureStepID = nil
        isPickingRevolutionAxis = false
        if let previous = pendingSketchBeforeCreation {
            document = previous
            if undoStack.count > pendingSketchUndoCount { undoStack.removeSubrange(pendingSketchUndoCount...) }
            redoStack.removeAll()
            pendingSketchBeforeCreation = nil
        }
        sketchCornerMode = nil
        cornerFirstEntityID = nil
        cornerFirstClickPoint = nil
        isCreatingHole = false
        isEditingDimension = false
        isManagingRelations = false
        isChoosingPlane = false
        isEditingSketch = false
        isEditingExtrusion = false
        isEditingRevolution = false
        isEditingCutExtrusion = false
        isEditingCutRevolution = false
        isEditingLinearPattern = false
        extrusionSourceID = nil
        revolutionSourceID = nil
        cutExtrusionSourceID = nil
        cutRevolutionSourceID = nil
        selectedPlane = nil
        highlightedPlane = nil
        managerTab = .featureTree
        commandTab = .features
        camera.reset()
    }

    func setCommandTabVisible(_ tab: CommandTab, visible: Bool) {
        if visible {
            guard !visibleCommandTabs.contains(tab) else { return }
            visibleCommandTabs.append(tab)
            visibleCommandTabs.sort { CommandTab.allCases.firstIndex(of: $0)! < CommandTab.allCases.firstIndex(of: $1)! }
        } else {
            guard visibleCommandTabs.count > 1 else { return }
            visibleCommandTabs.removeAll { $0 == tab }
            if commandTab == tab { commandTab = visibleCommandTabs[0] }
        }
        UserDefaults.standard.set(visibleCommandTabs.map(\.rawValue), forKey: "openSolid.visibleCommandTabs")
    }
}

struct ContentView: View {
    @State private var model = WorkspaceModel()

    var body: some View {
        VStack(spacing: 0) {
            CommandRibbon(model: model)
            HStack(spacing: 0) {
                ManagerSidebar(model: model)
                SidebarResizeHandle(model: model)
                CADViewport(model: model)
                TaskPaneRail(model: model)
            }
            if model.isMotionStudy {
                MotionStudyPanel(model: model)
            }
            WorkspaceStatusBar(model: model)
        }
        .frame(minWidth: 900, minHeight: 600)
        .background(CADTheme.chrome)
        .preferredColorScheme(.light)
        .focusedSceneValue(\.openSolidMenuActions, CADMenuActions(
            newDocument: { model.newDocument() },
            openDocument: { model.openDocument() },
            importModel: { model.importModel() },
            exportModel: { model.exportModel($0) },
            saveDocument: { model.saveDocument() },
            saveDocumentAs: { model.saveDocumentAs() },
            undo: { model.undo() },
            redo: { model.redo() },
            deleteSelection: { model.deleteSelectedEntity() },
            startSketch: { model.startSketch() },
            startHoleWizard: { model.startHoleWizard() },
            finishSketch: { model.finishSketch() },
            extrude: { model.startExtrusion() },
            revolve: { model.startRevolution() },
            cutExtrude: { model.startCutExtrusion() },
            cutRevolve: { model.startCutRevolution() },
            linearPattern: { model.startLinearPattern() },
            zoomToFit: { model.camera.fit(meshes: model.allVisibleMeshes, in: model.viewportSize) },
            resetView: { model.camera.reset() },
            toggleMotionStudy: { model.isMotionStudy.toggle() },
            toggleOrigin: { model.showOrigin.toggle() },
            canUndo: model.canUndo,
            canRedo: model.canRedo,
            canDeleteSelection: model.selectedEntityID != nil,
            canStartSketch: !model.isChoosingPlane,
            canStartHoleWizard: model.canStartHoleWizard,
            canFinishSketch: model.isEditingSketch,
            canExtrude: !model.isChoosingPlane,
            canRevolve: !model.isChoosingPlane,
            canCutExtrude: !model.isChoosingPlane,
            canCutRevolve: !model.isChoosingPlane,
            canLinearPattern: model.canLinearPattern,
            isMotionStudyOpen: model.isMotionStudy
        ))
        .alert(model.exchangeAlertTitle, isPresented: $model.isShowingExchangeAlert) {
            Button("确定", role: .cancel) {}
        } message: {
            Text(model.exchangeAlertMessage)
        }
    }
}

private struct CommandRibbon: View {
    @Bindable var model: WorkspaceModel

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 0) {
                HStack(spacing: 5) {
                    Image(systemName: "cube.transparent.fill")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(CADTheme.accent)
                    Text("openSolid")
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(.white)
                    Rectangle().fill(CADTheme.divider).frame(width: 1, height: 21).padding(.horizontal, 7)
                    ForEach([
                        ToolbarAction(symbol: "doc", title: "新建"),
                        ToolbarAction(symbol: "folder", title: "打开"),
                        ToolbarAction(symbol: "square.and.arrow.down", title: "保存"),
                        ToolbarAction(symbol: "arrow.uturn.backward", title: "撤销"),
                        ToolbarAction(symbol: "arrow.uturn.forward", title: "重做")
                    ]) { item in
                        Button {
                            switch item.title {
                            case "新建": model.newDocument()
                            case "打开": model.openDocument()
                            case "保存": model.saveDocument()
                            case "撤销": model.undo()
                            case "重做": model.redo()
                            default: break
                            }
                        } label: { Image(systemName: item.symbol).frame(width: 25, height: 25) }
                            .buttonStyle(ChromeIconButtonStyle())
                            .disabled((item.title == "撤销" && !model.canUndo) || (item.title == "重做" && !model.canRedo))
                            .help(item.title)
                    }
                }
                .padding(.leading, 12)
                Spacer(minLength: 8)
                Text(model.document.name)
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(.white.opacity(0.85))
                Spacer(minLength: 8)
                HStack(spacing: 10) {
                    Image(systemName: "questionmark.circle")
                    Circle().fill(Color.pink).frame(width: 18, height: 18)
                        .overlay(Text("Z").font(.system(size: 9, weight: .bold)).foregroundStyle(.white))
                }
                .font(.system(size: 14))
                .foregroundStyle(.white.opacity(0.82))
                .padding(.trailing, 13)
            }
            .frame(height: 34)

            HStack(spacing: 0) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(alignment: .top, spacing: 0) {
                        switch model.commandTab {
                        case .features:
                            RibbonGroup(title: "基体特征") {
                            RibbonTool("拉伸凸台", icon: "square.3.layers.3d", prominent: true, disabled: model.isChoosingPlane, disabledReason: "先完成草图，并选择闭合的矩形、圆或多边形轮廓") {
                                model.startExtrusion()
                            }
                            RibbonTool("旋转凸台", icon: "arrow.triangle.2.circlepath", disabled: model.isChoosingPlane, disabledReason: "选择位于旋转轴一侧的闭合轮廓") {
                                model.startRevolution()
                            }
                                RibbonTool("扫描", icon: "point.topleft.down.to.point.bottomright.curvepath", disabled: true, disabledReason: "扫描特征尚未实现")
                                RibbonTool("边界凸台", icon:"square.dashed.inset.filled",disabled:true,disabledReason:"边界特征尚未实现")
                                RibbonTool("放样", icon: "square.stack.3d.up", disabled: true, disabledReason: "放样特征尚未实现")
                            }
                            RibbonGroup(title: "切除特征") {
                                RibbonTool("孔向导", icon: "circle.dashed.inset.filled", disabled: !model.canStartHoleWizard, disabledReason: "先创建一个拉伸实体") {
                                    model.startHoleWizard()
                                }
                                RibbonTool("拉伸切除", icon: "square.dashed", disabled: model.isChoosingPlane, disabledReason: "先创建实体，再选择与实体相交的闭合切除轮廓") {
                                    model.startCutExtrusion()
                                }
                                RibbonTool("旋转切除", icon: "rotate.3d", disabled: model.isChoosingPlane, disabledReason: "先创建实体，再选择位于旋转轴一侧并与实体相交的闭合轮廓") {
                                    model.startCutRevolution()
                                }
                                RibbonTool("扫描切除",icon:"point.topleft.down.to.point.bottomright.curvepath",disabled:true,disabledReason:"扫描切除尚未实现")
                                RibbonTool("放样切除",icon:"square.stack.3d.up",disabled:true,disabledReason:"放样切除尚未实现")
                                RibbonTool("圆角", icon: "point.3.connected.trianglepath.dotted", disabled: true, disabledReason: "圆角特征尚未实现")
                                RibbonTool("倒角", icon: "cube.transparent", disabled: true, disabledReason: "倒角特征尚未实现")
                            }
                            RibbonGroup(title: "阵列特征") {
                                RibbonTool("线性阵列", icon: "square.grid.3x3", disabled: !model.canLinearPattern, disabledReason: "需要未切除的拉伸凸台；已有阵列可从特征树中编辑") {
                                    model.startLinearPattern()
                                }
                            }
                            RibbonGroup(title:"形状特征") {
                                RibbonTool("筋",icon:"square.split.diagonal.2x2",disabled:true,disabledReason:"筋特征尚未实现")
                                RibbonTool("拔模",icon:"trapezoid.and.line.vertical",disabled:true,disabledReason:"拔模特征尚未实现")
                                RibbonTool("抽壳",icon:"cube.transparent",disabled:true,disabledReason:"抽壳特征尚未实现")
                                RibbonTool("镜像",icon:"arrow.left.and.right.righttriangle.left.righttriangle.right",disabled:true,disabledReason:"实体镜像尚未实现")
                            }
                            RibbonGroup(title: "参考几何") {
                                RibbonTool("基准面", icon: "square.on.cube", disabled: true, disabledReason: "偏置基准面尚未实现")
                                RibbonTool("基准轴", icon: "line.3.horizontal", disabled: true, disabledReason: "基准轴尚未实现")
                                RibbonTool("坐标系", icon: "scope", disabled: true, disabledReason: "参考坐标系尚未实现")
                            }
                            RibbonGroup(title: "草图") {
                                RibbonTool("创建草图", icon: "pencil.and.outline", prominent: true, disabled: model.isChoosingPlane || model.isEditingSketch) { model.startSketch() }
                            }
                            RibbonGroup(title: "关系") {
                                RibbonTool("智能尺寸", icon: "ruler", disabled: !model.canEditDimension) {
                                    model.startDimensionEdit()
                                }
                                RibbonTool("管理关系", icon: "link", disabled: model.document.sketches.isEmpty) { model.manageRelations() }
                            }
                            RibbonGroup(title: "模式") {
                                RibbonTool(model.isMotionStudy ? "关闭运动研究" : "运动研究", icon: "timeline.selection") {
                                    model.isMotionStudy.toggle()
                                }
                            }
                        case .sketch:
                            RibbonGroup(title: "草图") {
                                if model.isEditingSketch {
                                    RibbonTool("完成草图", icon: "checkmark", prominent: true) { model.finishSketch() }
                                } else {
                                    RibbonTool("新建草图", icon: "pencil.and.outline", prominent: true, disabled: model.isChoosingPlane) { model.startSketch() }
                                    if model.document.sketchPlane != nil {
                                        RibbonTool("编辑草图", icon: "pencil") { model.enterSketchEditing() }
                                    }
                                }
                                ForEach([SketchTool.line, .rectangle, .circle, .arc, .slot, .ellipse, .polygon, .point, .spline, .text]) { tool in
                                    HStack(spacing: 0) {
                                        RibbonTool(tool.rawValue, icon: tool.symbol, prominent: tool == model.sketchTool, disabled: !model.isEditingSketch) {
                                            model.sketchTool = tool
                                        }
                                        if SketchToolFlyout.supports(tool) {
                                            SketchToolFlyout(model:model,tool:tool)
                                        }
                                    }
                                    .background(model.sketchTool == tool ? CADTheme.chromeSelected : .clear, in: RoundedRectangle(cornerRadius: 3))
                                }
                                RibbonTool("选择", icon: "arrow.up.left", prominent: model.sketchTool == .select, disabled: !model.isEditingSketch) {
                                    model.sketchTool = .select
                                }
                                .background(model.sketchTool == .select ? CADTheme.chromeSelected : .clear, in: RoundedRectangle(cornerRadius: 3))
                            }
                            RibbonGroup(title: "关系") {
                                RibbonTool("智能尺寸", icon: "ruler", disabled: !model.canEditDimension) {
                                    model.startDimensionEdit()
                                }
                                RibbonTool("管理关系", icon: "link", prominent: model.isManagingRelations, disabled: !model.isEditingSketch) { model.manageRelations() }
                            }
                            RibbonGroup(title: "修改") {
                                RibbonTool("圆角", icon: "point.3.connected.trianglepath.dotted", prominent: model.sketchCornerMode == "圆角", disabled: !model.isEditingSketch) {
                                    model.cornerFirstEntityID = nil
                                    model.cornerFirstClickPoint = nil
                                    model.sketchCornerMode = "圆角"
                                    model.sketchTool = .select
                                    model.notice = "单击实线拐点或依次选择两条邻边创建圆角（尺寸 \(model.sketchCornerSize)）。"
                                }
                                RibbonTool("倒角", icon: "cube.transparent", prominent: model.sketchCornerMode == "倒角", disabled: !model.isEditingSketch) {
                                    model.cornerFirstEntityID = nil
                                    model.cornerFirstClickPoint = nil
                                    model.sketchCornerMode = "倒角"
                                    model.sketchTool = .select
                                    model.notice = "单击实线拐点或依次选择两条邻边创建等距倒角（尺寸 \(model.sketchCornerSize)）。"
                                }
                                RibbonTool("修剪", icon: "scissors", disabled: !model.canTrimSelectedSketchEntity, disabledReason: "选择一条与其他直线或矩形边相交的直线") {
                                    model.trimSelectedSketchEntity()
                                }
                                RibbonTool("偏移", icon: "arrow.up.left.and.arrow.down.right", disabled: !model.hasSelectedSketchEntity, disabledReason: "在编辑草图时选择一个实体") {
                                    model.offsetSelectedSketchEntity()
                                }
                                RibbonTool("左右镜像", icon: "arrow.left.and.right", disabled: !model.hasSelectedSketchEntity, disabledReason: "在编辑草图时选择一个实体") {
                                    model.mirrorSelectedSketchEntity()
                                }
                                RibbonTool("上下镜像", icon: "arrow.up.and.down", disabled: !model.hasSelectedSketchEntity, disabledReason: "在编辑草图时选择一个实体") {
                                    model.mirrorSelectedSketchEntity(horizontal: true)
                                }
                                RibbonTool("线性阵列", icon: "square.grid.3x3", disabled: !model.hasSelectedSketchEntity, disabledReason: "在编辑草图时选择一个实体") {
                                    model.patternSelectedSketchEntity()
                                }
                            }
                        case .evaluate:
                            RibbonGroup(title: "测量") {
                                RibbonTool("测量", icon: "ruler", disabled: !model.canMeasureSelection, disabledReason: "选择草图实体或创建拉伸实体") {
                                    model.measureSelection()
                                }
                                RibbonTool("质量属性", icon: "scalemass", disabled: !model.canShowMassProperties, disabledReason: "先创建实体") {
                                    model.showMassProperties()
                                }
                                RibbonTool("剖面属性", icon: "square.split.2x2", disabled: true)
                            }
                            RibbonGroup(title: "检查") {
                                RibbonTool("几何分析", icon: "view.3d", disabled: true)
                                RibbonTool("拔模分析", icon: "triangle", disabled: true)
                            }
                        case .dataMigration:
                            RibbonGroup(title: "导入") {
                                RibbonTool("导入模型", icon: "square.and.arrow.down.on.square", prominent: true) {
                                    model.importModel()
                                }
                            }
                            RibbonGroup(title: "导出标准格式") {
                                RibbonTool("导出 STEP", icon: "square.and.arrow.up") {
                                    model.exportModel(.step)
                                }
                                RibbonTool("导出 IGES", icon: "square.and.arrow.up") {
                                    model.exportModel(.iges)
                                }
                                RibbonTool("导出 STL", icon: "cube") {
                                    model.exportModel(.stlBinary)
                                }
                                RibbonTool("STL ASCII", icon: "doc.text") {
                                    model.exportModel(.stlASCII)
                                }
                                RibbonTool("导出 OBJ", icon: "cube.transparent") {
                                    model.exportModel(.obj)
                                }
                                RibbonTool("导出 3MF", icon: "shippingbox") {
                                    model.exportModel(.threeMF)
                                }
                            }
                        default:
                            RibbonGroup(title: model.commandTab.rawValue) {
                                RibbonTool("此工作区尚未实现", icon: "info.circle", disabled: true)
                            }
                        }
                    }
                    .padding(.horizontal, 5)
                }
            }
            .frame(height: 53)

            HStack(spacing: 0) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 0) {
                        ForEach(model.visibleCommandTabs) { tab in
                            Button {
                                if model.isChoosingPlane { model.cancelCurrentTool() }
                                model.commandTab = tab
                            } label: {
                                Text(tab.rawValue)
                                    .font(.system(size: 10.5, weight: model.commandTab == tab ? .semibold : .regular))
                                    .foregroundStyle(model.commandTab == tab ? .white : .white.opacity(0.76))
                                    .padding(.horizontal, 9)
                                    .frame(height: 24)
                                    .background(model.commandTab == tab ? CADTheme.chromeSelected : .clear)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .frame(maxWidth: .infinity)
                Menu {
                    ForEach(CommandTab.allCases) { tab in
                        Toggle(tab.rawValue, isOn: Binding(
                            get: { model.visibleCommandTabs.contains(tab) },
                            set: { model.setCommandTabVisible(tab, visible: $0) }
                        ))
                        .disabled(model.visibleCommandTabs.count == 1 && model.visibleCommandTabs.contains(tab))
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(.white.opacity(0.86))
                        .frame(width: 34, height: 24)
                }
                .menuStyle(.borderlessButton)
                .help("自定义命令标签")
            }
            .background(CADTheme.chromeRaised)
            .frame(height: 24)
        }
        .foregroundStyle(.white)
        .background(CADTheme.chrome)
        .overlay(alignment: .bottom) { Rectangle().fill(Color.black.opacity(0.35)).frame(height: 1) }
    }
}

private struct RibbonGroup<Content: View>: View {
    let title: String
    @ViewBuilder var content: Content

    var body: some View {
        VStack(spacing: 2) {
            HStack(alignment: .top, spacing: 3) { content }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            Text(title)
                .font(.system(size: 9))
                .foregroundStyle(.white.opacity(0.68))
                .frame(maxWidth: .infinity)
        }
        .padding(.horizontal, 7)
        .padding(.top, 5)
        .padding(.bottom, 3)
        .frame(height: 53)
        .overlay(alignment: .trailing) { Rectangle().fill(CADTheme.divider).frame(width: 1).padding(.vertical, 3) }
    }
}

private struct RibbonTool: View {
    let title: String
    let icon: String
    var prominent = false
    var disabled = false
    var disabledReason: String?
    var action: () -> Void = {}

    init(_ title: String, icon: String, prominent: Bool = false, disabled: Bool = false, disabledReason: String? = nil, action: @escaping () -> Void = {}) {
        self.title = title
        self.icon = icon
        self.prominent = prominent
        self.disabled = disabled
        self.disabledReason = disabledReason
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            VStack(spacing: 3) {
                Image(systemName: icon)
                    .font(.system(size: prominent ? 20 : 16, weight: .regular))
                    .frame(height: 23)
                Text(title)
                    .font(.system(size: 9))
                    .lineLimit(1)
                    .fixedSize()
            }
            .foregroundStyle(disabled ? .white.opacity(0.30) : .white.opacity(0.91))
            .frame(minWidth: prominent ? 54 : 43, maxHeight: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .help(disabledReason ?? (disabled ? "此命令当前不可用" : title))
    }
}

private struct SketchToolFlyout: View {
    @Bindable var model: WorkspaceModel
    let tool: SketchTool

    static func supports(_ tool: SketchTool) -> Bool {
        [.line,.rectangle,.circle,.arc,.slot,.polygon].contains(tool)
    }

    private func methodRow(_ title: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action:action) {
            HStack {
                Text(title)
                Spacer()
                if selected { Image(systemName:"checkmark") }
            }
        }
    }

    @ViewBuilder private var menuItems: some View {
        switch tool {
        case .line:
            ForEach(SketchLineMethod.allCases) { method in
                methodRow(method.rawValue,selected:model.sketchLineMethod == method) {
                    model.sketchLineMethod=method; model.sketchTool = .line
                    if method == .centerline { model.sketchForConstruction=true }
                }
            }
        case .rectangle:
            ForEach(SketchRectangleMethod.allCases) { method in
                methodRow(method.rawValue,selected:model.sketchRectangleMethod == method) {
                    model.sketchRectangleMethod=method; model.sketchTool = .rectangle
                }
            }
        case .circle:
            ForEach(SketchCircleMethod.allCases) { method in
                methodRow(method.rawValue,selected:model.sketchCircleMethod == method) {
                    model.sketchCircleMethod=method; model.sketchTool = .circle
                }
            }
        case .arc:
            ForEach(SketchArcMethod.allCases) { method in
                methodRow(method.rawValue,selected:model.sketchArcMethod == method) {
                    model.sketchArcMethod=method; model.sketchTool = .arc
                }
            }
        case .slot:
            ForEach(SketchSlotMethod.allCases) { method in
                methodRow(method.rawValue,selected:model.sketchSlotMethod == method) {
                    model.sketchSlotMethod=method; model.sketchTool = .slot
                }
            }
        case .polygon:
            ForEach(SketchPolygonCircleMode.allCases) { method in
                methodRow(method.rawValue,selected:model.sketchPolygonCircleMode == method) {
                    model.sketchPolygonCircleMode=method; model.sketchTool = .polygon
                }
            }
        case .select, .ellipse, .point, .spline, .text:
            EmptyView()
        }
    }

    var body: some View {
        Menu { menuItems } label: {
            Image(systemName:"chevron.down")
                .font(.system(size:6,weight:.bold))
                .foregroundStyle(.white.opacity(0.78))
                .frame(width:11,height:19)
                .contentShape(Rectangle())
        }
        .menuStyle(.borderlessButton)
        .buttonStyle(.plain)
        .disabled(!model.isEditingSketch)
        .help("选择\(tool.rawValue)画法")
    }
}

private struct ManagerSidebar: View {
    @Bindable var model: WorkspaceModel

    var body: some View {
        HStack(spacing: 0) {
        VStack(spacing: 0) {
            HStack(spacing: 0) {
                ForEach(ManagerTab.allCases) { tab in
                    Button {
                        model.managerTab = tab
                    } label: {
                        Image(systemName: tab.symbol)
                            .font(.system(size: 15))
                            .foregroundStyle(model.managerTab == tab ? CADTheme.accent : .white.opacity(0.78))
                            .frame(maxWidth: .infinity)
                            .frame(height: 32)
                            .background(model.managerTab == tab ? CADTheme.chromeSelected.opacity(0.7) : .clear)
                    }
                    .buttonStyle(.plain)
                    .help(tab.rawValue)
                }
                Button { model.isAuxiliaryFeatureTreeExpanded.toggle() } label: {
                    Image(systemName: model.isAuxiliaryFeatureTreeExpanded ? "sidebar.right" : "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.white.opacity(0.7))
                        .frame(width: 20)
                }.buttonStyle(.plain)
            }
            .background(CADTheme.chrome)

            if model.managerTab == .featureTree {
                FeatureTree(model: model)
            } else if model.managerTab == .property && (model.isChoosingPlane || model.isEditingSketch || model.isEditingExtrusion || model.isEditingRevolution || model.isEditingCutExtrusion || model.isEditingCutRevolution || model.isEditingLinearPattern || model.isEditingDimension || model.isManagingRelations || model.isEditingHoleWizard) {
                PropertyManager(model: model)
            } else {
                ManagerPlaceholder(tab: model.managerTab)
            }
        }
        .frame(width: model.sidebarWidth, alignment: .topLeading)
        .clipped()
        .background(Color(red: 0.97, green: 0.975, blue: 0.985))
        .overlay(alignment: .trailing) { Rectangle().fill(Color.black.opacity(0.28)).frame(width: 1) }
        if model.managerTab == .property && model.isAuxiliaryFeatureTreeExpanded {
            FeatureTree(model: model)
                .frame(width: 210)
                .background(Color(red: 0.97, green: 0.975, blue: 0.985))
                .overlay(alignment: .trailing) { Rectangle().fill(Color.black.opacity(0.28)).frame(width: 1) }
        }
        }
    }
}

private struct SidebarResizeHandle: View {
    @Bindable var model: WorkspaceModel
    @State private var initialWidth: CGFloat?

    var body: some View {
        Rectangle()
            .fill(Color.black.opacity(0.14))
            .frame(width: 4)
            .overlay(Rectangle().fill(.white.opacity(0.35)).frame(width: 1))
            .contentShape(Rectangle().inset(by: -3))
            .gesture(
                // The handle moves while resizing; local coordinates feed that movement
                // back into the next drag sample. Window-independent coordinates stay stable.
                DragGesture(minimumDistance: 0, coordinateSpace: .global)
                    .onChanged { value in
                        if initialWidth == nil { initialWidth = model.sidebarWidth }
                        var transaction = Transaction()
                        transaction.disablesAnimations = true
                        withTransaction(transaction) {
                            model.sidebarWidth = min(420, max(180, (initialWidth ?? model.sidebarWidth) + value.translation.width))
                        }
                    }
                    .onEnded { _ in initialWidth = nil }
            )
            .help("拖动以调整管理器宽度")
    }
}

private struct FeatureTree: View {
    @Bindable var model: WorkspaceModel
    @State private var filter = ""

    private let treeRows: [TreeRow] = [
        TreeRow(title: "历史记录", symbol: "clock.arrow.circlepath"),
        TreeRow(title: "传感器", symbol: "sensor"),
        TreeRow(title: "注释", symbol: "text.bubble"),
        TreeRow(title: "材质 <未指定>", symbol: "circle.lefthalf.filled"),
        TreeRow(title: "前视基准面", symbol: "rectangle.portrait"),
        TreeRow(title: "上视基准面", symbol: "rectangle.portrait"),
        TreeRow(title: "右视基准面", symbol: "rectangle.portrait"),
        TreeRow(title: "原点", symbol: "point.topleft.down.to.point.bottomright.curvepath")
    ]

    private var visibleRows: [TreeRow] {
        var rows = treeRows
        let evaluation = model.historyOutcome(for: model.document)
        for body in model.document.importedBodies ?? [] {
            rows.append(TreeRow(
                title: "\(body.name) [\(body.sourceFormat.rawValue)]",
                symbol: body.brepData != nil ? "cube.fill" : "skew",
                importedBodyID: body.id,
                isHidden: !body.visible,
                warningMessage: body.warnings.isEmpty ? nil : body.warnings.joined(separator: "\n")
            ))
        }
        for sketch in model.document.storedSketches ?? [] {
            let status = evaluation?.supportStatuses[sketch.id]
            let errMsg = (status?.isResolved == false) ? status?.errorMessage : nil
            rows.append(TreeRow(
                title: "草图 · \(sketch.support != nil ? "实体平面" : sketch.plane.rawValue) (\(sketch.entities.count) 个实体) · \(sketch.id.uuidString.prefix(4))",
                symbol: "pencil.and.outline",
                sketchID: sketch.id,
                isHidden: !model.document.isSketchVisible(sketch.id),
                errorMessage: errMsg
            ))
        }
        if model.document.sketchPlane != nil {
            let activeID = model.document.activeSketchID ?? UUID(uuidString: "00000000-0000-0000-0000-000000000001")!
            let status = evaluation?.supportStatuses[activeID]
            let errMsg = (status?.isResolved == false) ? status?.errorMessage : nil
            rows.append(TreeRow(
                title: "草图 (\(model.document.entities.count) 个实体)",
                symbol: "pencil.and.outline",
                isSketchRoot: true,
                sketchID: activeID,
                isHidden: !model.document.isSketchVisible(activeID),
                errorMessage: errMsg
            ))
            var ordinals: [String: Int] = [:]
            for entity in model.document.entities {
                let ordinal = (ordinals[entity.tool.rawValue] ?? 0) + 1
                ordinals[entity.tool.rawValue] = ordinal
                rows.append(TreeRow(
                    title: "草图实体 · \(entity.tool.rawValue)\(ordinal)",
                    symbol: entity.tool.symbol,
                    entityID: entity.id
                ))
            }
        }
        var kindCounts: [FeatureStep.Kind: Int] = [:]
        for step in model.document.effectiveFeatures {
            let ordinal = (kindCounts[step.kind] ?? 0) + 1
            kindCounts[step.kind] = ordinal
            let symbol: String = {
                switch step.kind {
                case .bossExtrude: return "square.3.layers.3d"
                case .bossRevolve: return "arrow.triangle.2.circlepath"
                case .cutExtrude: return "square.dashed"
                case .cutRevolve: return "rotate.3d"
                case .holeWizard: return "circle.dashed.inset.filled"
                case .linearPattern: return "square.grid.3x3"
                }
            }()
            let diag = evaluation?.diagnostics.first(where: { $0.featureID == step.id })
            let errMsg = (diag != nil && diag!.statusCode != 0 && diag!.statusCode != 1)
                ? (diag!.message.isEmpty ? "特征重建失败" : diag!.message)
                : nil
            let baseTitle = step.name ?? "\(step.kind.localizedTitle)\(ordinal)"
            rows.append(TreeRow(
                title: step.isSuppressed ? "\(baseTitle) [已压缩]" : baseTitle,
                symbol: symbol,
                featureStepID: step.id,
                isSuppressed: step.isSuppressed,
                errorMessage: errMsg
            ))
        }
        return rows.filter { filter.isEmpty || $0.title.localizedCaseInsensitiveContains(filter) }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 5) {
                Image(systemName: "line.3.horizontal.decrease.circle")
                    .font(.system(size: 13)).foregroundStyle(.secondary)
                TextField("筛选特征树", text: $filter)
                    .textFieldStyle(.plain)
                    .font(.system(size: 11))
                Spacer()
                Button {
                    model.manageRelations()
                } label: {
                    Image(systemName: "link")
                        .font(.system(size: 11))
                        .foregroundStyle(model.isManagingRelations ? CADTheme.accent : Color.secondary)
                }
                .buttonStyle(.plain)
                .help("管理关系")
                .disabled(model.document.sketches.isEmpty)
            }
            .padding(.horizontal, 7).frame(height: 27)
            .background(Color.white.opacity(0.62))
            .overlay(alignment: .bottom) { Rectangle().fill(Color.black.opacity(0.1)).frame(height: 1) }

            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 5) {
                        Image(systemName: "chevron.down").font(.system(size: 8, weight: .bold)).foregroundStyle(.secondary)
                        Image(systemName: "shippingbox.fill").font(.system(size: 13)).foregroundStyle(model.document.bodyVisible == false ? Color.gray : Color.orange)
                        Text("零件1 (默认) <默认>_显示状态\(model.document.bodyVisible == false ? " [隐藏]" : "")")
                            .font(.system(size: 10.5, weight: .medium)).lineLimit(1)
                    }
                    .padding(.horizontal, 7).frame(height: 25)
                    .background(model.selectedTreeItem == "零件1" ? CADTheme.accent.opacity(0.16) : .clear)
                    .contentShape(Rectangle())
                    .onTapGesture { model.selectedTreeItem = "零件1" }
                    .contextMenu {
                        Button(model.document.bodyVisible == false ? "显示实体" : "隐藏实体") {
                            model.setBodyVisible(model.document.bodyVisible == false)
                        }
                    }

                    ForEach(visibleRows) { row in
                        Button {
                            model.selectedTreeItem = row.title
                            if let plane = ReferencePlane(rawValue: row.title) { model.selectReferencePlaneFromTree(plane) }
                            if let stepID = row.featureStepID { model.editFeatureStep(stepID) }
                            if row.isSketchRoot, let id = row.sketchID { model.selectNormalSketch(id) }
                            else if let sketchID = row.sketchID { model.activateSketch(sketchID) }
                            if let entityID = row.entityID, let sketch = model.document.sketch(containing: entityID) { model.selectNormalSketch(sketch.id, entityID: entityID) }
                        } label: {
                            HStack(spacing: 6) {
                                Color.clear.frame(width: row.entityID == nil ? 9 : 21, height: 1)
                                Image(systemName: row.symbol)
                                    .font(.system(size: 12))
                                    .foregroundStyle(row.errorMessage != nil ? Color.red : (row.isSuppressed || row.isHidden ? Color.gray.opacity(0.6) : (row.title.contains("基准面") ? Color.gray : Color.secondary)))
                                    .frame(width: 15)
                                Text(row.title)
                                    .font(.system(size: 11))
                                    .strikethrough(row.isSuppressed)
                                    .foregroundStyle(row.errorMessage != nil ? Color.red : (row.title == model.selectedTreeItem ? CADTheme.accent : (row.isSuppressed || row.isHidden ? Color.secondary : CADTheme.treeText)))
                                    .lineLimit(1)
                                Spacer(minLength: 2)
                                if row.isHidden {
                                    Image(systemName: "eye.slash")
                                        .font(.system(size: 10))
                                        .foregroundStyle(.secondary)
                                }
                                if row.errorMessage != nil {
                                    Image(systemName: "exclamationmark.triangle.fill")
                                        .font(.system(size: 10))
                                        .foregroundStyle(.red)
                                } else if row.warningMessage != nil {
                                    Image(systemName: "exclamationmark.circle.fill")
                                        .font(.system(size: 10))
                                        .foregroundStyle(.orange)
                                }
                            }
                            .padding(.horizontal, 7)
                            .frame(height: 23)
                            .background(row.title == model.selectedTreeItem ? CADTheme.accent.opacity(0.15) : .clear)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help(row.errorMessage ?? row.warningMessage ?? row.title)
                        .contextMenu {
                            if let stepID = row.featureStepID {
                                Button("编辑特征") { model.editFeatureStep(stepID) }
                                Button(row.isSuppressed ? "解除压缩" : "压缩") {
                                    model.setFeatureSuppressed(stepID, !row.isSuppressed)
                                }
                                Divider()
                                Button("上移") { model.moveFeatureStep(stepID, delta: -1) }
                                Button("下移") { model.moveFeatureStep(stepID, delta: 1) }
                                Divider()
                                Button("删除特征", role: .destructive) { model.deleteFeatureStep(stepID) }
                            } else if let sketchID = row.sketchID {
                                Button("编辑草图") {
                                    model.activateSketch(sketchID)
                                    model.enterSketchEditing()
                                }
                                Button(model.document.isSketchVisible(sketchID) ? "隐藏草图" : "显示草图") {
                                    model.setSketchVisible(sketchID, !model.document.isSketchVisible(sketchID))
                                }
                                Button("删除草图", role: .destructive) {
                                    model.deleteSketch(sketchID)
                                }
                            } else if let importedID = row.importedBodyID {
                                Button(row.isHidden ? "显示导入实体" : "隐藏导入实体") {
                                    model.setImportedBodyVisible(importedID, row.isHidden)
                                }
                                Button("删除导入实体", role: .destructive) {
                                    model.deleteImportedBody(importedID)
                                }
                            }
                        }
                    }
                }
                .padding(.top, 2)
            }
            Spacer(minLength: 0)
            HStack(spacing: 0) {
                Text("模型").foregroundStyle(CADTheme.treeText).background(Color.white.opacity(0.5))
                Text("运动算例 1").foregroundStyle(.secondary)
                Spacer()
            }
            .font(.system(size: 10))
            .padding(.leading, 8)
            .frame(height: 24)
            .background(Color(red: 0.91, green: 0.92, blue: 0.94))
            .overlay(alignment: .top) { Rectangle().fill(Color.black.opacity(0.12)).frame(height: 1) }
        }
    }
}

private struct FeatureSection<Content:View>: View {
    let title:String
    @ViewBuilder var content:Content
    @State private var expanded=true
    var body:some View {
        DisclosureGroup(isExpanded:$expanded) { content.padding(.top,6).padding(.bottom,8) } label: {
            Text(title).font(.system(size:11,weight:.semibold))
        }
        .padding(.horizontal,8).padding(.vertical,6)
        .overlay(alignment:.bottom) { Rectangle().fill(Color.black.opacity(0.12)).frame(height:1) }
    }
}

private struct RelationManagementPanel: View {
    @Bindable var model: WorkspaceModel

    private var selected: SketchEntity? { model.selectedSketchEntity }
    private var target: SketchEntity? { model.document.entities.first { $0.id == model.relationTargetID } }

    var body: some View {
        let analysis = model.sketchAnalysis
        let conflictingLinkIDs: Set<UUID> = {
            if case let .overDefined(links, _, _) = analysis.status { return Set(links) }
            return []
        }()
        let conflictingDimensionIDs: Set<UUID> = {
            if case let .overDefined(_, dims, _) = analysis.status { return Set(dims) }
            return []
        }()
        VStack(alignment: .leading, spacing: 0) {
            FeatureSection(title: "约束状态") {
                VStack(alignment: .leading, spacing: 4) {
                    switch analysis.status {
                    case .fullyDefined:
                        Label("草图状态：完全定义 (自由度 0)", systemImage: "checkmark.circle.fill")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(.green)
                    case .underDefined(let dof):
                        Label("草图状态：欠定义（剩余自由度 \(dof)）", systemImage: "info.circle")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(CADTheme.accent)
                    case .overDefined(_, _, let message):
                        Label("草图状态：过约束／冲突", systemImage: "exclamationmark.triangle.fill")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(.red)
                        Text(message)
                            .font(.system(size: 10))
                            .foregroundStyle(.red)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            FeatureSection(title: "所选实体") {
                VStack(alignment: .leading, spacing: 6) {
                    if model.selectionItems.count > 1 {
                        Text("已多选 \(model.selectionItems.count) 项；前两个草图对象用于二元关系。")
                            .font(.system(size:10,weight:.medium))
                            .foregroundStyle(CADTheme.accent)
                            .fixedSize(horizontal:false,vertical:true)
                    }
                    Picker("实体", selection: $model.selectedEntityID) {
                        Text("请选择实体").tag(nil as UUID?)
                        ForEach(Array(model.document.entities.enumerated()), id: \.element.id) { index, entity in
                            Text("\(entity.tool.rawValue)\(index + 1)").tag(Optional(entity.id))
                        }
                    }.labelsHidden().font(.system(size: 10))
                    Text("也可在视口中单击草图实体。")
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                }
            }
            FeatureSection(title: "已有关系") {
                VStack(alignment: .leading, spacing: 6) {
                    let pairMode=model.selectedSketchItems.count >= 2
                    let links = pairMode ? model.selectedPairLinks : (model.document.sketchLinks ?? []).filter {
                        selected == nil || $0.first.entityID == selected?.id || $0.second.entityID == selected?.id
                    }
                    if selected == nil && links.isEmpty { Text("当前草图没有关系。") }
                    ForEach(model.document.entities.filter { selected == nil || $0.id == selected?.id }) { entity in
                        ForEach(entity.relations ?? []) { relation in
                            HStack {
                                Text("\(entity.tool.rawValue) · \(relation.rawValue)")
                                Spacer()
                                Button {
                                    model.selectedEntityID = entity.id
                                    model.setSketchRelation(relation, enabled: false)
                                } label: { Image(systemName: "xmark") }
                                    .buttonStyle(.plain).help("删除关系")
                            }
                        }
                        if let size = entity.drivingSize {
                            HStack {
                                Text("\((entity.tool == .circle || entity.tool == .arc) ? "半径" : "长度") = \(size, specifier: "%.4f")")
                                Spacer()
                                Button {
                                    model.selectedEntityID = entity.id
                                    model.setDrivingSize(false)
                                } label: { Image(systemName: "xmark") }
                                    .buttonStyle(.plain).help("删除驱动尺寸")
                            }
                        }
                        ForEach(SketchDimensionAxis.allCases) { axis in
                            let dimension = axis == .horizontal ? entity.drivingWidth : entity.drivingHeight
                            if let dimension {
                                HStack {
                                    Text("\(entity.tool.rawValue) · \(axis == .horizontal ? "宽度" : "高度") = \(dimension, specifier: "%.4f")")
                                    Spacer()
                                    Button { model.removeRectangleDrivingDimension(axis, entityID: entity.id) } label: { Image(systemName: "xmark") }
                                        .buttonStyle(.plain).help("删除驱动尺寸")
                                }
                            }
                        }
                    }
                    ForEach(links) { link in
                        let isConflicting = conflictingLinkIDs.contains(link.id)
                        HStack {
                            if isConflicting {
                                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
                            }
                            Text(
                                link.kind == .pointOnLine || link.kind == .pointOnCircle
                                    ? "重合"
                                    : link.kind.rawValue
                            )
                            .foregroundStyle(isConflicting ? .red : .primary)
                            .lineLimit(1)
                            Spacer()
                            Button { model.deleteSketchLink(link.id) } label: { Image(systemName: "xmark") }
                                .buttonStyle(.plain).help("删除关系")
                        }
                    }
                    if pairMode {
                        ForEach(model.selectedPairGeometricRelations,id:\.self) { relation in
                            Text(relation)
                                .foregroundStyle(.secondary)
                        }
                    }
                    ForEach((model.document.sketchDimensions ?? []).filter {
                        selected == nil || $0.references(selected!.id)
                    }) { dimension in
                        let isConflicting = conflictingDimensionIDs.contains(dimension.id)
                        HStack {
                            if isConflicting {
                                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
                            }
                            Text(
                                dimension.kind == .angle
                                    ? "\(dimension.kind.rawValue) = \(dimension.value, specifier: "%.2f")°"
                                    : "\(dimension.kind.rawValue) = \(dimension.value, specifier: "%.4f")"
                            )
                            .foregroundStyle(isConflicting ? .red : .primary)
                            .lineLimit(1)
                            Spacer()
                            Button { model.deleteSketchDimension(dimension.id) } label: { Image(systemName:"xmark") }
                                .buttonStyle(.plain).help("删除驱动尺寸")
                        }
                    }
                }
                .font(.system(size: 10))
                .frame(maxWidth: .infinity, minHeight: 65, alignment: .topLeading)
            }
            FeatureSection(title: "添加关系") {
                VStack(alignment: .leading, spacing: 7) {
                    if model.selectedSketchItems.count >= 2 {
                        let options=model.availableSelectedPairRelations.filter {
                            !model.selectedPairHasLink($0.link)
                        }
                        if options.contains(where:{$0.kind == .symmetry}) {
                            Picker("对称轴",selection:$model.relationAxisEntityID) {
                                Text("请选择对称轴").tag(nil as UUID?)
                                ForEach(
                                    Array(model.document.entities.enumerated()).filter { candidate in
                                        candidate.element.tool == .line &&
                                        !model.selectedSketchItems.contains(where:{
                                            $0.sketchEntityID == candidate.element.id
                                        })
                                    },
                                    id:\.element.id
                                ) { index,entity in
                                    Text("直线\(index+1)").tag(Optional(entity.id))
                                }
                            }
                            .labelsHidden().font(.system(size:10))
                        }
                        if options.isEmpty {
                            Text("当前选择没有可添加的关系。")
                                .foregroundStyle(.secondary)
                        } else {
                            ForEach(options) { option in
                                Button(option.label) {
                                    if option.kind == .symmetry && model.relationAxisEntityID == nil {
                                        model.notice="请先选择对称轴（一条直线）。"
                                    } else {
                                        model.addSketchLink(option.kind)
                                    }
                                }
                                .disabled(option.kind == .symmetry && model.relationAxisEntityID == nil)
                            }
                        }
                    } else if let selected {
                        ForEach(SketchRelationKind.allCases) { relation in
                            if relation == .fixed || selected.tool == .line || selected.tool == .circle || selected.tool == .point || selected.tool == .arc {
                                Button(relation.rawValue) { model.setSketchRelation(relation, enabled: true) }
                                    .disabled((selected.relations ?? []).contains(relation))
                            }
                        }
                        if selected.tool == .line || selected.tool == .circle || selected.tool == .point || selected.polygonCircleMode != nil {
                            Picker("本实体点", selection: $model.relationFirstPoint) {
                                Text(selected.tool == .line ? "起点" : "圆心／点").tag(SketchPointReference.Position.start)
                                if selected.tool == .line { Text("终点").tag(SketchPointReference.Position.end) }
                            }
                            Picker("关联实体", selection: $model.relationTargetID) {
                                Text("请选择关联实体").tag(nil as UUID?)
                                ForEach(Array(model.document.entities.enumerated()).filter { $0.element.id != selected.id && [.line, .circle, .point].contains($0.element.tool) }, id: \.element.id) { index, entity in
                                    Text("\(entity.tool.rawValue)\(index + 1)").tag(Optional(entity.id))
                                }
                            }
                            if let target {
                                Picker("关联点", selection: $model.relationSecondPoint) {
                                    Text(target.tool == .line ? "起点" : "圆心／点").tag(SketchPointReference.Position.start)
                                    if target.tool == .line { Text("终点").tag(SketchPointReference.Position.end) }
                                }
                                // Symmetry axis picker
                                if SketchNonlinearSolver.supports(.symmetry, first: selected, second: target) {
                                    Picker("对称轴", selection: $model.relationAxisEntityID) {
                                        Text("请选择对称轴").tag(nil as UUID?)
                                        ForEach(Array(model.document.entities.enumerated()).filter { $0.element.tool == .line && $0.element.id != selected.id && $0.element.id != target.id }, id: \.element.id) { index, entity in
                                            Text("直线\(index + 1)").tag(Optional(entity.id))
                                        }
                                    }
                                    .labelsHidden().font(.system(size: 10))
                                }
                                ForEach(SketchLink.Kind.allCases.filter { SketchNonlinearSolver.supports($0, first: selected, second: target) }) { kind in
                                    Button(kind.rawValue) {
                                        if kind == .symmetry && model.relationAxisEntityID == nil {
                                            model.notice = "请先选择对称轴（一条直线）。"
                                        } else {
                                            model.addSketchLink(kind)
                                        }
                                    }
                                    .disabled(kind == .symmetry && model.relationAxisEntityID == nil)
                                }
                            }
                        }
                    } else {
                        Text("先选择一个草图实体，再添加关系。")
                            .foregroundStyle(.secondary)
                    }
                }.font(.system(size: 10)).buttonStyle(.plain)
            }
        }
    }
}

private struct FeatureNumberRow:View {
    let title:String
    @Binding var value:Double
    var step=0.1
    var body:some View {
        HStack(spacing:5) {
            Text(title).font(.system(size:10)).frame(maxWidth:.infinity,alignment:.leading)
            TextField(title,value:$value,format:.number.precision(.fractionLength(3)))
                .textFieldStyle(.roundedBorder).font(.system(size:11)).frame(minWidth:48,maxWidth:88)
            Stepper(title,value:$value,step:step).labelsHidden().fixedSize()
        }
    }
}

private struct ExtrusionFeaturePanel:View {
    @Bindable var model:WorkspaceModel
    var isCut=false
    private var parameters:Binding<ExtrusionParameters> { isCut ? $model.cutExtrusionParameters : $model.extrusionParameters }
    private var depth:Binding<Double> { isCut ? $model.cutExtrusionDepth : $model.extrusionDepth }
    private var source:Binding<UUID?> { isCut ? $model.cutExtrusionSourceID : $model.extrusionSourceID }
    var body:some View {
        VStack(alignment:.leading,spacing:0) {
            FeatureSection(title:"从") {
                VStack(alignment:.leading,spacing:7) {
                    if isCut && model.document.sketchSupport == nil {
                        Picker("起始位置",selection:parameters.fromBaseEnd) {
                            Text("草图平面").tag(false); Text("基体末端面").tag(true)
                        }.labelsHidden()
                    } else { Text(model.document.sketchSupport == nil ? "草图平面" : "实体支撑平面").font(.system(size:10)) }
                    FeatureNumberRow(title:"起始偏移",value:parameters.startOffset)
                }
            }
            FeatureSection(title:"方向 1") {
                VStack(alignment:.leading,spacing:7) {
                    Picker("终止条件",selection:parameters.endCondition) {
                        Text("给定深度").tag(FeatureEndCondition.blind)
                        if !isCut { Text("两侧对称").tag(FeatureEndCondition.midplane) }
                        if isCut { Text("完全贯穿").tag(FeatureEndCondition.throughAll) }
                    }.labelsHidden()
                    Toggle("反向",isOn:parameters.reversed).font(.system(size:10))
                    FeatureNumberRow(title:parameters.wrappedValue.endCondition == .midplane ? "总深度" : "深度",value:depth)
                        .disabled(parameters.wrappedValue.endCondition == .throughAll)
                    Text("尺寸与草图坐标使用相同单位。支持键盘直接输入。")
                        .font(.system(size:9)).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
                }
            }
            FeatureSection(title:"方向 2") {
                VStack(alignment:.leading,spacing:7) {
                    Toggle("启用第二方向",isOn:parameters.secondDirection)
                        .disabled(parameters.wrappedValue.endCondition != .blind)
                    FeatureNumberRow(title:"反向深度",value:parameters.secondDepth)
                        .disabled(!parameters.wrappedValue.secondDirection)
                }.font(.system(size:10))
            }
            FeatureSection(title:"薄壁特征") {
                VStack(alignment:.leading,spacing:7) {
                    Toggle("启用薄壁",isOn:parameters.thinWall).font(.system(size:10))
                    Text("向轮廓内侧等距形成薄壁。")
                        .font(.system(size:9)).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
                    FeatureNumberRow(title:"壁厚",value:parameters.wallThickness,step:0.01)
                        .disabled(!parameters.wrappedValue.thinWall)
                    if !isCut {
                        Toggle("封闭两端",isOn:parameters.capEnds).font(.system(size:10)).disabled(!parameters.wrappedValue.thinWall)
                        if parameters.wrappedValue.capEnds {
                            FeatureNumberRow(title:"端面厚度",value:parameters.capThickness,step:0.01).disabled(!parameters.wrappedValue.thinWall)
                        }
                    }
                }
            }
            FeatureSection(title:"所选轮廓") {
                Picker("轮廓",selection:source) {
                    Text("未选择").tag(Optional<UUID>.none)
                    let excluded = model.excludedBaseProfileEntityIDs(forCut: isCut)
                    ForEach(model.document.entities.filter { model.isProfileEntity($0, in: model.document.entities) && !excluded.contains($0.id) }) { entity in
                        Text(model.sketchEntityTreeTitle(entity.id) ?? entity.tool.rawValue).tag(Optional(entity.id))
                    }
                }.labelsHidden().font(.system(size:10))
            }
        }
        .onChange(of:parameters.wrappedValue.endCondition) {
            if parameters.wrappedValue.endCondition != .blind { parameters.wrappedValue.secondDirection=false }
        }
    }
}

private struct RevolutionFeaturePanel:View {
    @Bindable var model:WorkspaceModel
    var isCut=false
    private var parameters:Binding<RevolutionParameters> { isCut ? $model.cutRevolutionParameters : $model.revolutionParameters }
    private var axis:Binding<RevolutionAxis> { isCut ? $model.cutRevolutionAxis : $model.revolutionAxis }
    private var source:Binding<UUID?> { isCut ? $model.cutRevolutionSourceID : $model.revolutionSourceID }
    var body:some View {
        VStack(alignment:.leading,spacing:0) {
            FeatureSection(title:"旋转轴") {
                VStack(alignment:.leading,spacing:6) {
                    Picker("旋转轴",selection:axis) {
                        ForEach(RevolutionAxis.allCases) { Text($0.rawValue).tag($0) }
                    }.labelsHidden()
                    Button(model.isPickingRevolutionAxis ? "点击视口中的旋转轴…" : "在视口选择旋转轴") {
                        model.isPickingRevolutionAxis=true
                        model.notice="点击视口中橙色的水平或竖直草图轴。"
                    }.font(.system(size:10))
                    Text("当前支持通过草图原点的水平或竖直轴。")
                        .font(.system(size:9)).foregroundStyle(.secondary)
                }
            }
            FeatureSection(title:"方向 1") {
                VStack(alignment:.leading,spacing:7) {
                    FeatureNumberRow(title:"角度（°）",value:parameters.angle,step:1)
                    Toggle("反向",isOn:parameters.reversed).font(.system(size:10))
                }
            }
            FeatureSection(title:"方向 2") {
                VStack(alignment:.leading,spacing:7) {
                    Toggle("启用第二方向",isOn:parameters.secondDirection).font(.system(size:10))
                    FeatureNumberRow(title:"反向角度（°）",value:parameters.secondAngle,step:1).disabled(!parameters.wrappedValue.secondDirection)
                    Text("两方向总角度不超过 360°；轮廓须位于轴的一侧。")
                        .font(.system(size:9)).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
                }
            }
            FeatureSection(title:"所选轮廓") {
                Picker("轮廓",selection:source) {
                    Text("未选择").tag(Optional<UUID>.none)
                    let excluded = model.excludedBaseProfileEntityIDs(forCut: isCut)
                    ForEach(model.document.entities.filter { model.isProfileEntity($0, in: model.document.entities) && !excluded.contains($0.id) }) { entity in
                        Text(model.sketchEntityTreeTitle(entity.id) ?? entity.tool.rawValue).tag(Optional(entity.id))
                    }
                }.labelsHidden()
            }
        }
    }
}

private struct HoleWizardPanel:View {
    @Bindable var model:WorkspaceModel
    private var hole:Binding<HoleFeature> {
        Binding(get:{ model.holeDraft ?? HoleFeature(support:.reference(.front),positions:[]) },set:{ model.holeDraft=$0 })
    }
    var body:some View {
        VStack(alignment:.leading,spacing:0) {
            Picker("孔向导",selection:$model.holePositionsTab) { Text("类型").tag(false); Text("位置").tag(true) }
                .pickerStyle(.segmented).labelsHidden().padding(8)
            if !model.holePositionsTab {
                FeatureSection(title:"孔类型") {
                    Picker("类型",selection:hole.type) { ForEach(HoleType.allCases) { Text($0.rawValue).tag($0) } }.labelsHidden()
                }
                FeatureSection(title:"孔规格") {
                    VStack(alignment:.leading,spacing:7) {
                        Text("自定义尺寸").font(.system(size:10,weight:.medium))
                        FeatureNumberRow(title:"孔径",value:hole.diameter,step:0.01)
                        if hole.wrappedValue.type != .simple {
                            FeatureNumberRow(title:"沉头直径",value:hole.headDiameter,step:0.01)
                            if hole.wrappedValue.type == .counterbore { FeatureNumberRow(title:"沉头深度",value:hole.headDepth,step:0.01) }
                            else { FeatureNumberRow(title:"锥角（°）",value:hole.countersinkAngle,step:1) }
                        }
                    }
                }
                FeatureSection(title:"终止条件") {
                    VStack(alignment:.leading,spacing:7) {
                        Picker("终止条件",selection:hole.throughAll) { Text("给定深度").tag(false); Text("完全贯穿").tag(true) }.labelsHidden()
                        FeatureNumberRow(title:"孔深",value:hole.depth).disabled(hole.wrappedValue.throughAll)
                        Toggle("反向钻孔",isOn:hole.reversed).font(.system(size:10))
                    }
                }
            } else {
                FeatureSection(title:"孔位置") {
                    VStack(alignment:.leading,spacing:7) {
                        Text("在实体平面上单击放置孔；同一特征可包含多个孔。")
                            .font(.system(size:10)).fixedSize(horizontal:false,vertical:true)
                        ForEach(hole.wrappedValue.positions.indices,id:\.self) { index in
                            VStack(spacing:5) {
                                HStack { Text("位置 \(index+1)").font(.system(size:10,weight:.medium)); Spacer()
                                    Button { model.holeDraft?.positions.remove(at:index) } label: { Image(systemName:"trash") }.buttonStyle(.plain)
                                }
                                FeatureNumberRow(title:"X",value:Binding(get:{ model.holePositionValue(index,x:true) },set:{ model.setHolePosition(index,x:true,value:$0) }))
                                FeatureNumberRow(title:"Y",value:Binding(get:{ model.holePositionValue(index,x:false) },set:{ model.setHolePosition(index,x:false,value:$0) }))
                            }.padding(.vertical,4)
                        }
                        if !hole.wrappedValue.positions.isEmpty {
                            Button("清除所有位置") { model.holeDraft?.positions=[] }
                        }
                    }
                }
            }
            Text("预览通过后，绿色勾确认生成孔；红色叉取消。")
                .font(.system(size:9)).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true).padding(8)
        }
    }
}

private struct HolePositionCanvas:View {
    @Bindable var model:WorkspaceModel
    @State private var hover:CGPoint?
    var body:some View {
        GeometryReader { proxy in
            ZStack {
                Canvas { context,size in
                    if model.holePositionsTab,let hover,
                       let mesh=model.visibleBodyMesh,
                       let support=model.camera.face(at:hover,in:size,mesh:mesh) {
                        for triangle in mesh.triangles where model.camera.isCoplanar(triangle,with:support) {
                            let points=[triangle.a,triangle.b,triangle.c].map { model.camera.project(SIMD3(Float($0.x),Float($0.y),Float($0.z)),in:size) }
                            var path=Path(); path.move(to:points[0]); path.addLine(to:points[1]); path.addLine(to:points[2]); path.closeSubpath()
                            context.fill(path,with:.color(.orange.opacity(0.15)))
                        }
                    }
                    if let hole=model.holeDraft {
                        let transform=model.camera.sketchTransform(plane:.front,support:hole.support,in:size)
                        let scale=min(size.width,size.height)*0.39*model.camera.zoom
                        let center=CGPoint(x:size.width/2+model.camera.pan.x,y:size.height/2+model.camera.pan.y)
                        context.concatenate(transform)
                        for position in hole.positions {
                            let p=CGPoint(x:center.x+position.x*scale,y:center.y-position.y*scale)
                            let radius=hole.diameter/2*scale
                            context.stroke(Path(ellipseIn:CGRect(x:p.x-radius,y:p.y-radius,width:radius*2,height:radius*2)),with:.color(.orange),lineWidth:1.5)
                            var cross=Path(); cross.move(to:CGPoint(x:p.x-5,y:p.y)); cross.addLine(to:CGPoint(x:p.x+5,y:p.y)); cross.move(to:CGPoint(x:p.x,y:p.y-5)); cross.addLine(to:CGPoint(x:p.x,y:p.y+5))
                            context.stroke(cross,with:.color(.orange),lineWidth:1.5)
                        }
                    }
                }.allowsHitTesting(false)
                SketchInputSurface(onHover:{ hover=$0 },onPreview:{ _,_ in },resolvePoint:{ $0 },onScroll:{ event in
                    model.camera.zoom(by:exp(event.scrollingDeltaY*0.003))
                },onMagnify:{ model.camera.zoom(by:1+$0) },onOrbitBegan:{ point,size in
                    model.camera.beginOrbit(at:point,in:size,meshes:model.allVisibleMeshes)
                },onOrbitDragged:{ delta,shift in
                    if shift { model.camera.pan(by:delta) } else { model.camera.orbit(by:delta) }
                },onOrbitEnded:{ model.camera.endOrbit() }) { _,point,size,_,_ in
                    model.placeHole(at:point,in:size)
                }
            }
        }
    }
}

private struct SketchCircleMethodButton: View {
    let method: SketchCircleMethod
    let selected: Bool
    let action: () -> Void

    private var tint: Color { selected ? CADTheme.accent : Color.secondary }

    var body: some View {
        Button(action: action) {
            VStack(spacing: 3) {
                ZStack {
                    Circle().stroke(tint, lineWidth: 1.5).frame(width: 25, height: 25)
                    if method == .center {
                        Path { path in
                            path.move(to: CGPoint(x: 14, y: 14))
                            path.addLine(to: CGPoint(x: 27, y: 14))
                        }.stroke(tint, lineWidth: 1)
                        Circle().fill(tint).frame(width: 4, height: 4).offset(x: -5, y: -5)
                        Circle().fill(tint).frame(width: 4, height: 4).offset(x: 7.5, y: -5)
                    } else {
                        Path { path in
                            path.move(to: CGPoint(x: 14, y: 2))
                            path.addLine(to: CGPoint(x: 3, y: 22))
                            path.addLine(to: CGPoint(x: 25, y: 22))
                            path.closeSubpath()
                        }.stroke(tint, lineWidth: 0.9)
                        Circle().fill(tint).frame(width: 4, height: 4).offset(y: -12)
                        Circle().fill(tint).frame(width: 4, height: 4).offset(x: -11, y: 8)
                        Circle().fill(tint).frame(width: 4, height: 4).offset(x: 11, y: 8)
                    }
                }
                .frame(width: 30, height: 28)
                Text(method == .center ? "圆心圆" : "周边圆")
                    .font(.system(size: 9))
                    .lineLimit(1)
            }
            .frame(width: 66, height: 48)
            .foregroundStyle(tint)
            .background(selected ? CADTheme.accent.opacity(0.10) : Color.white.opacity(0.55))
            .clipShape(RoundedRectangle(cornerRadius: 4))
            .overlay(RoundedRectangle(cornerRadius: 4).stroke(selected ? CADTheme.accent : Color.gray.opacity(0.35), lineWidth: selected ? 1.2 : 0.7))
        }
        .buttonStyle(.plain)
        .help(method.rawValue)
    }
}

private struct SketchRectangleMethodButton: View {
    let method: SketchRectangleMethod
    let selected: Bool
    let action: () -> Void

    private var tint: Color { selected ? CADTheme.accent : Color.secondary }

    var body: some View {
        Button(action: action) {
            VStack(spacing: 3) {
                ZStack {
                    Path { path in
                        switch method {
                        case .corner:
                            path.move(to: CGPoint(x: 6,y: 5)); path.addLine(to: CGPoint(x: 31,y: 5)); path.addLine(to: CGPoint(x: 31,y: 23)); path.addLine(to: CGPoint(x: 6,y: 23)); path.closeSubpath()
                        case .center:
                            path.move(to: CGPoint(x: 6,y: 5)); path.addLine(to: CGPoint(x: 31,y: 5)); path.addLine(to: CGPoint(x: 31,y: 23)); path.addLine(to: CGPoint(x: 6,y: 23)); path.closeSubpath()
                            path.move(to: CGPoint(x: 18.5,y: 2)); path.addLine(to: CGPoint(x: 18.5,y: 26))
                            path.move(to: CGPoint(x: 3,y: 14)); path.addLine(to: CGPoint(x: 34,y: 14))
                        case .threePointCorner:
                            path.move(to: CGPoint(x: 7,y: 8)); path.addLine(to: CGPoint(x: 30,y: 3)); path.addLine(to: CGPoint(x: 34,y: 20)); path.addLine(to: CGPoint(x: 11,y: 25)); path.closeSubpath()
                        case .threePointCenter:
                            path.move(to: CGPoint(x: 7,y: 8)); path.addLine(to: CGPoint(x: 30,y: 3)); path.addLine(to: CGPoint(x: 34,y: 20)); path.addLine(to: CGPoint(x: 11,y: 25)); path.closeSubpath()
                            path.move(to: CGPoint(x: 20,y: 14)); path.addLine(to: CGPoint(x: 19,y: 2))
                            path.move(to: CGPoint(x: 9,y: 14)); path.addLine(to: CGPoint(x: 32,y: 9))
                        case .parallelogram:
                            path.move(to: CGPoint(x: 8,y: 5)); path.addLine(to: CGPoint(x: 28,y: 5)); path.addLine(to: CGPoint(x: 34,y: 23)); path.addLine(to: CGPoint(x: 14,y: 23)); path.closeSubpath()
                        }
                    }
                    .stroke(tint, style: StrokeStyle(lineWidth: 1.4, lineCap: .round, lineJoin: .round, dash: method == .center || method == .threePointCenter ? [3,2] : []))
                    if method == .center || method == .threePointCenter {
                        Circle().fill(tint).frame(width: 3.5,height: 3.5)
                    }
                }
                .frame(width: 39,height: 29)
                Text(method.rawValue).font(.system(size: 8.5)).lineLimit(1).minimumScaleFactor(0.75)
            }
            .frame(maxWidth: .infinity).frame(height: 47)
            .foregroundStyle(tint)
            .padding(.horizontal, 2)
            .background(selected ? CADTheme.accent.opacity(0.10) : Color.white.opacity(0.55))
            .clipShape(RoundedRectangle(cornerRadius: 4))
            .overlay(RoundedRectangle(cornerRadius: 4).stroke(selected ? CADTheme.accent : Color.gray.opacity(0.35), lineWidth: selected ? 1.2 : 0.7))
        }
        .buttonStyle(.plain)
        .help(method.rawValue)
    }
}

private struct PropertyManagerStatusBanner: View {
    @Bindable var model: WorkspaceModel

    private var brokenSketchMessage: String? {
        for (index, sketch) in model.document.sketches.enumerated() {
            if let status = model.supportStatus(for: sketch.id),
               !status.isResolved,
               let message = status.errorMessage {
                return "草图\(index + 1)：\(message)"
            }
        }
        return nil
    }

    var body: some View {
        if let error = model.featurePreviewError {
            Text(error)
                .font(.system(size: 10))
                .foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.red.opacity(0.07))
        } else if let stepID = model.editingFeatureStepID,
                  let diagnostic = model.diagnostic(for: stepID),
                  diagnostic.statusCode != 0,
                  !diagnostic.message.isEmpty {
            Text(diagnostic.message)
                .font(.system(size: 10))
                .foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.red.opacity(0.07))
        } else if let brokenMessage = brokenSketchMessage {
            Text(brokenMessage)
                .font(.system(size: 10))
                .foregroundStyle(.orange)
                .fixedSize(horizontal: false, vertical: true)
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.orange.opacity(0.10))
        }
    }
}

private struct PropertyManager: View {
    @Bindable var model: WorkspaceModel

    private var title:String {
        if model.isEditingHoleWizard { return "孔向导" }
        if model.isEditingExtrusion { return "拉伸凸台" }
        if model.isEditingRevolution { return "旋转凸台" }
        if model.isEditingCutExtrusion { return "拉伸切除" }
        if model.isEditingCutRevolution { return "旋转切除" }
        if model.isEditingLinearPattern { return "线性阵列" }
        if model.isEditingDimension { return "智能尺寸" }
        if model.isManagingRelations { return "管理关系" }
        if model.isChoosingPlane { return "创建草图" }
        if let corner = model.sketchCornerMode { return corner == "圆角" ? "草图圆角" : "草图倒角" }
        return model.sketchTool == .select ? (model.selectedSketchEntity.map { "\($0.tool.rawValue)属性" } ?? "编辑草图") : "\(model.sketchTool.rawValue)属性"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(title)
                    .font(.system(size: 12, weight: .semibold))
                Spacer()
            }
            .lineLimit(1)
            .padding(.horizontal, 9).frame(height: 34)
            .overlay(alignment: .bottom) { Rectangle().fill(Color.black.opacity(0.13)).frame(height: 1) }

            HStack(spacing: 14) {
                Button {
                    if model.isEditingHoleWizard { model.finishHoleWizard() }
                    else if model.isEditingExtrusion { model.finishExtrusion() }
                    else if model.isEditingRevolution { model.finishRevolution() }
                    else if model.isEditingCutExtrusion { model.finishCutExtrusion() }
                    else if model.isEditingCutRevolution { model.finishCutRevolution() }
                    else if model.isEditingLinearPattern { model.finishLinearPattern() }
                    else if model.isEditingDimension { model.finishDimensionEdit() }
                    else if model.isManagingRelations { model.isManagingRelations = false }
                    else if model.sketchCornerMode != nil { model.exitSketchCornerMode() }
                    else if model.sketchTool != .select { model.sketchTool = .select }
                    else { model.finishSketch() }
                } label: {
                    Image(systemName: "checkmark").foregroundStyle(.green)
                }.help("完成")
                    .keyboardShortcut(.defaultAction)
                    .disabled(!model.featureParametersValid || model.isChoosingPlane || (model.isEditingDimension && (!model.sketchDimensionValue.isFinite || (!model.dimensionIsAngle && model.sketchDimensionValue <= 0))) || (model.isEditingLinearPattern && !model.canFinishLinearPattern))
                Button {
                    if model.isEditingDimension { model.cancelDimensionEdit() }
                    else if model.isManagingRelations { model.isManagingRelations = false }
                    else if model.sketchCornerMode != nil { model.exitSketchCornerMode() }
                    else if model.isEditingSketch && model.sketchTool != .select { model.sketchTool = .select }
                    else { model.cancelCurrentTool() }
                } label: {
                    Image(systemName: "xmark").foregroundStyle(.red)
                }.keyboardShortcut(.cancelAction).help("取消")
                if model.isEditingFeatureCommand {
                    Button { model.showFeaturePreview.toggle() } label: {
                        Image(systemName:model.showFeaturePreview ? "eye" : "eye.slash").foregroundStyle(.secondary)
                    }.help("显示／隐藏特征预览")
                }
                Spacer()

            }
            .font(.system(size: 15, weight: .bold))
            .buttonStyle(.plain)
            .padding(8)
            .overlay(alignment: .bottom) { Rectangle().fill(Color.black.opacity(0.12)).frame(height: 1) }

            GeometryReader { geometry in
            ScrollView(.vertical) {
                VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 5) {
                Image(systemName: "info.circle.fill").font(.system(size: 12))
                Text("消息").font(.system(size: 10, weight: .semibold))
                Spacer()
                Image(systemName: "chevron.up").font(.system(size: 9))
            }
            .foregroundStyle(.secondary)
            .padding(.horizontal, 8).frame(height: 25)

            PropertyManagerStatusBanner(model: model)
            if model.isChoosingPlane {
                Text("选择基准面或实体的平面。曲面暂不支持建草图。")
                    .font(.system(size: 11))
                    .foregroundStyle(Color(red: 0.25, green: 0.28, blue: 0.32))
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.yellow.opacity(0.50))
                    .padding(.horizontal, 7)
            } else if model.isEditingHoleWizard {
                HoleWizardPanel(model:model)
            } else if model.isEditingExtrusion {
                ExtrusionFeaturePanel(model:model)
            } else if model.isEditingRevolution {
                RevolutionFeaturePanel(model:model)
            } else if model.isEditingCutExtrusion {
                ExtrusionFeaturePanel(model:model,isCut:true)
            } else if model.isEditingCutRevolution {
                RevolutionFeaturePanel(model:model,isCut:true)
            } else if model.isEditingLinearPattern {
                VStack(alignment: .leading, spacing: 10) {
                    Label("线性阵列预览", systemImage: "square.grid.3x3")
                        .font(.system(size: 11, weight: .medium)).foregroundStyle(CADTheme.accent)
                    Picker("阵列方向", selection: $model.patternAxis) {
                        ForEach(LinearPatternAxis.allCases) { axis in Text(axis.rawValue).tag(axis) }
                    }
                    .pickerStyle(.menu).labelsHidden()
                    Stepper("实例数量：\(model.patternInstanceCount)", value: $model.patternInstanceCount, in: 2...50)
                        .font(.system(size: 10))
                    HStack {
                        Text("实例间距").font(.system(size: 10))
                        Spacer()
                        TextField("间距", value: $model.patternSpacing, format: .number.precision(.fractionLength(2)))
                            .textFieldStyle(.roundedBorder).frame(width: 90)
                    }
                    Toggle("反向阵列",isOn:$model.patternParameters.reversed).font(.system(size:10))
                    FeatureSection(title:"方向 2") {
                        VStack(alignment:.leading,spacing:7) {
                            Toggle("启用第二方向",isOn:$model.patternParameters.secondDirection).font(.system(size:10))
                            Picker("第二方向",selection:$model.patternParameters.secondAxis) {
                                ForEach(LinearPatternAxis.allCases) { Text($0.rawValue).tag($0) }
                            }.disabled(!model.patternParameters.secondDirection)
                            Stepper("实例数量：\(model.patternParameters.secondCount)",value:$model.patternParameters.secondCount,in:2...50).font(.system(size:10)).disabled(!model.patternParameters.secondDirection)
                            FeatureNumberRow(title:"第二间距",value:$model.patternParameters.secondSpacing).disabled(!model.patternParameters.secondDirection)
                            Toggle("第二方向反向",isOn:$model.patternParameters.secondReversed).font(.system(size:10)).disabled(!model.patternParameters.secondDirection)
                        }
                    }
                    Text("沿全局轴复制整个实体，两方向不同，实例总数最多 250。")
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                }
                .padding(9)
            } else if model.isManagingRelations {
                RelationManagementPanel(model: model)
            } else if model.isEditingDimension {
                VStack(alignment: .leading, spacing: 10) {
                    Label("智能尺寸", systemImage: "ruler")
                        .font(.system(size: 11, weight: .medium)).foregroundStyle(CADTheme.accent)
                    if let draft=model.dimensionDraft {
                        Text("两对象尺寸：\(draft.kind.rawValue)")
                            .font(.system(size:10,weight:.medium))
                        Text("尺寸方向由鼠标放置位置自动判断；点—线、平行直线使用最短直线距离，相交直线标注角度。")
                            .font(.system(size:10)).foregroundStyle(.secondary)
                            .fixedSize(horizontal:false,vertical:true)
                        HStack {
                            Text(draft.kind == .angle ? "角度 (°)" : "尺寸").font(.system(size:10))
                            Spacer()
                            TextField("尺寸",value:$model.sketchDimensionValue,format:.number.precision(.fractionLength(3)))
                                .textFieldStyle(.roundedBorder).frame(width:92)
                                .onSubmit { model.finishDimensionEdit() }
                        }
                        HStack {
                            Button("确认") { model.finishDimensionEdit() }
                                .disabled(!model.sketchDimensionValue.isFinite || (!model.dimensionIsAngle && model.sketchDimensionValue <= 0))
                            Button("取消") { model.cancelDimensionEdit() }
                        }
                        .font(.system(size:10))
                    } else if model.dimensionSelections.contains(where:{$0.point != nil}) || model.dimensionSelections.count >= 2 {
                        Text("已选择 \(model.dimensionSelections.count) 个尺寸对象。")
                            .font(.system(size:10,weight:.medium))
                        Text("移动鼠标确定直线／水平／竖直尺寸方向，再单击空白处打开数值输入框。")
                            .font(.system(size:10)).foregroundStyle(.secondary)
                            .fixedSize(horizontal:false,vertical:true)
                    } else if let entity = model.document.entities.first(where: { $0.id == model.selectedEntityID }) {
                        Text("实体：\(entity.tool.rawValue)")
                            .font(.system(size: 10)).foregroundStyle(.secondary)
                        if entity.tool == .line {
                            Picker("尺寸类型", selection: $model.dimensionIsAngle) {
                                Text("长度").tag(false)
                                Text("角度").tag(true)
                            }
                            .pickerStyle(.segmented)
                            .onChange(of: model.dimensionIsAngle) {
                                if model.dimensionIsAngle {
                                    model.sketchDimensionValue = SketchParameter.angle.value(in: entity)
                                } else {
                                    model.sketchDimensionValue = SketchParameter.length.value(in: entity)
                                }
                            }
                        }
                        if entity.tool == .rectangle || (entity.tool == .polygon && entity.polygonCircleMode == nil) {
                            Picker("尺寸方向", selection: $model.sketchDimensionAxis) {
                                ForEach(SketchDimensionAxis.allCases) { axis in Text(axis.rawValue).tag(axis) }
                            }
                            .pickerStyle(.segmented)
                            .onChange(of: model.sketchDimensionAxis) {
                                if entity.tool == .rectangle {
                                    model.sketchDimensionValue = (model.sketchDimensionAxis == .horizontal ? SketchParameter.width : .height).value(in: entity)
                                } else {
                                    model.sketchDimensionValue = (model.sketchDimensionAxis == .horizontal ? SketchParameter.width : .height).value(in: entity) / 2
                                }
                            }
                        }
                        if entity.tool == .ellipse {
                            Picker("尺寸类型", selection: $model.sketchDimensionAxis) {
                                Text("主轴半径").tag(SketchDimensionAxis.horizontal)
                                Text("次轴半径").tag(SketchDimensionAxis.vertical)
                            }
                            .pickerStyle(.segmented)
                            .onChange(of: model.sketchDimensionAxis) {
                                model.sketchDimensionValue = (model.sketchDimensionAxis == .horizontal ? SketchParameter.majorRadius : SketchParameter.minorRadius).value(in: entity)
                            }
                        }
                        HStack {
                            let label: String = {
                                switch entity.tool {
                                case .circle: return "半径"
                                case .arc: return "半径"
                                case .line: return model.dimensionIsAngle ? "角度（°）" : "长度"
                                case .ellipse: return model.sketchDimensionAxis == .horizontal ? "主轴半径" : "次轴半径"
                                case .slot: return "总长度"
                                case .polygon: return entity.polygonCircleMode != nil ? "半径" : (model.sketchDimensionAxis == .horizontal ? "半宽" : "半高")
                                case .rectangle: return model.sketchDimensionAxis == .horizontal ? "宽度" : "高度"
                                default: return "尺寸"
                                }
                            }()
                            Text(label)
                                .font(.system(size: 10))
                            Spacer()
                            TextField("尺寸", value: $model.sketchDimensionValue, format: .number.precision(.fractionLength(3)))
                                .textFieldStyle(.roundedBorder)
                                .frame(width: 92)
                        }
                        Text("尺寸单位与草图坐标一致。")
                            .font(.system(size: 10)).foregroundStyle(.secondary)
                        if entity.tool == .rectangle || entity.tool == .polygon {
                            Text("矩形/多边形宽高作为驱动尺寸保存，拖动时保持已设置的尺寸。")
                                .font(.system(size: 10)).foregroundStyle(.secondary)
                        }
                        if entity.tool == .line && !model.dimensionIsAngle {
                            Text("长度驱动尺寸在拖动时保持固定长度。")
                                .font(.system(size: 10)).foregroundStyle(.secondary)
                        }
                        if entity.tool == .line && model.dimensionIsAngle {
                            Text("角度尺寸修改直线方向，长度保持不变。")
                                .font(.system(size: 10)).foregroundStyle(.secondary)
                        }
                        if entity.tool == .circle || entity.tool == .arc {
                            Text("半径驱动尺寸在拖动时保持固定半径。")
                                .font(.system(size: 10)).foregroundStyle(.secondary)
                        }
                    } else {
                        Text("在视口中点击直线、圆、圆弧、点或直线端点。可选择第二个对象建立对象间尺寸。")
                            .font(.system(size:10)).foregroundStyle(.secondary)
                            .fixedSize(horizontal:false,vertical:true)
                    }
                }
                .padding(9)
            } else {
                VStack(alignment: .leading, spacing: 9) {
                    Label(model.isCreatingHole ? "孔向导已激活" : "草图已激活", systemImage: model.isCreatingHole ? "circle.dashed.inset.filled" : "pencil.and.outline")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(CADTheme.accent)
                    Text("当前平面：\(model.document.sketchSupport != nil ? "实体平面" : (model.document.sketchPlane?.rawValue ?? "未指定"))")
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                    Text(model.isCreatingHole ? "拖动以放置孔中心和孔半径；完成草图后使用拉伸切除。" :
                         (model.sketchCornerMode.map { "单击实线拐点或依次选择两条相交有限实线应用\($0)，尺寸可在下方调整。" } ?? model.selectedSketchEntity.map { entity in
                             (entity.relations ?? []).contains(.fixed)
                                ? "所选\(entity.tool.rawValue)已固定；删除固定关系后，可拖动实体或控制点。"
                                : "正在编辑所选\(entity.tool.rawValue)。拖动实体或控制点可变换几何，关系和尺寸会同步求解。"
                         } ?? (model.sketchTool == .arc ? "按圆弧类型依次单击指定点；使用叉取消未完成的绘制。" :
                              ((model.sketchTool == .rectangle && model.sketchRectangleMethod.requiresThreePoints) || (model.sketchTool == .circle && model.sketchCircleMethod == .perimeter) ? "依次单击指定三个点；使用叉取消未完成的绘制。" : "在视口中拖动鼠标绘制所选几何。"))))
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    if let cornerMode = model.sketchCornerMode {
                        FeatureSection(title: cornerMode == "圆角" ? "圆角参数" : "倒角参数") {
                            HStack(spacing: 4) {
                                Text(cornerMode == "圆角" ? "半径" : "距离")
                                    .font(.system(size: 10))
                                TextField("", value: $model.sketchCornerSize, format: .number.precision(.fractionLength(0...4)))
                                    .textFieldStyle(.roundedBorder)
                                    .font(.system(size: 10, design: .monospaced))
                                Stepper("", value: $model.sketchCornerSize, in: 0.01...5, step: 0.01)
                                    .labelsHidden()
                            }
                            if model.cornerFirstEntityID != nil {
                                Text("已选第一条直线，请点击相交的第二条直线")
                                    .font(.system(size: 10))
                                    .foregroundStyle(.secondary)
                            } else {
                                Text("点击拐点，或依次点击两条相交有限直线")
                                    .font(.system(size: 10))
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                    Label("当前工具：\(model.sketchTool.rawValue)", systemImage: model.sketchTool.symbol)
                        .font(.system(size: 10, weight: .medium)).foregroundStyle(CADTheme.accent)
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 42, maximum: 64), spacing: 6)], spacing: 6) {
                        ForEach([SketchTool.line, .rectangle, .circle, .arc, .slot, .ellipse, .polygon, .point, .spline, .text]) { tool in
                            Button { model.sketchTool = tool } label: {
                                Image(systemName: tool.symbol)
                                    .font(.system(size: 13))
                                    .frame(maxWidth: .infinity)
                                    .frame(height: 22)
                            }
                            .buttonStyle(.bordered)
                            .tint(model.sketchTool == tool ? CADTheme.accent : .gray)
                            .help(tool.rawValue)
                            .accessibilityLabel(tool.rawValue)
                        }
                    }
                    if model.sketchTool == .line {
                        Text("直线类型").font(.system(size: 11, weight: .semibold))
                        Picker("直线类型", selection: $model.sketchLineMethod) {
                            ForEach(SketchLineMethod.allCases) { Text($0.rawValue).tag($0) }
                        }.pickerStyle(.menu).labelsHidden().font(.system(size: 10))
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(model.sketchLineMethod == .midpoint ? "先指定中点，拖动指定一个端点，另一端对称生成。" : "拖动指定起点与终点。")
                            .font(.system(size: 10)).foregroundStyle(.secondary)
                    }
                    if model.selectedSketchEntity == nil && model.sketchTool != .select {
                        Toggle("作为构造线", isOn: $model.sketchForConstruction).font(.system(size: 10))
                    }
                    if model.sketchTool == .line || model.selectedSketchEntity?.tool == .line {
                        Toggle("无限长度", isOn: Binding(
                            get: { model.selectedSketchEntity?.tool == .line ? model.selectedSketchEntity?.isInfinite == true : model.sketchInfiniteLength },
                            set: { model.setInfiniteLine($0) })).font(.system(size: 10))
                            .disabled(model.selectedSketchEntity?.isInfinite == true)
                        Button("新建直线") {
                            model.selectedEntityID = nil
                            model.sketchTool = .line
                        }.font(.system(size: 10))
                    }
                    if model.sketchTool == .circle {
                        Text("圆类型").font(.system(size: 11, weight: .semibold))
                        HStack(alignment: .top, spacing: 6) {
                            ForEach(SketchCircleMethod.allCases) { method in
                                SketchCircleMethodButton(method: method, selected: model.sketchCircleMethod == method) {
                                    model.sketchCircleMethod = method
                                }
                            }
                        }.labelsHidden().font(.system(size: 10))
                    }
                    if model.sketchTool == .ellipse {
                        Text("依次单击椭圆中心、主轴端点和次轴位置。")
                            .font(.system(size:10)).foregroundStyle(.secondary)
                    }
                    if model.sketchTool == .spline {
                        Text("单击添加曲线经过点；双击结束样条。")
                            .font(.system(size:10)).foregroundStyle(.secondary)
                    }
                    if model.sketchTool == .text || model.selectedSketchEntity?.tool == .text {
                        TextField("文本内容",text:Binding(
                            get:{ model.selectedSketchEntity?.tool == .text ? (model.selectedSketchEntity?.textContent ?? "") : model.sketchTextContent },
                            set:{ model.setSketchTextProperties(content:$0) }
                        )).textFieldStyle(.roundedBorder).font(.system(size:10))
                        HStack {
                            Text("文字高度").font(.system(size:10)); Spacer()
                            Stepper(value:Binding(
                                get:{ model.selectedSketchEntity?.tool == .text ? model.selectedSketchEntity?.textSize ?? 0.25 : model.sketchTextSize },
                                set:{ model.setSketchTextProperties(size:$0) }
                            ),in:0.05...10,step:0.05) {
                                Text(String(format:"%.2f",model.selectedSketchEntity?.textSize ?? model.sketchTextSize)).font(.system(size:10)).monospacedDigit()
                            }.fixedSize()
                        }
                    }
                    if model.sketchTool == .slot {
                        Picker("槽口类型",selection:$model.sketchSlotMethod) {
                            ForEach(SketchSlotMethod.allCases) { Text($0.rawValue).tag($0) }
                        }.pickerStyle(.menu).labelsHidden().font(.system(size:10))
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(model.sketchSlotMethod == .straight ? "依次指定两端圆心，再指定槽宽。" :
                             model.sketchSlotMethod == .centerpoint ? "依次指定槽中心、总长方向和槽宽。" :
                             model.sketchSlotMethod == .threePointArc ? "依次指定圆弧槽起点、终点、弧上点和槽宽。" :
                             "依次指定圆心、圆弧起点、终点和槽宽。")
                            .font(.system(size:10)).foregroundStyle(.secondary)
                    }
                    if model.sketchTool == .arc {
                        Picker("圆弧类型", selection: $model.sketchArcMethod) {
                            ForEach(SketchArcMethod.allCases) { Text($0.rawValue).tag($0) }
                        }.pickerStyle(.menu).font(.system(size: 10))
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(model.sketchArcMethod == .center ? "依次单击圆心、起点和终点。" : (model.sketchArcMethod == .tangent ? "先单击直线或圆弧端点，再指定新圆弧终点。" : "依次单击起点、终点和圆弧上的第三点。"))
                            .font(.system(size: 10)).foregroundStyle(.secondary)
                    }
                    if model.sketchTool == .rectangle {
                        Text("矩形类型").font(.system(size: 11, weight: .semibold))
                        LazyVGrid(columns: [GridItem(.flexible(),spacing:5),GridItem(.flexible(),spacing:5)], spacing:5) {
                            ForEach(SketchRectangleMethod.allCases) { method in
                                SketchRectangleMethodButton(method: method,selected: model.sketchRectangleMethod == method) {
                                    model.sketchRectangleMethod=method
                                }
                            }
                        }
                    }
                    if model.sketchTool == .polygon || model.selectedSketchEntity?.tool == .polygon {
                        HStack {
                            Text("多边形边数").font(.system(size: 10))
                            Spacer()
                            Stepper(value: Binding(
                                get: { model.selectedSketchEntity?.tool == .polygon ? (model.selectedSketchEntity?.polygonSideCount ?? 6) : model.sketchPolygonSideCount },
                                set: { model.setPolygonOptions(sides: $0) }), in: 3...40) {
                                Text("\(model.selectedSketchEntity?.tool == .polygon ? (model.selectedSketchEntity?.polygonSideCount ?? 6) : model.sketchPolygonSideCount)").font(.system(size: 10)).monospacedDigit()
                            }
                            .fixedSize()
                        }
                    }
                    if let entity = model.selectedSketchEntity {
                        Divider()
                        Text("已有关系").font(.system(size: 11, weight: .semibold))
                        if entity.tangentAttachment != nil {
                            HStack {
                                Text("端点相切").font(.system(size: 10))
                                Spacer()
                                Button("删除") { model.removeTangentAttachment() }.font(.system(size: 10))
                            }
                        }

                        VStack(alignment: .leading, spacing: 5) {
                            ForEach(entity.relations ?? []) { relation in
                                HStack {
                                    Text(relation.rawValue)
                                    Spacer()
                                    Button { model.setSketchRelation(relation, enabled: false) } label: {
                                        Image(systemName: "xmark")
                                    }.buttonStyle(.plain).help("删除关系")
                                }
                            }
                            if let size = entity.drivingSize {
                                HStack {
                                    Text("\((entity.tool == .circle || entity.tool == .arc) ? "半径" : "长度") = \(size, specifier: "%.4f")")
                                    Spacer()
                                    Button { model.setDrivingSize(false) } label: { Image(systemName: "xmark") }
                                        .buttonStyle(.plain).help("删除驱动尺寸")
                                }
                            }
                            ForEach(SketchDimensionAxis.allCases) { axis in
                                let dimension = axis == .horizontal ? entity.drivingWidth : entity.drivingHeight
                                if let dimension {
                                    HStack {
                                        Text("\(axis == .horizontal ? "宽度" : "高度") = \(dimension, specifier: "%.4f")")
                                        Spacer()
                                        Button { model.removeRectangleDrivingDimension(axis) } label: { Image(systemName: "xmark") }
                                            .buttonStyle(.plain).help("删除驱动尺寸")
                                    }
                                }
                            }
                            ForEach((model.document.sketchLinks ?? []).filter { $0.first.entityID == entity.id || $0.second.entityID == entity.id }) { link in
                                HStack {
                                    let relationName = link.kind == .pointOnLine || link.kind == .pointOnCircle
                                        ? "重合"
                                        : link.kind.rawValue
                                    Text(link.kind.isPointRelation ? "\(relationName) · \(link.first.position.rawValue) ↔ \(link.second.position.rawValue)" : relationName)
                                    Spacer()
                                    Button { model.deleteSketchLink(link.id) } label: { Image(systemName: "xmark") }
                                        .buttonStyle(.plain).help("删除关系")
                                }
                            }
                        }
                        .font(.system(size: 10))
                        .frame(maxWidth: .infinity, minHeight: 56, alignment: .topLeading)
                        .padding(6).background(Color.white.opacity(0.6))
                        let analysis = model.sketchAnalysis
                        switch analysis.status {
                        case .fullyDefined:
                            Label("完全定义 (自由度 0)", systemImage: "checkmark.circle.fill")
                                .font(.system(size: 10)).foregroundStyle(.green)
                        case .underDefined(let dof):
                            Label("欠定义 (自由度 \(dof))", systemImage: "info.circle")
                                .font(.system(size: 10)).foregroundStyle(.secondary)
                        case .overDefined(_, _, let message):
                            Label("过约束：\(message)", systemImage: "exclamationmark.triangle.fill")
                                .font(.system(size: 10)).foregroundStyle(.red)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        Divider()
                        Text("添加关系").font(.system(size: 11, weight: .semibold))
                        ForEach(SketchRelationKind.allCases) { relation in
                    if relation == .fixed || entity.tool == .line || ((entity.tool == .circle || entity.tool == .point) && relation != .fixed) {
                                Button(relation.rawValue) { model.setSketchRelation(relation, enabled: true) }
                                    .font(.system(size: 10)).buttonStyle(.plain)
                                    .disabled((entity.relations ?? []).contains(relation) || (relation != .fixed && (entity.relations ?? []).contains(.fixed)))
                            }
                        }
                        if entity.tool == .line || entity.tool == .circle || entity.tool == .point || entity.polygonCircleMode != nil {
                            Picker("本实体点", selection: $model.relationFirstPoint) {
                                Text(entity.tool == .line ? "起点" : (entity.tool == .point ? "点" : "圆心")).tag(SketchPointReference.Position.start)
                                if entity.tool == .line { Text("终点").tag(SketchPointReference.Position.end) }
                            }
                            Picker("关联实体", selection: $model.relationTargetID) {
                                Text("选择实体").tag(nil as UUID?)
                                ForEach(model.document.entities.filter { $0.id != entity.id && ($0.tool == .line || $0.tool == .circle || $0.tool == .point || $0.polygonCircleMode != nil) }) { target in
                                    Text("\(target.tool.rawValue) · \(model.document.entities.firstIndex(where: { $0.id == target.id }).map { $0+1 } ?? 0)").tag(Optional(target.id))
                                }
                            }
                            if let target = model.document.entities.first(where: { $0.id == model.relationTargetID }) {
                                Picker("关联点", selection: $model.relationSecondPoint) {
                                    Text(target.tool == .line ? "起点" : (target.tool == .point ? "点" : "圆心")).tag(SketchPointReference.Position.start)
                                    if target.tool == .line { Text("终点").tag(SketchPointReference.Position.end) }
                                }
                                ForEach(SketchLink.Kind.allCases.filter { SketchNonlinearSolver.supports($0,first: entity,second: target) }) { kind in
                                    Button(kind.rawValue) { model.addSketchLink(kind) }
                                        .buttonStyle(.plain).font(.system(size: 10))
                                }
                            }
                        }
                        Divider()
                        Text("选项").font(.system(size: 11, weight: .semibold))
                        Toggle("作为构造线", isOn: Binding(
                            get: { model.selectedSketchEntity?.isConstruction == true },
                            set: { model.setConstruction($0) }))
                            .font(.system(size: 10))
                        Divider()
                        Text("参数").font(.system(size: 11, weight: .semibold))
                        if (entity.tool == .line && entity.isInfinite != true) || entity.tool == .circle {
                            Button(entity.drivingSize == nil ? "设为驱动尺寸" : "已设为驱动尺寸") { model.setDrivingSize(true) }
                                .font(.system(size: 10)).disabled(entity.drivingSize != nil)
                        }
                        ForEach((entity.isInfinite == true ? [SketchParameter.startX, .startY, .angle] : (entity.tool == .polygon && entity.polygonCircleMode == nil ? [SketchParameter.startX, .startY, .endX, .endY] : SketchParameter.fields(for: entity)))) { parameter in
                            HStack(spacing: 6) {
                                Text(parameter.rawValue).frame(width: 62, alignment: .leading)
                                TextField(parameter.rawValue, value: Binding(
                                    get: { model.selectedSketchEntity.map { parameter.value(in: $0) } ?? 0 },
                                    set: { model.setSketchParameter(parameter, value: $0) }), format: .number.precision(.fractionLength(0...6)))
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: max(50, geometry.size.width - 100))
                                    .disabled((entity.relations ?? []).contains(.fixed) || (parameter == .angle && ((entity.relations ?? []).contains(.horizontal) || (entity.relations ?? []).contains(.vertical))))
                            }.font(.system(size: 10))
                        }
                    }
                    if model.sketchTool == .polygon || model.selectedSketchEntity?.tool == .polygon {
                        Picker("定义圆", selection: Binding(
                            get: { model.selectedSketchEntity?.polygonCircleMode ?? model.sketchPolygonCircleMode },
                            set: { model.setPolygonOptions(mode: $0) })) {
                            ForEach(SketchPolygonCircleMode.allCases) { Text($0.rawValue).tag($0) }
                        }.pickerStyle(.radioGroup).font(.system(size: 10))
                        Button("新建多边形") {
                            model.selectedEntityID = nil
                            model.sketchTool = .polygon
                        }.font(.system(size: 10))
                    }
                    Text("草图实体：\(model.document.entities.count)")
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                    Divider()
                    HStack {
                        Text("偏移距离").font(.system(size: 10))
                        Spacer()
                        Stepper(value: $model.sketchOffsetDistance, in: 0.05...2.0, step: 0.05) {
                            Text(String(format: "%.2f", model.sketchOffsetDistance)).font(.system(size: 10)).monospacedDigit()
                        }
                        .fixedSize()
                    }
                    HStack {
                        Text("阵列数量").font(.system(size: 10))
                        Spacer()
                        Stepper(value: $model.sketchPatternCount, in: 2...10) {
                            Text("\(model.sketchPatternCount)").font(.system(size: 10)).monospacedDigit()
                        }
                        .fixedSize()
                    }
                    HStack {
                        Text("阵列方向").font(.system(size: 10))
                        Spacer()
                        Picker("阵列方向", selection: $model.sketchPatternAlongY) {
                            Text("X").tag(false)
                            Text("Y").tag(true)
                        }
                        .labelsHidden()
                        .pickerStyle(.segmented)
                        .frame(width: 70)
                    }
                    HStack {
                        Text("阵列间距").font(.system(size: 10))
                        Spacer()
                        Stepper(value: $model.sketchPatternSpacing, in: 0.05...5.0, step: 0.05) {
                            Text(String(format: "%.2f", model.sketchPatternSpacing)).font(.system(size: 10)).monospacedDigit()
                        }
                        .fixedSize()
                    }
                    if model.selectedEntityID != nil {
                        Button("删除所选实体") { model.deleteSelectedEntity() }
                            .font(.system(size: 10))
                            .disabled(model.selectedEntityID == nil)
                    }
                }
                .padding(9)
            }
                }
                // A vertical ScrollView otherwise adopts its children's ideal width.
                // Reserve space for the scroller and propose a finite width to every section.
                .frame(width: max(0, geometry.size.width - 14), alignment: .leading)
                .padding(.trailing, 14)
            }
            }

        }
        .foregroundStyle(CADTheme.treeText)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .onChange(of: model.selectedEntityID) {
            if model.selectedSketchItems.count < 2 {
                model.relationFirstPoint = .start
                model.relationTargetID = nil
                model.relationSecondPoint = .start
            }
        }
        .onChange(of: model.relationTargetID) {
            if model.selectedSketchItems.count < 2 { model.relationSecondPoint = .start }
        }
    }
}

private struct ManagerPlaceholder: View {
    let tab: ManagerTab
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(tab.rawValue).font(.system(size: 12, weight: .semibold))
            Text("此面板将在后续阶段完善。")
                .font(.system(size: 11)).foregroundStyle(.secondary)
        }
        .padding(12)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

// MetalKit 绘制视口与参考几何；SwiftUI 在其上承载命中区域、标签和工具栏。
private struct CADViewport: View {
    @Bindable var model: WorkspaceModel

    var body: some View {
        GeometryReader { geometry in
            ZStack(alignment: .top) {
                MetalViewportSurface(
                    camera: model.camera,
                    choosingPlane: model.isChoosingPlane && model.visibleBodyMesh == nil && model.visibleImportedMeshBodies.isEmpty,
                    sketchPlane: model.document.sketchSupport != nil ? nil : (model.isChoosingPlane ? model.highlightedPlane : (model.isEditingSketch ? model.selectedPlane : (model.shouldShowSketchInViewport ? model.document.sketchPlane : nil))),
                    showOrigin: model.showOrigin,
                    extrusionMesh: model.visibleBodyMesh,
                    displayStyle: model.displayStyle,
                    importedMeshes: model.visibleImportedMeshBodies
                )
                .allowsHitTesting(false)
                if model.isEditingHoleWizard {
                    HolePositionCanvas(model:model)
                } else if model.isChoosingPlane {
                    PlaneSelectionCanvas(model: model)
                } else if model.isEditingSketch {
                    SketchCanvas(model: model)
                } else {
                    NormalSelectionCanvas(model:model)
                }
                if !model.isChoosingPlane, !model.isEditingSketch, model.shouldShowSketchInViewport, let plane = model.highlightedPlane {
                    Text(plane.rawValue)
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(.blue)
                        .shadow(color: .white.opacity(0.9), radius: 1)
                        .position(model.camera.labelPosition(for: plane, in: geometry.size))
                }
                ViewportToolbar(model: model, viewportSize: geometry.size)
                    .frame(maxWidth: .infinity, alignment: .top)
                    .padding(.top, 8)
                VStack {
                    Spacer()
                    HStack(alignment: .bottom) {
                        AxisTriad()
                        Spacer()
                        Text(model.isEditingSketch ? "正视" : "* 等轴测")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(Color.black.opacity(0.7))
                    }
                    .padding(.horizontal, 12).padding(.bottom, 9)
                }
                .allowsHitTesting(false)
                if model.isChoosingPlane {
                    VStack {
                        Spacer()
                        Text("选择基准面或实体平面以开始绘制草图")
                            .font(.system(size: 12, weight: .medium))
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 12).padding(.vertical, 7)
                            .background(.regularMaterial, in: Capsule())
                            .padding(.bottom, 48)
                    }
                }
            }
            .frame(width: geometry.size.width, height: geometry.size.height)
            .onAppear { model.viewportSize=geometry.size }
            .onChange(of:geometry.size) { model.viewportSize=geometry.size }
            .clipped()
            .contentShape(Rectangle())
        }
        .overlay(alignment: .topLeading) {
            if model.isEditingSketch {
                HStack(spacing: 5) {
                    Image(systemName: "pencil.and.outline")
                    Text("正在编辑草图")
                }
                .font(.system(size: 10, weight: .medium))
                .padding(.horizontal, 8).padding(.vertical, 5)
                .background(Color.white.opacity(0.8), in: Capsule())
                .padding(.top, 42).padding(.leading, 12)
                .allowsHitTesting(false)
            }
        }
    }
}

private struct NormalSelectionCanvas: View {
    @Bindable var model:WorkspaceModel
    @State private var hover:CGPoint?

    func revolutionAxisSegments(size:CGSize)->[(RevolutionAxis,CGPoint,CGPoint)] {
        guard model.isPickingRevolutionAxis,
              let sourceID=model.isEditingRevolution ? model.revolutionSourceID : model.cutRevolutionSourceID,
              let sketch=model.document.sketch(containing:sourceID) else { return [] }
        return [(.horizontal,CGPoint(x:-10,y:0),CGPoint(x:10,y:0)),
                (.vertical,CGPoint(x:0,y:-10),CGPoint(x:0,y:10))].map { axis,a,b in
            (axis,screen(a,sketch:sketch,size:size),screen(b,sketch:sketch,size:size))
        }
    }

    func boundary(_ entity:SketchEntity)->[CGPoint] {
        switch entity.tool {
        case .line: [entity.start,entity.end]
        case .rectangle: entity.rectangleVertices + [entity.rectangleVertices[0]]
        case .polygon: entity.polygonVertices + [entity.polygonVertices[0]]
        case .circle:
            (0...96).map { i in let a=CGFloat(i)*2 * .pi/96,r=hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y); return CGPoint(x:entity.start.x+r*cos(a),y:entity.start.y+r*sin(a)) }
        case .arc: entity.arcPoints
        case .ellipse: SketchEllipseGeometry.boundary(entity) + [SketchEllipseGeometry.boundary(entity)[0]]
        case .slot: SketchSlotGeometry.boundary(entity) + [SketchSlotGeometry.boundary(entity)[0]]
        case .spline: SketchSplineGeometry.sample(entity.splinePoints ?? [])
        default: [entity.start]
        }
    }
    func world(_ point:CGPoint,sketch:StoredSketch)->SIMD3<Float> {
        let support=sketch.support ?? SketchSupport.reference(sketch.plane)
        let o=support.origin,u=support.u,v=support.v
        return SIMD3(Float(o.x+Double(point.x)*u.x+Double(point.y)*v.x),Float(o.y+Double(point.x)*u.y+Double(point.y)*v.y),Float(o.z+Double(point.x)*u.z+Double(point.y)*v.z))
    }
    func screen(_ point:CGPoint,sketch:StoredSketch,size:CGSize)->CGPoint {
        model.camera.project(world(point,sketch:sketch),in:size)
    }
    func closestFraction(_ point:CGPoint,_ a:CGPoint,_ b:CGPoint)->CGFloat {
        let x=b.x-a.x,y=b.y-a.y
        return max(0,min(1,((point.x-a.x)*x+(point.y-a.y)*y)/max(x*x+y*y,1e-12)))
    }
    func distance(_ point:CGPoint,_ a:CGPoint,_ b:CGPoint)->CGFloat {
        let x=b.x-a.x,y=b.y-a.y
        let t=closestFraction(point,a,b)
        return hypot(point.x-a.x-t*x,point.y-a.y-t*y)
    }
    func visible(_ world:SIMD3<Float>,at point:CGPoint,size:CGSize)->Bool {
        if model.displayStyle == .wireframe { return true }
        return model.camera.isVisible(world,at:point,in:size,meshes:model.allVisibleMeshes)
    }
    func textHitScreenRect(for entity: SketchEntity, sketch: StoredSketch, size: CGSize) -> CGRect? {
        guard entity.tool == .text else { return nil }
        let localRect = SketchTextLayout.boundingRect(for: entity)
        let corners = [
            CGPoint(x: localRect.minX, y: localRect.minY),
            CGPoint(x: localRect.maxX, y: localRect.minY),
            CGPoint(x: localRect.maxX, y: localRect.maxY),
            CGPoint(x: localRect.minX, y: localRect.maxY)
        ].map { screen($0, sketch: sketch, size: size) }
        guard let minX = corners.map(\.x).min(),
              let maxX = corners.map(\.x).max(),
              let minY = corners.map(\.y).min(),
              let maxY = corners.map(\.y).max() else { return nil }
        return CGRect(x: minX, y: minY, width: max(10, maxX - minX), height: max(10, maxY - minY)).insetBy(dx: -4, dy: -4)
    }
    func sketchHit(_ point:CGPoint,size:CGSize)->(UUID,UUID)? {
        var nearest:(CGFloat,UUID,UUID)?
        for sketch in model.document.sketches where model.document.isSketchVisible(sketch.id) {
            for entity in sketch.entities {
                if entity.tool == .text {
                    let projected = screen(entity.start, sketch: sketch, size: size)
                    guard visible(world(entity.start, sketch: sketch), at: projected, size: size),
                          let hitRect = textHitScreenRect(for: entity, sketch: sketch, size: size),
                          hitRect.contains(point) else { continue }
                    let d = hypot(point.x - hitRect.midX, point.y - hitRect.midY)
                    if nearest == nil || d < nearest!.0 { nearest = (d, sketch.id, entity.id) }
                    continue
                }
                let geometry=boundary(entity)
                let points=geometry.map { screen($0,sketch:sketch,size:size) }
                guard !points.isEmpty else { continue }
                for index in 0..<max(1,points.count-1) {
                    let next=min(index+1,points.count-1)
                    let t=closestFraction(point,points[index],points[next])
                    let d=distance(point,points[index],points[next])
                    guard d<8,nearest == nil || d<nearest!.0 else { continue }
                    let local=CGPoint(x:geometry[index].x+(geometry[next].x-geometry[index].x)*t,y:geometry[index].y+(geometry[next].y-geometry[index].y)*t)
                    let projected=CGPoint(x:points[index].x+(points[next].x-points[index].x)*t,y:points[index].y+(points[next].y-points[index].y)*t)
                    if visible(world(local,sketch:sketch),at:projected,size:size) { nearest=(d,sketch.id,entity.id) }
                }
            }
        }
        return nearest.map { ($0.1,$0.2) }
    }
    func solidHover(_ point:CGPoint,size:CGSize)->(points:[CGPoint],isPoint:Bool,item:WorkspaceSelectionItem)? {
        guard model.document.bodyVisible != false,let mesh=model.visibleBodyMesh else { return nil }
        @MainActor func project(_ p:CADPoint3D)->CGPoint { model.camera.project(SIMD3(Float(p.x),Float(p.y),Float(p.z)),in:size) }
        if model.displayStyle == .wireframe {
            let vertices = mesh.topologyVertices ?? []
            if let nearestVertex = vertices.enumerated().compactMap({ index, vertex -> (CGFloat, Int, CGPoint)? in
                let p = project(vertex)
                let d = hypot(p.x - point.x, p.y - point.y)
                return d <= 5 ? (d, index, p) : nil
            }).min(by: { abs($0.0 - $1.0) < 1e-9 ? $0.1 < $1.1 : $0.0 < $1.0 }) {
                return ([nearestVertex.2], true, .solidVertex(nearestVertex.1))
            }
        } else if let vertexHit = model.camera.nearestVisibleVertex(
            at: point,
            in: size,
            mesh: mesh,
            occludingMeshes: model.visibleImportedMeshBodies,
            tolerance: 5
        ) {
            return ([vertexHit.screen], true, .solidVertex(vertexHit.index))
        }
        var nearest:(CGFloat,Int)?
        for (index,edge) in mesh.edges.enumerated() {
            let a=project(edge.0),b=project(edge.1)
            let d=distance(point,a,b)
            guard d<7,nearest == nil || d<nearest!.0 else { continue }
            let t=Float(closestFraction(point,a,b))
            let start=SIMD3(Float(edge.0.x),Float(edge.0.y),Float(edge.0.z))
            let end=SIMD3(Float(edge.1.x),Float(edge.1.y),Float(edge.1.z))
            let projected=CGPoint(x:a.x+(b.x-a.x)*CGFloat(t),y:a.y+(b.y-a.y)*CGFloat(t))
            if visible(start+(end-start)*t,at:projected,size:size) { nearest=(d,index) }
        }
        guard let nearest else { return nil }
        let indices=mesh.edgeIDs.map { ids in ids.indices.filter { ids[$0] == ids[nearest.1] } } ?? [nearest.1]
        let edgeID=Int(mesh.edgeIDs?[nearest.1] ?? UInt32(nearest.1))
        return (indices.flatMap { [project(mesh.edges[$0].0),project(mesh.edges[$0].1)] },false,.solidEdge(edgeID))
    }
    func rightClickMenu(at point: CGPoint, size: CGSize) -> NSMenu? {
        let menu = NSMenu(title: "上下文菜单")
        if let hit = sketchHit(point, size: size) {
            if !model.isSketchEntitySelected(hit.1) {
                model.selectNormalSketch(hit.0, entityID: hit.1, additive: false)
            }
            menu.addItem(makeMenuItem(title: "编辑草图") {
                model.enterSketchEditing(selecting: hit.1)
            })
            menu.addItem(makeMenuItem(title: "隐藏草图") {
                model.setSketchVisible(hit.0, false)
            })
            return menu
        }
        if model.document.bodyVisible != false,
           let mesh = model.visibleBodyMesh,
           let faceID = model.camera.faceID(at: point, in: size, mesh: mesh),
           let support = model.camera.face(at: point, in: size, mesh: mesh) {
            model.selectedNormalSketchID = nil
            model.applyWorkspaceSelection(.solidFace(faceID), additive: false)
            model.selectedSolidFace = support
            model.selectedSolidSupportRef = model.faceRef(for: faceID, in: model.document)
            menu.addItem(makeMenuItem(title: "新建草图") {
                model.startSketch()
            })
            menu.addItem(makeMenuItem(title: "隐藏实体") {
                model.setBodyVisible(false)
            })
            return menu
        }
        if model.document.bodyVisible == false && model.hasSolidBody {
            menu.addItem(makeMenuItem(title: "显示实体") {
                model.setBodyVisible(true)
            })
            return menu
        }
        return nil
    }
    var body:some View {
        GeometryReader { proxy in
            ZStack {
                Canvas { context,size in
                    for (_,a,b) in revolutionAxisSegments(size:size) {
                        var path=Path(); path.move(to:a); path.addLine(to:b)
                        context.stroke(path,with:.color(.orange),style:StrokeStyle(lineWidth:2,dash:[7,4]))
                    }
                    let selectedFaces=Set(model.selectionItems.compactMap { item -> Int? in
                        if case .solidFace(let id)=item { return id }
                        return nil
                    })
                    if model.document.bodyVisible != false,!selectedFaces.isEmpty {
                        for triangle in model.extrusionMesh?.triangles ?? [] where triangle.faceID.map(selectedFaces.contains) == true {
                            let points=[triangle.a,triangle.b,triangle.c].map { model.camera.project(SIMD3(Float($0.x),Float($0.y),Float($0.z)),in:size) }
                            var path=Path(); path.move(to:points[0]); path.addLines(Array(points.dropFirst())); path.closeSubpath()
                            context.fill(path,with:.color(.blue.opacity(0.25)))
                        }
                    }
                    if model.document.bodyVisible != false,let mesh=model.extrusionMesh {
                        for (index,vertex) in (mesh.topologyVertices ?? []).enumerated() where model.isSolidVertexSelected(index) {
                            let p=model.camera.project(SIMD3(Float(vertex.x),Float(vertex.y),Float(vertex.z)),in:size)
                            context.fill(Path(ellipseIn:CGRect(x:p.x-5,y:p.y-5,width:10,height:10)),with:.color(.blue))
                        }
                        for (index,edge) in mesh.edges.enumerated() {
                            let edgeID=Int(mesh.edgeIDs?[index] ?? UInt32(index))
                            guard model.isSolidEdgeSelected(edgeID) else { continue }
                            let a=model.camera.project(SIMD3(Float(edge.0.x),Float(edge.0.y),Float(edge.0.z)),in:size)
                            let b=model.camera.project(SIMD3(Float(edge.1.x),Float(edge.1.y),Float(edge.1.z)),in:size)
                            var path=Path(); path.move(to:a); path.addLine(to:b)
                            context.stroke(path,with:.color(.blue),lineWidth:3)
                        }
                    }
                    let hit=hover.flatMap { sketchHit($0,size:size) }
                    let occluders: [ExtrusionMesh] = model.displayStyle == .wireframe ? [] : model.allVisibleMeshes
                    let showOccluded = model.displayStyle == .hiddenLinesVisible
                    for sketch in model.document.sketches where model.document.isSketchVisible(sketch.id) {
                        for entity in sketch.entities {
                            let localBoundary = boundary(entity)
                            let selected=model.isSketchEntitySelected(entity.id)
                            let color:Color=hit?.1 == entity.id ? .orange : (selected ? .blue : (model.selectedNormalSketchID == sketch.id ? Color.blue.opacity(0.7) : Color(red:0.15,green:0.25,blue:0.38)))
                            let lineWidth: CGFloat = selected ? 2.5 : (model.selectedNormalSketchID == sketch.id ? 2 : 1)
                            if entity.tool == .text {
                                let point = screen(entity.start, sketch: sketch, size: size)
                                if visible(world(entity.start, sketch: sketch), at: point, size: size) || showOccluded {
                                    let text=entity.textContent?.isEmpty == false ? entity.textContent! : "草图文本"
                                    // Stored text height is in sketch coordinates.  Normal-view
                                    // labels remain readable at overview scale while retaining a
                                    // bounded visual distinction between different text heights.
                                    let fontSize=min(26,max(10,CGFloat(entity.textSize ?? 0.25)*42))
                                    context.draw(Text(text).font(.system(size:fontSize)).foregroundStyle(color),at:point,anchor:.bottomLeading)
                                }
                            } else if localBoundary.count <= 1, let first = localBoundary.first {
                                let point = screen(first, sketch: sketch, size: size)
                                if visible(world(first, sketch: sketch), at: point, size: size) {
                                    context.fill(Path(ellipseIn:CGRect(x:point.x-3,y:point.y-3,width:6,height:6)),with:.color(color))
                                } else if showOccluded {
                                    context.stroke(Path(ellipseIn:CGRect(x:point.x-3,y:point.y-3,width:6,height:6)),with:.color(color.opacity(0.45)),lineWidth:1)
                                }
                            } else {
                                let worldSegments = zip(localBoundary, localBoundary.dropFirst()).map {
                                    (world($0, sketch: sketch), world($1, sketch: sketch))
                                }
                                let segmented = model.camera.visibleOverlaySegments(
                                    worldSegments: worldSegments,
                                    in: size,
                                    meshes: occluders,
                                    isHiddenLinesVisible: showOccluded
                                )
                                if !segmented.visible.isEmpty {
                                    var path = Path()
                                    for (a, b) in segmented.visible { path.move(to: a); path.addLine(to: b) }
                                    context.stroke(path, with: .color(color), style: StrokeStyle(lineWidth: lineWidth, dash: entity.isConstruction == true ? [5,4] : []))
                                }
                                if !segmented.occluded.isEmpty {
                                    var occludedPath = Path()
                                    for (a, b) in segmented.occluded { occludedPath.move(to: a); occludedPath.addLine(to: b) }
                                    context.stroke(occludedPath, with: .color(color.opacity(0.45)), style: StrokeStyle(lineWidth: lineWidth, dash: [4,4]))
                                }
                            }
                        }
                    }
                    if hit == nil,let hover,let edge=solidHover(hover,size:size) {
                        if edge.isPoint { let p=edge.points[0]; context.fill(Path(ellipseIn:CGRect(x:p.x-4,y:p.y-4,width:8,height:8)),with:.color(.orange)) }
                        else { var path=Path(); for i in stride(from:0,to:edge.points.count,by:2) { path.move(to:edge.points[i]); path.addLine(to:edge.points[i+1]) }; context.stroke(path,with:.color(.orange),lineWidth:2) }
                    }
                }.allowsHitTesting(false)
                SketchInputSurface(onHover:{ hover=$0 },onPreview:{ _,_ in },resolvePoint:{ $0 },onScroll:{ event in
                    if event.hasPreciseScrollingDeltas { model.camera.pan(by:CGPoint(x:event.scrollingDeltaX,y:event.scrollingDeltaY)) }
                    else { model.camera.zoom(by:exp(event.scrollingDeltaY*0.003)) }
                },onMagnify:{ model.camera.zoom(by:1+$0) },onOrbitBegan:{ point,size in model.camera.beginOrbit(at:point,in:size,meshes:model.allVisibleMeshes) },onOrbitDragged:{ delta,shift in
                    if shift { model.camera.pan(by:delta) } else { model.camera.orbit(by:delta) }
                },onOrbitEnded:{ model.camera.endOrbit() },onRightClick:{ point,size in
                    rightClickMenu(at: point, size: size)
                }) { start,point,size,count,controlHeld in
                    guard hypot(point.x-start.x,point.y-start.y)<4 else { return }
                    if model.isPickingRevolutionAxis {
                        let candidates=revolutionAxisSegments(size:size).map { ($0.0,distance(point,$0.1,$0.2)) }
                        if let picked=candidates.min(by:{$0.1<$1.1}),picked.1<12 {
                            if model.isEditingRevolution { model.revolutionAxis=picked.0 }
                            if model.isEditingCutRevolution { model.cutRevolutionAxis=picked.0 }
                            model.isPickingRevolutionAxis=false
                            model.notice="已选择\(picked.0.rawValue)。"
                        } else { model.notice="请点击橙色的草图旋转轴。" }
                        return
                    }
                    if let hit=sketchHit(point,size:size) {
                        model.selectNormalSketch(hit.0,entityID:hit.1,additive:controlHeld)
                        if count == 2 && !controlHeld && !model.isEditingFeatureCommand {
                            model.enterSketchEditing(selecting:hit.1)
                        }
                    } else {
                        let solid=solidHover(point,size:size)
                        let faceID=model.document.bodyVisible == false ? nil : model.camera.faceID(at:point,in:size,mesh:model.visibleBodyMesh)
                        let face=model.document.bodyVisible == false ? nil : model.camera.face(at:point,in:size,mesh:model.visibleBodyMesh)
                        if let item=solid?.item {
                            model.selectedNormalSketchID=nil
                            model.selectedSolidFace=nil
                            model.selectedSolidSupportRef=nil
                            model.applyWorkspaceSelection(item,additive:controlHeld)
                        } else if let faceID {
                            model.selectedNormalSketchID=nil
                            model.applyWorkspaceSelection(.solidFace(faceID),additive:controlHeld)
                            model.selectedSolidFace=model.isSolidFaceSelected(faceID) ? face : nil
                            model.selectedSolidSupportRef=model.isSolidFaceSelected(faceID) ? model.faceRef(for: faceID, in: model.document) : nil
                        } else if !controlHeld {
                            model.clearNormalSelection()
                        }
                    }
                }
            }
        }
    }
}

@MainActor
private final class ContextMenuAction: NSObject {
    private let action: @MainActor () -> Void
    init(_ action: @escaping @MainActor () -> Void) { self.action = action }
    @objc func perform(_ sender: Any?) { action() }
}

@MainActor
private func makeMenuItem(title: String, action: @escaping @MainActor () -> Void) -> NSMenuItem {
    let handler = ContextMenuAction(action)
    let item = NSMenuItem(title: title, action: #selector(ContextMenuAction.perform(_:)), keyEquivalent: "")
    item.target = handler
    item.representedObject = handler
    return item
}

private struct PlaneSelectionCanvas: View {
    @Bindable var model: WorkspaceModel
    @State private var hover: CGPoint?

    var body: some View {
        GeometryReader { proxy in
            ZStack {
                if model.visibleBodyMesh == nil {
                    ForEach(ReferencePlane.allCases) { plane in
                        Text(plane.rawValue)
                            .font(.system(size:11,weight:.medium)).foregroundStyle(.blue)
                            .position(model.camera.labelPosition(for:plane,in:proxy.size))
                            .allowsHitTesting(false)
                    }
                }
                Canvas { context, size in
                    if let hover, let face=model.camera.face(at:hover,in:size,mesh:model.visibleBodyMesh) {
                        for triangle in model.visibleBodyMesh?.triangles ?? [] where model.camera.isCoplanar(triangle,with:face) {
                            var path=Path()
                            let points=[triangle.a,triangle.b,triangle.c].map { model.camera.project(SIMD3(Float($0.x),Float($0.y),Float($0.z)),in:size) }
                            path.move(to:points[0]); path.addLine(to:points[1]); path.addLine(to:points[2]); path.closeSubpath()
                            context.fill(path,with:.color(.orange.opacity(0.3)))
                        }
                    }
                }.allowsHitTesting(false)
                SketchInputSurface(onHover:{ hover=$0 },onPreview:{ _,_ in },resolvePoint:{ $0 },onScroll:{ event in
                    model.camera.zoom(by:exp(event.scrollingDeltaY*0.003))
                },onMagnify:{ model.camera.zoom(by:1+$0) },onOrbitBegan:{ point,size in
                    model.camera.beginOrbit(at:point,in:size,meshes:model.allVisibleMeshes)
                },onOrbitDragged:{ delta,shift in
                    if shift { model.camera.pan(by:delta) } else { model.camera.orbit(by:delta) }
                },onOrbitEnded:{ model.camera.endOrbit() }) { _,point,size,_,_ in
                    if let support=model.camera.face(at:point,in:size,mesh:model.visibleBodyMesh) {
                        let faceID = model.camera.faceID(at: point, in: size, mesh: model.visibleBodyMesh)
                        let supportRef = faceID.flatMap { model.faceRef(for: $0, in: model.document) }
                        model.select(.front, support: support, supportRef: supportRef)
                    } else if model.visibleBodyMesh == nil {
                        let planes=ReferencePlane.allCases.filter { plane in
                            let points=model.camera.corners(of:plane,in:size)
                            var path=Path(); path.move(to:points[0]); points.dropFirst().forEach { path.addLine(to:$0) }; path.closeSubpath()
                            return path.contains(point)
                        }
                        if let plane=planes.min(by:{ a,b in
                            let pa=model.camera.labelPosition(for:a,in:size),pb=model.camera.labelPosition(for:b,in:size)
                            return hypot(pa.x-point.x,pa.y-point.y)<hypot(pb.x-point.x,pb.y-point.y)
                        }) { model.select(plane) }
                    } else { model.notice="请选择实体平面；曲面不支持，基准面可从左侧选择。" }
                }
            }
        }
    }
}

private struct PlaneHitTarget: View {
    let points: [CGPoint]
    let size: CGSize
    let action: () -> Void

    private var path: Path {
        Path { p in
            guard let first = points.first else { return }
            p.move(to: first)
            for point in points.dropFirst() { p.addLine(to: point) }
            p.closeSubpath()
        }
    }

    var body: some View {
        Button(action: action) {
            path.fill(.clear)
                .frame(width: size.width, height: size.height)
            .contentShape(path)
        }
        .buttonStyle(.plain)
        .frame(width: size.width, height: size.height)
    }
}

private struct SketchCanvas: View {
    @Bindable var model: WorkspaceModel
    @State private var hoverPoint: CGPoint?
    @State private var armedCircleCenterID: UUID?
    @State private var revealedCircleCenterID: UUID?
    @State private var constructionPoints: [CGPoint] = []
    @State private var tangentSource: SketchArcAttachment?
    @State private var previewStart: CGPoint?
    @State private var previewEnd: CGPoint?

    private var projectedEdges: [SketchEntity] {
        guard let mesh=model.extrusionMesh, let plane=model.document.sketchPlane else { return [] }
        func local(_ p: CADPoint3D) -> CGPoint {
            if let support=model.document.sketchSupport { return support.local(p) }
            switch plane { case .front: return CGPoint(x:p.x,y:p.z)
            case .top: return CGPoint(x:p.x,y:p.y)
            case .right: return CGPoint(x:p.y,y:p.z) }
        }
        return mesh.edges.map { SketchEntity(tool:.line,start:local($0.0),end:local($0.1),isConstruction:true) }
    }

    var body: some View {
        GeometryReader { proxy in
            let referenceEdges=projectedEdges
            let size = min(proxy.size.width, proxy.size.height) * 0.39 * model.camera.zoom
            let center = CGPoint(x: proxy.size.width * 0.5 + model.camera.pan.x, y: proxy.size.height * 0.5 + model.camera.pan.y)
            let transform=model.camera.sketchTransform(plane:model.document.sketchPlane ?? .front,support:model.document.sketchSupport,in:proxy.size)
            let canProject=abs(transform.a*transform.d-transform.b*transform.c)>1e-5
            let inverse=transform.inverted()
            ZStack {
                Canvas { context, canvasSize in
                    context.concatenate(transform)
                    var axes = Path()
                    axes.move(to: CGPoint(x: center.x - size, y: center.y))
                    axes.addLine(to: CGPoint(x: center.x + size, y: center.y))
                    axes.move(to: CGPoint(x: center.x, y: center.y - size))
                    axes.addLine(to: CGPoint(x: center.x, y: center.y + size))
                    context.stroke(axes, with: .color(.gray.opacity(0.52)), style: StrokeStyle(lineWidth: 0.7, dash: [3, 3]))
                    for storedEntity in model.document.entities {
                        let entity = model.dimensionPreview(for: storedEntity)
                        let start = CGPoint(x: center.x + entity.start.x * size, y: center.y - entity.start.y * size)
                        let end = CGPoint(x: center.x + entity.end.x * size, y: center.y - entity.end.y * size)
                        var path = Path()
                        switch entity.tool {
                        case .line:
                            if entity.isInfinite == true {
                                if let (a,b) = SketchConstruction.clippedLine(from: start,to: end,in: CGRect(origin: .zero,size: canvasSize)) {
                                    path.move(to: a); path.addLine(to: b)
                                }
                            } else { path.move(to: start); path.addLine(to: end) }
                        case .rectangle:
                            let vertices = entity.rectangleVertices.map { CGPoint(x: center.x+$0.x*size, y: center.y-$0.y*size) }
                            if let first = vertices.first {
                                path.move(to: first)
                                vertices.dropFirst().forEach { path.addLine(to: $0) }
                                path.closeSubpath()
                            }
                        case .ellipse:
                            let vertices=SketchEllipseGeometry.boundary(entity).map { CGPoint(x:center.x+$0.x*size,y:center.y-$0.y*size) }
                            if let first=vertices.first { path.move(to:first); for vertex in vertices.dropFirst() { path.addLine(to:vertex) }; path.closeSubpath() }
                        case .arc:
                            let points = entity.arcPoints.map { CGPoint(x: center.x+$0.x*size,y: center.y-$0.y*size) }
                            if let first = points.first {
                                path.move(to: first)
                                points.dropFirst().forEach { path.addLine(to: $0) }
                            }
                        case .slot:
                            let vertices = SketchSlotGeometry.boundary(entity).map { CGPoint(x:center.x+$0.x*size,y:center.y-$0.y*size) }
                            if let first=vertices.first { path.move(to:first); vertices.dropFirst().forEach { path.addLine(to:$0) }; path.closeSubpath() }
                        case .circle:
                            let radius = hypot(end.x - start.x, end.y - start.y)
                            path.addEllipse(in: CGRect(x: start.x - radius, y: start.y - radius, width: radius * 2, height: radius * 2))
                        case .point:
                            path.move(to: CGPoint(x:start.x-4,y:start.y)); path.addLine(to: CGPoint(x:start.x+4,y:start.y))
                            path.move(to: CGPoint(x:start.x,y:start.y-4)); path.addLine(to: CGPoint(x:start.x,y:start.y+4))
                        case .polygon:
                            let vertices: [CGPoint] = entity.polygonVertices.map { vertex in
                                CGPoint(x: center.x + vertex.x * size, y: center.y - vertex.y * size)
                            }
                            if let first = vertices.first {
                                path.move(to: first)
                                vertices.dropFirst().forEach { path.addLine(to: $0) }
                                path.closeSubpath()
                            }
                        case .spline:
                            let points = SketchSplineGeometry.sample(entity.splinePoints ?? [entity.start, entity.end])
                            if let first = points.first { path.move(to: CGPoint(x:center.x+first.x*size,y:center.y-first.y*size)); for point in points.dropFirst() { path.addLine(to:CGPoint(x:center.x+point.x*size,y:center.y-point.y*size)) } }
                        case .text:
                            let label = entity.textContent ?? "草图文本"
                            context.draw(Text(label).font(.system(size:max(8,CGFloat(entity.textSize ?? 0.25)*size))).foregroundStyle(model.isSketchEntitySelected(entity.id) ? .blue : .black), at:start)
                        case .select: continue
                        }
                        if entity.tool == .polygon && entity.polygonCircleMode != nil {
                            let radius = hypot(end.x-start.x,end.y-start.y)
                            context.stroke(Path(ellipseIn: CGRect(x: start.x-radius,y: start.y-radius,width: radius*2,height: radius*2)), with: .color(model.isSketchEntitySelected(entity.id) ? Color.blue.opacity(0.6) : Color.gray.opacity(0.6)), style: StrokeStyle(lineWidth: 0.7,dash: [5,3]))
                        }
                        if entity.tool == .circle,
                           revealedCircleCenterID == entity.id || model.selectedCircleCenterIDs.contains(entity.id) {
                            let centerSelected=model.isSketchPointSelected(
                                SketchPointReference(entityID:entity.id,position:.start)
                            )
                            let centerColor:Color=centerSelected ? .blue : .orange
                            var centerMark=Path()
                            centerMark.move(to:CGPoint(x:start.x-5,y:start.y))
                            centerMark.addLine(to:CGPoint(x:start.x+5,y:start.y))
                            centerMark.move(to:CGPoint(x:start.x,y:start.y-5))
                            centerMark.addLine(to:CGPoint(x:start.x,y:start.y+5))
                            context.stroke(centerMark,with:.color(centerColor),lineWidth:centerSelected ? 2.2 : 1.5)
                            context.stroke(
                                Path(ellipseIn:CGRect(x:start.x-3,y:start.y-3,width:6,height:6)),
                                with:.color(centerColor),
                                lineWidth:1.2
                            )
                        }
                        if let dimension = entity.drivingSize {
                            context.draw(Text("\(entity.tool == .circle ? "R" : "L") \(dimension, specifier: "%.3f")")
                                .font(.system(size: 10)).foregroundStyle(.blue), at: CGPoint(x: end.x+14,y: end.y-14))
                        }
                        if let width = entity.drivingWidth {
                            context.draw(Text("W \(width, specifier: "%.3f")")
                                .font(.system(size: 10)).foregroundStyle(.blue), at: CGPoint(x: end.x+14,y: end.y-28))
                        }
                        if let height = entity.drivingHeight {
                            context.draw(Text("H \(height, specifier: "%.3f")")
                                .font(.system(size: 10)).foregroundStyle(.blue), at: CGPoint(x: end.x+14,y: end.y-14))
                        }
                        let cursor = hoverPoint.map { CGPoint(x: ($0.x - center.x) / max(size, 1), y: (center.y - $0.y) / max(size, 1)) }
                        let revealedCenters=model.selectedCircleCenterIDs.union(
                            revealedCircleCenterID.map { Set([$0]) } ?? []
                        )
                        let hovered = cursor.flatMap {
                            SketchPicking.hit(
                                $0,
                                entities:model.document.entities,
                                tolerance:10/max(size,1),
                                revealedCircleCenters:revealedCenters
                            )
                        }?.entityID == entity.id
                        let selected=model.isSketchEntitySelected(entity.id)
                        let isCornerFirst = model.sketchCornerMode != nil && model.cornerFirstEntityID == entity.id
                        let color: Color = isCornerFirst ? .orange : (selected ? .blue : (hovered ? .orange : .black))
                    if entity.tool != .text { context.stroke(path, with: .color(color), style: StrokeStyle(lineWidth: (selected || isCornerFirst) ? 2.4 : 1.6, dash: entity.isConstruction == true ? [7, 4] : [])) }
                    }
                    for dimension in model.document.sketchDimensions ?? [] {
                        guard let labelPosition=dimension.labelPosition else { continue }
                        let label:String
                        switch dimension.kind {
                        case .distance: label="L"
                        case .horizontal: label="H"
                        case .vertical: label="V"
                        case .angle: label="∠"
                        }
                        let screen=CGPoint(
                            x:center.x+labelPosition.x*size,
                            y:center.y-labelPosition.y*size
                        )
                        let textValue = dimension.kind == .angle
                            ? String(format: "%@ %.1f°", label, dimension.value)
                            : String(format: "%@ %.3f", label, dimension.value)
                        context.draw(
                            Text(textValue)
                                .font(.system(size:10,weight:.medium))
                                .foregroundStyle(.blue),
                            at:screen
                        )
                    }
                    if model.sketchCornerMode != nil,
                       let hoverPoint,
                       let preview = model.cornerPreview(
                           at: CGPoint(x: (hoverPoint.x - center.x) / max(size, 1), y: (center.y - hoverPoint.y) / max(size, 1)),
                           scale: max(size, 1)
                       ) {
                        var cornerPath = Path()
                        for trimmed in [preview.0, preview.1] {
                            cornerPath.move(to: CGPoint(x: center.x + trimmed.start.x * size, y: center.y - trimmed.start.y * size))
                            cornerPath.addLine(to: CGPoint(x: center.x + trimmed.end.x * size, y: center.y - trimmed.end.y * size))
                        }
                        if preview.2.tool == .arc {
                            let arcPoints = preview.2.arcPoints.map { CGPoint(x: center.x + $0.x * size, y: center.y - $0.y * size) }
                            if let first = arcPoints.first {
                                cornerPath.move(to: first)
                                arcPoints.dropFirst().forEach { cornerPath.addLine(to: $0) }
                            }
                        } else {
                            cornerPath.move(to: CGPoint(x: center.x + preview.2.start.x * size, y: center.y - preview.2.start.y * size))
                            cornerPath.addLine(to: CGPoint(x: center.x + preview.2.end.x * size, y: center.y - preview.2.end.y * size))
                        }
                        context.stroke(cornerPath, with: .color(.orange), style: StrokeStyle(lineWidth: 2, dash: [5, 3]))
                    }
                    if let start = previewStart, let end = previewEnd {
                        var preview = Path()
                        switch model.sketchTool {
                        case .rectangle:
                            let rectangle = SketchConstruction.rectangle(from: start, to: end, method: model.sketchRectangleMethod)
                            preview.addRect(CGRect(x: min(rectangle.start.x, rectangle.end.x), y: min(rectangle.start.y, rectangle.end.y), width: abs(rectangle.end.x-rectangle.start.x), height: abs(rectangle.end.y-rectangle.start.y)))
                        case .polygon:
                            let entity = SketchEntity(tool: .polygon,
                                start: CGPoint(x: (start.x-center.x)/max(size,1),y: (center.y-start.y)/max(size,1)),
                                end: CGPoint(x: (end.x-center.x)/max(size,1),y: (center.y-end.y)/max(size,1)),
                                polygonSideCount: model.sketchPolygonSideCount, polygonCircleMode: model.sketchPolygonCircleMode)
                            let vertices = entity.polygonVertices.map { CGPoint(x: center.x+$0.x*size,y: center.y-$0.y*size) }
                            if let first = vertices.first {
                                preview.move(to: first)
                                vertices.dropFirst().forEach { preview.addLine(to: $0) }
                                preview.closeSubpath()
                            }
                        case .arc, .slot, .ellipse, .spline, .text, .point: break
                        case .circle:
                            let radius = hypot(end.x-start.x, end.y-start.y)
                            preview.addEllipse(in: CGRect(x: start.x-radius, y: start.y-radius, width: radius*2, height: radius*2))
                        case .line:
                            let line = SketchConstruction.line(from: start,to: end,method: model.sketchLineMethod)
                            if model.sketchInfiniteLength,
                               let (a,b) = SketchConstruction.clippedLine(from: line.start,to: line.end,in: CGRect(origin: .zero,size: canvasSize)) {
                                preview.move(to: a); preview.addLine(to: b)
                            } else { preview.move(to: line.start); preview.addLine(to: line.end) }
                        default: preview.move(to: start); preview.addLine(to: end)
                        }
                        context.stroke(preview, with: .color(.blue), style: StrokeStyle(lineWidth: 1.5, dash: [4, 3]))
                    }
                    if model.sketchTool == .ellipse, constructionPoints.count == 2, let hoverPoint {
                        let point=CGPoint(x:(hoverPoint.x-center.x)/max(size,1),y:(center.y-hoverPoint.y)/max(size,1))
                        if let ellipse=SketchEllipseGeometry.create(center:constructionPoints[0],majorPoint:constructionPoints[1],minorPoint:point) {
                            let vertices=SketchEllipseGeometry.boundary(ellipse).map { CGPoint(x:center.x+$0.x*size,y:center.y-$0.y*size) }
                            var path=Path(); if let first=vertices.first { path.move(to:first); for vertex in vertices.dropFirst() { path.addLine(to:vertex) }; path.closeSubpath() }
                            context.stroke(path,with:.color(.blue),style:StrokeStyle(lineWidth:1.5,dash:[4,3]))
                        }
                    }
                    if model.sketchTool == .slot, let hoverPoint,
                       (constructionPoints.count == 2 && model.sketchSlotMethod.requiredPointCount == 3) ||
                       (constructionPoints.count == 3 && model.sketchSlotMethod.requiredPointCount == 4) {
                        let point=CGPoint(x:(hoverPoint.x-center.x)/max(size,1),y:(center.y-hoverPoint.y)/max(size,1))
                        let slot: SketchEntity?
                        switch model.sketchSlotMethod {
                        case .straight,.centerpoint:
                            slot=SketchSlotGeometry.create(constructionPoints[0],constructionPoints[1],widthPoint:point,method:model.sketchSlotMethod)
                        case .threePointArc:
                            slot=SketchSlotGeometry.createThreePointArc(constructionPoints[0],constructionPoints[1],through:constructionPoints[2],widthPoint:point)
                        case .centerpointArc:
                            slot=SketchSlotGeometry.createCenterpointArc(constructionPoints[0],start:constructionPoints[1],end:constructionPoints[2],widthPoint:point)
                        }
                        if let slot {
                            let vertices=SketchSlotGeometry.boundary(slot).map { CGPoint(x:center.x+$0.x*size,y:center.y-$0.y*size) }
                            var path=Path(); if let first=vertices.first { path.move(to:first); vertices.dropFirst().forEach { path.addLine(to:$0) }; path.closeSubpath() }
                            context.stroke(path,with:.color(.blue),style:StrokeStyle(lineWidth:1.5,dash:[4,3]))
                        }
                    }
                    if model.sketchTool == .spline, !constructionPoints.isEmpty, let hoverPoint {
                        let current=CGPoint(x:(hoverPoint.x-center.x)/max(size,1),y:(center.y-hoverPoint.y)/max(size,1))
                        let sampled=SketchSplineGeometry.sample(constructionPoints+[current])
                        var spline=Path()
                        if let first=sampled.first { spline.move(to:CGPoint(x:center.x+first.x*size,y:center.y-first.y*size)); for p in sampled.dropFirst() { spline.addLine(to:CGPoint(x:center.x+p.x*size,y:center.y-p.y*size)) } }
                        context.stroke(spline,with:.color(.blue),style:StrokeStyle(lineWidth:1.5,dash:[4,3]))
                    }
                    for point in constructionPoints {
                        let screen = CGPoint(x: center.x+point.x*size, y: center.y-point.y*size)
                        context.fill(Path(ellipseIn: CGRect(x: screen.x-3, y: screen.y-3, width: 6, height: 6)), with: .color(.blue))
                    }
                    if model.sketchTool == .arc, model.sketchArcMethod == .tangent,
                       constructionPoints.count == 1, let attachment = tangentSource, let hoverPoint,
                       let source = model.document.entities.first(where: { $0.id == attachment.sourceEntityID }),
                       let arc = SketchArcGeometry.tangent(from: source,atEnd: attachment.atEnd,
                            to: CGPoint(x: (hoverPoint.x-center.x)/max(size,1),y: (center.y-hoverPoint.y)/max(size,1))) {
                        var path = Path()
                        let points = arc.arcPoints.map { CGPoint(x: center.x+$0.x*size,y: center.y-$0.y*size) }
                        if let first = points.first { path.move(to: first); points.dropFirst().forEach { path.addLine(to: $0) } }
                        context.stroke(path,with: .color(.blue),style: StrokeStyle(lineWidth: 1.5,dash: [4,3]))
                    }
                    if constructionPoints.count == 2, let hoverPoint {
                        let local = CGPoint(x: (hoverPoint.x-center.x)/max(size, 1), y: (center.y-hoverPoint.y)/max(size, 1))
                        if model.sketchTool == .rectangle,
                           let rectangle = SketchConstruction.rectangle(through: constructionPoints[0], constructionPoints[1], local, method: model.sketchRectangleMethod) {
                            var path = Path()
                            let vertices = rectangle.rectangleVertices.map { CGPoint(x: center.x+$0.x*size,y: center.y-$0.y*size) }
                            path.move(to: vertices[0])
                            vertices.dropFirst().forEach { path.addLine(to: $0) }
                            path.closeSubpath()
                            context.stroke(path, with: .color(.blue), style: StrokeStyle(lineWidth: 1.5,dash: [4,3]))
                        }
                        if model.sketchTool == .arc, model.sketchArcMethod != .tangent,
                           let arc = SketchArcGeometry.create(constructionPoints[0], constructionPoints[1], local, method: model.sketchArcMethod) {
                            var path = Path()
                            let points = arc.arcPoints.map { CGPoint(x: center.x+$0.x*size,y: center.y-$0.y*size) }
                            if let first = points.first { path.move(to: first); points.dropFirst().forEach { path.addLine(to: $0) } }
                            context.stroke(path, with: .color(.blue), style: StrokeStyle(lineWidth: 1.5,dash: [4,3]))
                        }
                        if model.sketchTool == .circle, let circle = SketchConstruction.circle(through: constructionPoints[0], constructionPoints[1], local) {
                            let screen = CGPoint(x: center.x+circle.start.x*size, y: center.y-circle.start.y*size)
                            let radius = hypot(circle.end.x-circle.start.x, circle.end.y-circle.start.y)*size
                            context.stroke(Path(ellipseIn: CGRect(x: screen.x-radius, y: screen.y-radius, width: radius*2, height: radius*2)), with: .color(.blue), style: StrokeStyle(lineWidth: 1.5, dash: [4, 3]))
                        }
                    }
                    if let hoverPoint {
                        let local = CGPoint(x: (hoverPoint.x-center.x)/max(size, 1), y: (center.y-hoverPoint.y)/max(size, 1))
                        if let hit=SketchPicking.hit(local,entities:referenceEdges,tolerance:10/max(size,1)),
                           let edge=referenceEdges.first(where: { $0.id == hit.entityID }) {
                            var path=Path(); path.move(to:CGPoint(x:center.x+edge.start.x*size,y:center.y-edge.start.y*size))
                            path.addLine(to:CGPoint(x:center.x+edge.end.x*size,y:center.y-edge.end.y*size))
                            context.stroke(path,with:.color(.orange),lineWidth:2.5)
                            let p=CGPoint(x:center.x+hit.point.x*size,y:center.y-hit.point.y*size)
                            context.stroke(Path(ellipseIn:CGRect(x:p.x-4,y:p.y-4,width:8,height:8)),with:.color(.orange),lineWidth:2)
                        }
                        let revealedCenters=model.selectedCircleCenterIDs.union(
                            revealedCircleCenterID.map { Set([$0]) } ?? []
                        )
                        if let hit = SketchPicking.hit(
                            local,
                            entities:model.document.entities,
                            tolerance:10/max(size,1),
                            revealedCircleCenters:revealedCenters
                        ) {
                            let point = CGPoint(x: center.x+hit.point.x*size, y: center.y-hit.point.y*size)
                            context.stroke(Path(ellipseIn: CGRect(x: point.x-4, y: point.y-4, width: 8, height: 8)), with: .color(hit.entityID != nil && hit.entityID == model.selectedEntityID ? .blue : .orange), lineWidth: 2)
                        }
                    }
                    _ = canvasSize
                }
                Path { path in
                    path.addEllipse(in: CGRect(x: center.x - 3, y: center.y - 3, width: 6, height: 6))
                }
                .fill(Color.blue)
                .transformEffect(transform)
                Text("\(model.document.sketchSupport != nil ? "实体平面" : (model.document.sketchPlane?.rawValue ?? "基准面")) · 草图")
                    .font(.system(size: 11)).foregroundStyle(.blue)
                    .position(CGPoint(x:center.x,y:center.y-size*0.62).applying(transform))
                SketchInputSurface(onHover: { rawPoint in
                    hoverPoint=canProject ? rawPoint?.applying(inverse) : nil
                    if let point=hoverPoint {
                        let local=CGPoint(
                            x:(point.x-center.x)/max(size,1),
                            y:(center.y-point.y)/max(size,1)
                        )
                        let tolerance=10/max(size,1)
                        if let revealedID=revealedCircleCenterID,
                           let circle=model.document.entities.first(where:{$0.id == revealedID && $0.tool == .circle}) {
                            let radius=hypot(circle.end.x-circle.start.x,circle.end.y-circle.start.y)
                            if hypot(local.x-circle.start.x,local.y-circle.start.y) > radius+tolerance {
                                revealedCircleCenterID=nil
                                armedCircleCenterID=nil
                            }
                        }
                        if revealedCircleCenterID == nil,let armedID=armedCircleCenterID,
                           let circle=model.document.entities.first(where:{$0.id == armedID && $0.tool == .circle}) {
                            let radius=hypot(circle.end.x-circle.start.x,circle.end.y-circle.start.y)
                            let distance=hypot(local.x-circle.start.x,local.y-circle.start.y)
                            if distance < radius {
                                revealedCircleCenterID=armedID
                            } else if distance > radius+tolerance {
                                armedCircleCenterID=nil
                            }
                        }
                        if revealedCircleCenterID == nil {
                            let rim = model.document.entities
                                .filter { $0.tool == .circle }
                                .min { lhs,rhs in
                                    let lr=hypot(lhs.end.x-lhs.start.x,lhs.end.y-lhs.start.y)
                                    let rr=hypot(rhs.end.x-rhs.start.x,rhs.end.y-rhs.start.y)
                                    let ld=abs(hypot(local.x-lhs.start.x,local.y-lhs.start.y)-lr)
                                    let rd=abs(hypot(local.x-rhs.start.x,local.y-rhs.start.y)-rr)
                                    return ld<rd
                                }
                            if let rim {
                                let radius=hypot(rim.end.x-rim.start.x,rim.end.y-rim.start.y)
                                let distance=abs(hypot(local.x-rim.start.x,local.y-rim.start.y)-radius)
                                if distance<=tolerance { armedCircleCenterID=rim.id }
                            }
                        }
                    } else {
                        armedCircleCenterID=nil
                        revealedCircleCenterID=nil
                    }
                    if model.isEditingDimension,let point=hoverPoint {
                        model.updateDimensionPlacement(
                            CGPoint(x:(point.x-center.x)/max(size,1),y:(center.y-point.y)/max(size,1))
                        )
                    }
                }, onPreview: { rawStart, rawEnd in
                    guard canProject else { return }
                    let start=rawStart?.applying(inverse),end=rawEnd?.applying(inverse)
                    if model.isEditingDimension {
                        previewStart=nil
                        previewEnd=nil
                        return
                    }
                    if model.sketchTool == .select {
                        if model.sketchCornerMode != nil { return }
                        previewStart = nil
                        previewEnd = nil
                        if let start, let end {
                            model.previewSketchDrag(
                                from: CGPoint(x: (start.x-center.x)/max(size, 1), y: (center.y-start.y)/max(size, 1)),
                                to: CGPoint(x: (end.x-center.x)/max(size, 1), y: (center.y-end.y)/max(size, 1)),
                                tolerance: 10/max(size, 1),
                                revealedCircleCenters:model.selectedCircleCenterIDs.union(
                                    revealedCircleCenterID.map { Set([$0]) } ?? []
                                ))
                        } else { model.finishSketchDrag() }
                    } else if model.sketchTool == .slot || model.sketchTool == .ellipse || model.sketchTool == .spline || model.sketchTool == .text || model.sketchTool == .point {
                        previewStart = nil; previewEnd = nil
                    } else {
                        previewStart = start
                        previewEnd = end
                    }
                }, resolvePoint: { rawPoint in
                    guard canProject else { return rawPoint }
                    let point=rawPoint.applying(inverse)
                    let local = CGPoint(x: (point.x-center.x)/max(size, 1), y: (center.y-point.y)/max(size, 1))
                    let snapped = model.sketchTool == .select ? local : (
                        SketchPicking.hit(
                            local,
                            entities:model.document.entities + referenceEdges,
                            tolerance:10/max(size,1),
                            revealedCircleCenters:model.selectedCircleCenterIDs.union(
                                revealedCircleCenterID.map { Set([$0]) } ?? []
                            )
                        )?.point ?? local
                    )
                    return CGPoint(x: center.x+snapped.x*size, y: center.y-snapped.y*size).applying(transform)
                }, onScroll: { event in
                    if event.hasPreciseScrollingDeltas {
                        model.camera.pan(by: CGPoint(x:event.scrollingDeltaX,y:event.scrollingDeltaY))
                    } else {
                        model.camera.zoom(by: exp(event.scrollingDeltaY*0.003))
                    }
                }, onMagnify: { amount in
                    model.camera.zoom(by: 1+amount)
                }, onOrbitBegan: { point, canvasSize in
                    model.camera.beginOrbit(at:point,in:canvasSize,meshes:model.allVisibleMeshes)
                }, onOrbitDragged: { delta, shiftHeld in
                    if shiftHeld { model.camera.pan(by:delta) }
                    else { model.camera.orbit(by:delta) }
                }, onOrbitEnded: {
                    model.camera.endOrbit()
                }) { rawStart, rawEnd, canvasSize, clickCount, controlHeld in
                    guard model.isEditingSketch, canProject else { return }
                    let start=rawStart.applying(inverse),end=rawEnd.applying(inverse)
                    let safeSize = max(size, 1)
                    let local=CGPoint(x:(end.x-center.x)/safeSize,y:(center.y-end.y)/safeSize)
                    if model.isEditingDimension {
                        model.handleDimensionClick(at:local,screenPoint:rawEnd,tolerance:10/safeSize)
                        return
                    }
                    if model.sketchCornerMode != nil {
                        model.applySketchCorner(at:local,scale:safeSize)
                        return
                    }
                    if model.sketchTool == .select {
                        if hypot(end.x-start.x, end.y-start.y) > 3 {
                            model.previewSketchDrag(
                                from: CGPoint(x: (start.x-center.x)/safeSize, y: (center.y-start.y)/safeSize),
                                to: CGPoint(x: (end.x-center.x)/safeSize, y: (center.y-end.y)/safeSize),
                                tolerance: 10/safeSize,
                                revealedCircleCenters:revealedCircleCenterID.map { Set([$0]) } ?? [])
                        }
                        if let revealedCircleCenterID {
                            model.selectSketchEntity(
                                at:end,
                                size:canvasSize,
                                scale:safeSize,
                                center:center,
                                additive:controlHeld,
                                revealedCircleCenters:model.selectedCircleCenterIDs.union([revealedCircleCenterID])
                            )
                        } else {
                            model.selectSketchEntity(
                                at:end,
                                size:canvasSize,
                                scale:safeSize,
                                center:center,
                                additive:controlHeld,
                                revealedCircleCenters:model.selectedCircleCenterIDs
                            )
                        }
                        return
                    }
                    if model.sketchTool == .point {
                        let position=CGPoint(x:(end.x-center.x)/safeSize,y:(center.y-end.y)/safeSize)
                        model.addSketchEntity(SketchEntity(tool:.point,start:position,end:position,isConstruction:model.sketchForConstruction))
                        model.notice="已创建草图点。"
                        return
                    }
                    if model.sketchTool == .spline {
                        let point=CGPoint(x:(end.x-center.x)/safeSize,y:(center.y-end.y)/safeSize)
                        if constructionPoints.last.map({ hypot($0.x-point.x,$0.y-point.y)>1e-8 }) ?? true { constructionPoints.append(point) }
                        if clickCount > 1 {
                            if var entity=SketchSplineGeometry.create(constructionPoints) {
                                entity.isConstruction=model.sketchForConstruction; model.addSketchEntity(entity); model.notice="已创建样条曲线。"
                            } else { model.notice="样条曲线至少需要两个不同的点。" }
                            constructionPoints.removeAll()
                        } else { model.notice="样条曲线：已添加 (constructionPoints.count) 个控制点；双击结束。" }
                        return
                    }
                    if model.sketchTool == .text {
                        let point=CGPoint(x:(end.x-center.x)/safeSize,y:(center.y-end.y)/safeSize)
                        var entity=SketchEntity(tool:.text,start:point,end:point,textContent:model.sketchTextContent,textSize:model.sketchTextSize)
                        entity.isConstruction=model.sketchForConstruction; model.addSketchEntity(entity); model.notice="已放置草图文本。"
                        return
                    }
                    if model.sketchTool == .rectangle && model.sketchRectangleMethod.requiresThreePoints {
                        let point = CGPoint(x: (end.x-center.x)/safeSize, y: (center.y-end.y)/safeSize)
                        constructionPoints.append(point)
                        if constructionPoints.count == 3 {
                            if var entity = SketchConstruction.rectangle(through: constructionPoints[0], constructionPoints[1], constructionPoints[2], method: model.sketchRectangleMethod) {
                                if entity.tool == .line { entity.isInfinite = model.sketchInfiniteLength }
                    entity.isConstruction = model.sketchForConstruction
                                model.addSketchEntity(entity)
                                constructionPoints.removeAll()
                                model.notice = "已创建\(model.sketchRectangleMethod.rawValue)。"
                            } else {
                                constructionPoints.removeLast()
                                model.notice = "无法生成有效轮廓，请重新指定第三点。"
                            }
                        } else { model.notice = "\(model.sketchRectangleMethod.rawValue)：已指定 \(constructionPoints.count) 点。" }
                        return
                    }
                    if model.sketchTool == .ellipse {
                        constructionPoints.append(CGPoint(x:(end.x-center.x)/safeSize,y:(center.y-end.y)/safeSize))
                        if constructionPoints.count == 3 {
                            if var entity=SketchEllipseGeometry.create(center:constructionPoints[0],majorPoint:constructionPoints[1],minorPoint:constructionPoints[2]) {
                                entity.isConstruction=model.sketchForConstruction
                                model.addSketchEntity(entity); constructionPoints.removeAll(); model.notice="已创建椭圆。"
                            } else { constructionPoints.removeLast(); model.notice="椭圆主轴与次轴必须大于零。" }
                        } else { model.notice="椭圆：已指定 \(constructionPoints.count) 点。" }
                        return
                    }
                    if model.sketchTool == .slot {
                        constructionPoints.append(CGPoint(x:(end.x-center.x)/safeSize,y:(center.y-end.y)/safeSize))
                        if constructionPoints.count == model.sketchSlotMethod.requiredPointCount {
                            let entity: SketchEntity?
                            switch model.sketchSlotMethod {
                            case .straight,.centerpoint:
                                entity=SketchSlotGeometry.create(constructionPoints[0],constructionPoints[1],widthPoint:constructionPoints[2],method:model.sketchSlotMethod)
                            case .threePointArc:
                                entity=SketchSlotGeometry.createThreePointArc(constructionPoints[0],constructionPoints[1],through:constructionPoints[2],widthPoint:constructionPoints[3])
                            case .centerpointArc:
                                entity=SketchSlotGeometry.createCenterpointArc(constructionPoints[0],start:constructionPoints[1],end:constructionPoints[2],widthPoint:constructionPoints[3])
                            }
                            if var entity {
                                entity.isConstruction=model.sketchForConstruction
                                model.addSketchEntity(entity)
                                constructionPoints.removeAll()
                                model.notice="已创建\(model.sketchSlotMethod.rawValue)。"
                            } else { constructionPoints.removeLast(); model.notice="槽长和宽必须大于零，请重设槽宽。" }
                        } else { model.notice="\(model.sketchSlotMethod.rawValue)：已指定 \(constructionPoints.count) 点。" }
                        return
                    }
                    if model.sketchTool == .arc && model.sketchArcMethod == .tangent {
                        let point = CGPoint(x: (end.x-center.x)/safeSize,y: (center.y-end.y)/safeSize)
                        if constructionPoints.isEmpty {
                            let candidates = model.document.entities.flatMap { entity in
                                [false,true].compactMap { atEnd -> (SketchArcAttachment,CGPoint)? in
                                    guard let endpoint = SketchArcGeometry.endpoint(entity,atEnd: atEnd),
                                          hypot(endpoint.x-point.x,endpoint.y-point.y) <= 10/safeSize else { return nil }
                                    return (SketchArcAttachment(sourceEntityID: entity.id,atEnd: atEnd),endpoint)
                                }
                            }
                            if let nearest = candidates.min(by: { hypot($0.1.x-point.x,$0.1.y-point.y) < hypot($1.1.x-point.x,$1.1.y-point.y) }) {
                                tangentSource = nearest.0
                                constructionPoints = [nearest.1]
                                model.notice = "相切圆弧：指定终点。"
                            } else { model.notice = "请选择有限直线或圆弧的端点。" }
                        } else if let attachment = tangentSource,
                                  let source = model.document.entities.first(where: { $0.id == attachment.sourceEntityID }),
                                  var entity = SketchArcGeometry.tangent(from: source,atEnd: attachment.atEnd,to: point) {
                            entity.isConstruction = model.sketchForConstruction
                            model.addSketchEntity(entity)
                            constructionPoints.removeAll()
                            tangentSource = nil
                            model.notice = "已创建相切圆弧，保留端点相切关系。"
                        } else { model.notice = "无法生成圆弧，请指定偏离切线方向的终点。" }
                        return
                    }
                    if model.sketchTool == .arc {
                        constructionPoints.append(CGPoint(x: (end.x-center.x)/safeSize,y: (center.y-end.y)/safeSize))
                        if constructionPoints.count == 3 {
                            if var entity = SketchArcGeometry.create(constructionPoints[0],constructionPoints[1],constructionPoints[2],method: model.sketchArcMethod) {
                                entity.isConstruction = model.sketchForConstruction
                                model.addSketchEntity(entity)
                                constructionPoints.removeAll()
                                model.notice = "已创建圆弧。"
                            } else {
                                constructionPoints.removeLast()
                                model.notice = "无法生成圆弧，请重新指定第三点。"
                            }
                        } else { model.notice = "圆弧：已指定 \(constructionPoints.count) 点。" }
                        return
                    }
                    if model.sketchTool == .circle && model.sketchCircleMethod == .perimeter {
                        let point = CGPoint(x: (end.x-center.x)/safeSize, y: (center.y-end.y)/safeSize)
                        constructionPoints.append(point)
                        if constructionPoints.count == 3 {
                            if var entity = SketchConstruction.circle(through: constructionPoints[0], constructionPoints[1], constructionPoints[2]) {
                                if entity.tool == .line { entity.isInfinite = model.sketchInfiniteLength }
                    entity.isConstruction = model.sketchForConstruction
                                model.addSketchEntity(entity)
                                model.notice = "已创建周边圆。"
                                constructionPoints.removeAll()
                            } else {
                                constructionPoints.removeLast()
                                model.notice = "三点不能共线，请重新指定第三点。"
                            }
                        } else { model.notice = "周边圆：已指定 \(constructionPoints.count) 点，请单击指定下一点。" }
                        return
                    }
                    guard hypot(end.x - start.x, end.y - start.y) > 3 else { return }
                    var entity = SketchEntity(
                        tool: model.sketchTool,
                        start: CGPoint(x: (start.x - center.x) / safeSize, y: (center.y - start.y) / safeSize),
                        end: CGPoint(x: (end.x - center.x) / safeSize, y: (center.y - end.y) / safeSize)
                    )
                    if entity.tool == .line {
                        entity = SketchConstruction.line(from: entity.start,to: entity.end,method: model.sketchLineMethod)
                    }
                    if entity.tool == .rectangle {
                        entity = SketchConstruction.rectangle(from: entity.start, to: entity.end, method: model.sketchRectangleMethod)
                    }
                    if entity.tool == .polygon {
                        entity.polygonSideCount = model.sketchPolygonSideCount
                        entity.polygonCircleMode = model.sketchPolygonCircleMode
                    }
                    if entity.tool == .line { entity.isInfinite = model.sketchInfiniteLength }
                    entity.isConstruction = model.sketchForConstruction || (entity.tool == .line && model.sketchLineMethod == .centerline)
                    model.addSketchEntity(entity)
                }
                .frame(width: proxy.size.width, height: proxy.size.height)
                .allowsHitTesting(model.isEditingSketch)
                if model.isEditingDimension,model.dimensionEditorActive {
                    HStack(spacing:4) {
                        TextField("尺寸",value:$model.sketchDimensionValue,format:.number.precision(.fractionLength(3)))
                            .textFieldStyle(.roundedBorder)
                            .frame(width:82)
                            .onSubmit { model.finishDimensionEdit() }
                        Button {
                            model.finishDimensionEdit()
                        } label: {
                            Image(systemName:"checkmark")
                        }
                        .buttonStyle(.borderless)
                        Button {
                            model.cancelDimensionEdit()
                        } label: {
                            Image(systemName:"xmark")
                        }
                        .buttonStyle(.borderless)
                    }
                    .padding(4)
                    .background(.regularMaterial,in:RoundedRectangle(cornerRadius:6))
                    .position(model.dimensionEditorPoint)
                } else if model.isEditingDimension,let draft=model.dimensionDraft {
                    Text("\(draft.kind.rawValue)  \(draft.value, specifier: "%.3f")")
                        .font(.system(size:10,weight:.medium))
                        .foregroundStyle(CADTheme.accent)
                        .padding(.horizontal,6).padding(.vertical,3)
                        .background(.regularMaterial,in:Capsule())
                        .position(hoverPoint?.applying(transform) ?? CGPoint(x:center.x,y:center.y))
                        .allowsHitTesting(false)
                }
            }
            .onChange(of: model.document.activeSketchID) { constructionPoints.removeAll(); previewStart=nil; previewEnd=nil; hoverPoint=nil; tangentSource=nil; armedCircleCenterID=nil; revealedCircleCenterID=nil }
            .onChange(of: model.sketchTool) { constructionPoints.removeAll(); tangentSource = nil }
            .onChange(of: model.sketchSlotMethod) { constructionPoints.removeAll() }
            .onChange(of: model.sketchArcMethod) { constructionPoints.removeAll(); tangentSource = nil }
            .onChange(of: model.sketchCircleMethod) { constructionPoints.removeAll() }
            .onChange(of: model.sketchRectangleMethod) { constructionPoints.removeAll() }
            .onChange(of: model.isEditingSketch) { constructionPoints.removeAll(); armedCircleCenterID=nil; revealedCircleCenterID=nil }
            .onDeleteCommand { model.deleteSelectedEntity() }
        }
    }
}

private struct SketchInputSurface: NSViewRepresentable {
    let onHover: (CGPoint?) -> Void
    let onPreview: (CGPoint?, CGPoint?) -> Void
    let resolvePoint: (CGPoint) -> CGPoint
    let onScroll: (NSEvent) -> Void
    let onMagnify: (CGFloat) -> Void
    let onOrbitBegan: (CGPoint, CGSize) -> Void
    let onOrbitDragged: (CGPoint, Bool) -> Void
    let onOrbitEnded: () -> Void
    var onRightClick: ((CGPoint, CGSize) -> NSMenu?)? = nil
    let onDrag: (CGPoint, CGPoint, CGSize, Int, Bool) -> Void

    func makeNSView(context: Context) -> SketchInputView {
        let view = SketchInputView()
        view.onDrag = onDrag
        view.onHover = onHover
        view.onPreview = onPreview
        view.resolvePoint = resolvePoint
        view.onScroll = onScroll
        view.onMagnify = onMagnify
        view.onOrbitBegan = onOrbitBegan
        view.onOrbitDragged = onOrbitDragged
        view.onOrbitEnded = onOrbitEnded
        view.onRightClick = onRightClick
        view.setAccessibilityIdentifier("sketchInputSurface")
        return view
    }

    func updateNSView(_ nsView: SketchInputView, context: Context) {
        nsView.onDrag = onDrag
        nsView.onHover = onHover
        nsView.onPreview = onPreview
        nsView.resolvePoint = resolvePoint
        nsView.onScroll = onScroll
        nsView.onMagnify = onMagnify
        nsView.onOrbitBegan = onOrbitBegan
        nsView.onOrbitDragged = onOrbitDragged
        nsView.onOrbitEnded = onOrbitEnded
        nsView.onRightClick = onRightClick
    }
}

private final class SketchInputView: NSView {
    var onDrag: ((CGPoint, CGPoint, CGSize, Int, Bool) -> Void)?
    var onHover: ((CGPoint?) -> Void)?
    var onPreview: ((CGPoint?, CGPoint?) -> Void)?
    var resolvePoint: ((CGPoint) -> CGPoint)?
    var onScroll: ((NSEvent) -> Void)?
    var onMagnify: ((CGFloat) -> Void)?
    var onOrbitBegan: ((CGPoint, CGSize) -> Void)?
    var onOrbitDragged: ((CGPoint, Bool) -> Void)?
    var onOrbitEnded: (() -> Void)?
    var onRightClick: ((CGPoint, CGSize) -> NSMenu?)?
    private var dragStart: CGPoint?
    private var middleDragPoint: CGPoint?
    private var tracking: NSTrackingArea?

    override func resetCursorRects() { addCursorRect(bounds, cursor: .crosshair) }
    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let tracking { removeTrackingArea(tracking) }
        let area = NSTrackingArea(rect: .zero, options: [.mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self)
        addTrackingArea(area)
        tracking = area
    }
    override func mouseMoved(with event: NSEvent) { onHover?(convert(event.locationInWindow, from: nil)) }
    override func mouseExited(with event: NSEvent) { onHover?(nil) }
    override func mouseDragged(with event: NSEvent) {
        let point = convert(event.locationInWindow, from: nil)
        onPreview?(dragStart, resolvePoint?(point) ?? point)
        onHover?(point)
    }

    override func scrollWheel(with event: NSEvent) { onScroll?(event) }
    override func magnify(with event: NSEvent) { onMagnify?(event.magnification) }

    override func otherMouseDown(with event: NSEvent) {
        let point=convert(event.locationInWindow,from:nil)
        window?.makeFirstResponder(self)
        middleDragPoint=point
        onOrbitBegan?(point,bounds.size)
    }

    override func otherMouseDragged(with event: NSEvent) {
        let point=convert(event.locationInWindow,from:nil)
        if let previous=middleDragPoint {
            onOrbitDragged?(CGPoint(x:point.x-previous.x,y:point.y-previous.y),event.modifierFlags.contains(.shift))
        }
        middleDragPoint=point
    }

    override func otherMouseUp(with event: NSEvent) {
        middleDragPoint=nil
        onOrbitEnded?()
    }

    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { true }
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func mouseDown(with event: NSEvent) {
        let point = convert(event.locationInWindow, from: nil)
        window?.makeFirstResponder(self)
        dragStart = resolvePoint?(point) ?? point
    }

    override func rightMouseDown(with event: NSEvent) {
        let point = convert(event.locationInWindow, from: nil)
        window?.makeFirstResponder(self)
        if let menu = onRightClick?(point, bounds.size) {
            NSMenu.popUpContextMenu(menu, with: event, for: self)
        } else {
            super.rightMouseDown(with: event)
        }
    }

    override func mouseUp(with event: NSEvent) {
        defer {
            dragStart = nil
            onPreview?(nil, nil)
        }
        guard let start = dragStart else { return }
        let end = convert(event.locationInWindow, from: nil)
        onDrag?(
            start,
            resolvePoint?(end) ?? end,
            bounds.size,
            event.clickCount,
            event.modifierFlags.contains(.control)
        )
    }
}

private struct ViewportOrigin: View {
    var body: some View {
        Image(systemName: "arrow.up.left.and.arrow.down.right")
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(.blue)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

private struct ViewportToolbar: View {
    @Bindable var model: WorkspaceModel
    let viewportSize: CGSize
    private let tools = ["magnifyingglass", "plus.magnifyingglass", "minus.magnifyingglass", "view.3d", "cube", "eye", "paintpalette"]

    var body: some View {
        HStack(spacing: 1) {
            Spacer()
            ForEach(tools.indices, id: \.self) { index in
                Button {
                    switch index {
                    case 0: model.camera.fit(meshes: model.allVisibleMeshes, in: viewportSize)
                    case 1: model.camera.zoom(by: 1.2)
                    case 2: model.camera.zoom(by: 1 / 1.2)
                    case 3: model.camera.reset()
                    case 4: model.camera.showNextStandardView()
                    case 5: model.showOrigin.toggle()
                    case 6: model.isTaskPaneOpen = true
                    default: break
                    }
                } label: {
                    Image(systemName: tools[index])
                        .font(.system(size: 13))
                        .foregroundStyle(Color.black.opacity(0.62))
                        .frame(width: 25, height: 23)
                }
                .buttonStyle(.plain)
                .help(["缩放至适合", "放大", "缩小", "等轴测", "切换标准视图", "显示／隐藏原点", "外观和场景"][index])
            }
            Menu {
                Picker("显示样式",selection:$model.displayStyle) {
                    ForEach(ViewportDisplayStyle.allCases) { style in
                        Label(style.rawValue,systemImage:style.symbol).tag(style)
                    }
                }
            } label: {
                Image(systemName:model.displayStyle.symbol).font(.system(size:13))
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .help("显示样式："+model.displayStyle.rawValue)
            Spacer().frame(width: 8)
        }
        .frame(height: 27)
        .background(LinearGradient(colors: [.white.opacity(0.12), .white.opacity(0.42)], startPoint: .top, endPoint: .bottom))
    }
}

private struct AxisTriad: View {
    var body: some View {
        ZStack {
            Path { path in
                path.move(to: CGPoint(x: 18, y: 28)); path.addLine(to: CGPoint(x: 18, y: 5))
                path.move(to: CGPoint(x: 18, y: 28)); path.addLine(to: CGPoint(x: 37, y: 36))
                path.move(to: CGPoint(x: 18, y: 28)); path.addLine(to: CGPoint(x: 3, y: 38))
            }
            .stroke(style: StrokeStyle(lineWidth: 2.2, lineCap: .round))
            .foregroundStyle(.primary.opacity(0.75))
            Circle().fill(.white).frame(width: 6, height: 6).position(x: 18, y: 28)
            Text("Y").font(.system(size: 8, weight: .bold)).foregroundStyle(.green).position(x: 18, y: 2)
            Text("X").font(.system(size: 8, weight: .bold)).foregroundStyle(.red).position(x: 41, y: 38)
            Text("Z").font(.system(size: 8, weight: .bold)).foregroundStyle(.blue).position(x: 1, y: 42)
        }
        .frame(width: 45, height: 48)
        .background(.white.opacity(0.15), in: RoundedRectangle(cornerRadius: 4))
    }
}

private struct TaskPaneRail: View {
    @Bindable var model: WorkspaceModel
    private let icons = ["globe.americas", "square.grid.2x2", "folder", "paintpalette", "cube.transparent", "bolt"]

    var body: some View {
        HStack(spacing: 0) {
            if model.isTaskPaneOpen {
                VStack(alignment: .leading, spacing: 10) {
                    HStack {
                        Text("任务窗格").font(.system(size: 12, weight: .semibold))
                        Spacer()
                        Button { model.isTaskPaneOpen = false } label: { Image(systemName: "xmark") }.buttonStyle(.plain)
                    }
                    Divider()
                    Text("此窗格用于访问设计资源、外观和文件。")
                        .font(.system(size: 11)).foregroundStyle(.secondary)
                    Spacer()
                }
                .padding(10)
                .frame(width: 205)
                .background(Color(red: 0.95, green: 0.96, blue: 0.97))
            }
            VStack(spacing: 0) {
                ForEach(Array(icons.enumerated()), id: \.offset) { index, symbol in
                    Button {
                        model.isTaskPaneOpen.toggle()
                    } label: {
                        Image(systemName: symbol)
                            .font(.system(size: 14))
                            .foregroundStyle(model.isTaskPaneOpen && index == 0 ? CADTheme.accent : .white.opacity(0.82))
                            .frame(width: CADTheme.taskTabWidth, height: 28)
                    }
                    .buttonStyle(.plain)
                    .help(["资源", "设计库", "文件浏览器", "外观", "场景", "工具"][index])
                }
                Spacer()
            }
            .padding(.top, 2)
            .background(CADTheme.chrome)
        }
        .overlay(alignment: .leading) { Rectangle().fill(Color.black.opacity(0.22)).frame(width: 1) }
    }
}

private struct MotionStudyPanel: View {
    @Bindable var model: WorkspaceModel
    @State private var initialHeight: CGFloat?
    private let rulerValues = Array(0...20)

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 11) {
                Image(systemName: "play.fill").font(.system(size: 11))
                Image(systemName: "pause.fill").font(.system(size: 11))
                Image(systemName: "stop.fill").font(.system(size: 11))
                Divider().frame(height: 16)
                Image(systemName: "gearshape").font(.system(size: 13))
                Slider(value: $model.studyProgress, in: 0...20).frame(maxWidth: 140)
                Text("1x").font(.system(size: 10)).padding(.horizontal, 12).padding(.vertical, 3).background(.white.opacity(0.13), in: RoundedRectangle(cornerRadius: 3))
                Spacer()
                Button { model.isMotionStudy = false } label: { Image(systemName: "xmark") }.buttonStyle(.plain).help("关闭运动研究")
            }
            .foregroundStyle(.white.opacity(0.78))
            .padding(.horizontal, 10).frame(height: 27)
            .background(CADTheme.chrome)
            HStack(spacing: 0) {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 5) { Image(systemName: "chevron.down"); Image(systemName: "shippingbox.fill"); Text("零件1") }
                        .font(.system(size: 10)).frame(height: 23).padding(.horizontal, 7)
                    HStack(spacing: 6) { Image(systemName: "sun.max"); Text("光源、相机与布景") }
                        .font(.system(size: 10)).padding(.leading, 28).frame(height: 22)
                    Spacer()
                }
                .foregroundStyle(.white.opacity(0.82))
                .frame(width: 210, alignment: .leading)
                .background(CADTheme.chromeRaised)
                ScrollView(.horizontal) {
                    GeometryReader { proxy in
                        ZStack(alignment: .topLeading) {
                            HStack(spacing: 0) {
                                ForEach(rulerValues, id: \.self) { value in
                                    VStack(alignment: .leading, spacing: 3) {
                                        Text("\(value) sec").font(.system(size: 9)).foregroundStyle(.white.opacity(0.85)).padding(.leading, 3)
                                        Rectangle().fill(.white.opacity(0.45)).frame(width: 1, height: 162)
                                    }
                                    .frame(width: max(44, proxy.size.width / 21), alignment: .leading)
                                }
                            }
                            Rectangle().fill(CADTheme.accent).frame(width: 1.5, height: proxy.size.height)
                                .offset(x: CGFloat(model.studyProgress / 20) * max(0, proxy.size.width - 2))
                        }
                    }
                }
                .background(CADTheme.chromeRaised.opacity(0.92))
            }
        }
        .frame(height: model.studyHeight)
        .overlay(alignment: .top) {
            Rectangle()
                .fill(Color.black.opacity(0.42))
                .frame(height: 4)
                .contentShape(Rectangle().inset(by: -3))
                .gesture(
                    DragGesture(minimumDistance: 0)
                        .onChanged { value in
                            if initialHeight == nil { initialHeight = model.studyHeight }
                            model.studyHeight = min(480, max(150, (initialHeight ?? model.studyHeight) - value.translation.height))
                        }
                        .onEnded { _ in initialHeight = nil }
                )
                .help("拖动以调整运动研究面板高度")
        }
    }
}

private struct WorkspaceStatusBar: View {
    @Bindable var model: WorkspaceModel
    var body: some View {
        HStack(spacing: 8) {
            Text(model.notice ?? (model.isEditingSketch ? "正在编辑草图" : "就绪"))
            Spacer()
            if model.isEditingSketch {
                switch model.sketchAnalysis.status {
                case .fullyDefined:
                    Text("完全定义 (DOF 0)").foregroundStyle(.green)
                case .underDefined(let dof):
                    Text("欠定义 (DOF \(dof))")
                case .overDefined:
                    Text("过约束／冲突").foregroundStyle(.red)
                }
            }
            if model.isChoosingPlane { Text("选择基准面") }
            else if let plane = model.selectedPlane, model.isEditingSketch { Text(plane.rawValue) }
            else { Text("自定义") }
            Image(systemName: "chevron.up.chevron.down").font(.system(size: 8))
        }
        .font(.system(size: 10))
        .foregroundStyle(.white.opacity(0.82))
        .padding(.horizontal, 8)
        .frame(height: 21)
        .background(CADTheme.chromeRaised)
    }
}

private struct ChromeIconButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 13))
            .foregroundStyle(configuration.isPressed ? .white : .white.opacity(0.7))
            .background(configuration.isPressed ? CADTheme.chromeSelected : .clear, in: RoundedRectangle(cornerRadius: 3))
    }
}

#Preview {
    ContentView()
}
