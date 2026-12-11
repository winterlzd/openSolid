import Foundation
import CoreGraphics

@main
struct SketchFilletTests {
    static func main() throws {
        func near(_ a: CGPoint, _ b: CGPoint, tol: CGFloat = 1e-8) {
            precondition(hypot(a.x - b.x, a.y - b.y) < tol, "Expected \(b), got \(a)")
        }
        func nearVal(_ a: Double, _ b: Double, tol: Double = 1e-8) {
            precondition(abs(a - b) < tol, "Expected \(b), got \(a)")
        }

        // 1. Non-horizontal second line (second.end.y != second.start.y) regression
        do {
            let l1 = SketchEntity(tool: .line, start: CGPoint(x: 1, y: 2), end: CGPoint(x: 6, y: 2))
            let l2 = SketchEntity(tool: .line, start: CGPoint(x: 1, y: 2), end: CGPoint(x: 3, y: 6))
            let (t1, t2, arc) = SketchCornerGeometry.create(
                first: l1, second: l2, corner: CGPoint(x: 1, y: 2), size: 0.5, fillet: true
            )!
            nearVal(Double(arc.arcRadius), 0.5)
            near(t1.start, arc.end)
            near(t2.start, arc.arcEndPoint)
            // Tangent orthogonality at both contact points
            let dir1 = CGPoint(x: t1.end.x - t1.start.x, y: t1.end.y - t1.start.y)
            let rad1 = CGPoint(x: arc.end.x - arc.start.x, y: arc.end.y - arc.start.y)
            nearVal(Double(dir1.x * rad1.x + dir1.y * rad1.y), 0, tol: 1e-7)
            let dir2 = CGPoint(x: t2.end.x - t2.start.x, y: t2.end.y - t2.start.y)
            let rad2 = CGPoint(x: arc.arcEndPoint.x - arc.start.x, y: arc.arcEndPoint.y - arc.start.y)
            nearVal(Double(dir2.x * rad2.x + dir2.y * rad2.y), 0, tol: 1e-7)

            // Reversed non-horizontal second line
            let l2Rev = SketchEntity(tool: .line, start: CGPoint(x: 3, y: 6), end: CGPoint(x: 1, y: 2))
            let (_, t2Rev, arcRev) = SketchCornerGeometry.create(
                first: l1, second: l2Rev, corner: CGPoint(x: 1, y: 2), size: 0.5, fillet: true
            )!
            near(t2Rev.end, arcRev.arcEndPoint)
            near(t2Rev.start, CGPoint(x: 3, y: 6))

            // Chamfer on non-horizontal lines
            let (c1, c2, chamfer) = SketchCornerGeometry.create(
                first: l1, second: l2, corner: CGPoint(x: 1, y: 2), size: 0.5, fillet: false
            )!
            near(c1.start, chamfer.start)
            near(c2.start, chamfer.end)
            nearVal(Double(hypot(c1.start.x - 1, c1.start.y - 2)), 0.5)
            nearVal(Double(hypot(c2.start.x - 1, c2.start.y - 2)), 0.5)
        }

        // 2. T-junction and X-crossing disambiguation via hints
        do {
            let horiz = SketchEntity(tool: .line, start: CGPoint(x: -2, y: 0), end: CGPoint(x: 6, y: 0))
            let vert = SketchEntity(tool: .line, start: CGPoint(x: 0, y: -1.5), end: CGPoint(x: 0, y: 5))
            let corner = CGPoint.zero

            // Hint selects shorter left ray (-2, 0) and shorter bottom ray (0, -1.5)
            let (tH, tV, arc) = SketchCornerGeometry.create(
                first: horiz, second: vert, corner: corner, size: 1.0, fillet: true,
                firstHint: CGPoint(x: -1, y: 0), secondHint: CGPoint(x: 0, y: -1)
            )!
            near(tH.start, CGPoint(x: -2, y: 0))
            near(tH.end, CGPoint(x: -1, y: 0))
            near(tV.start, CGPoint(x: 0, y: -1.5))
            near(tV.end, CGPoint(x: 0, y: -1))
            near(arc.start, CGPoint(x: -1, y: -1))

            // Oversized against chosen shorter ray (-1.5) must fail even though longer rays are 6 and 5
            precondition(SketchCornerGeometry.create(
                first: horiz, second: vert, corner: corner, size: 1.6, fillet: true,
                firstHint: CGPoint(x: -1, y: 0), secondHint: CGPoint(x: 0, y: -1)
            ) == nil)

            // Nil or perpendicular/equidistant hints fall back to longer rays (6,0) and (0,5)
            let (fH, fV, _) = SketchCornerGeometry.create(
                first: horiz, second: vert, corner: corner, size: 2.0, fillet: true,
                firstHint: CGPoint(x: 0, y: 3), secondHint: nil
            )!
            near(fH.start, CGPoint(x: 2, y: 0))
            near(fH.end, CGPoint(x: 6, y: 0))
            near(fV.start, CGPoint(x: 0, y: 2))
            near(fV.end, CGPoint(x: 0, y: 5))
        }

        // 3. Parallel / collinear / degenerate rejection
        do {
            let a = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 4, y: 0))
            let collinear = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 0), end: CGPoint(x: 8, y: 0))
            let parallel = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 1), end: CGPoint(x: 4, y: 1))
            let perp = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 0, y: 4))
            precondition(SketchCornerGeometry.create(first: a, second: collinear, corner: CGPoint(x: 4, y: 0), size: 0.5, fillet: true) == nil)
            precondition(SketchCornerGeometry.create(first: a, second: parallel, corner: .zero, size: 0.5, fillet: true) == nil)
            precondition(SketchCornerGeometry.create(first: a, second: perp, corner: .zero, size: 0, fillet: true) == nil)
            precondition(SketchCornerGeometry.create(first: a, second: perp, corner: .zero, size: -1, fillet: true) == nil)
            precondition(SketchCornerGeometry.create(first: a, second: perp, corner: .zero, size: .infinity, fillet: true) == nil)
            precondition(SketchCornerGeometry.create(first: a, second: perp, corner: .zero, size: 4, fillet: true) == nil)
        }

        // 4. Constraint conflict validation: corner coincident consumption vs far-end preservation vs rejection
        do {
            var l0 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 10, y: 0), relations: [.horizontal])
            var l1 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 0), end: CGPoint(x: 10, y: 10), relations: [.vertical])
            let l2 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 10), end: CGPoint(x: 0, y: 10), relations: [.horizontal])
            let l3 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 10), end: CGPoint(x: 0, y: 0), relations: [.vertical])

            let origL0 = l0
            let origL1 = l1

            let c01 = SketchLink(kind: .coincident,
                                 first: SketchPointReference(entityID: l0.id, position: .end),
                                 second: SketchPointReference(entityID: l1.id, position: .start))
            let c12 = SketchLink(kind: .coincident,
                                 first: SketchPointReference(entityID: l1.id, position: .end),
                                 second: SketchPointReference(entityID: l2.id, position: .start))
            let c23 = SketchLink(kind: .coincident,
                                 first: SketchPointReference(entityID: l2.id, position: .end),
                                 second: SketchPointReference(entityID: l3.id, position: .start))
            let c30 = SketchLink(kind: .coincident,
                                 first: SketchPointReference(entityID: l3.id, position: .end),
                                 second: SketchPointReference(entityID: l0.id, position: .start))

            var links = [c01, c12, c23, c30]
            var entities = [l0, l1, l2, l3]

            let v1 = SketchCornerGeometry.validateCornerConstraints(
                first: l0, second: l1, corner: CGPoint(x: 10, y: 0),
                entities: entities, links: links, dimensions: []
            )
            precondition(v1.isAllowed && v1.consumedLinkIDs == [c01.id])

            // Consume c01, trim l0 & l1, add arc1, then fillet second corner (l1, l2)
            links.removeAll { v1.consumedLinkIDs.contains($0.id) }
            let (t0, t1a, arc1) = SketchCornerGeometry.create(first: l0, second: l1, corner: CGPoint(x: 10, y: 0), size: 1, fillet: true)!
            l0 = t0; l1 = t1a
            entities = [l0, l1, l2, l3, arc1]

            let v2 = SketchCornerGeometry.validateCornerConstraints(
                first: l1, second: l2, corner: CGPoint(x: 10, y: 10),
                entities: entities, links: links, dimensions: []
            )
            precondition(v2.isAllowed && v2.consumedLinkIDs == [c12.id])

            // 3-way junction coincident must be rejected
            let extra = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 0), end: CGPoint(x: 15, y: -5))
            let extraLink = SketchLink(kind: .coincident,
                                       first: SketchPointReference(entityID: origL1.id, position: .start),
                                       second: SketchPointReference(entityID: extra.id, position: .start))
            let v3way = SketchCornerGeometry.validateCornerConstraints(
                first: origL0,
                second: origL1,
                corner: CGPoint(x: 10, y: 0),
                entities: [origL0, origL1, extra],
                links: [c01, extraLink],
                dimensions: []
            )
            precondition(!v3way.isAllowed)

            // Non-trimmable conflict checks
            var fixedL0 = l0; fixedL0.relations = [.fixed]
            let vFixed = SketchCornerGeometry.validateCornerConstraints(
                first: fixedL0, second: l2, corner: .zero, entities: [fixedL0, l2], links: [], dimensions: []
            )
            precondition(vFixed.conflict == .fixedNeighbor(fixedL0.id))

            var sizedL0 = l0; sizedL0.drivingSize = 10
            let vSized = SketchCornerGeometry.validateCornerConstraints(
                first: sizedL0, second: l2, corner: .zero, entities: [sizedL0, l2], links: [], dimensions: []
            )
            precondition(vSized.conflict == .drivingSize(sizedL0.id))

            let dim = SketchDimensionConstraint(
                first: SketchDimensionReference(entityID: l0.id, point: .start),
                second: SketchDimensionReference(entityID: l0.id, point: .end),
                kind: .distance, value: 9
            )
            let vDim = SketchCornerGeometry.validateCornerConstraints(
                first: l0, second: l2, corner: .zero, entities: [l0, l2], links: [], dimensions: [dim]
            )
            precondition(vDim.conflict == .dimensionConstraint(dim.id))

            let tangentArc = SketchArcGeometry.tangent(from: l3, atEnd: true, to: CGPoint(x: 2, y: -2))!
            let vTan = SketchCornerGeometry.validateCornerConstraints(
                first: l2, second: l3, corner: CGPoint(x: 0, y: 10), entities: [l2, l3, tangentArc], links: [], dimensions: []
            )
            precondition(vTan.conflict == .tangentAttachmentDependency(l3.id))

            for linkKind in [SketchLink.Kind.parallel, .perpendicular, .equal, .collinear, .midpoint, .pointOnLine] {
                let badLink = SketchLink(
                    kind: linkKind,
                    first: SketchPointReference(entityID: l0.id, position: .start),
                    second: SketchPointReference(entityID: l2.id, position: .start)
                )
                let vLink = SketchCornerGeometry.validateCornerConstraints(
                    first: l0, second: l2, corner: .zero, entities: [l0, l2], links: [badLink], dimensions: []
                )
                precondition(vLink.conflict == .conflictingLink(badLink.id, linkKind))
            }

            let symLink = SketchLink(
                kind: .symmetry,
                first: SketchPointReference(entityID: l2.id, position: .start),
                second: SketchPointReference(entityID: l3.id, position: .start),
                axisEntityID: l0.id
            )
            let vSym = SketchCornerGeometry.validateCornerConstraints(
                first: l0, second: l1, corner: CGPoint(x: 10, y: 0),
                entities: [l0, l1, l2, l3], links: [symLink], dimensions: []
            )
            precondition(vSym.conflict == .conflictingLink(symLink.id, .symmetry))
        }

        // 5. SketchFilletMetadata & updateFilletRadius (moved lines + multi-fillet safety)
        do {
            let l0 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 10, y: 0))
            let l1 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 0), end: CGPoint(x: 10, y: 10))
            let l2 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 10), end: CGPoint(x: 0, y: 10))

            let (t0, t1, arc1) = SketchCornerGeometry.create(first: l0, second: l1, corner: CGPoint(x: 10, y: 0), size: 1.0, fillet: true)!
            let meta1 = SketchFilletMetadata(firstLineID: l0.id, secondLineID: l1.id, cornerPoint: CGPoint(x: 10, y: 0), radius: 1.0)
            let decodedMeta = try JSONDecoder().decode(SketchFilletMetadata.self, from: JSONEncoder().encode(meta1))
            precondition(decodedMeta == meta1)

            // Add second fillet at (10, 10) on l1 and l2 with radius 2.0
            let (t1Both, t2, arc2) = SketchCornerGeometry.create(first: t1, second: l2, corner: CGPoint(x: 10, y: 10), size: 2.0, fillet: true)!
            let list = [t0, t1Both, t2, arc1, arc2]

            // Increase fillet1 radius from 1.0 -> 3.0 (remaining on l1 is 8.0, so 3.0 is valid)
            let (updated1, updatedMeta1) = SketchCornerGeometry.updateFilletRadius(
                arcID: arc1.id, newRadius: 3.0, filletInfo: meta1, in: list
            )!
            near(updated1[0].end, CGPoint(x: 7, y: 0))
            near(updated1[1].start, CGPoint(x: 10, y: 3))
            near(updated1[1].end, CGPoint(x: 10, y: 8)) // second fillet endpoint untouched!
            nearVal(Double(updated1[3].arcRadius), 3.0)
            precondition(updated1[3].drivingSize == 3.0)
            nearVal(updatedMeta1.radius, 3.0)

            // Increasing fillet1 radius to 8.0 or 8.5 must fail (would collide with fillet2 at y = 8)
            precondition(SketchCornerGeometry.updateFilletRadius(
                arcID: arc1.id, newRadius: 8.0, filletInfo: updatedMeta1, in: updated1
            ) == nil)
            precondition(SketchCornerGeometry.updateFilletRadius(
                arcID: arc1.id, newRadius: 8.5, filletInfo: updatedMeta1, in: updated1
            ) == nil)

            // Move l1 horizontally to x = 12 and verify dynamic intersection recomputation
            var movedList = updated1
            movedList[1].start.x = 12
            movedList[1].end.x = 12
            let (movedUpdated, movedMeta) = SketchCornerGeometry.updateFilletRadius(
                arcID: arc1.id, newRadius: 1.5, filletInfo: updatedMeta1, in: movedList
            )!
            near(movedMeta.cornerPoint, CGPoint(x: 12, y: 0))
            near(movedUpdated[0].end, CGPoint(x: 10.5, y: 0))
            near(movedUpdated[1].start, CGPoint(x: 12, y: 1.5))
            nearVal(Double(movedUpdated[3].arcRadius), 1.5)
        }

        // 6. SketchProfileLoop: closed filleted contours, inner holes & diagnostics
        do {
            // Closed 4-line + 4-arc filleted rectangle
            var l0 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 10, y: 0))
            var l1 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 0), end: CGPoint(x: 10, y: 10))
            var l2 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 10), end: CGPoint(x: 0, y: 10))
            var l3 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 10), end: CGPoint(x: 0, y: 0))

            let (a0, a1, arc01) = SketchCornerGeometry.create(first: l0, second: l1, corner: CGPoint(x: 10, y: 0), size: 1, fillet: true)!
            l0 = a0; l1 = a1
            let (b1, b2, arc12) = SketchCornerGeometry.create(first: l1, second: l2, corner: CGPoint(x: 10, y: 10), size: 1, fillet: true)!
            l1 = b1; l2 = b2
            let (c2, c3, arc23) = SketchCornerGeometry.create(first: l2, second: l3, corner: CGPoint(x: 0, y: 10), size: 1, fillet: true)!
            l2 = c2; l3 = c3
            let (d3, d0, arc30) = SketchCornerGeometry.create(first: l3, second: l0, corner: CGPoint(x: 0, y: 0), size: 1, fillet: true)!
            l3 = d3; l0 = d0

            let outerEntities = [l0, arc01, l1, arc12, l2, arc23, l3, arc30]
            let contourRes = SketchLoopValidator.contour(seedEntityID: l0.id, in: outerEntities)
            guard case .success(let contour) = contourRes else {
                fatalError("Expected valid filleted closed contour, got \(contourRes)")
            }
            precondition(contour.outerLoop.count == 8)
            precondition(contour.innerLoops.isEmpty)
            precondition(contour.entityIDs == Set(outerEntities.map(\.id)))

            // Add nested inner holes: circle, rectangle, polygon, slot, and line+arc loop + an outside circle
            let innerCircle = SketchEntity(tool: .circle, start: CGPoint(x: 3, y: 3), end: CGPoint(x: 3.5, y: 3))
            let innerRect = SketchEntity(tool: .rectangle, start: CGPoint(x: 6, y: 2), end: CGPoint(x: 8, y: 4))
            let innerSlot = SketchSlotGeometry.create(CGPoint(x: 3, y: 7), CGPoint(x: 5, y: 7), widthPoint: CGPoint(x: 3, y: 7.4), method: .straight)!
            let holeL1 = SketchEntity(tool: .line, start: CGPoint(x: 6.5, y: 6.5), end: CGPoint(x: 8.5, y: 6.5))
            let holeL2 = SketchEntity(tool: .line, start: CGPoint(x: 8.5, y: 6.5), end: CGPoint(x: 7.5, y: 8.5))
            let holeL3 = SketchEntity(tool: .line, start: CGPoint(x: 7.5, y: 8.5), end: CGPoint(x: 6.5, y: 6.5))
            let outsideCircle = SketchEntity(tool: .circle, start: CGPoint(x: 20, y: 20), end: CGPoint(x: 21, y: 20))

            let withHoles = outerEntities + [innerCircle, innerRect, innerSlot, holeL1, holeL2, holeL3, outsideCircle]
            let holedRes = SketchLoopValidator.contour(seedEntityID: arc01.id, in: withHoles)
            guard case .success(let holedContour) = holedRes else {
                fatalError("Expected valid contour with holes, got \(holedRes)")
            }
            precondition(holedContour.innerLoops.count == 4)
            precondition(!holedContour.entityIDs.contains(outsideCircle.id))

            // D-shape (1 line + 1 arc)
            let dLine = SketchEntity(tool: .line, start: CGPoint(x: 0, y: -2), end: CGPoint(x: 0, y: 2))
            let dArc = SketchEntity(tool: .arc, start: .zero, end: CGPoint(x: 0, y: 2), arcSweepRadians: -.pi)
            if case .success(let dContour) = SketchLoopValidator.contour(seedEntityID: dLine.id, in: [dLine, dArc]) {
                precondition(dContour.outerLoop.count == 2)
            } else {
                fatalError("Expected valid D-shape contour")
            }

            // Open loop diagnostic (gap = 0.25)
            let open1 = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 4, y: 0))
            let open2 = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 0), end: CGPoint(x: 4, y: 4))
            let open3 = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 4), end: CGPoint(x: 0, y: 0.25))
            let openRes = SketchLoopValidator.contour(seedEntityID: open1.id, in: [open1, open2, open3])
            guard case .failure(.openLoop(let gap)) = openRes else {
                fatalError("Expected openLoop, got \(openRes)")
            }
            precondition(abs(gap - 0.25) < 1e-8)
            precondition(SketchLoopDiagnostic.openLoop(gap: gap).errorDescription == "轮廓未闭合（端点存在间隙）")

            // Zero-length edge
            let zeroLine = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 0), end: CGPoint(x: 4, y: 0))
            let zeroRes = SketchLoopValidator.contour(seedEntityID: open1.id, in: [open1, zeroLine])
            precondition(zeroRes == .failure(.zeroLengthEdge(zeroLine.id)))

            // Branched junction (degree > 2)
            let branch = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 0), end: CGPoint(x: 6, y: 0))
            let tri3 = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 4), end: .zero)
            let branchRes = SketchLoopValidator.contour(seedEntityID: open1.id, in: [open1, open2, tri3, branch])
            precondition(branchRes == .failure(.branchedJunction))
            precondition(SketchLoopDiagnostic.branchedJunction.errorDescription == "轮廓存在分叉线段，无法构成单一闭合轮廓。")

            // Self-intersection (bowtie)
            let bow1 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 4, y: 4))
            let bow2 = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 4), end: CGPoint(x: 4, y: 0))
            let bow3 = SketchEntity(tool: .line, start: CGPoint(x: 4, y: 0), end: CGPoint(x: 0, y: 4))
            let bow4 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 4), end: CGPoint(x: 0, y: 0))
            let bowRes = SketchLoopValidator.contour(seedEntityID: bow1.id, in: [bow1, bow2, bow3, bow4])
            precondition(bowRes == .failure(.selfIntersecting))
            precondition(SketchLoopDiagnostic.selfIntersecting.errorDescription == "轮廓存在自交，无法生成实体。")

            // Line-arc self-intersection
            let la1 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 2, y: 0))
            let la2 = SketchEntity(tool: .line, start: CGPoint(x: 2, y: 0), end: CGPoint(x: 0, y: 1))
            let la3 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 1), end: CGPoint(x: -1, y: 0))
            let laArc = SketchEntity(tool: .arc, start: CGPoint(x: -0.5, y: 1.5), end: CGPoint(x: -1, y: 0), arcSweepRadians: .pi * 0.9)
            // Connect arc back to (0, 0) via line crossing la2
            let la4 = SketchEntity(tool: .line, start: laArc.arcEndPoint, end: CGPoint(x: 0, y: 0))
            let laRes = SketchLoopValidator.contour(seedEntityID: la1.id, in: [la1, la2, la3, laArc, la4])
            precondition(laRes == .failure(.selfIntersecting))
        }

        // 7. Acute (30°), obtuse (150°), tiny segments (1e-4), non-orthogonal X-crossing, sequential 30°/150° collision & near-180° tangency
        do {
            // Acute 30° & Obtuse 150° fillets + sequential radius collision on shared line
            let c30 = cos(30.0 * .pi / 180.0), s30 = sin(30.0 * .pi / 180.0)
            let l1 = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 10, y: 0))
            let l2 = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 10 * c30, y: 10 * s30))
            let l3 = SketchEntity(tool: .line, start: CGPoint(x: 10, y: 0), end: CGPoint(x: 10 + 10 * c30, y: 10 * s30))

            let (t1a, t2, arc30) = SketchCornerGeometry.create(first: l1, second: l2, corner: .zero, size: 1.0, fillet: true)!
            nearVal(Double(arc30.arcRadius), 1.0)
            nearVal(abs(arc30.arcSweep), 150.0 * .pi / 180.0, tol: 1e-6)
            near(t1a.start, arc30.end)
            near(t2.start, arc30.arcEndPoint)

            let meta1 = SketchFilletMetadata(firstLineID: l1.id, secondLineID: l2.id, cornerPoint: .zero, radius: 1.0)
            let (t1b, t3, arc150) = SketchCornerGeometry.create(first: t1a, second: l3, corner: CGPoint(x: 10, y: 0), size: 2.0, fillet: true)!
            nearVal(Double(arc150.arcRadius), 2.0)
            nearVal(abs(arc150.arcSweep), 30.0 * .pi / 180.0, tol: 1e-6)
            near(t1b.end, arc150.end)
            near(t3.start, arc150.arcEndPoint)

            let ents = [t1b, t2, t3, arc30, arc150]
            precondition(SketchCornerGeometry.updateFilletRadius(arcID: arc30.id, newRadius: 2.5, filletInfo: meta1, in: ents) != nil)
            precondition(SketchCornerGeometry.updateFilletRadius(arcID: arc30.id, newRadius: 2.6, filletInfo: meta1, in: ents) == nil)

            // Non-orthogonal (30°) X-crossing: trim length = 1.0 / tan(15°) = 3.732 > shorter ray 2.0 -> must reject
            let x1 = SketchEntity(tool: .line, start: CGPoint(x: -2, y: 0), end: CGPoint(x: 10, y: 0))
            let x2 = SketchEntity(tool: .line, start: CGPoint(x: -2 * c30, y: -2 * s30), end: CGPoint(x: 10 * c30, y: 10 * s30))
            precondition(SketchCornerGeometry.create(
                first: x1, second: x2, corner: .zero, size: 1.0, fillet: true,
                firstHint: CGPoint(x: -1, y: 0), secondHint: CGPoint(x: -c30, y: -s30)
            ) == nil)
            precondition(SketchCornerGeometry.create(
                first: x1, second: x2, corner: .zero, size: 1.0, fillet: true,
                firstHint: CGPoint(x: -1, y: 0), secondHint: CGPoint(x: 2 * c30, y: 2 * s30)
            ) != nil)

            // Tiny 1e-4 segments with r=2e-5 form a valid closed contour
            let s = 1e-4
            let tl0 = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: s, y: 0))
            let tl1 = SketchEntity(tool: .line, start: CGPoint(x: s, y: 0), end: CGPoint(x: s, y: s))
            let tl2 = SketchEntity(tool: .line, start: CGPoint(x: s, y: s), end: CGPoint(x: 0, y: s))
            let tl3 = SketchEntity(tool: .line, start: CGPoint(x: 0, y: s), end: .zero)
            let (ta0, ta1, tarc) = SketchCornerGeometry.create(first: tl0, second: tl1, corner: CGPoint(x: s, y: 0), size: 2e-5, fillet: true)!
            if case .success(let tinyContour) = SketchLoopValidator.contour(seedEntityID: ta0.id, in: [ta0, tarc, ta1, tl2, tl3]) {
                precondition(tinyContour.outerLoop.count == 5)
            } else {
                fatalError("Expected valid 1e-4 filleted closed contour")
            }

            // Near-180° (179.99°): accepted corner must preserve exact tangent orthogonality & radius without dot clamping distortion
            let nearRad = 0.01 * .pi / 180.0
            let nl1 = SketchEntity(tool: .line, start: CGPoint(x: -10, y: 0), end: .zero)
            let nl2 = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 10 * cos(nearRad), y: 10 * sin(nearRad)))
            if let (nt1, nt2, narc) = SketchCornerGeometry.create(first: nl1, second: nl2, corner: .zero, size: 1.0, fillet: true) {
                let d1 = CGPoint(x: nt1.end.x - nt1.start.x, y: nt1.end.y - nt1.start.y)
                let r1 = CGPoint(x: narc.end.x - narc.start.x, y: narc.end.y - narc.start.y)
                let cosErr1 = Double(d1.x * r1.x + d1.y * r1.y) / (Double(hypot(d1.x, d1.y)) * Double(hypot(r1.x, r1.y)))
                nearVal(cosErr1, 0, tol: 1e-7)
                let d2 = CGPoint(x: nt2.end.x - nt2.start.x, y: nt2.end.y - nt2.start.y)
                let r2 = CGPoint(x: narc.arcEndPoint.x - narc.start.x, y: narc.arcEndPoint.y - narc.start.y)
                let cosErr2 = Double(d2.x * r2.x + d2.y * r2.y) / (Double(hypot(d2.x, d2.y)) * Double(hypot(r2.x, r2.y)))
                nearVal(cosErr2, 0, tol: 1e-7)
                nearVal(Double(narc.arcRadius), 1.0, tol: 1e-7)
            }
        }

        print("Sketch fillet & closed profile loop tests passed")
    }
}
