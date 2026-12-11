import Foundation
import CoreGraphics

@main
struct FeatureHistoryTests {
    static func main() throws {
        func assertNear(_ a: Double, _ b: Double, tol: Double = 1e-6, _ msg: String = "") {
            precondition(abs(a - b) <= tol, "Expected \(b), got \(a): \(msg)")
        }
        func assertNearVec(_ a: CADPoint3D, _ b: CADPoint3D, tol: Double = 1e-6, _ msg: String = "") {
            assertNear(a.x, b.x, tol: tol, msg)
            assertNear(a.y, b.y, tol: tol, msg)
            assertNear(a.z, b.z, tol: tol, msg)
        }

        // 1. Legacy v1–v5 -> v6 migration & deterministic effectiveFeatures
        let rectID = UUID()
        let cutID = UUID()
        let addBossID = UUID()
        let addBossStepID = UUID()
        let addCutID = UUID()
        let addCutStepID = UUID()

        let v5JSON = """
        {
          "formatVersion": 5,
          "name": "历史兼容零件",
          "sketchPlane": "前视基准面",
          "entities": [
            { "id": "\(rectID.uuidString)", "tool": "矩形", "start": [0, 0], "end": [4, 4] }
          ],
          "extrusion": { "sourceEntityID": "\(rectID.uuidString)", "depth": 3 },
          "cutExtrusion": { "sourceEntityID": "\(cutID.uuidString)", "depth": 1 },
          "hole": {
            "support": {
              "origin": { "x": 0, "y": 0, "z": 3 },
              "u": { "x": 1, "y": 0, "z": 0 },
              "v": { "x": 0, "y": 1, "z": 0 },
              "normal": { "x": 0, "y": 0, "z": 1 }
            },
            "positions": [[2, 2]],
            "type": "直孔",
            "diameter": 0.4,
            "depth": 1.0,
            "throughAll": true,
            "reversed": true,
            "headDiameter": 0.8,
            "headDepth": 0.2,
            "countersinkAngle": 90.0
          },
          "additionalFeatures": [
            {
              "id": "\(addBossStepID.uuidString)",
              "extrusion": { "sourceEntityID": "\(addBossID.uuidString)", "depth": 2 },
              "isCut": false
            },
            {
              "id": "\(addCutStepID.uuidString)",
              "revolution": { "sourceEntityID": "\(addCutID.uuidString)", "axis": "竖直轴" },
              "isCut": true
            }
          ]
        }
        """
        let decodedV5 = try JSONDecoder().decode(CADDocument.self, from: Data(v5JSON.utf8))
        precondition(decodedV5.formatVersion == 5)
        let eff1 = decodedV5.effectiveFeatures
        let eff2 = decodedV5.effectiveFeatures
        precondition(eff1 == eff2, "effectiveFeatures must be deterministic across calls")
        precondition(eff1.count == 5)
        precondition(eff1[0].kind == .bossExtrude && eff1[0].extrusion?.sourceEntityID == rectID)
        precondition(eff1[1].kind == .cutExtrude && eff1[1].extrusion?.sourceEntityID == cutID)
        precondition(eff1[2].kind == .holeWizard && eff1[2].hole != nil)
        precondition(eff1[3].id == addBossStepID && eff1[3].kind == .bossExtrude)
        precondition(eff1[4].id == addCutStepID && eff1[4].kind == .cutRevolve && eff1[4].isCut)

        // Legacy v1..v4 decode checks
        for v in 1...4 {
            let minJSON = """
            {"formatVersion":\(v),"name":"v\(v)","sketchPlane":"上视基准面","entities":[]}
            """
            let doc = try JSONDecoder().decode(CADDocument.self, from: Data(minJSON.utf8))
            precondition(doc.formatVersion == v)
            precondition(doc.sketches.count == 1)
            precondition(doc.effectiveFeatures.isEmpty)
        }

        // 2. sanitizeLegacySupports() on skewed & near-vertical frames
        let skewedSupport = SketchSupport(
            origin: CADPoint3D(x: 1, y: 2, z: 3),
            u: CADPoint3D(x: 1.0, y: 0.25, z: 0.05),
            v: CADPoint3D(x: 0.0, y: 2.0, z: 0.01),
            normal: CADPoint3D(x: 1e-4, y: -1e-4, z: 1.5)
        )
        let skewedJSON = """
        {
          "formatVersion": 4,
          "name": "偏斜坐标系",
          "sketchPlane": "前视基准面",
          "sketchSupport": {
            "origin": { "x": 1, "y": 2, "z": 3 },
            "u": { "x": 1.0, "y": 0.25, "z": 0.05 },
            "v": { "x": 0.0, "y": 2.0, "z": 0.01 },
            "normal": { "x": 0.0001, "y": -0.0001, "z": 1.5 }
          },
          "storedSketches": [
            {
              "id": "\(UUID().uuidString)",
              "plane": "上视基准面",
              "entities": [],
              "support": {
                "origin": { "x": 0, "y": 0, "z": 5 },
                "u": { "x": 0, "y": 0, "z": 2 },
                "v": { "x": 0, "y": 1, "z": 0 },
                "normal": { "x": 0, "y": 0, "z": 2 }
              }
            }
          ],
          "entities": []
        }
        """
        let sanitizedDoc = try JSONDecoder().decode(CADDocument.self, from: Data(skewedJSON.utf8))
        let s1 = sanitizedDoc.sketchSupport!
        func len(_ p: CADPoint3D) -> Double { sqrt(p.x * p.x + p.y * p.y + p.z * p.z) }
        func dot(_ a: CADPoint3D, _ b: CADPoint3D) -> Double { a.x * b.x + a.y * b.y + a.z * b.z }
        assertNear(len(s1.u), 1.0, tol: 1e-9)
        assertNear(len(s1.v), 1.0, tol: 1e-9)
        assertNear(len(s1.normal), 1.0, tol: 1e-9)
        assertNear(dot(s1.u, s1.v), 0.0, tol: 1e-9)
        assertNear(dot(s1.u, s1.normal), 0.0, tol: 1e-9)
        assertNear(dot(s1.v, s1.normal), 0.0, tol: 1e-9)
        assertNearVec(s1.origin, skewedSupport.origin, tol: 1e-9)

        // Degenerate u parallel to normal fallback in storedSketches
        let s2 = sanitizedDoc.storedSketches![0].support!
        assertNear(len(s2.u), 1.0, tol: 1e-9)
        assertNear(len(s2.v), 1.0, tol: 1e-9)
        assertNear(len(s2.normal), 1.0, tol: 1e-9)
        assertNear(dot(s2.u, s2.v), 0.0, tol: 1e-9)
        assertNear(dot(s2.u, s2.normal), 0.0, tol: 1e-9)
        assertNear(dot(s2.v, s2.normal), 0.0, tol: 1e-9)

        // 3. FeatureStep interleaved ordering (Boss -> Hole -> Boss -> Pattern -> Cut), suppress/unsuppress, reorder guard
        let boss1SketchEntity = SketchEntity(tool: .rectangle, start: .zero, end: CGPoint(x: 4, y: 4))
        let boss2SketchEntity = SketchEntity(tool: .circle, start: CGPoint(x: 2, y: 2), end: CGPoint(x: 3, y: 2))
        let cutSketchEntity = SketchEntity(tool: .rectangle, start: CGPoint(x: 1, y: 1), end: CGPoint(x: 2, y: 2))

        let boss1StepID = UUID()
        let holeStepID = UUID()
        let boss2StepID = UUID()
        let patternStepID = UUID()
        let cutStepID = UUID()

        let boss1TopFaceRef = PersistentFaceRef(
            featureID: boss1StepID,
            role: .endCap,
            subIndex: 0,
            expectedNormal: CADPoint3D(x: 0, y: 0, z: 1),
            expectedCentroid: CADPoint3D(x: 2, y: 2, z: 3),
            expectedArea: 16.0
        )

        var doc = CADDocument()
        doc.sketchPlane = .top
        doc.entities = [boss1SketchEntity]
        doc.createSketch(
            on: .top,
            support: SketchSupport(
                origin: CADPoint3D(x: 0, y: 0, z: 3),
                u: CADPoint3D(x: 1, y: 0, z: 0),
                v: CADPoint3D(x: 0, y: 1, z: 0),
                normal: CADPoint3D(x: 0, y: 0, z: 1)
            ),
            supportRef: boss1TopFaceRef
        )
        doc.entities = [boss2SketchEntity]
        doc.createSketch(on: .top)
        doc.entities = [cutSketchEntity]

        var holeOnBoss1 = HoleFeature(
            support: SketchSupport.reference(.top),
            positions: [CGPoint(x: 1, y: 1)],
            type: .simple,
            diameter: 0.5,
            depth: 1.0,
            throughAll: false
        )
        holeOnBoss1.supportRef = boss1TopFaceRef

        let steps: [FeatureStep] = [
            FeatureStep(id: boss1StepID, name: "底座", kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: boss1SketchEntity.id, depth: 3)),
            FeatureStep(id: holeStepID, name: "孔", kind: .holeWizard, hole: holeOnBoss1),
            FeatureStep(id: boss2StepID, name: "凸台2", kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: boss2SketchEntity.id, depth: 2)),
            FeatureStep(id: patternStepID, name: "阵列", kind: .linearPattern, linearPattern: LinearPatternFeature(instanceCount: 2, spacing: 6, axis: .x)),
            FeatureStep(id: cutStepID, name: "切除", kind: .cutExtrude, extrusion: ExtrusionFeature(sourceEntityID: cutSketchEntity.id, depth: 1))
        ]
        doc.featureHistory = steps
        precondition(doc.formatVersion == 6)
        precondition(doc.effectiveFeatures == steps)

        // Sketch visibility automatically hides sketches referenced by featureHistory
        precondition(!doc.isSketchVisible(doc.sketches[0].id))
        precondition(!doc.isSketchVisible(doc.sketches[1].id))
        precondition(!doc.isSketchVisible(doc.sketches[2].id))

        // Dependency validation passes in original order
        precondition(FeatureHistoryOrdering.validateOrdering(steps, sketches: doc.sketches) == nil)
        precondition(FeatureHistoryOrdering.dependentStepIDs(of: boss1StepID, in: steps, sketches: doc.sketches) == [holeStepID, boss2StepID])

        // Reorder guard: cannot move boss2 (whose sketch references boss1TopFaceRef) before boss1 (index 0)
        let badReorder1 = FeatureHistoryOrdering.canReorder(steps, from: 2, to: 0, sketches: doc.sketches)
        if case .failure(.precedesSupportFeature(let stepID, let reqID)) = badReorder1 {
            precondition(stepID == boss2StepID && reqID == boss1StepID)
        } else {
            preconditionFailure("Expected reorder dependency guard failure for boss2 before boss1")
        }

        // Reorder guard: cannot move hole (whose supportRef references boss1TopFaceRef) before boss1
        let badReorder2 = FeatureHistoryOrdering.canReorder(steps, from: 1, to: 0, sketches: doc.sketches)
        if case .failure(.precedesSupportFeature(let stepID, let reqID)) = badReorder2 {
            precondition(stepID == holeStepID && reqID == boss1StepID)
        } else {
            preconditionFailure("Expected reorder dependency guard failure for hole before boss1")
        }

        // Valid reorder: move cut (no supportRef) to index 1 (after boss1)
        let goodReorder = FeatureHistoryOrdering.canReorder(steps, from: 4, to: 1, sketches: doc.sketches)
        if case .success(let reordered) = goodReorder {
            precondition(reordered[1].id == cutStepID)
        } else {
            preconditionFailure("Expected valid reorder to succeed")
        }

        // Suppress / unsuppress roundtrip
        doc.featureHistory?[2].isSuppressed = true
        let suppressedRoundtrip = try JSONDecoder().decode(CADDocument.self, from: JSONEncoder().encode(doc))
        precondition(suppressedRoundtrip.featureHistory?[2].isSuppressed == true)
        precondition(suppressedRoundtrip.effectiveFeatures[2].isSuppressed == true)

        // 4. PersistentFaceRef resolution (.resolved, .missing, .split, .nonPlanar, origin' & u' projection)
        let origSupport = SketchSupport(
            origin: CADPoint3D(x: 0, y: 0, z: 3),
            u: CADPoint3D(x: 1, y: 0, z: 0),
            v: CADPoint3D(x: 0, y: 1, z: 0),
            normal: CADPoint3D(x: 0, y: 0, z: 1)
        )
        // Depth changed from 3 to 7, descriptor origin sits off-axis at (1.5, -2.0, 7.0)
        let movedDescriptor = FaceDescriptorSnapshot(
            faceID: 4,
            featureID: boss1StepID,
            role: .endCap,
            subIndex: 0,
            splitCount: 1,
            isPlanar: true,
            origin: CADPoint3D(x: 1.5, y: -2.0, z: 7.0),
            u: CADPoint3D(x: 1, y: 0, z: 0),
            v: CADPoint3D(x: 0, y: 1, z: 0),
            normal: CADPoint3D(x: 0, y: 0, z: 1),
            centroid: CADPoint3D(x: 2, y: 2, z: 7.0),
            area: 16.0
        )
        switch resolveSketchSupport(ref: boss1TopFaceRef, originalSupport: origSupport, descriptors: [movedDescriptor]) {
        case .success(let updated):
            // origin' = n' * dot(n', faceOrigin) = (0, 0, 7) matching ViewportCamera.face(at:)
            assertNearVec(updated.origin, CADPoint3D(x: 0, y: 0, z: 7))
            assertNearVec(updated.u, CADPoint3D(x: 1, y: 0, z: 0))
            assertNearVec(updated.v, CADPoint3D(x: 0, y: 1, z: 0))
            assertNearVec(updated.normal, CADPoint3D(x: 0, y: 0, z: 1))
        case .failure(let err):
            preconditionFailure("Unexpected support resolution failure: \(err)")
        }

        // Tilted plane preserves orthogonal projection of original u and handedness
        let tiltAngle = Double.pi / 6
        let tiltedNormal = CADPoint3D(x: sin(tiltAngle), y: 0, z: cos(tiltAngle))
        let tiltedDescriptor = FaceDescriptorSnapshot(
            faceID: 5,
            featureID: boss1StepID,
            role: .endCap,
            subIndex: 0,
            splitCount: 1,
            isPlanar: true,
            origin: CADPoint3D(x: 0, y: 0, z: 5),
            u: CADPoint3D(x: 1, y: 0, z: 0),
            v: CADPoint3D(x: 0, y: 1, z: 0),
            normal: tiltedNormal,
            centroid: CADPoint3D(x: 0, y: 0, z: 5),
            area: 16.0
        )
        if case .success(let tilted) = resolveSketchSupport(ref: boss1TopFaceRef, originalSupport: origSupport, descriptors: [tiltedDescriptor]) {
            assertNear(dot(tilted.u, tilted.normal), 0.0, tol: 1e-12)
            assertNear(dot(tilted.v, tilted.normal), 0.0, tol: 1e-12)
            assertNear(dot(tilted.u, tilted.v), 0.0, tol: 1e-12)
            assertNearVec(tilted.u, CADPoint3D(x: cos(tiltAngle), y: 0, z: -sin(tiltAngle)), tol: 1e-9)
        } else {
            preconditionFailure("Expected tilted support to resolve")
        }

        // Missing face
        if case .failure(let status) = resolveSketchSupport(ref: boss1TopFaceRef, originalSupport: origSupport, descriptors: []) {
            if case .missing(let fid, _) = status {
                precondition(fid == boss1StepID)
                precondition(status.errorMessage != nil && !status.isResolved)
            } else {
                preconditionFailure("Expected .missing, got \(status)")
            }
        } else {
            preconditionFailure("Expected missing failure")
        }

        // Split face (splitCount > 1)
        var splitDescriptor = movedDescriptor
        splitDescriptor.splitCount = 2
        if case .failure(let status) = resolveSketchSupport(ref: boss1TopFaceRef, originalSupport: origSupport, descriptors: [splitDescriptor]) {
            if case .split(let fid, let count) = status {
                precondition(fid == boss1StepID && count == 2)
                precondition(status.errorMessage?.contains("2") == true)
            } else {
                preconditionFailure("Expected .split, got \(status)")
            }
        } else {
            preconditionFailure("Expected split failure")
        }

        // Non-planar face
        var nonPlanarDescriptor = movedDescriptor
        nonPlanarDescriptor.isPlanar = false
        if case .failure(let status) = resolveSketchSupport(ref: boss1TopFaceRef, originalSupport: origSupport, descriptors: [nonPlanarDescriptor]) {
            if case .nonPlanar(let fid) = status {
                precondition(fid == boss1StepID)
                precondition(status.errorMessage != nil)
            } else {
                preconditionFailure("Expected .nonPlanar, got \(status)")
            }
        } else {
            preconditionFailure("Expected nonPlanar failure")
        }

        // 5. SketchEntity.filletInfo and CADDocument.importedBodies JSON roundtrip + toExtrusionMesh()
        let line1ID = UUID()
        let line2ID = UUID()
        let filletArc = SketchEntity(
            tool: .arc,
            start: CGPoint(x: 0.5, y: 0.5),
            end: CGPoint(x: 0.5, y: 0),
            drivingSize: 0.5,
            arcSweepRadians: -Double.pi / 2,
            filletInfo: SketchFilletMetadata(
                firstLineID: line1ID,
                secondLineID: line2ID,
                cornerPoint: .zero,
                radius: 0.5
            )
        )
        let importedMesh = ImportedMeshData(
            positions: [0, 0, 0,  1, 0, 0,  0, 1, 0],
            normals: [0, 0, 1,  0, 0, 1,  0, 0, 1],
            indices: [0, 1, 2],
            edgeSegments: [0, 0, 0, 1, 0, 0,  1, 0, 0, 0, 1, 0,  0, 1, 0, 0, 0, 0],
            volume: 0.0
        )
        precondition(importedMesh.vertexCount == 3 && importedMesh.triangleCount == 1)
        assertNearVec(importedMesh.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0))
        assertNearVec(importedMesh.boundingBoxMax, CADPoint3D(x: 1, y: 1, z: 0))
        let extrusionMesh = importedMesh.toExtrusionMesh()
        precondition(extrusionMesh.triangles.count == 1 && extrusionMesh.edges.count == 3)
        precondition(extrusionMesh.triangles[0].faceID == nil)

        let importedBody = ImportedBody(
            name: "导入网格",
            sourceFormat: .stl,
            visible: true,
            brepData: nil,
            meshData: importedMesh,
            warnings: ["仅包含三角网格"]
        )
        doc.entities.append(filletArc)
        doc.importedBodies = [importedBody]

        let encodedV6 = try JSONEncoder().encode(doc)
        let decodedV6 = try JSONDecoder().decode(CADDocument.self, from: encodedV6)
        precondition(decodedV6 == doc)
        precondition(decodedV6.formatVersion == 6)
        precondition(decodedV6.entities.last?.filletInfo == filletArc.filletInfo)
        precondition(decodedV6.importedBodies == [importedBody])

        // 6. CJK-aware text bounding box & SketchPicking.hit on text entities
        let cjkText = SketchEntity(
            tool: .text,
            start: CGPoint(x: 2.0, y: 3.0),
            end: CGPoint(x: 2.0, y: 3.0),
            textContent: "测试中文草图标签",
            textSize: 0.5
        )
        let asciiText = SketchEntity(
            tool: .text,
            start: CGPoint(x: 2.0, y: 3.0),
            end: CGPoint(x: 2.0, y: 3.0),
            textContent: "iiii",
            textSize: 0.5
        )
        let cjkBounds = SketchTextLayout.boundingRect(for: cjkText)
        let asciiBounds = SketchTextLayout.boundingRect(for: asciiText)
        precondition(cjkBounds.width > asciiBounds.width * 2.0, "CJK string should measure significantly wider than narrow ASCII")
        precondition(cjkBounds.width >= 3.0, "8 CJK chars at height 0.5 should span at least ~3.0 units, got \(cjkBounds.width)")

        // Clicking near the far right end of the CJK text label must hit it!
        let rightHitCursor = CGPoint(x: cjkBounds.maxX - 0.15, y: cjkBounds.midY)
        let textHit = SketchPicking.hit(rightHitCursor, entities: [cjkText], tolerance: 0.05)
        precondition(textHit?.entityID == cjkText.id, "Expected SketchPicking.hit to hit anywhere on rendered CJK text")

        // Clicking outside the CJK text label must NOT hit it
        let missCursor = CGPoint(x: cjkBounds.maxX + 0.5, y: cjkBounds.midY)
        precondition(SketchPicking.hit(missCursor, entities: [cjkText], tolerance: 0.05) == nil)

        // 7. Cascading two-level PersistentFaceRef resolution & FeatureHistoryOrdering across pattern/cut
        do {
            let s0 = UUID(), s1 = UUID(), s2 = UUID(), s3 = UUID()
            let p0 = SketchEntity(tool: .rectangle, start: .zero, end: CGPoint(x: 4, y: 4))
            let p1 = SketchEntity(tool: .rectangle, start: CGPoint(x: 1, y: 1), end: CGPoint(x: 3, y: 3))
            let p2 = SketchEntity(tool: .circle, start: CGPoint(x: 2, y: 2), end: CGPoint(x: 2.5, y: 2))

            var cascadeDoc = CADDocument()
            cascadeDoc.sketchPlane = .top
            cascadeDoc.entities = [p0]
            let ref0 = PersistentFaceRef(
                featureID: s0, role: .endCap, subIndex: 0,
                expectedNormal: CADPoint3D(x: 0, y: 0, z: 1),
                expectedCentroid: CADPoint3D(x: 2, y: 2, z: 3),
                expectedArea: 16
            )
            cascadeDoc.createSketch(
                on: .top,
                support: SketchSupport(origin: CADPoint3D(x: 0, y: 0, z: 3), u: CADPoint3D(x: 1, y: 0, z: 0), v: CADPoint3D(x: 0, y: 1, z: 0), normal: CADPoint3D(x: 0, y: 0, z: 1)),
                supportRef: ref0
            )
            cascadeDoc.entities = [p1]
            let ref1 = PersistentFaceRef(
                featureID: s1, role: .endCap, subIndex: 0,
                expectedNormal: CADPoint3D(x: 0, y: 0, z: 1),
                expectedCentroid: CADPoint3D(x: 2, y: 2, z: 5),
                expectedArea: 4
            )
            cascadeDoc.createSketch(
                on: .top,
                support: SketchSupport(origin: CADPoint3D(x: 0, y: 0, z: 5), u: CADPoint3D(x: 1, y: 0, z: 0), v: CADPoint3D(x: 0, y: 1, z: 0), normal: CADPoint3D(x: 0, y: 0, z: 1)),
                supportRef: ref1
            )
            cascadeDoc.entities = [p2]
            let cascadeSteps: [FeatureStep] = [
                FeatureStep(id: s0, kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: p0.id, depth: 3)),
                FeatureStep(id: s1, kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: p1.id, depth: 2)),
                FeatureStep(id: s2, kind: .bossExtrude, extrusion: ExtrusionFeature(sourceEntityID: p2.id, depth: 1)),
                FeatureStep(id: s3, kind: .linearPattern, linearPattern: LinearPatternFeature(instanceCount: 2, spacing: 6, axis: .x))
            ]
            precondition(FeatureHistoryOrdering.validateOrdering(cascadeSteps, sketches: cascadeDoc.sketches) == nil)
            precondition(FeatureHistoryOrdering.dependentStepIDs(of: s1, in: cascadeSteps, sketches: cascadeDoc.sketches) == [s2])
            if case .failure(.precedesSupportFeature(let sid, let reqID)) = FeatureHistoryOrdering.canReorder(cascadeSteps, from: 2, to: 1, sketches: cascadeDoc.sketches) {
                precondition(sid == s2 && reqID == s1)
            } else {
                preconditionFailure("Expected s2 before s1 reorder failure")
            }
        }

        print("FeatureHistory, PersistentFaceRef, v6 migration, ImportedBody & CJK text picking tests passed")
    }
}
