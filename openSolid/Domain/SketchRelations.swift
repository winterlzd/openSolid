import Foundation
import CoreGraphics

struct SketchPointReference: Codable, Equatable, Hashable {
    enum Position: String, Codable, CaseIterable, Identifiable {
        case start = "起点／圆心"
        case end = "终点"
        case arcStart = "圆弧起点"
        case arcEnd = "圆弧终点"
        var id: String { rawValue }
    }
    var entityID: UUID
    var position: Position
}

struct SketchLink: Codable, Equatable, Identifiable {
    enum Kind: String, Codable, CaseIterable, Identifiable {
        case coincident = "重合"
        case horizontal = "水平对齐"
        case vertical = "竖直对齐"
        case parallel = "平行"
        case collinear = "共线"
        case perpendicular = "垂直"
        case equal = "相等（长度／半径）"
        case concentric = "同心"
        case tangent = "相切（外切）"
        case internalTangent = "内切"
        case midpoint = "中点"
        case pointOnLine = "点在线上"
        case pointOnCircle = "点在圆上"
        case symmetry = "对称"
        var isSymmetric: Bool { self != .midpoint && self != .pointOnLine && self != .pointOnCircle && self != .symmetry }
        var isPointRelation: Bool { self == .coincident || self == .horizontal || self == .vertical || self == .concentric }
        var id: String { rawValue }
    }
    var id = UUID()
    var kind: Kind
    var first: SketchPointReference
    var second: SketchPointReference
    /// For symmetry constraint: the axis entity (a line) about which first and second are symmetric.
    var axisEntityID: UUID? = nil
}

struct SketchDimensionReference: Codable, Equatable, Hashable {
    var entityID: UUID
    /// nil means the whole entity (currently used for lines). A value means a
    /// concrete point carried by the entity's start/end coordinates.
    var point: SketchPointReference.Position? = nil
}

struct SketchDimensionConstraint: Codable, Equatable, Identifiable {
    enum Kind: String, Codable, CaseIterable, Identifiable {
        case distance = "直线距离"
        case horizontal = "水平距离"
        case vertical = "竖直距离"
        case angle = "角度"
        var id: String { rawValue }
    }

    var id = UUID()
    var first: SketchDimensionReference
    var second: SketchDimensionReference
    var kind: Kind
    var value: Double
    var labelPosition: CGPoint? = nil

    func references(_ entityID: UUID) -> Bool {
        first.entityID == entityID || second.entityID == entityID
    }
}

enum SketchSolveStatus: Equatable {
    case fullyDefined
    case underDefined(dof: Int)
    case overDefined(conflictingLinkIDs: [UUID], conflictingDimensionIDs: [UUID], message: String)
}

struct SketchAnalysisResult: Equatable {
    var status: SketchSolveStatus
    var freeVariablesCount: Int
    var constraintRank: Int
    var degreesOfFreedom: Int
}

/// Point relations are linear equalities. Coordinate groups solve them exactly,
/// including chains and cycles, without iteration or accumulated drag error.
enum SketchRelationSolver {
    static func supports(_ reference: SketchPointReference, in entities: [SketchEntity]) -> Bool {
        guard let entity = entities.first(where: { $0.id == reference.entityID }) else { return false }
        switch entity.tool {
        case .line:
            return reference.position == .start || reference.position == .end
        case .arc:
            return reference.position == .start || reference.position == .arcStart || reference.position == .arcEnd
        case .circle, .point:
            return reference.position == .start
        default:
            return entity.polygonCircleMode != nil && reference.position == .start
        }
    }

    static func solve(
        original: [SketchEntity],
        proposed proposedInput: [SketchEntity],
        links: [SketchLink],
        dimensions: [SketchDimensionConstraint] = [],
        drivingID: UUID?
    ) -> [SketchEntity]? {
        var proposed = proposedInput
        guard original.count == proposed.count, zip(original,proposed).allSatisfy({ $0.id == $1.id }) else { return nil }
        guard Set(original.map(\.id)).count == original.count else { return nil }
        for index in proposed.indices {
            guard proposed[index].tool == .rectangle else {
                guard proposed[index].drivingWidth == nil, proposed[index].drivingHeight == nil else { return nil }
                continue
            }
            for (parameter, value) in [(SketchParameter.width, proposed[index].drivingWidth),
                                       (SketchParameter.height, proposed[index].drivingHeight)] {
                guard let value else { continue }
                guard value.isFinite, value > 1e-8,
                      let adjusted = parameter.applying(value, to: proposed[index]) else { return nil }
                proposed[index] = adjusted
            }
        }
        guard proposed.allSatisfy({ entity in
            if entity.tool == .arc { return entity.arcSweep.isFinite && abs(entity.arcSweep) > 1e-8 && abs(entity.arcSweep) < 2 * .pi && entity.arcRadius.isFinite && entity.arcRadius > 1e-8 }
                if entity.tool == .slot {
                guard (entity.slotWidth ?? 0).isFinite, (entity.slotWidth ?? 0) > 0 else { return false }
                if let center=entity.slotArcCenter, let sweep=entity.slotArcSweepRadians {
                    return center.x.isFinite && center.y.isFinite && sweep.isFinite && abs(sweep)>1e-8 && abs(sweep)<2 * .pi && hypot(entity.start.x-center.x,entity.start.y-center.y)>(entity.slotWidth ?? 0)/2
                }
                if entity.tool == .spline { return (entity.splinePoints?.count ?? 0) >= 2 }
                if entity.tool == .text { return !(entity.textContent ?? "").isEmpty && (entity.textSize ?? 0) > 0 }
                return hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y)>1e-8
            }
            if entity.tool == .ellipse, let minor=entity.ellipseMinorEnd {
                let u=CGPoint(x:entity.end.x-entity.start.x,y:entity.end.y-entity.start.y)
                let v=CGPoint(x:minor.x-entity.start.x,y:minor.y-entity.start.y)
                return hypot(u.x,u.y)>1e-8 && hypot(v.x,v.y)>1e-8 && abs(u.x*v.x+u.y*v.y)<1e-7*hypot(u.x,u.y)*hypot(v.x,v.y)
            }
            return entity.tool != .ellipse || entity.ellipseMinorEnd != nil
        }) else { return nil }
        let count = original.count*4
        var parents = Array(0..<count)
        var axisAnchors = Set<Int>()
        func root(_ index: Int) -> Int {
            var result = index
            while parents[result] != result { result = parents[result] }
            return result
        }
        func unite(_ a: Int, _ b: Int) { parents[root(b)] = root(a) }
        func slot(_ point: SketchPointReference) -> Int? {
            guard supports(point,in: original), let index = original.firstIndex(where: { $0.id == point.entityID }) else { return nil }
            let offset: Int
            switch point.position {
            case .start: offset = 0
            case .end, .arcStart, .arcEnd: offset = 2
            }
            return index*4+offset
        }
        for (index,entity) in proposed.enumerated() {
            if entity.tool == .line {
                if (entity.relations ?? []).contains(.horizontal) { unite(index*4+1,index*4+3) }
                if (entity.relations ?? []).contains(.vertical) { unite(index*4,index*4+2) }
            } else if entity.tool == .circle || entity.tool == .arc {
                if (entity.relations ?? []).contains(.horizontal) { axisAnchors.insert(index*4+1) }
                if (entity.relations ?? []).contains(.vertical) { axisAnchors.insert(index*4) }
            } else if entity.tool == .point {
                if (entity.relations ?? []).contains(.horizontal) { axisAnchors.insert(index*4+1) }
                if (entity.relations ?? []).contains(.vertical) { axisAnchors.insert(index*4) }
            }
        }
        for link in links {
            guard let a = slot(link.first), let b = slot(link.second) else { return nil }
            if link.kind == .concentric {
                guard link.first.position == .start, link.second.position == .start,
                      let first = proposed.first(where: { $0.id == link.first.entityID }), let second = proposed.first(where: { $0.id == link.second.entityID }),
                      SketchNonlinearSolver.supports(link.kind,first: first,second: second) else { return nil }
            }
            let usesArcEndpoint = link.first.position == .arcStart || link.first.position == .arcEnd ||
                                  link.second.position == .arcStart || link.second.position == .arcEnd
            guard link.kind.isPointRelation, !usesArcEndpoint else { continue }
            if link.kind != .horizontal { unite(a,b) }
            if link.kind != .vertical { unite(a+1,b+1) }
        }
        func coordinates(_ entities: [SketchEntity]) -> [CGFloat] {
            entities.flatMap { [$0.start.x,$0.start.y,$0.end.x,$0.end.y] }
        }
        let old = coordinates(original), desired = coordinates(proposed)
        guard old.allSatisfy(\.isFinite), desired.allSatisfy(\.isFinite) else { return nil }
        var groups: [Int:[Int]] = [:]
        for index in 0..<count { groups[root(index),default: []].append(index) }
        var values = old
        for indices in groups.values {
            let fixed = indices.filter { (proposed[$0/4].relations ?? []).contains(.fixed) }
            let driving = indices.filter { original[$0/4].id == drivingID }
            let axis = indices.contains(where: axisAnchors.contains)
            let value: CGFloat
            if let first = fixed.first {
                value = old[first]
                guard fixed.allSatisfy({ abs(old[$0]-value) < 1e-8 }) else { return nil }
                guard !axis || abs(value) < 1e-8 else { return nil }
            } else if axis {
                value = 0
            } else if !driving.isEmpty {
                value = driving.reduce(0) { $0+desired[$1] }/CGFloat(driving.count)
            } else {
                value = indices.reduce(0) { $0+old[$1] }/CGFloat(indices.count)
            }
            for index in indices { values[index] = value }
        }
        var result = proposed
        for index in result.indices {
            result[index].start = CGPoint(x: values[index*4],y: values[index*4+1])
            result[index].end = CGPoint(x: values[index*4+2],y: values[index*4+3])
            if original[index].tool == .circle || original[index].tool == .arc || original[index].tool == .ellipse || original[index].tool == .point || original[index].polygonCircleMode != nil {
                // Preserve the proposed radius/orientation while a linked center moves.
                result[index].end = CGPoint(x: result[index].start.x+proposed[index].end.x-proposed[index].start.x,
                                            y: result[index].start.y+proposed[index].end.y-proposed[index].start.y)
                if let minor=proposed[index].ellipseMinorEnd {
                    result[index].ellipseMinorEnd=CGPoint(x:result[index].start.x+minor.x-proposed[index].start.x,
                                                          y:result[index].start.y+minor.y-proposed[index].start.y)
                }
            }
            if (proposed[index].relations ?? []).contains(.fixed) {
                result[index].start = original[index].start
                result[index].end = original[index].end
                result[index].rectangleCorners = original[index].rectangleCorners
                result[index].arcSweepRadians = original[index].arcSweepRadians
                result[index].ellipseMinorEnd = original[index].ellipseMinorEnd
            }
        }
        for (before,after) in zip(original,result) where after.tool == .line {
            if hypot(before.end.x-before.start.x,before.end.y-before.start.y) > 1e-8 && hypot(after.end.x-after.start.x,after.end.y-after.start.y) <= 1e-8 { return nil }
        }
        let needsNonlinear = links.contains {
            !$0.kind.isPointRelation ||
            $0.first.position == .arcStart || $0.first.position == .arcEnd ||
            $0.second.position == .arcStart || $0.second.position == .arcEnd
        }
        if needsNonlinear || !dimensions.isEmpty || result.contains(where: { $0.drivingSize != nil }) {
            let orderedGroups = groups.values.sorted { ($0.min() ?? 0) < ($1.min() ?? 0) }
            guard let solved = SketchNonlinearSolver.solve(
                entities: result,
                groups: orderedGroups,
                links: links,
                dimensions: dimensions,
                drivingID: drivingID
            ) else { return nil }
            return SketchArcGeometry.solveAttachments(original: original,proposed: solved,drivingID: drivingID)
        }
        return SketchArcGeometry.solveAttachments(original: original,proposed: result,drivingID: drivingID)
    }

    static func analyze(
        entities: [SketchEntity],
        links: [SketchLink],
        dimensions: [SketchDimensionConstraint] = []
    ) -> SketchAnalysisResult {
        guard let solved = solve(
            original: entities,
            proposed: entities,
            links: links,
            dimensions: dimensions,
            drivingID: nil
        ) else {
            let diagnosis = diagnoseConflict(entities: entities, links: links, dimensions: dimensions)
            let fallbackMetrics = SketchNonlinearSolver.analyzeJacobian(
                entities: entities,
                links: [],
                dimensions: [],
                tolerance: 1e-7
            )
            return SketchAnalysisResult(
                status: .overDefined(
                    conflictingLinkIDs: diagnosis.conflictingLinkIDs,
                    conflictingDimensionIDs: diagnosis.conflictingDimensionIDs,
                    message: diagnosis.message
                ),
                freeVariablesCount: fallbackMetrics.freeVariablesCount,
                constraintRank: fallbackMetrics.constraintRank,
                degreesOfFreedom: 0
            )
        }

        let metrics = SketchNonlinearSolver.analyzeJacobian(
            entities: solved,
            links: links,
            dimensions: dimensions,
            tolerance: 1e-7
        )
        let dof = max(0, metrics.freeVariablesCount - metrics.constraintRank)
        let status: SketchSolveStatus = dof == 0 ? .fullyDefined : .underDefined(dof: dof)
        return SketchAnalysisResult(
            status: status,
            freeVariablesCount: metrics.freeVariablesCount,
            constraintRank: metrics.constraintRank,
            degreesOfFreedom: dof
        )
    }

    static func diagnoseConflict(
        entities: [SketchEntity],
        links: [SketchLink],
        dimensions: [SketchDimensionConstraint] = []
    ) -> (conflictingLinkIDs: [UUID], conflictingDimensionIDs: [UUID], message: String) {
        var conflictingLinks: [UUID] = []
        var conflictingDimensions: [UUID] = []

        for index in links.indices {
            var remaining = links
            let removed = remaining.remove(at: index)
            if solve(original: entities, proposed: entities, links: remaining, dimensions: dimensions, drivingID: nil) != nil {
                conflictingLinks.append(removed.id)
            }
        }
        for index in dimensions.indices {
            var remaining = dimensions
            let removed = remaining.remove(at: index)
            if solve(original: entities, proposed: entities, links: links, dimensions: remaining, drivingID: nil) != nil {
                conflictingDimensions.append(removed.id)
            }
        }

        if conflictingLinks.isEmpty && conflictingDimensions.isEmpty && (!links.isEmpty || !dimensions.isEmpty) {
            // Multi-constraint or redundant conflict: isolate a deterministic greedy conflict core.
            var acceptedDims: [SketchDimensionConstraint] = []
            for dim in dimensions {
                let candidate = acceptedDims + [dim]
                if solve(original: entities, proposed: entities, links: [], dimensions: candidate, drivingID: nil) != nil {
                    acceptedDims = candidate
                } else {
                    conflictingDimensions.append(dim.id)
                }
            }
            var acceptedLinks: [SketchLink] = []
            for link in links {
                let candidate = acceptedLinks + [link]
                if solve(original: entities, proposed: entities, links: candidate, dimensions: acceptedDims, drivingID: nil) != nil {
                    acceptedLinks = candidate
                } else {
                    conflictingLinks.append(link.id)
                }
            }
        }

        var parts: [String] = []
        if !conflictingLinks.isEmpty {
            let names = links.filter { conflictingLinks.contains($0.id) }.map(\.kind.rawValue)
            let uniqueNames = Array(NSOrderedSet(array: names)) as? [String] ?? names
            parts.append("几何关系冲突（\(uniqueNames.joined(separator: "、"))）")
        }
        if !conflictingDimensions.isEmpty {
            let names = dimensions.filter { conflictingDimensions.contains($0.id) }.map(\.kind.rawValue)
            let uniqueNames = Array(NSOrderedSet(array: names)) as? [String] ?? names
            parts.append("尺寸约束冲突（\(uniqueNames.joined(separator: "、"))）")
        }

        let message = parts.isEmpty
            ? "草图存在过约束或冲突的固定／尺寸条件，请检查约束后重试。"
            : "草图过约束：\(parts.joined(separator: "，"))。"
        return (conflictingLinks, conflictingDimensions, message)
    }
}
