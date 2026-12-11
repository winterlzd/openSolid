import Foundation
import CoreGraphics

/// Damped least-squares over coordinate groups already satisfying point relations.
/// Fixed groups are excluded from the unknowns; a failed solve never changes the document.
enum SketchNonlinearSolver {
    private struct NonlinearPair {
        var kind: SketchLink.Kind
        var a: Int
        var b: Int
        var firstPosition: SketchPointReference.Position
        var secondPosition: SketchPointReference.Position
        var parameter: Double
    }

    private struct SymmetryPair {
        var a: Int
        var b: Int
        var axis: Int
        var firstPosition: SketchPointReference.Position
        var secondPosition: SketchPointReference.Position
    }

    private struct ArcPointLink {
        var kind: SketchLink.Kind
        var a: Int
        var b: Int
        var firstPosition: SketchPointReference.Position
        var secondPosition: SketchPointReference.Position
    }

    static func supports(_ kind: SketchLink.Kind, first: SketchEntity, second: SketchEntity) -> Bool {
        func round(_ entity: SketchEntity) -> Bool { entity.tool == .circle || entity.tool == .arc }
        func pointCarrier(_ entity: SketchEntity) -> Bool {
            entity.tool == .point || entity.tool == .line || entity.tool == .circle || entity.tool == .arc || entity.polygonCircleMode != nil
        }
        return switch kind {
        case .pointOnCircle: second.tool == .circle && pointCarrier(first)
        case .midpoint, .pointOnLine: second.tool == .line && pointCarrier(first)
        case .parallel, .collinear, .perpendicular: first.tool == .line && second.tool == .line
        case .equal: (first.tool == .line && second.tool == .line) || (round(first) && round(second))
        case .concentric, .internalTangent: round(first) && round(second)
        case .tangent: (round(first) && round(second)) || (first.tool == .line && round(second)) || (round(first) && second.tool == .line)
        case .symmetry: pointCarrier(first) && pointCarrier(second)
        default: true
        }
    }

    static func supports(_ dimension: SketchDimensionConstraint, first: SketchEntity, second: SketchEntity) -> Bool {
        func validPoint(_ reference: SketchDimensionReference, entity: SketchEntity) -> Bool {
            guard let point = reference.point else { return false }
            switch entity.tool {
            case .line:
                return point == .start || point == .end
            case .arc:
                return point == .start || point == .arcStart || point == .arcEnd
            case .point, .circle:
                return point == .start
            default:
                return false
            }
        }

        let firstPoint = validPoint(dimension.first, entity: first)
        let secondPoint = validPoint(dimension.second, entity: second)
        let firstLine = dimension.first.point == nil && first.tool == .line && first.isInfinite != true
        let secondLine = dimension.second.point == nil && second.tool == .line && second.isInfinite != true

        switch dimension.kind {
        case .horizontal, .vertical:
            return firstPoint && secondPoint
        case .distance:
            return (firstPoint && secondPoint) ||
                   (firstPoint && secondLine) ||
                   (firstLine && secondPoint) ||
                   (firstLine && secondLine)
        case .angle:
            return firstLine && secondLine
        }
    }

    static func solve(
        entities: [SketchEntity],
        groups: [[Int]],
        links: [SketchLink],
        dimensions: [SketchDimensionConstraint] = [],
        drivingID: UUID?
    ) -> [SketchEntity]? {
        let coordinates = entities.flatMap { [Double($0.start.x),Double($0.start.y),Double($0.end.x),Double($0.end.y)] }
        let circleAxisAnchors = entities.indices.flatMap { index -> [(Int, Int)] in
            guard entities[index].tool == .circle || entities[index].tool == .arc else { return [] }
            var axes: [(Int,Int)] = []
            if (entities[index].relations ?? []).contains(.vertical) { axes.append((index,0)) }
            if (entities[index].relations ?? []).contains(.horizontal) { axes.append((index,1)) }
            return axes
        }

        var arcPointLinks: [ArcPointLink] = []
        var pairs: [NonlinearPair] = []
        var symmetryConstraints: [SymmetryPair] = []

        func direction(_ values: [Double], _ index: Int) -> Double {
            atan2(values[index*4+3]-values[index*4+1],values[index*4+2]-values[index*4])
        }

        for link in links {
            guard let a = entities.firstIndex(where: { $0.id == link.first.entityID }),
                  let b = entities.firstIndex(where: { $0.id == link.second.entityID }),
                  SketchRelationSolver.supports(link.first, in: entities),
                  SketchRelationSolver.supports(link.second, in: entities) else { return nil }

            let usesArcEndpoint = link.first.position == .arcStart || link.first.position == .arcEnd ||
                                  link.second.position == .arcStart || link.second.position == .arcEnd
            if link.kind.isPointRelation {
                guard usesArcEndpoint else { continue }
                if a == b && (link.kind == .coincident || link.kind == .concentric) { return nil }
                arcPointLinks.append(ArcPointLink(
                    kind: link.kind,
                    a: a,
                    b: b,
                    firstPosition: link.first.position,
                    secondPosition: link.second.position
                ))
                continue
            }

            guard a != b, supports(link.kind, first: entities[a], second: entities[b]) else { return nil }
            if link.kind == .symmetry {
                guard let axisID = link.axisEntityID,
                      let axisIdx = entities.firstIndex(where: { $0.id == axisID }),
                      entities[axisIdx].tool == .line else { return nil }
                symmetryConstraints.append(SymmetryPair(
                    a: a,
                    b: b,
                    axis: axisIdx,
                    firstPosition: link.first.position,
                    secondPosition: link.second.position
                ))
                continue
            }

            let angle = direction(coordinates,b)-direction(coordinates,a)
            let offset = link.kind == .perpendicular ? Double.pi/2 : 0
            let target = offset+((angle-offset)/Double.pi).rounded()*Double.pi
            if link.kind == .midpoint || link.kind == .pointOnLine || link.kind == .pointOnCircle {
                pairs.append(NonlinearPair(
                    kind: link.kind,
                    a: a,
                    b: b,
                    firstPosition: link.first.position,
                    secondPosition: link.second.position,
                    parameter: 0
                ))
            } else if link.kind == .tangent && entities[a].tool != entities[b].tool {
                let line = entities[a].tool == .line ? a : b
                let circle = entities[a].tool == .line ? b : a
                let dx = coordinates[line*4+2]-coordinates[line*4], dy = coordinates[line*4+3]-coordinates[line*4+1]
                let side = dx*(coordinates[circle*4+1]-coordinates[line*4+1])-dy*(coordinates[circle*4]-coordinates[line*4])
                pairs.append(NonlinearPair(
                    kind: link.kind,
                    a: a,
                    b: b,
                    firstPosition: link.first.position,
                    secondPosition: link.second.position,
                    parameter: side < 0 ? -1 : 1
                ))
            } else {
                pairs.append(NonlinearPair(
                    kind: link.kind,
                    a: a,
                    b: b,
                    firstPosition: link.first.position,
                    secondPosition: link.second.position,
                    parameter: target
                ))
            }
        }

        var dimensionPairs: [(SketchDimensionConstraint, Int, Int)] = []
        for dimension in dimensions {
            guard dimension.value.isFinite else { return nil }
            if dimension.kind == .angle {
                guard abs(dimension.value) <= 360 else { return nil }
            } else {
                guard dimension.value > 1e-8 else { return nil }
            }
            guard let a = entities.firstIndex(where: { $0.id == dimension.first.entityID }),
                  let b = entities.firstIndex(where: { $0.id == dimension.second.entityID }),
                  supports(dimension, first: entities[a], second: entities[b]) else { return nil }
            dimensionPairs.append((dimension, a, b))
        }

        let singleDimensions = entities.indices.filter { entities[$0].drivingSize != nil }
        guard singleDimensions.allSatisfy({ index in
            let value = entities[index].drivingSize!
            return value.isFinite && value > 1e-8 && ((entities[index].tool == .line && entities[index].isInfinite != true) || entities[index].tool == .circle || entities[index].tool == .arc)
        }) else { return nil }

        // Identify arcs participating in .arcStart/.arcEnd constraints so arcSweep becomes a solver variable.
        var arcEndpointEntities = Set<Int>()
        for link in arcPointLinks {
            if entities[link.a].tool == .arc && (link.firstPosition == .arcStart || link.firstPosition == .arcEnd) {
                arcEndpointEntities.insert(link.a)
            }
            if entities[link.b].tool == .arc && (link.secondPosition == .arcStart || link.secondPosition == .arcEnd) {
                arcEndpointEntities.insert(link.b)
            }
        }
        for pair in pairs where pair.kind == .midpoint || pair.kind == .pointOnLine || pair.kind == .pointOnCircle {
            if entities[pair.a].tool == .arc && (pair.firstPosition == .arcStart || pair.firstPosition == .arcEnd) {
                arcEndpointEntities.insert(pair.a)
            }
        }
        for sym in symmetryConstraints {
            if entities[sym.a].tool == .arc && (sym.firstPosition == .arcStart || sym.firstPosition == .arcEnd) {
                arcEndpointEntities.insert(sym.a)
            }
            if entities[sym.b].tool == .arc && (sym.secondPosition == .arcStart || sym.secondPosition == .arcEnd) {
                arcEndpointEntities.insert(sym.b)
            }
        }
        for (dim, a, b) in dimensionPairs {
            if entities[a].tool == .arc && (dim.first.point == .arcStart || dim.first.point == .arcEnd) {
                arcEndpointEntities.insert(a)
            }
            if entities[b].tool == .arc && (dim.second.point == .arcStart || dim.second.point == .arcEnd) {
                arcEndpointEntities.insert(b)
            }
        }

        let arcSweepEntities = arcEndpointEntities.filter { !(entities[$0].relations ?? []).contains(.fixed) }.sorted()

        var active = Set(pairs.flatMap { [$0.a, $0.b] })
            .union(arcPointLinks.flatMap { [$0.a, $0.b] })
            .union(arcEndpointEntities)
            .union(singleDimensions)
            .union(dimensionPairs.flatMap { [$0.1, $0.2] })
            .union(symmetryConstraints.flatMap { [$0.a, $0.b, $0.axis] })
        var changed = true
        while changed {
            changed = false
            for group in groups where group.contains(where: { active.contains($0/4) }) {
                for slot in group where !active.contains(slot/4) { active.insert(slot/4); changed = true }
            }
        }

        let radiusEntities = Set(pairs.filter { $0.kind == .equal || $0.kind == .tangent || $0.kind == .internalTangent }.flatMap { [$0.a, $0.b] })
        let angleLineEntities = Set(dimensionPairs.filter { $0.0.kind == .angle }.flatMap { [$0.1, $0.2] })
            .filter { entities[$0].tool == .line && entities[$0].drivingSize == nil && !(entities[$0].relations ?? []).contains(.fixed) }
            .sorted()
        let preservedRadii = active.filter { index in
            (entities[index].tool == .circle || entities[index].tool == .arc || entities[index].polygonCircleMode != nil) &&
            !radiusEntities.contains(index) &&
            !arcEndpointEntities.contains(index) &&
            entities[index].drivingSize == nil
        }.sorted()

        let free = groups.filter { group in
            group.contains { active.contains($0/4) } && !group.contains { (entities[$0/4].relations ?? []).contains(.fixed) }
        }

        var sweepVarIndex: [Int: Int] = [:]
        var variables = free.map { coordinates[$0[0]] }
        var weights = free.map { group in group.contains { entities[$0/4].id == drivingID } ? 1e-3 : 1e-5 }
        for arcIndex in arcSweepEntities {
            sweepVarIndex[arcIndex] = variables.count
            variables.append(Double(entities[arcIndex].arcSweep))
            weights.append(entities[arcIndex].id == drivingID ? 1e-3 : 1e-5)
        }
        let target = variables

        func expand(_ input: [Double]) -> [Double] {
            var values = coordinates
            for (index,group) in free.enumerated() { for slot in group { values[slot] = input[index] } }
            return values
        }

        // Break exact ±180° antiparallel symmetry on angle dimensions so central-difference
        // derivatives do not straddle the atan2(±π) branch cut on iteration 0.
        if !variables.isEmpty {
            let initValues = expand(variables)
            for (dim, a, b) in dimensionPairs where dim.kind == .angle {
                let targetRad = dim.value * Double.pi / 180.0
                let adx = initValues[a*4+2] - initValues[a*4], ady = initValues[a*4+3] - initValues[a*4+1]
                let bdx = initValues[b*4+2] - initValues[b*4], bdy = initValues[b*4+3] - initValues[b*4+1]
                let current = a == b ? atan2(ady, adx) : atan2(bdy, bdx) - atan2(ady, adx)
                let diff = current - targetRad
                if cos(diff) < -0.999 && abs(sin(diff)) < 0.05 {
                    let candidateIdx = (entities[b].relations ?? []).contains(.fixed) ? a : b
                    if !(entities[candidateIdx].relations ?? []).contains(.fixed),
                       let gx = free.firstIndex(where: { $0.contains(candidateIdx*4+2) }),
                       let gy = free.firstIndex(where: { $0.contains(candidateIdx*4+3) }),
                       !free[gx].contains(candidateIdx*4),
                       !free[gy].contains(candidateIdx*4+1) {
                        let dx = initValues[candidateIdx*4+2] - initValues[candidateIdx*4]
                        let dy = initValues[candidateIdx*4+3] - initValues[candidateIdx*4+1]
                        let kick = 0.05
                        let cosK = cos(kick), sinK = sin(kick)
                        variables[gx] = initValues[candidateIdx*4] + dx * cosK - dy * sinK
                        variables[gy] = initValues[candidateIdx*4+1] + dx * sinK + dy * cosK
                    }
                }
            }
        }

        func pointCoords(_ position: SketchPointReference.Position, entity index: Int, values: [Double], input: [Double]) -> (Double, Double) {
            switch position {
            case .start:
                return (values[index*4], values[index*4+1])
            case .end, .arcStart:
                return (values[index*4+2], values[index*4+3])
            case .arcEnd:
                let cx = values[index*4], cy = values[index*4+1]
                let rx = values[index*4+2] - cx, ry = values[index*4+3] - cy
                let sweep = sweepVarIndex[index].map { input[$0] } ?? Double(entities[index].arcSweep)
                let c = cos(sweep), s = sin(sweep)
                return (cx + rx * c - ry * s, cy + rx * s + ry * c)
            }
        }

        func hardResidual(_ input: [Double]) -> [Double] {
            let values = expand(input)
            var output: [Double] = []
            func point(_ reference: SketchDimensionReference, entity index: Int) -> (Double, Double)? {
                guard let position = reference.point else { return nil }
                return pointCoords(position, entity: index, values: values, input: input)
            }
            func line(_ reference: SketchDimensionReference, entity index: Int) -> (Double, Double, Double, Double)? {
                guard reference.point == nil, entities[index].tool == .line else { return nil }
                return (values[index*4], values[index*4+1], values[index*4+2], values[index*4+3])
            }
            for (entity,axis) in circleAxisAnchors { output.append(values[entity*4+axis]) }
            for link in arcPointLinks {
                let p1 = pointCoords(link.firstPosition, entity: link.a, values: values, input: input)
                let p2 = pointCoords(link.secondPosition, entity: link.b, values: values, input: input)
                switch link.kind {
                case .coincident, .concentric:
                    output.append(1000 * (p1.0 - p2.0))
                    output.append(1000 * (p1.1 - p2.1))
                case .horizontal:
                    output.append(1000 * (p1.1 - p2.1))
                case .vertical:
                    output.append(1000 * (p1.0 - p2.0))
                default:
                    break
                }
            }
            for pair in pairs {
                let a = pair.a, b = pair.b, kind = pair.kind, angle = pair.parameter
                let ax = values[a*4+2]-values[a*4], ay = values[a*4+3]-values[a*4+1]
                let bx = values[b*4+2]-values[b*4], by = values[b*4+3]-values[b*4+1]
                let al = hypot(ax,ay), bl = hypot(bx,by)
                guard (al > 1e-9 || entities[a].tool == .point), bl > 1e-9 else { return [1e20] }
                if kind == .midpoint {
                    let p = pointCoords(pair.firstPosition, entity: a, values: values, input: input)
                    output.append(p.0 - (values[b*4]+values[b*4+2])/2)
                    output.append(p.1 - (values[b*4+1]+values[b*4+3])/2)
                } else if kind == .pointOnLine {
                    let p = pointCoords(pair.firstPosition, entity: a, values: values, input: input)
                    let px = p.0 - values[b*4], py = p.1 - values[b*4+1]
                    output.append((bx*py-by*px)/bl)
                } else if kind == .pointOnCircle {
                    let p = pointCoords(pair.firstPosition, entity: a, values: values, input: input)
                    output.append(hypot(p.0 - values[b*4], p.1 - values[b*4+1]) - bl)
                } else if kind == .tangent || kind == .internalTangent {
                    let aRound = entities[a].tool == .circle || entities[a].tool == .arc
                    let bRound = entities[b].tool == .circle || entities[b].tool == .arc
                    if aRound && bRound {
                        let distance = hypot(values[a*4]-values[b*4],values[a*4+1]-values[b*4+1])
                        output.append(distance-(kind == .internalTangent ? abs(al-bl) : al+bl))
                    } else {
                        let line = entities[a].tool == .line ? a : b
                        let circle = entities[a].tool == .line ? b : a
                        let dx = values[line*4+2]-values[line*4], dy = values[line*4+3]-values[line*4+1]
                        let distance = (dx*(values[circle*4+1]-values[line*4+1])-dy*(values[circle*4]-values[line*4]))/hypot(dx,dy)
                        let radius = circle == a ? al : bl
                        output.append(distance-angle*radius)
                    }
                } else if kind == .equal { output.append(al-bl) }
                else if kind == .collinear {
                    let delta = direction(values,b)-direction(values,a)-angle
                    output.append(atan2(sin(delta),cos(delta)))
                    let offsetX = values[a*4]-values[b*4]
                    let offsetY = values[a*4+1]-values[b*4+1]
                    output.append((bx*offsetY-by*offsetX)/bl)
                }
                else {
                    let delta = direction(values,b)-direction(values,a)-angle
                    output.append(atan2(sin(delta),cos(delta)))
                }
            }
            for sym in symmetryConstraints {
                let pA = pointCoords(sym.firstPosition, entity: sym.a, values: values, input: input)
                let pB = pointCoords(sym.secondPosition, entity: sym.b, values: values, input: input)
                let axis = sym.axis
                let midX = (pA.0 + pB.0) / 2
                let midY = (pA.1 + pB.1) / 2
                let axLen = hypot(values[axis*4+2]-values[axis*4], values[axis*4+3]-values[axis*4+1])
                guard axLen > 1e-9 else { return [1e20] }
                let axisDX = values[axis*4+2]-values[axis*4], axisDY = values[axis*4+3]-values[axis*4+1]
                let midOffX = midX - values[axis*4], midOffY = midY - values[axis*4+1]
                output.append((axisDX*midOffY - axisDY*midOffX) / axLen)
                let connDX = pB.0 - pA.0, connDY = pB.1 - pA.1
                let connLen = hypot(connDX, connDY)
                guard connLen > 1e-9 else { return [1e20] }
                output.append((axisDX*connDX + axisDY*connDY) / (axLen * connLen))
            }
            for (dimension, a, b) in dimensionPairs {
                let target = dimension.value
                if let p = point(dimension.first, entity: a),
                   let q = point(dimension.second, entity: b) {
                    switch dimension.kind {
                    case .distance:
                        output.append(1000*(hypot(p.0-q.0,p.1-q.1)-target))
                    case .horizontal:
                        output.append(1000*(sqrt((p.0-q.0)*(p.0-q.0)+1e-18)-target))
                    case .vertical:
                        output.append(1000*(sqrt((p.1-q.1)*(p.1-q.1)+1e-18)-target))
                    case .angle:
                        return [1e20]
                    }
                    continue
                }

                if let p = point(dimension.first, entity: a),
                   let l = line(dimension.second, entity: b) {
                    let dx=l.2-l.0,dy=l.3-l.1,length=hypot(dx,dy)
                    guard length > 1e-9 else { return [1e20] }
                    let cross=dx*(p.1-l.1)-dy*(p.0-l.0)
                    output.append(1000*(sqrt(cross*cross+1e-18)/length-target))
                    continue
                }
                if let l = line(dimension.first, entity: a),
                   let p = point(dimension.second, entity: b) {
                    let dx=l.2-l.0,dy=l.3-l.1,length=hypot(dx,dy)
                    guard length > 1e-9 else { return [1e20] }
                    let cross=dx*(p.1-l.1)-dy*(p.0-l.0)
                    output.append(1000*(sqrt(cross*cross+1e-18)/length-target))
                    continue
                }
                if let firstLine = line(dimension.first, entity: a),
                   let secondLine = line(dimension.second, entity: b) {
                    let adx=firstLine.2-firstLine.0,ady=firstLine.3-firstLine.1
                    let bdx=secondLine.2-secondLine.0,bdy=secondLine.3-secondLine.1
                    let al=hypot(adx,ady),bl=hypot(bdx,bdy)
                    guard al > 1e-9, bl > 1e-9 else { return [1e20] }
                    if dimension.kind == .angle {
                        let targetRad = target * Double.pi / 180.0
                        let angleA = atan2(ady, adx)
                        if a == b {
                            let diff = atan2(sin(angleA - targetRad), cos(angleA - targetRad))
                            output.append(1000 * diff)
                        } else {
                            let angleB = atan2(bdy, bdx)
                            let diff = atan2(sin((angleB - angleA) - targetRad), cos((angleB - angleA) - targetRad))
                            output.append(1000 * diff)
                        }
                    } else {
                        output.append(1000*(adx*bdy-ady*bdx)/(al*bl))
                        let cross=bdx*(firstLine.1-secondLine.1)-bdy*(firstLine.0-secondLine.0)
                        output.append(1000*(sqrt(cross*cross+1e-18)/bl-target))
                    }
                    continue
                }
                return [1e20]
            }
            for index in singleDimensions {
                output.append(1000*(hypot(values[index*4+2]-values[index*4],values[index*4+3]-values[index*4+1])-entities[index].drivingSize!))
            }
            for index in preservedRadii {
                output.append(values[index*4+2]-values[index*4]-(coordinates[index*4+2]-coordinates[index*4]))
                output.append(values[index*4+3]-values[index*4+1]-(coordinates[index*4+3]-coordinates[index*4+1]))
            }
            return output
        }
        func residual(_ input: [Double]) -> [Double] {
            var result = hardResidual(input) + input.indices.map { (input[$0]-target[$0])*weights[$0] }
            if !angleLineEntities.isEmpty {
                let values = expand(input)
                for index in angleLineEntities {
                    let initialLen = hypot(coordinates[index*4+2]-coordinates[index*4], coordinates[index*4+3]-coordinates[index*4+1])
                    let currentLen = hypot(values[index*4+2]-values[index*4], values[index*4+3]-values[index*4+1])
                    result.append((currentLen - initialLen) * 1e-2)
                }
            }
            return result
        }
        func cost(_ residual: [Double]) -> Double { residual.reduce(0) { $0+$1*$1 } }
        var damping = 1e-6
        for _ in 0..<80 {
            let hard = hardResidual(variables)
            if variables.isEmpty {
                guard hard.allSatisfy({ abs($0) < 1e-8 }) else { return nil }
                break
            }
            let base = residual(variables)
            if cost(base) < 1e-20 { break }
            let dimension = variables.count
            var columns: [[Double]] = []
            for column in 0..<dimension {
                let step = 1e-6*max(1,abs(variables[column]))
                var upper = variables, lower = variables
                upper[column] += step; lower[column] -= step
                let up = residual(upper), down = residual(lower)
                guard up.count == base.count, down.count == base.count else { return nil }
                columns.append(zip(up,down).map { ($0-$1)/(2*step) })
            }
            var matrix = Array(repeating: Array(repeating: 0.0,count: dimension),count: dimension)
            var rhs = Array(repeating: 0.0,count: dimension)
            for row in 0..<dimension {
                rhs[row] = -zip(columns[row],base).reduce(0) { $0+$1.0*$1.1 }
                for col in 0..<dimension {
                    matrix[row][col] = zip(columns[row],columns[col]).reduce(0) { $0+$1.0*$1.1 }
                }
                matrix[row][row] += damping
            }
            guard let delta = solveLinear(matrix,rhs) else { return nil }
            let candidate = zip(variables,delta).map(+)
            if candidate.allSatisfy(\.isFinite), cost(residual(candidate)) < cost(base) {
                variables = candidate
                if delta.allSatisfy({ abs($0) < 1e-10 }) && hardResidual(variables).allSatisfy({ abs($0) < 1e-8 }) { break }
                damping = max(1e-12,damping/4)
            } else { damping = min(1e12,damping*10) }
        }
        guard hardResidual(variables).allSatisfy({ abs($0) < 1e-7 }) else { return nil }
        let values = expand(variables)
        for pair in pairs where pair.kind == .internalTangent {
            let a = pair.a, b = pair.b
            let r0 = hypot(values[a*4+2]-values[a*4],values[a*4+3]-values[a*4+1])
            let r1 = hypot(values[b*4+2]-values[b*4],values[b*4+3]-values[b*4+1])
            guard abs(r0-r1) > 1e-8 else { return nil }
        }
        var result = entities
        for index in result.indices {
            result[index].start = CGPoint(x: values[index*4],y: values[index*4+1])
            result[index].end = CGPoint(x: values[index*4+2],y: values[index*4+3])
            if let sweepIdx = sweepVarIndex[index] {
                let sweep = variables[sweepIdx]
                guard sweep.isFinite, abs(sweep) > 1e-8, abs(sweep) < 2 * .pi else { return nil }
                result[index].arcSweepRadians = sweep
            }
            if result[index].tool == .point { result[index].end = result[index].start }
            if (result[index].tool == .line || result[index].tool == .circle || result[index].tool == .arc) &&
                hypot(result[index].end.x-result[index].start.x,result[index].end.y-result[index].start.y) < 1e-8 { return nil }
        }
        return result
    }

    static func analyzeJacobian(
        entities: [SketchEntity],
        links: [SketchLink],
        dimensions: [SketchDimensionConstraint],
        tolerance: Double = 1e-7
    ) -> (freeVariablesCount: Int, constraintRank: Int) {
        enum EntityVarLayout {
            case fixed
            case point(offset: Int)
            case line(offset: Int)
            case circle(offset: Int, angle: Double)
            case arc(offset: Int)
            case rectAxisAligned(offset: Int)
            case rectRotated(offset: Int)
            case parallelogram(offset: Int)
            case polygon(offset: Int)
            case ellipse(offset: Int)
            case slotStraight(offset: Int)
            case slotArc(offset: Int)
            case spline(offset: Int, count: Int)
            case text(offset: Int)
        }

        var x0: [Double] = []
        var layouts: [EntityVarLayout] = []
        layouts.reserveCapacity(entities.count)

        for entity in entities {
            if (entity.relations ?? []).contains(.fixed) {
                layouts.append(.fixed)
                continue
            }
            let base = x0.count
            switch entity.tool {
            case .point:
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y)])
                layouts.append(.point(offset: base))
            case .line:
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), Double(entity.end.x), Double(entity.end.y)])
                layouts.append(.line(offset: base))
            case .circle:
                let r = Double(hypot(entity.end.x - entity.start.x, entity.end.y - entity.start.y))
                let theta = Double(atan2(entity.end.y - entity.start.y, entity.end.x - entity.start.x))
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), r])
                layouts.append(.circle(offset: base, angle: theta))
            case .arc:
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), Double(entity.end.x), Double(entity.end.y), Double(entity.arcSweep)])
                layouts.append(.arc(offset: base))
            case .rectangle:
                if let corners = entity.rectangleCorners, corners.count == 4 {
                    let ux = Double(corners[1].x - corners[0].x), uy = Double(corners[1].y - corners[0].y)
                    let vx = Double(corners[3].x - corners[0].x), vy = Double(corners[3].y - corners[0].y)
                    let uLen = hypot(ux, uy), vLen = hypot(vx, vy)
                    if abs(ux * vx + uy * vy) <= 1e-6 * max(1.0, uLen * vLen) {
                        let theta = atan2(uy, ux)
                        x0.append(contentsOf: [Double(corners[0].x), Double(corners[0].y), uLen, vLen, theta])
                        layouts.append(.rectRotated(offset: base))
                    } else {
                        x0.append(contentsOf: [Double(corners[0].x), Double(corners[0].y), ux, uy, vx, vy])
                        layouts.append(.parallelogram(offset: base))
                    }
                } else {
                    x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), Double(entity.end.x), Double(entity.end.y)])
                    layouts.append(.rectAxisAligned(offset: base))
                }
            case .polygon:
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), Double(entity.end.x), Double(entity.end.y)])
                layouts.append(.polygon(offset: base))
            case .ellipse:
                let minorR = Double(SketchEllipseGeometry.minorRadius(entity))
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), Double(entity.end.x), Double(entity.end.y), minorR])
                layouts.append(.ellipse(offset: base))
            case .slot:
                let width = entity.slotWidth ?? 0
                if let center = entity.slotArcCenter {
                    x0.append(contentsOf: [Double(center.x), Double(center.y), Double(entity.start.x), Double(entity.start.y), entity.slotArcSweepRadians ?? 0, width])
                    layouts.append(.slotArc(offset: base))
                } else {
                    x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y), Double(entity.end.x), Double(entity.end.y), width])
                    layouts.append(.slotStraight(offset: base))
                }
            case .spline:
                let pts = entity.splinePoints ?? [entity.start, entity.end]
                for pt in pts {
                    x0.append(contentsOf: [Double(pt.x), Double(pt.y)])
                }
                layouts.append(.spline(offset: base, count: pts.count))
            case .text:
                x0.append(contentsOf: [Double(entity.start.x), Double(entity.start.y)])
                layouts.append(.text(offset: base))
            case .select:
                layouts.append(.fixed)
            }
        }

        let freeCount = x0.count
        if freeCount == 0 { return (0, 0) }

        func entityCoords(_ index: Int, in x: [Double]) -> (sx: Double, sy: Double, ex: Double, ey: Double, sweep: Double) {
            let e = entities[index]
            switch layouts[index] {
            case .fixed:
                return (Double(e.start.x), Double(e.start.y), Double(e.end.x), Double(e.end.y), Double(e.arcSweep))
            case .point(let o), .text(let o):
                return (x[o], x[o+1], x[o], x[o+1], 0)
            case .line(let o), .rectAxisAligned(let o), .polygon(let o), .ellipse(let o), .slotStraight(let o):
                return (x[o], x[o+1], x[o+2], x[o+3], 0)
            case .circle(let o, let angle):
                return (x[o], x[o+1], x[o] + x[o+2] * cos(angle), x[o+1] + x[o+2] * sin(angle), 0)
            case .arc(let o):
                return (x[o], x[o+1], x[o+2], x[o+3], x[o+4])
            case .rectRotated(let o):
                let ox = x[o], oy = x[o+1], w = x[o+2], h = x[o+3], theta = x[o+4]
                return (ox, oy, ox + w * cos(theta) - h * sin(theta), oy + w * sin(theta) + h * cos(theta), 0)
            case .parallelogram(let o):
                return (x[o], x[o+1], x[o] + x[o+2] + x[o+4], x[o+1] + x[o+3] + x[o+5], 0)
            case .slotArc(let o):
                return (x[o+2], x[o+3], Double(e.end.x), Double(e.end.y), x[o+4])
            case .spline(let o, let count):
                let last = o + max(0, count - 1) * 2
                return (x[o], x[o+1], x[last], x[last+1], 0)
            }
        }

        func pointPos(_ position: SketchPointReference.Position, entity index: Int, in x: [Double]) -> (Double, Double) {
            let c = entityCoords(index, in: x)
            switch position {
            case .start:
                return (c.sx, c.sy)
            case .end, .arcStart:
                return (c.ex, c.ey)
            case .arcEnd:
                let rx = c.ex - c.sx, ry = c.ey - c.sy
                let cosS = cos(c.sweep), sinS = sin(c.sweep)
                return (c.sx + rx * cosS - ry * sinS, c.sy + rx * sinS + ry * cosS)
            }
        }

        func unscaledResiduals(_ x: [Double]) -> [Double] {
            var rows: [Double] = []

            for index in entities.indices {
                let entity = entities[index]
                let isFixed = (entity.relations ?? []).contains(.fixed)
                if !isFixed {
                    let c = entityCoords(index, in: x)
                    if entity.tool == .line {
                        if (entity.relations ?? []).contains(.horizontal) {
                            rows.append(c.ey - c.sy)
                        }
                        if (entity.relations ?? []).contains(.vertical) {
                            rows.append(c.ex - c.sx)
                        }
                    } else if entity.tool == .circle || entity.tool == .arc || entity.tool == .point {
                        if (entity.relations ?? []).contains(.horizontal) {
                            rows.append(c.sy)
                        }
                        if (entity.relations ?? []).contains(.vertical) {
                            rows.append(c.sx)
                        }
                    }
                    if let drivingSize = entity.drivingSize {
                        rows.append(hypot(c.ex - c.sx, c.ey - c.sy) - drivingSize)
                    }
                    if entity.tool == .rectangle {
                        switch layouts[index] {
                        case .rectAxisAligned(let o):
                            if let w = entity.drivingWidth { rows.append(abs(x[o+2] - x[o]) - w) }
                            if let h = entity.drivingHeight { rows.append(abs(x[o+3] - x[o+1]) - h) }
                        case .rectRotated(let o):
                            if let w = entity.drivingWidth { rows.append(x[o+2] - w) }
                            if let h = entity.drivingHeight { rows.append(x[o+3] - h) }
                        case .parallelogram(let o):
                            if let w = entity.drivingWidth { rows.append(hypot(x[o+2], x[o+3]) - w) }
                            if let h = entity.drivingHeight { rows.append(hypot(x[o+4], x[o+5]) - h) }
                        default:
                            break
                        }
                    }
                }

                if entity.tool == .arc,
                   let attachment = entity.tangentAttachment,
                   let srcIndex = entities.firstIndex(where: { $0.id == attachment.sourceEntityID }) {
                    let arcC = entityCoords(index, in: x)
                    let srcC = entityCoords(srcIndex, in: x)
                    let srcEntity = entities[srcIndex]
                    let attachPt: (Double, Double)
                    let tanDir: (Double, Double)
                    if srcEntity.tool == .line {
                        attachPt = attachment.atEnd ? (srcC.ex, srcC.ey) : (srcC.sx, srcC.sy)
                        let dx = srcC.ex - srcC.sx, dy = srcC.ey - srcC.sy
                        let len = max(hypot(dx, dy), 1e-12)
                        tanDir = attachment.atEnd ? (dx / len, dy / len) : (-dx / len, -dy / len)
                    } else if srcEntity.tool == .arc {
                        attachPt = attachment.atEnd ? pointPos(.arcEnd, entity: srcIndex, in: x) : (srcC.ex, srcC.ey)
                        let rx = attachPt.0 - srcC.sx, ry = attachPt.1 - srcC.sy
                        let sign = (srcC.sweep >= 0 ? 1.0 : -1.0) * (attachment.atEnd ? 1.0 : -1.0)
                        let tx = -ry * sign, ty = rx * sign
                        let len = max(hypot(tx, ty), 1e-12)
                        tanDir = (tx / len, ty / len)
                    } else {
                        continue
                    }
                    rows.append(arcC.ex - attachPt.0)
                    rows.append(arcC.ey - attachPt.1)
                    let r = max(hypot(arcC.ex - arcC.sx, arcC.ey - arcC.sy), 1e-12)
                    rows.append(((arcC.ex - arcC.sx) * tanDir.0 + (arcC.ey - arcC.sy) * tanDir.1) / r)
                }
            }

            for link in links {
                guard let a = entities.firstIndex(where: { $0.id == link.first.entityID }),
                      let b = entities.firstIndex(where: { $0.id == link.second.entityID }) else { continue }
                let p1 = pointPos(link.first.position, entity: a, in: x)
                let p2 = pointPos(link.second.position, entity: b, in: x)
                let ca = entityCoords(a, in: x)
                let cb = entityCoords(b, in: x)
                let ax = ca.ex - ca.sx, ay = ca.ey - ca.sy
                let bx = cb.ex - cb.sx, by = cb.ey - cb.sy
                let al = max(hypot(ax, ay), 1e-12), bl = max(hypot(bx, by), 1e-12)
                let dirA = atan2(ay, ax), dirB = atan2(by, bx)

                switch link.kind {
                case .coincident, .concentric:
                    rows.append(p1.0 - p2.0)
                    rows.append(p1.1 - p2.1)
                case .horizontal:
                    rows.append(p1.1 - p2.1)
                case .vertical:
                    rows.append(p1.0 - p2.0)
                case .parallel:
                    rows.append(sin(dirB - dirA))
                case .perpendicular:
                    rows.append(cos(dirB - dirA))
                case .collinear:
                    rows.append(sin(dirB - dirA))
                    rows.append((bx * (ca.sy - cb.sy) - by * (ca.sx - cb.sx)) / bl)
                case .equal:
                    rows.append(al - bl)
                case .tangent, .internalTangent:
                    let aRound = entities[a].tool == .circle || entities[a].tool == .arc
                    let bRound = entities[b].tool == .circle || entities[b].tool == .arc
                    if aRound && bRound {
                        let dist = hypot(ca.sx - cb.sx, ca.sy - cb.sy)
                        rows.append(dist - (link.kind == .internalTangent ? abs(al - bl) : al + bl))
                    } else {
                        let lineC = entities[a].tool == .line ? ca : cb
                        let circC = entities[a].tool == .line ? cb : ca
                        let dx = lineC.ex - lineC.sx, dy = lineC.ey - lineC.sy
                        let len = max(hypot(dx, dy), 1e-12)
                        let r = max(hypot(circC.ex - circC.sx, circC.ey - circC.sy), 1e-12)
                        let signedDist = (dx * (circC.sy - lineC.sy) - dy * (circC.sx - lineC.sx)) / len
                        let sign = signedDist < 0 ? -1.0 : 1.0
                        rows.append(signedDist - sign * r)
                    }
                case .midpoint:
                    rows.append(p1.0 - (cb.sx + cb.ex) * 0.5)
                    rows.append(p1.1 - (cb.sy + cb.ey) * 0.5)
                case .pointOnLine:
                    rows.append((bx * (p1.1 - cb.sy) - by * (p1.0 - cb.sx)) / bl)
                case .pointOnCircle:
                    rows.append(hypot(p1.0 - cb.sx, p1.1 - cb.sy) - bl)
                case .symmetry:
                    guard let axisID = link.axisEntityID,
                          let axisIdx = entities.firstIndex(where: { $0.id == axisID }) else { continue }
                    let axisC = entityCoords(axisIdx, in: x)
                    let adx = axisC.ex - axisC.sx, ady = axisC.ey - axisC.sy
                    let axisLen = max(hypot(adx, ady), 1e-12)
                    let midX = (p1.0 + p2.0) * 0.5, midY = (p1.1 + p2.1) * 0.5
                    rows.append((adx * (midY - axisC.sy) - ady * (midX - axisC.sx)) / axisLen)
                    let cdx = p2.0 - p1.0, cdy = p2.1 - p1.1
                    let connLen = max(hypot(cdx, cdy), 1e-12)
                    rows.append((adx * cdx + ady * cdy) / (axisLen * connLen))
                }
            }

            for dim in dimensions {
                guard let a = entities.firstIndex(where: { $0.id == dim.first.entityID }),
                      let b = entities.firstIndex(where: { $0.id == dim.second.entityID }) else { continue }
                let target = dim.value
                if let p1Pos = dim.first.point, let p2Pos = dim.second.point {
                    let p1 = pointPos(p1Pos, entity: a, in: x)
                    let p2 = pointPos(p2Pos, entity: b, in: x)
                    switch dim.kind {
                    case .distance:
                        rows.append(hypot(p1.0 - p2.0, p1.1 - p2.1) - target)
                    case .horizontal:
                        rows.append(sqrt((p1.0 - p2.0) * (p1.0 - p2.0) + 1e-18) - target)
                    case .vertical:
                        rows.append(sqrt((p1.1 - p2.1) * (p1.1 - p2.1) + 1e-18) - target)
                    case .angle:
                        break
                    }
                } else if let pPos = dim.first.point, dim.second.point == nil {
                    let p = pointPos(pPos, entity: a, in: x)
                    let l = entityCoords(b, in: x)
                    let dx = l.ex - l.sx, dy = l.ey - l.sy
                    let len = max(hypot(dx, dy), 1e-12)
                    let cross = dx * (p.1 - l.sy) - dy * (p.0 - l.sx)
                    rows.append(sqrt(cross * cross + 1e-18) / len - target)
                } else if dim.first.point == nil, let pPos = dim.second.point {
                    let l = entityCoords(a, in: x)
                    let p = pointPos(pPos, entity: b, in: x)
                    let dx = l.ex - l.sx, dy = l.ey - l.sy
                    let len = max(hypot(dx, dy), 1e-12)
                    let cross = dx * (p.1 - l.sy) - dy * (p.0 - l.sx)
                    rows.append(sqrt(cross * cross + 1e-18) / len - target)
                } else {
                    let ca = entityCoords(a, in: x)
                    let cb = entityCoords(b, in: x)
                    let adx = ca.ex - ca.sx, ady = ca.ey - ca.sy
                    let bdx = cb.ex - cb.sx, bdy = cb.ey - cb.sy
                    let al = max(hypot(adx, ady), 1e-12), bl = max(hypot(bdx, bdy), 1e-12)
                    if dim.kind == .angle {
                        let targetRad = target * Double.pi / 180.0
                        let angleA = atan2(ady, adx)
                        if a == b {
                            rows.append(atan2(sin(angleA - targetRad), cos(angleA - targetRad)))
                        } else {
                            let angleB = atan2(bdy, bdx)
                            rows.append(atan2(sin((angleB - angleA) - targetRad), cos((angleB - angleA) - targetRad)))
                        }
                    } else {
                        rows.append((adx * bdy - ady * bdx) / (al * bl))
                        let cross = bdx * (ca.sy - cb.sy) - bdy * (ca.sx - cb.sx)
                        rows.append(sqrt(cross * cross + 1e-18) / bl - target)
                    }
                }
            }

            return rows
        }

        let baseResiduals = unscaledResiduals(x0)
        let rowCount = baseResiduals.count
        if rowCount == 0 { return (freeCount, 0) }

        var columns = Array(repeating: Array(repeating: 0.0, count: rowCount), count: freeCount)
        for col in 0..<freeCount {
            let step = 1e-6 * max(1.0, abs(x0[col]))
            var up = x0, down = x0
            up[col] += step
            down[col] -= step
            let rUp = unscaledResiduals(up)
            let rDown = unscaledResiduals(down)
            guard rUp.count == rowCount, rDown.count == rowCount else { continue }
            for row in 0..<rowCount {
                columns[col][row] = (rUp[row] - rDown[row]) / (2.0 * step)
            }
        }

        let rank = matrixRankHouseholderQR(columns: columns, rowCount: rowCount, tolerance: tolerance)
        return (freeCount, rank)
    }

    private static func matrixRankHouseholderQR(columns inputColumns: [[Double]], rowCount: Int, tolerance: Double) -> Int {
        let colCount = inputColumns.count
        guard colCount > 0, rowCount > 0 else { return 0 }
        var cols = inputColumns
        var rank = 0
        let maxRank = min(rowCount, colCount)

        for k in 0..<maxRank {
            var bestCol = k
            var bestNormSq = 0.0
            for j in k..<colCount {
                var normSq = 0.0
                for i in k..<rowCount {
                    let v = cols[j][i]
                    normSq += v * v
                }
                if normSq > bestNormSq {
                    bestNormSq = normSq
                    bestCol = j
                }
            }
            guard sqrt(bestNormSq) > tolerance else { break }
            if bestCol != k {
                cols.swapAt(k, bestCol)
            }

            let alpha = cols[k][k] >= 0 ? -sqrt(bestNormSq) : sqrt(bestNormSq)
            var v = [Double](repeating: 0.0, count: rowCount - k)
            v[0] = cols[k][k] - alpha
            for i in 1..<(rowCount - k) {
                v[i] = cols[k][k + i]
            }
            let vNormSq = v.reduce(0.0) { $0 + $1 * $1 }
            if vNormSq > 1e-30 {
                for j in k..<colCount {
                    var dot = 0.0
                    for i in 0..<(rowCount - k) {
                        dot += v[i] * cols[j][k + i]
                    }
                    let scale = 2.0 * dot / vNormSq
                    for i in 0..<(rowCount - k) {
                        cols[j][k + i] -= scale * v[i]
                    }
                }
            }
            rank += 1
        }
        return rank
    }

    private static func solveLinear(_ matrix: [[Double]], _ vector: [Double]) -> [Double]? {
        var a = matrix, b = vector
        let count = b.count
        for column in 0..<count {
            guard let pivot = (column..<count).max(by: { abs(a[$0][column]) < abs(a[$1][column]) }), abs(a[pivot][column]) > 1e-20 else { return nil }
            if pivot != column { a.swapAt(pivot,column); b.swapAt(pivot,column) }
            let diagonal = a[column][column]
            for index in column..<count { a[column][index] /= diagonal }
            b[column] /= diagonal
            for row in 0..<count where row != column {
                let factor = a[row][column]
                for index in column..<count { a[row][index] -= factor*a[column][index] }
                b[row] -= factor*b[column]
            }
        }
        return b
    }
}
