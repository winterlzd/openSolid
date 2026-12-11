import Foundation
import CoreGraphics

enum SketchProfileSegment: Codable, Equatable {
    case line(start: CGPoint, end: CGPoint)
    case arc(center: CGPoint, radius: Double, startAngle: Double, sweep: Double)

    var startPoint: CGPoint {
        switch self {
        case .line(let start, _):
            return start
        case .arc(let center, let radius, let startAngle, _):
            return CGPoint(
                x: center.x + CGFloat(radius * cos(startAngle)),
                y: center.y + CGFloat(radius * sin(startAngle))
            )
        }
    }

    var endPoint: CGPoint {
        switch self {
        case .line(_, let end):
            return end
        case .arc(let center, let radius, let startAngle, let sweep):
            let endAngle = startAngle + sweep
            return CGPoint(
                x: center.x + CGFloat(radius * cos(endAngle)),
                y: center.y + CGFloat(radius * sin(endAngle))
            )
        }
    }

    var midpoint: CGPoint {
        switch self {
        case .line(let start, let end):
            return CGPoint(x: (start.x + end.x) * 0.5, y: (start.y + end.y) * 0.5)
        case .arc(let center, let radius, let startAngle, let sweep):
            let midAngle = startAngle + sweep * 0.5
            return CGPoint(
                x: center.x + CGFloat(radius * cos(midAngle)),
                y: center.y + CGFloat(radius * sin(midAngle))
            )
        }
    }

    func reversed() -> SketchProfileSegment {
        switch self {
        case .line(let start, let end):
            return .line(start: end, end: start)
        case .arc(let center, let radius, let startAngle, let sweep):
            return .arc(center: center, radius: radius, startAngle: startAngle + sweep, sweep: -sweep)
        }
    }
}

struct SketchProfileContour: Codable, Equatable {
    var outerLoop: [SketchProfileSegment]
    var innerLoops: [[SketchProfileSegment]]
    var entityIDs: Set<UUID>
}

enum SketchLoopDiagnostic: Error, LocalizedError, Equatable {
    case emptyOrUnsupportedSeed
    case zeroLengthEdge(UUID)
    case openLoop(gap: Double)
    case branchedJunction
    case selfIntersecting

    var errorDescription: String? {
        switch self {
        case .emptyOrUnsupportedSeed:
            return "未找到可构成闭合轮廓的草图线段。"
        case .zeroLengthEdge:
            return "轮廓包含零长度退化线段，无法生成实体。"
        case .openLoop:
            return "轮廓未闭合（端点存在间隙）"
        case .branchedJunction:
            return "轮廓存在分叉线段，无法构成单一闭合轮廓。"
        case .selfIntersecting:
            return "轮廓存在自交，无法生成实体。"
        }
    }
}

enum SketchLoopValidator {
    static func contour(
        seedEntityID: UUID,
        in entities: [SketchEntity],
        endpointTolerance: Double = 1e-5
    ) -> Result<SketchProfileContour, SketchLoopDiagnostic> {
        guard let seed = entities.first(where: { $0.id == seedEntityID }),
              seed.isConstruction != true,
              isOpenChainEntity(seed) else {
            return .failure(.emptyOrUnsupportedSeed)
        }

        let chainEntities = entities.filter { $0.isConstruction != true && isOpenChainEntity($0) }
        guard let seedEdgeIndex = chainEntities.firstIndex(where: { $0.id == seedEntityID }) else {
            return .failure(.emptyOrUnsupportedSeed)
        }

        let edges = chainEntities.map(makeEdge)
        let clusters = clusterEndpoints(edges: edges, tolerance: endpointTolerance)

        let componentEdgeIndices = reachableEdges(from: seedEdgeIndex, edges: edges, clusters: clusters)
        let outerResult = validateAndOrderLoop(
            edgeIndices: componentEdgeIndices,
            edges: edges,
            clusters: clusters
        )
        let outerLoop: [SketchProfileSegment]
        let outerEntityIDs: Set<UUID>
        switch outerResult {
        case .success(let loop):
            outerLoop = orientLoop(loop.segments, positiveArea: true)
            outerEntityIDs = loop.entityIDs
        case .failure(let error):
            return .failure(error)
        }

        let candidateLoops = collectCandidateLoops(
            excluding: outerEntityIDs,
            entities: entities,
            chainEntities: chainEntities,
            edges: edges,
            clusters: clusters
        )

        var directHoles: [(segments: [SketchProfileSegment], entityIDs: Set<UUID>)] = []
        let insideOuter = candidateLoops.filter { candidate in
            isLoop(candidate.segments, strictlyInside: outerLoop)
        }
        for (idx, candidate) in insideOuter.enumerated() {
            let nestedInsideOtherHole = insideOuter.enumerated().contains { otherIdx, other in
                otherIdx != idx && isLoop(candidate.segments, strictlyInside: other.segments)
            }
            if !nestedInsideOtherHole {
                directHoles.append((
                    segments: orientLoop(candidate.segments, positiveArea: false),
                    entityIDs: candidate.entityIDs
                ))
            }
        }

        var allEntityIDs = outerEntityIDs
        for hole in directHoles {
            allEntityIDs.formUnion(hole.entityIDs)
        }

        return .success(
            SketchProfileContour(
                outerLoop: outerLoop,
                innerLoops: directHoles.map(\.segments),
                entityIDs: allEntityIDs
            )
        )
    }

    static func allContours(
        in entities: [SketchEntity],
        endpointTolerance: Double = 1e-5
    ) -> Result<[SketchProfileContour], SketchLoopDiagnostic> {
        let chainEntities = entities.filter { $0.isConstruction != true && isOpenChainEntity($0) }
        let edges = chainEntities.map(makeEdge)
        let clusters = clusterEndpoints(edges: edges, tolerance: endpointTolerance)

        var visitedEdges = Set<Int>()
        var loops: [(segments: [SketchProfileSegment], entityIDs: Set<UUID>)] = []

        for edgeIndex in edges.indices where !visitedEdges.contains(edgeIndex) {
            let component = reachableEdges(from: edgeIndex, edges: edges, clusters: clusters)
            visitedEdges.formUnion(component)
            switch validateAndOrderLoop(edgeIndices: component, edges: edges, clusters: clusters) {
            case .success(let loop):
                loops.append(loop)
            case .failure(let error):
                return .failure(error)
            }
        }

        for entity in entities where entity.isConstruction != true {
            if let primitive = segments(forClosedPrimitive: entity) {
                loops.append((segments: primitive, entityIDs: [entity.id]))
            }
        }

        guard !loops.isEmpty else {
            return .failure(.emptyOrUnsupportedSeed)
        }

        // Partition into top-level outer loops and their directly nested inner holes.
        var contours: [SketchProfileContour] = []
        for (i, outer) in loops.enumerated() {
            let containedInAnother = loops.enumerated().contains { j, other in
                j != i && isLoop(outer.segments, strictlyInside: other.segments)
            }
            guard !containedInAnother else { continue }
            let orientedOuter = orientLoop(outer.segments, positiveArea: true)
            let insideOuter = loops.enumerated().compactMap { j, candidate -> (segments: [SketchProfileSegment], entityIDs: Set<UUID>)? in
                guard j != i, isLoop(candidate.segments, strictlyInside: orientedOuter) else { return nil }
                return candidate
            }
            var innerLoops: [[SketchProfileSegment]] = []
            var entityIDs = outer.entityIDs
            for (k, hole) in insideOuter.enumerated() {
                let nested = insideOuter.enumerated().contains { m, other in
                    m != k && isLoop(hole.segments, strictlyInside: other.segments)
                }
                if !nested {
                    innerLoops.append(orientLoop(hole.segments, positiveArea: false))
                    entityIDs.formUnion(hole.entityIDs)
                }
            }
            contours.append(SketchProfileContour(outerLoop: orientedOuter, innerLoops: innerLoops, entityIDs: entityIDs))
        }
        return .success(contours)
    }

    // MARK: - Edge Representation & Clustering

    private struct ChainEdge {
        var entityID: UUID
        var segment: SketchProfileSegment
        var startPoint: CGPoint
        var endPoint: CGPoint
        var length: Double
        var isArc: Bool
    }

    private struct ClusterInfo {
        var endpointVertex: [Int] // length 2 * edgeCount
        var vertexPosition: [Int: CGPoint]
    }

    private static func isOpenChainEntity(_ entity: SketchEntity) -> Bool {
        (entity.tool == .line && entity.isInfinite != true) || entity.tool == .arc
    }

    private static func makeEdge(_ entity: SketchEntity) -> ChainEdge {
        if entity.tool == .arc {
            let center = entity.start
            let radius = Double(entity.arcRadius)
            let startAngle = Double(atan2(entity.end.y - entity.start.y, entity.end.x - entity.start.x))
            let sweep = Double(entity.arcSweep)
            let seg = SketchProfileSegment.arc(center: center, radius: radius, startAngle: startAngle, sweep: sweep)
            return ChainEdge(
                entityID: entity.id,
                segment: seg,
                startPoint: entity.end,
                endPoint: entity.arcEndPoint,
                length: radius * abs(sweep),
                isArc: true
            )
        } else {
            let len = Double(hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y))
            return ChainEdge(
                entityID: entity.id,
                segment: .line(start: entity.start, end: entity.end),
                startPoint: entity.start,
                endPoint: entity.end,
                length: len,
                isArc: false
            )
        }
    }

    private static func clusterEndpoints(edges: [ChainEdge], tolerance: Double) -> ClusterInfo {
        let count = edges.count * 2
        var parents = Array(0..<count)
        func find(_ x: Int) -> Int {
            var curr = x
            while parents[curr] != curr {
                parents[curr] = parents[parents[curr]]
                curr = parents[curr]
            }
            return curr
        }
        func unite(_ a: Int, _ b: Int) {
            let ra = find(a), rb = find(b)
            if ra != rb { parents[rb] = ra }
        }
        func endpoint(_ idx: Int) -> CGPoint {
            let edge = edges[idx / 2]
            return idx.isMultiple(of: 2) ? edge.startPoint : edge.endPoint
        }

        for i in 0..<count {
            let pi = endpoint(i)
            for j in (i + 1)..<count {
                let pj = endpoint(j)
                if Double(hypot(pi.x - pj.x, pi.y - pj.y)) <= tolerance {
                    unite(i, j)
                }
            }
        }

        var mapped = [Int](repeating: 0, count: count)
        var groups: [Int: [Int]] = [:]
        for i in 0..<count {
            let r = find(i)
            mapped[i] = r
            groups[r, default: []].append(i)
        }

        // Prefer arc endpoints as canonical cluster positions so arc radius/center stays exact.
        var positions: [Int: CGPoint] = [:]
        for (root, members) in groups {
            if let arcMember = members.first(where: { edges[$0 / 2].isArc }) {
                positions[root] = endpoint(arcMember)
            } else {
                var sx: CGFloat = 0, sy: CGFloat = 0
                for m in members {
                    let pt = endpoint(m)
                    sx += pt.x
                    sy += pt.y
                }
                let n = CGFloat(members.count)
                positions[root] = CGPoint(x: sx / n, y: sy / n)
            }
        }

        return ClusterInfo(endpointVertex: mapped, vertexPosition: positions)
    }

    private static func reachableEdges(from seedIndex: Int, edges: [ChainEdge], clusters: ClusterInfo) -> [Int] {
        var vertexToEdges: [Int: [Int]] = [:]
        for idx in edges.indices {
            let v0 = clusters.endpointVertex[idx * 2]
            let v1 = clusters.endpointVertex[idx * 2 + 1]
            vertexToEdges[v0, default: []].append(idx)
            if v1 != v0 {
                vertexToEdges[v1, default: []].append(idx)
            }
        }

        var visitedEdges = Set<Int>([seedIndex])
        var queue: [Int] = [seedIndex]
        var cursor = 0
        while cursor < queue.count {
            let e = queue[cursor]
            cursor += 1
            for v in [clusters.endpointVertex[e * 2], clusters.endpointVertex[e * 2 + 1]] {
                for nextEdge in vertexToEdges[v] ?? [] where !visitedEdges.contains(nextEdge) {
                    visitedEdges.insert(nextEdge)
                    queue.append(nextEdge)
                }
            }
        }
        return queue.sorted()
    }

    private static func validateAndOrderLoop(
        edgeIndices: [Int],
        edges: [ChainEdge],
        clusters: ClusterInfo
    ) -> Result<(segments: [SketchProfileSegment], entityIDs: Set<UUID>), SketchLoopDiagnostic> {
        for idx in edgeIndices {
            let edge = edges[idx]
            if !edge.length.isFinite || edge.length <= 1e-8 {
                return .failure(.zeroLengthEdge(edge.entityID))
            }
            if edge.isArc {
                if case .arc(_, let r, _, let s) = edge.segment,
                   (!r.isFinite || r <= 1e-8 || !s.isFinite || abs(s) <= 1e-8 || abs(s) >= 2 * .pi) {
                    return .failure(.zeroLengthEdge(edge.entityID))
                }
            }
        }

        var incident: [Int: [Int]] = [:]
        for idx in edgeIndices {
            let v0 = clusters.endpointVertex[idx * 2]
            let v1 = clusters.endpointVertex[idx * 2 + 1]
            if v0 == v1 {
                // Single edge whose endpoints collapse together (without being a valid circle).
                return .failure(.selfIntersecting)
            }
            incident[v0, default: []].append(idx)
            incident[v1, default: []].append(idx)
        }

        var degreeOneVertices: [Int] = []
        for (vertex, adj) in incident {
            if adj.count > 2 {
                return .failure(.branchedJunction)
            }
            if adj.count == 1 {
                degreeOneVertices.append(vertex)
            }
        }

        if !degreeOneVertices.isEmpty {
            let sortedOpen = degreeOneVertices.sorted()
            var minGap = Double.infinity
            for i in sortedOpen.indices {
                for j in (i + 1)..<sortedOpen.count {
                    if let p0 = clusters.vertexPosition[sortedOpen[i]],
                       let p1 = clusters.vertexPosition[sortedOpen[j]] {
                        minGap = min(minGap, Double(hypot(p0.x - p1.x, p0.y - p1.y)))
                    }
                }
            }
            if !minGap.isFinite {
                minGap = 0
            }
            return .failure(.openLoop(gap: minGap))
        }

        // Every vertex has degree == 2; walk the single cycle starting from the first edge.
        let startEdge = edgeIndices[0]
        var ordered: [SketchProfileSegment] = []
        var used = Set<Int>()
        var currentEdge = startEdge
        var currentStartVertex = clusters.endpointVertex[startEdge * 2]

        while !used.contains(currentEdge) {
            used.insert(currentEdge)
            let e = edges[currentEdge]
            let v0 = clusters.endpointVertex[currentEdge * 2]
            let v1 = clusters.endpointVertex[currentEdge * 2 + 1]
            let forward = (currentStartVertex == v0)
            let nextVertex = forward ? v1 : v0

            var seg = forward ? e.segment : e.segment.reversed()
            if !e.isArc,
               let p0 = clusters.vertexPosition[currentStartVertex],
               let p1 = clusters.vertexPosition[nextVertex] {
                seg = .line(start: p0, end: p1)
            }
            ordered.append(seg)

            guard let candidates = incident[nextVertex],
                  let nextEdge = candidates.first(where: { $0 != currentEdge }) else {
                break
            }
            currentEdge = nextEdge
            currentStartVertex = nextVertex
        }

        guard ordered.count == edgeIndices.count else {
            return .failure(.branchedJunction)
        }

        if abs(signedArea(ordered)) <= 1e-9 {
            return .failure(.selfIntersecting)
        }

        if hasSelfIntersection(ordered) {
            return .failure(.selfIntersecting)
        }

        let entityIDs = Set(edgeIndices.map { edges[$0].entityID })
        return .success((segments: ordered, entityIDs: entityIDs))
    }

    private static func collectCandidateLoops(
        excluding excludedIDs: Set<UUID>,
        entities: [SketchEntity],
        chainEntities: [SketchEntity],
        edges: [ChainEdge],
        clusters: ClusterInfo
    ) -> [(segments: [SketchProfileSegment], entityIDs: Set<UUID>)] {
        var result: [(segments: [SketchProfileSegment], entityIDs: Set<UUID>)] = []
        var visitedEdges = Set<Int>()

        for (idx, entity) in chainEntities.enumerated() {
            if excludedIDs.contains(entity.id) || visitedEdges.contains(idx) { continue }
            let component = reachableEdges(from: idx, edges: edges, clusters: clusters)
            visitedEdges.formUnion(component)
            if component.contains(where: { excludedIDs.contains(edges[$0].entityID) }) { continue }
            if case .success(let loop) = validateAndOrderLoop(edgeIndices: component, edges: edges, clusters: clusters) {
                result.append(loop)
            }
        }

        for entity in entities where entity.isConstruction != true && !excludedIDs.contains(entity.id) {
            if let primitive = segments(forClosedPrimitive: entity) {
                result.append((segments: primitive, entityIDs: [entity.id]))
            }
        }
        return result
    }

    private static func segments(forClosedPrimitive entity: SketchEntity) -> [SketchProfileSegment]? {
        switch entity.tool {
        case .circle:
            let radius = Double(hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y))
            guard radius > 1e-8, radius.isFinite else { return nil }
            return [
                .arc(center: entity.start, radius: radius, startAngle: 0, sweep: .pi),
                .arc(center: entity.start, radius: radius, startAngle: .pi, sweep: .pi)
            ]
        case .rectangle:
            let v = entity.rectangleVertices
            guard v.count == 4 else { return nil }
            return (0..<4).map { i in .line(start: v[i], end: v[(i + 1) % 4]) }
        case .polygon:
            let v = entity.polygonVertices
            guard v.count >= 3 else { return nil }
            return v.indices.map { i in .line(start: v[i], end: v[(i + 1) % v.count]) }
        case .slot:
            let half = (entity.slotWidth ?? 0) * 0.5
            guard half > 1e-8, half.isFinite else { return nil }
            if let center = entity.slotArcCenter, let sweep = entity.slotArcSweepRadians {
                let dx = Double(entity.start.x - center.x), dy = Double(entity.start.y - center.y)
                let radius = hypot(dx, dy)
                guard radius > half + 1e-8, abs(sweep) > 1e-8, abs(sweep) < 2 * .pi else { return nil }
                let startAngle = atan2(dy, dx)
                let endAngle = startAngle + sweep
                let dir = sweep >= 0 ? 1.0 : -1.0
                let endCenter = CGPoint(
                    x: center.x + CGFloat(radius * cos(endAngle)),
                    y: center.y + CGFloat(radius * sin(endAngle))
                )
                return [
                    .arc(center: center, radius: radius + half, startAngle: startAngle, sweep: sweep),
                    .arc(center: endCenter, radius: half, startAngle: endAngle, sweep: dir * .pi),
                    .arc(center: center, radius: radius - half, startAngle: endAngle, sweep: -sweep),
                    .arc(center: entity.start, radius: half, startAngle: startAngle + .pi, sweep: dir * .pi)
                ]
            } else {
                let dx = Double(entity.end.x - entity.start.x), dy = Double(entity.end.y - entity.start.y)
                let len = hypot(dx, dy)
                guard len > 1e-8 else { return nil }
                let angle = atan2(dy, dx)
                let nx = -sin(angle) * half, ny = cos(angle) * half
                let p0 = CGPoint(x: Double(entity.start.x) - nx, y: Double(entity.start.y) - ny)
                let p1 = CGPoint(x: Double(entity.end.x) - nx, y: Double(entity.end.y) - ny)
                let p2 = CGPoint(x: Double(entity.end.x) + nx, y: Double(entity.end.y) + ny)
                let p3 = CGPoint(x: Double(entity.start.x) + nx, y: Double(entity.start.y) + ny)
                return [
                    .line(start: p0, end: p1),
                    .arc(center: entity.end, radius: half, startAngle: angle - .pi / 2, sweep: .pi),
                    .line(start: p2, end: p3),
                    .arc(center: entity.start, radius: half, startAngle: angle + .pi / 2, sweep: .pi)
                ]
            }
        default:
            return nil
        }
    }

    // MARK: - Area, Orientation & 2D Intersections

    private static func signedArea(_ loop: [SketchProfileSegment]) -> Double {
        var area = 0.0
        for seg in loop {
            let p0 = seg.startPoint
            let p1 = seg.endPoint
            area += Double(p0.x * p1.y - p1.x * p0.y) * 0.5
            if case .arc(_, let radius, _, let sweep) = seg {
                area += 0.5 * radius * radius * (sweep - sin(sweep))
            }
        }
        return area
    }

    private static func orientLoop(_ loop: [SketchProfileSegment], positiveArea: Bool) -> [SketchProfileSegment] {
        let area = signedArea(loop)
        if (positiveArea && area >= 0) || (!positiveArea && area <= 0) {
            return loop
        }
        return loop.reversed().map { $0.reversed() }
    }

    private static func hasSelfIntersection(_ loop: [SketchProfileSegment]) -> Bool {
        let count = loop.count
        guard count >= 2 else { return true }
        if count == 2 {
            // Only valid 2-segment loops have at least one arc and non-overlapping interiors.
            if case .line = loop[0], case .line = loop[1] {
                return true
            }
            return segmentsIntersect(loop[0], loop[1], adjacentSharedPoints: [loop[0].endPoint, loop[0].startPoint])
        }

        for i in 0..<count {
            for j in (i + 1)..<count {
                let nextOfI = (i + 1) % count
                let nextOfJ = (j + 1) % count
                if j == nextOfI {
                    if segmentsIntersect(loop[i], loop[j], adjacentSharedPoints: [loop[i].endPoint]) {
                        return true
                    }
                } else if i == nextOfJ {
                    if segmentsIntersect(loop[i], loop[j], adjacentSharedPoints: [loop[j].endPoint]) {
                        return true
                    }
                } else {
                    if segmentsIntersect(loop[i], loop[j], adjacentSharedPoints: []) {
                        return true
                    }
                }
            }
        }
        return false
    }

    private static func isLoop(_ inner: [SketchProfileSegment], strictlyInside outer: [SketchProfileSegment]) -> Bool {
        let outerArea = abs(signedArea(outer))
        let innerArea = abs(signedArea(inner))
        guard outerArea > 1e-9, innerArea > 1e-9, innerArea < outerArea - 1e-9 else {
            return false
        }
        for s1 in inner {
            for s2 in outer {
                if segmentsIntersect(s1, s2, adjacentSharedPoints: []) {
                    return false
                }
            }
        }
        let polygon = sampleLoopPolygon(outer)
        guard !polygon.isEmpty else { return false }
        return inner.allSatisfy { pointInPolygon($0.midpoint, polygon: polygon) }
    }

    private static func sampleLoopPolygon(_ loop: [SketchProfileSegment]) -> [CGPoint] {
        var pts: [CGPoint] = []
        for seg in loop {
            switch seg {
            case .line(let start, _):
                pts.append(start)
            case .arc(let center, let radius, let startAngle, let sweep):
                let steps = max(24, Int(ceil(abs(sweep) * 32.0)))
                for k in 0..<steps {
                    let theta = startAngle + sweep * Double(k) / Double(steps)
                    pts.append(CGPoint(
                        x: center.x + CGFloat(radius * cos(theta)),
                        y: center.y + CGFloat(radius * sin(theta))
                    ))
                }
            }
        }
        return pts
    }

    private static func pointInPolygon(_ point: CGPoint, polygon: [CGPoint]) -> Bool {
        var inside = false
        let count = polygon.count
        var j = count - 1
        for i in 0..<count {
            let pi = polygon[i], pj = polygon[j]
            let intersects = ((pi.y > point.y) != (pj.y > point.y)) &&
                (point.x < (pj.x - pi.x) * (point.y - pi.y) / ((pj.y - pi.y) == 0 ? 1e-18 : (pj.y - pi.y)) + pi.x)
            if intersects { inside.toggle() }
            j = i
        }
        return inside
    }

    private static func segmentsIntersect(
        _ a: SketchProfileSegment,
        _ b: SketchProfileSegment,
        adjacentSharedPoints: [CGPoint]
    ) -> Bool {
        func isExcluded(_ point: CGPoint) -> Bool {
            adjacentSharedPoints.contains { hypot($0.x - point.x, $0.y - point.y) <= 1e-5 }
        }

        switch (a, b) {
        case (.line(let a0, let a1), .line(let b0, let b1)):
            return lineIntersectsLine(a0, a1, b0, b1, isAdjacent: !adjacentSharedPoints.isEmpty)

        case (.line(let p0, let p1), .arc(let c, let r, let startAngle, let sweep)),
             (.arc(let c, let r, let startAngle, let sweep), .line(let p0, let p1)):
            let pts = lineArcIntersections(p0, p1, center: c, radius: r, startAngle: startAngle, sweep: sweep)
            return pts.contains { !isExcluded($0) }

        case (.arc(let c1, let r1, let a1, let s1), .arc(let c2, let r2, let a2, let s2)):
            let dist = Double(hypot(c2.x - c1.x, c2.y - c1.y))
            if dist <= 1e-9 && abs(r1 - r2) <= 1e-7 {
                // Co-circular arcs: check interior angular overlap.
                return arcsOverlap(start1: a1, sweep1: s1, start2: a2, sweep2: s2)
            }
            let pts = arcArcIntersections(c1: c1, r1: r1, a1: a1, s1: s1, c2: c2, r2: r2, a2: a2, s2: s2)
            return pts.contains { !isExcluded($0) }
        }
    }

    private static func lineIntersectsLine(
        _ a0: CGPoint, _ a1: CGPoint,
        _ b0: CGPoint, _ b1: CGPoint,
        isAdjacent: Bool
    ) -> Bool {
        let rx = Double(a1.x - a0.x), ry = Double(a1.y - a0.y)
        let sx = Double(b1.x - b0.x), sy = Double(b1.y - b0.y)
        let rLen = hypot(rx, ry), sLen = hypot(sx, sy)
        guard rLen > 1e-9, sLen > 1e-9 else { return false }

        let den = rx * sy - ry * sx
        let qx = Double(b0.x - a0.x), qy = Double(b0.y - a0.y)

        if abs(den) <= 1e-9 * rLen * sLen {
            // Collinear check.
            let crossQ = qx * ry - qy * rx
            guard abs(crossQ) <= 1e-7 * rLen else { return false }
            let rr = rx * rx + ry * ry
            let t0 = (qx * rx + qy * ry) / rr
            let t1 = ((Double(b1.x - a0.x) * rx + Double(b1.y - a0.y) * ry)) / rr
            let lo = min(t0, t1), hi = max(t0, t1)
            if isAdjacent {
                // Adjacent collinear segments overlap only if interior overlap > tolerance.
                return min(1.0, hi) - max(0.0, lo) > 1e-5 / rLen
            }
            return hi >= -1e-7 && lo <= 1.0 + 1e-7
        }

        if isAdjacent {
            // Non-collinear adjacent line segments can only touch at their shared vertex.
            return false
        }

        let t = (qx * sy - qy * sx) / den
        let u = (qx * ry - qy * rx) / den
        return t >= -1e-7 && t <= 1.0 + 1e-7 && u >= -1e-7 && u <= 1.0 + 1e-7
    }

    private static func lineArcIntersections(
        _ p0: CGPoint,
        _ p1: CGPoint,
        center: CGPoint,
        radius: Double,
        startAngle: Double,
        sweep: Double
    ) -> [CGPoint] {
        let dx = Double(p1.x - p0.x), dy = Double(p1.y - p0.y)
        let fx = Double(p0.x - center.x), fy = Double(p0.y - center.y)
        let a = dx * dx + dy * dy
        guard a > 1e-16 else { return [] }
        let b = 2.0 * (fx * dx + fy * dy)
        let c = fx * fx + fy * fy - radius * radius
        var disc = b * b - 4.0 * a * c
        if disc < -1e-7 * a * max(1.0, radius * radius) { return [] }
        if disc < 0 { disc = 0 }
        let sqrtDisc = sqrt(disc)
        let roots = disc <= 1e-16 ? [-b / (2.0 * a)] : [(-b - sqrtDisc) / (2.0 * a), (-b + sqrtDisc) / (2.0 * a)]

        var hits: [CGPoint] = []
        for t in roots where t >= -1e-7 && t <= 1.0 + 1e-7 {
            let clamped = max(0.0, min(1.0, t))
            let pt = CGPoint(x: Double(p0.x) + clamped * dx, y: Double(p0.y) + clamped * dy)
            let theta = atan2(Double(pt.y - center.y), Double(pt.x - center.x))
            if arcContains(angle: theta, startAngle: startAngle, sweep: sweep, tolerance: 1e-6) {
                hits.append(pt)
            }
        }
        return hits
    }

    private static func arcArcIntersections(
        c1: CGPoint, r1: Double, a1: Double, s1: Double,
        c2: CGPoint, r2: Double, a2: Double, s2: Double
    ) -> [CGPoint] {
        let dx = Double(c2.x - c1.x), dy = Double(c2.y - c1.y)
        let d = hypot(dx, dy)
        guard d > 1e-9 else { return [] }
        if d > r1 + r2 + 1e-7 || d < abs(r1 - r2) - 1e-7 { return [] }

        let a = (r1 * r1 - r2 * r2 + d * d) / (2.0 * d)
        let hSq = max(0.0, r1 * r1 - a * a)
        let h = sqrt(hSq)
        let mx = Double(c1.x) + a * dx / d
        let my = Double(c1.y) + a * dy / d
        let px = -dy / d * h
        let py = dx / d * h

        let candidates = h <= 1e-9
            ? [CGPoint(x: mx, y: my)]
            : [CGPoint(x: mx + px, y: my + py), CGPoint(x: mx - px, y: my - py)]

        return candidates.filter { pt in
            let theta1 = atan2(Double(pt.y - c1.y), Double(pt.x - c1.x))
            let theta2 = atan2(Double(pt.y - c2.y), Double(pt.x - c2.x))
            return arcContains(angle: theta1, startAngle: a1, sweep: s1, tolerance: 1e-6) &&
                   arcContains(angle: theta2, startAngle: a2, sweep: s2, tolerance: 1e-6)
        }
    }

    private static func arcsOverlap(start1: Double, sweep1: Double, start2: Double, sweep2: Double) -> Bool {
        let samples = 16
        for k in 1..<samples {
            let theta = start1 + sweep1 * Double(k) / Double(samples)
            if arcContains(angle: theta, startAngle: start2, sweep: sweep2, tolerance: -1e-6) {
                return true
            }
        }
        return false
    }

    private static func arcContains(angle: Double, startAngle: Double, sweep: Double, tolerance: Double) -> Bool {
        let twoPi = 2.0 * Double.pi
        func norm(_ x: Double) -> Double {
            let r = x.truncatingRemainder(dividingBy: twoPi)
            return r < 0 ? r + twoPi : r
        }
        let delta = sweep >= 0 ? norm(angle - startAngle) : norm(startAngle - angle)
        let absSweep = abs(sweep)
        if tolerance >= 0 {
            return delta <= absSweep + tolerance || delta >= twoPi - tolerance
        } else {
            return delta < absSweep + tolerance && delta > -tolerance
        }
    }
}
