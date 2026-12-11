import AppKit
import CoreGraphics
import Foundation
import simd

@main
struct ViewportProjectionTests {
    @MainActor static func main() {
        let camera=ViewportCamera()
        let size=CGSize(width:1200,height:700)
        for plane in ReferencePlane.allCases {
            camera.align(to:plane)
            camera.pan(by:CGPoint(x:24,y:-17))
            camera.zoom(by:1.4)
            camera.beginOrbit(at:CGPoint(x:370,y:290),in:size)
            camera.orbit(by:CGPoint(x:22,y:18))
            let transform=camera.sketchTransform(plane:plane,support:nil,in:size)
            let scale=min(size.width,size.height)*0.39*camera.zoom
            let center=CGPoint(x:size.width/2+camera.pan.x,y:size.height/2+camera.pan.y)
            let local=CGPoint(x:0.37,y:-0.21)
            let virtual=CGPoint(x:center.x+local.x*scale,y:center.y-local.y*scale)
            let world: SIMD3<Float>
            switch plane {
            case .front: world=SIMD3(Float(local.x),0,Float(local.y))
            case .top: world=SIMD3(Float(local.x),Float(local.y),0)
            case .right: world=SIMD3(0,Float(local.x),Float(local.y))
            }
            let actual=camera.project(world,in:size),mapped=virtual.applying(transform)
            precondition(hypot(mapped.x-actual.x,mapped.y-actual.y)<0.001)
            let restored=mapped.applying(transform.inverted())
            precondition(hypot(restored.x-virtual.x,restored.y-virtual.y)<1e-7)
        }
        camera.reset()
        for plane in ReferencePlane.allCases {
            for point in camera.corners(of:plane,in:size) {
                precondition(point.x>0 && point.x<size.width && point.y>0 && point.y<size.height)
            }
        }
        let a=CADPoint3D(x:-1,y:0,z:-1),b=CADPoint3D(x:1,y:0,z:-1)
        let c=CADPoint3D(x:1,y:0,z:1),d=CADPoint3D(x:-1,y:0,z:1)
        let mesh=ExtrusionMesh(triangles:[CADTriangle(a:a,b:b,c:c),CADTriangle(a:a,b:c,c:d)],edges:[(a,b),(b,c),(c,d),(d,a)],volume:0)
        camera.align(to:.front)
        let face=camera.face(at:camera.project(SIMD3<Float>(0.2,0,0.3),in:size),in:size,mesh:mesh)!
        precondition(abs(face.normal.y-1)<1e-6 && abs(face.origin.y)<1e-6)
        precondition(camera.face(at:CGPoint(x:5,y:5),in:size,mesh:mesh) == nil)
        camera.align(to:.top)
        let top=[CADPoint3D(x:-1,y:-1,z:1),CADPoint3D(x:1,y:-1,z:1),CADPoint3D(x:1,y:1,z:1),CADPoint3D(x:-1,y:1,z:1)]
        let cover=ExtrusionMesh(triangles:[CADTriangle(a:top[0],b:top[1],c:top[2]),CADTriangle(a:top[0],b:top[2],c:top[3])],edges:[],volume:0)
        let center=camera.project(SIMD3<Float>(0,0,0),in:size)
        precondition(!camera.isVisible(SIMD3<Float>(0,0,0),at:center,in:size,mesh:cover))
        precondition(camera.isVisible(SIMD3<Float>(0,0,1),at:center,in:size,mesh:cover))
        precondition(camera.isVisible(SIMD3<Float>(0,0,2),at:center,in:size,mesh:cover))
        precondition(camera.isVisible(SIMD3<Float>(0,0,0),at:center,in:size,mesh:nil))
        camera.align(to:face)
        let t=camera.sketchTransform(plane:.front,support:face,in:size)
        precondition(abs(t.a-1)<1e-6 && abs(t.d-1)<1e-6)
        let n=Float(1/sqrt(2.0))
        let worldOrigin=SIMD3<Float>(0,2*n,2*n),u=SIMD3<Float>(1,0,0),v=SIMD3<Float>(0,-n,n)
        func cad(_ p:SIMD3<Float>)->CADPoint3D { CADPoint3D(x:Double(p.x),y:Double(p.y),z:Double(p.z)) }
        let tiltedPoints=[worldOrigin-u-v,worldOrigin+u-v,worldOrigin+u+v,worldOrigin-u+v].map(cad)
        let tilted=ExtrusionMesh(triangles:[CADTriangle(a:tiltedPoints[0],b:tiltedPoints[1],c:tiltedPoints[2]),CADTriangle(a:tiltedPoints[0],b:tiltedPoints[2],c:tiltedPoints[3])],edges:[(tiltedPoints[0],tiltedPoints[1]),(tiltedPoints[1],tiltedPoints[2]),(tiltedPoints[2],tiltedPoints[3]),(tiltedPoints[3],tiltedPoints[0])],volume:0)
        camera.reset()
        let tiltedFace=camera.face(at:camera.project(worldOrigin,in:size),in:size,mesh:tilted)!
        precondition(abs(tiltedFace.u.x*tiltedFace.normal.x+tiltedFace.u.y*tiltedFace.normal.y+tiltedFace.u.z*tiltedFace.normal.z)<1e-6)
        precondition(abs(tiltedFace.v.x*tiltedFace.normal.x+tiltedFace.v.y*tiltedFace.normal.y+tiltedFace.v.z*tiltedFace.normal.z)<1e-6)
        camera.align(to:tiltedFace)
        let tiltedTransform=camera.sketchTransform(plane:.front,support:tiltedFace,in:size)
        precondition(abs(tiltedTransform.a-1)<1e-6 && abs(tiltedTransform.d-1)<1e-6)
        // Near-horizontal faces used to lose the small tilt when Float asin
        // rounded the normal's z component to one, failing kernel orthogonality.
        for slope in [0.00001,0.0001,0.0003,0.001] {
            let points=[CADPoint3D(x:-1,y:-1,z:2-slope),CADPoint3D(x:1,y:-1,z:2-slope),CADPoint3D(x:1,y:1,z:2+slope),CADPoint3D(x:-1,y:1,z:2+slope)]
            let patch=ExtrusionMesh(triangles:[CADTriangle(a:points[0],b:points[1],c:points[2]),CADTriangle(a:points[0],b:points[2],c:points[3])],edges:[(points[0],points[1]),(points[1],points[2]),(points[2],points[3]),(points[3],points[0])],volume:0)
            camera.reset()
            let picked=camera.face(at:camera.project(SIMD3<Float>(0,0,2),in:size),in:size,mesh:patch)!
            func vector(_ p:CADPoint3D)->SIMD3<Double> { SIMD3(p.x,p.y,p.z) }
            let axes=[vector(picked.u),vector(picked.v),vector(picked.normal)]
            for axis in axes { precondition(abs(simd_length(axis)-1)<1e-6) }
            precondition(abs(simd_dot(axes[0],axes[1]))<1e-6)
            precondition(abs(simd_dot(axes[0],axes[2]))<1e-6)
            precondition(abs(simd_dot(axes[1],axes[2]))<1e-6)
        }
        // 1. Refined isVisible depth bias on thin features and near-surface edges.
        do {
            camera.align(to: .top)
            let thinPlate = [
                CADPoint3D(x: -1, y: -1, z: 1.0),
                CADPoint3D(x: 1, y: -1, z: 1.0),
                CADPoint3D(x: 1, y: 1, z: 1.0),
                CADPoint3D(x: -1, y: 1, z: 1.0)
            ]
            let thinPlateMesh = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: thinPlate[0], b: thinPlate[1], c: thinPlate[2]),
                    CADTriangle(a: thinPlate[0], b: thinPlate[2], c: thinPlate[3])
                ],
                edges: [
                    (thinPlate[0], thinPlate[1]),
                    (thinPlate[1], thinPlate[2]),
                    (thinPlate[2], thinPlate[3]),
                    (thinPlate[3], thinPlate[0])
                ],
                volume: 0
            )
            // Back-side point only 0.002 behind the front face must be occluded (no bleed-through).
            let thinBack = SIMD3<Float>(0.25, -0.15, 0.998)
            precondition(!camera.isVisible(thinBack, at: camera.project(thinBack, in: size), in: size, mesh: thinPlateMesh))
            // Point directly on the front face / edge with tiny Float-level offset remains visible.
            let nearSurfaceEdge = SIMD3<Float>(1.0, 0.0, 0.99995)
            precondition(camera.isVisible(nearSurfaceEdge, at: camera.project(nearSurfaceEdge, in: size), in: size, mesh: thinPlateMesh))

            // Large imported-scale mesh (100 units) must not clamp depth and break occlusion.
            let largeFront = [
                CADPoint3D(x: -50, y: -50, z: 100),
                CADPoint3D(x: 50, y: -50, z: 100),
                CADPoint3D(x: 50, y: 50, z: 100),
                CADPoint3D(x: -50, y: 50, z: 100)
            ]
            let largeMesh = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: largeFront[0], b: largeFront[1], c: largeFront[2]),
                    CADTriangle(a: largeFront[0], b: largeFront[2], c: largeFront[3])
                ],
                edges: [],
                volume: 0
            )
            let largeOccluded = SIMD3<Float>(0, 0, 50)
            let largeVisible = SIMD3<Float>(0, 0, 100)
            precondition(!camera.isVisible(largeOccluded, at: camera.project(largeOccluded, in: size), in: size, mesh: largeMesh))
            precondition(camera.isVisible(largeVisible, at: camera.project(largeVisible, in: size), in: size, mesh: largeMesh))
        }

        // 2. visibleOverlaySegments clipping across an occluding box & persistence after pan/zoom/orbit.
        do {
            camera.align(to: .top)
            let boxMin = SIMD3<Float>(-0.5, -0.5, 0)
            let boxMax = SIMD3<Float>(0.5, 0.5, 1)
            let b001 = CADPoint3D(x: Double(boxMin.x), y: Double(boxMin.y), z: Double(boxMax.z))
            let b101 = CADPoint3D(x: Double(boxMax.x), y: Double(boxMin.y), z: Double(boxMax.z))
            let b111 = CADPoint3D(x: Double(boxMax.x), y: Double(boxMax.y), z: Double(boxMax.z))
            let b011 = CADPoint3D(x: Double(boxMin.x), y: Double(boxMax.y), z: Double(boxMax.z))
            let boxTop = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: b001, b: b101, c: b111),
                    CADTriangle(a: b001, b: b111, c: b011)
                ],
                edges: [(b001, b101), (b101, b111), (b111, b011), (b011, b001)],
                volume: 1
            )
            // Segment on z = 0 runs from x = -1.5 (visible) through box [-0.5, 0.5] (occluded) to x = 1.5 (visible).
            let segStart = SIMD3<Float>(-1.5, 0, 0)
            let segEnd = SIMD3<Float>(1.5, 0, 0)
            let clipped = camera.visibleOverlaySegments(
                from: segStart,
                to: segEnd,
                in: size,
                mesh: boxTop,
                isHiddenLinesVisible: false,
                maxSegmentPoints: 8
            )
            precondition(!clipped.visible.isEmpty)
            precondition(clipped.occluded.isEmpty)
            for (p0, p1) in clipped.visible {
                precondition(hypot(p1.x - p0.x, p1.y - p0.y) <= 8.0 + 1e-4)
            }
            let withHidden = camera.visibleOverlaySegments(
                from: segStart,
                to: segEnd,
                in: size,
                mesh: boxTop,
                isHiddenLinesVisible: true,
                maxSegmentPoints: 8
            )
            precondition(!withHidden.visible.isEmpty && !withHidden.occluded.isEmpty)
            for (p0, p1) in withHidden.visible + withHidden.occluded {
                precondition(hypot(p1.x - p0.x, p1.y - p0.y) <= 8.0 + 1e-4)
            }
            let allMidX = withHidden.occluded.map { ($0.0.x + $0.1.x) * 0.5 }
            let boxMinX = camera.project(SIMD3<Float>(-0.5, 0, 0), in: size).x
            let boxMaxX = camera.project(SIMD3<Float>(0.5, 0, 0), in: size).x
            precondition(allMidX.allSatisfy { $0 >= boxMinX - 4 && $0 <= boxMaxX + 4 })

            // Verify persistence after pan/zoom/orbit and unproject roundtrip.
            camera.pan(by: CGPoint(x: 37, y: -23))
            camera.zoom(by: 1.5)
            camera.beginOrbit(at: CGPoint(x: 450, y: 310), in: size)
            camera.orbit(by: CGPoint(x: 15, y: 12))
            let sampleWorld = SIMD3<Float>(0.3, -0.4, 0.25)
            let projectedSample = camera.project(sampleWorld, in: size)
            let unprojectedSample = camera.unproject(projectedSample, viewDepth: camera.viewDepth(of: sampleWorld), in: size)
            precondition(simd_length(unprojectedSample - sampleWorld) < 1e-4)

            let planeHit = camera.unproject(projectedSample, ontoPlaneOrigin: SIMD3<Float>(0, 0, 0.25), normal: SIMD3<Float>(0, 0, 1), in: size)!
            precondition(simd_length(planeHit - sampleWorld) < 1e-4)

            let transformedOverlay = camera.visibleOverlaySegments(
                from: segStart,
                to: segEnd,
                in: size,
                mesh: boxTop,
                isHiddenLinesVisible: true,
                maxSegmentPoints: 8
            )
            precondition(!transformedOverlay.visible.isEmpty && !transformedOverlay.occluded.isEmpty)
        }

        // 3. Nearest visible vertex selection within 5 pt (nearest over array order, ignoring occluded).
        do {
            camera.align(to: .top)
            let coverPts = [
                CADPoint3D(x: -1, y: -1, z: 1),
                CADPoint3D(x: 1, y: -1, z: 1),
                CADPoint3D(x: 1, y: 1, z: 1),
                CADPoint3D(x: -1, y: 1, z: 1)
            ]
            // Order topologyVertices so the farther vertex (index 0) and occluded vertex (index 1)
            // appear BEFORE the nearest visible vertex (index 2).
            let scalePx = min(size.width, size.height) * 0.39 * camera.zoom
            let offsetNear = Double(2.0 / scalePx)
            let offsetFar = Double(4.0 / scalePx)
            let vertexMesh = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: coverPts[0], b: coverPts[1], c: coverPts[2]),
                    CADTriangle(a: coverPts[0], b: coverPts[2], c: coverPts[3])
                ],
                edges: [],
                volume: 0,
                topologyVertices: [
                    CADPoint3D(x: offsetFar, y: 0, z: 1.0),    // index 0: 4 pt away, visible
                    CADPoint3D(x: 0.0, y: 0, z: 0.0),          // index 1: 0 pt away, occluded behind z=1
                    CADPoint3D(x: offsetNear, y: 0, z: 1.0)    // index 2: 2 pt away, visible -> MUST win!
                ]
            )
            let queryPoint = camera.project(SIMD3<Float>(0, 0, 1), in: size)
            let picked = camera.nearestVisibleVertex(at: queryPoint, in: size, mesh: vertexMesh, tolerance: 5)!
            precondition(picked.index == 2)
            let farQuery = CGPoint(x: queryPoint.x - 10, y: queryPoint.y)
            precondition(camera.nearestVisibleVertex(at: farQuery, in: size, mesh: vertexMesh, tolerance: 5) == nil)
        }

        // 4. importedMeshes combined fit bounds, anchor snapping, faceID isolation, and right-click wiring.
        do {
            camera.reset()
            let primaryPts = [
                CADPoint3D(x: 0, y: 0, z: 0),
                CADPoint3D(x: 1, y: 0, z: 0),
                CADPoint3D(x: 1, y: 1, z: 0),
                CADPoint3D(x: 0, y: 1, z: 0)
            ]
            let primaryMesh = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: primaryPts[0], b: primaryPts[1], c: primaryPts[2], faceID: 7),
                    CADTriangle(a: primaryPts[0], b: primaryPts[2], c: primaryPts[3], faceID: 7)
                ],
                edges: [(primaryPts[0], primaryPts[1]), (primaryPts[1], primaryPts[2])],
                volume: 1
            )
            let importedPts = [
                CADPoint3D(x: 8, y: 0, z: 0),
                CADPoint3D(x: 10, y: 0, z: 0),
                CADPoint3D(x: 10, y: 2, z: 0),
                CADPoint3D(x: 8, y: 2, z: 0)
            ]
            let importedMesh = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: importedPts[0], b: importedPts[1], c: importedPts[2], faceID: nil),
                    CADTriangle(a: importedPts[0], b: importedPts[2], c: importedPts[3], faceID: nil)
                ],
                edges: [(importedPts[0], importedPts[1]), (importedPts[1], importedPts[2])],
                volume: 2
            )
            camera.fit(meshes: [primaryMesh, importedMesh], in: size)
            for pt in primaryPts + importedPts {
                let s = camera.project(SIMD3<Float>(Float(pt.x), Float(pt.y), Float(pt.z)), in: size)
                precondition(s.x > 0 && s.x < size.width && s.y > 0 && s.y < size.height)
            }
            let importedEdgeMid = camera.project(SIMD3<Float>(9, 0, 0), in: size)
            let anchor = camera.nearestAnchor(at: importedEdgeMid, in: size, meshes: [primaryMesh, importedMesh])!
            precondition(abs(anchor.world.x - 9) < 1e-4 && abs(anchor.world.y) < 1e-4)
            // Imported meshes have faceID == nil and must not pollute B-Rep faceID picking.
            let importedCenter = camera.project(SIMD3<Float>(9, 1, 0), in: size)
            precondition(camera.faceID(at: importedCenter, in: size, mesh: importedMesh) == nil)
            // Multi-mesh occlusion works across imported meshes as well.
            precondition(!camera.isVisible(SIMD3<Float>(9, 1, -1), at: importedCenter, in: size, meshes: [primaryMesh, importedMesh]))

            let metalView = CADMetalView(frame: NSRect(origin: .zero, size: size), device: nil)
            var rightClickTriggered = false
            metalView.onRightClick = { _, _ in
                rightClickTriggered = true
                return nil
            }
            let rightClickEvent = NSEvent.mouseEvent(
                with: .rightMouseDown,
                location: NSPoint(x: 100, y: 100),
                modifierFlags: [],
                timestamp: 0,
                windowNumber: 0,
                context: nil,
                eventNumber: 1,
                clickCount: 1,
                pressure: 1
            )!
            metalView.rightMouseDown(with: rightClickEvent)
            precondition(rightClickTriggered)
        }

        // 5. Grazing elevation, multi-rotation occlusion & large-aspect thin-wall occlusion
        do {
            let boxVerts: [(Double, Double, Double)] = [
                (0, 0, 0), (2, 0, 0), (2, 2, 0), (0, 2, 0),
                (0, 0, 2), (2, 0, 2), (2, 2, 2), (0, 2, 2)
            ]
            let p = boxVerts.map { CADPoint3D(x: $0.0, y: $0.1, z: $0.2) }
            let boxTris = [
                // top (z=2) & bottom (z=0)
                CADTriangle(a: p[4], b: p[5], c: p[6]), CADTriangle(a: p[4], b: p[6], c: p[7]),
                CADTriangle(a: p[0], b: p[2], c: p[1]), CADTriangle(a: p[0], b: p[3], c: p[2]),
                // front/back/left/right
                CADTriangle(a: p[0], b: p[1], c: p[5]), CADTriangle(a: p[0], b: p[5], c: p[4]),
                CADTriangle(a: p[2], b: p[3], c: p[7]), CADTriangle(a: p[2], b: p[7], c: p[6]),
                CADTriangle(a: p[1], b: p[2], c: p[6]), CADTriangle(a: p[1], b: p[6], c: p[5]),
                CADTriangle(a: p[3], b: p[0], c: p[4]), CADTriangle(a: p[3], b: p[4], c: p[7])
            ]
            let boxMesh = ExtrusionMesh(triangles: boxTris, edges: [], volume: 8)

            // Grazing elevation (0.035): top face diagonal remains visible, bottom face diagonal remains occluded
            camera.reset()
            camera.orbit(by: CGPoint(x: 0, y: 200))
            let topDiag = camera.visibleOverlaySegments(from: SIMD3<Float>(0.2, 0.2, 2), to: SIMD3<Float>(1.8, 1.8, 2), in: size, mesh: boxMesh)
            let botDiag = camera.visibleOverlaySegments(from: SIMD3<Float>(0.2, 0.2, 0), to: SIMD3<Float>(1.8, 1.8, 0), in: size, mesh: boxMesh)
            precondition(!topDiag.visible.isEmpty && botDiag.visible.isEmpty)

            // Rotate across 8 yaw steps: z=2 diagonal stays visible and z=0 diagonal stays occluded
            for step in 0..<8 {
                camera.reset()
                camera.orbit(by: CGPoint(x: Double(step) * 98.0, y: 0))
                let fSeg = camera.visibleOverlaySegments(from: SIMD3<Float>(0.2, 0.2, 2), to: SIMD3<Float>(1.8, 1.8, 2), in: size, mesh: boxMesh)
                let bSeg = camera.visibleOverlaySegments(from: SIMD3<Float>(0.2, 0.2, 0), to: SIMD3<Float>(1.8, 1.8, 0), in: size, mesh: boxMesh)
                precondition(!fSeg.visible.isEmpty && bSeg.visible.isEmpty, "Rotation step \(step) occlusion mismatch")
            }

            // Large-aspect thin plate (100 x 100 x 0.01): back face center (0, 0, 0) behind z = 0.01 must NOT bleed through
            camera.reset()
            let t0 = CADPoint3D(x: -50, y: -50, z: 0.01), t1 = CADPoint3D(x: 50, y: -50, z: 0.01)
            let t2 = CADPoint3D(x: 50, y: 50, z: 0.01), t3 = CADPoint3D(x: -50, y: 50, z: 0.01)
            let b0 = CADPoint3D(x: -50, y: -50, z: 0.0), b1 = CADPoint3D(x: 50, y: -50, z: 0.0)
            let b2 = CADPoint3D(x: 50, y: 50, z: 0.0), b3 = CADPoint3D(x: -50, y: 50, z: 0.0)
            let largeThinPlate = ExtrusionMesh(
                triangles: [
                    CADTriangle(a: t0, b: t1, c: t2), CADTriangle(a: t0, b: t2, c: t3),
                    CADTriangle(a: b0, b: b2, c: b1), CADTriangle(a: b0, b: b3, c: b2)
                ],
                edges: [],
                volume: 100
            )
            let backCenter = SIMD3<Float>(0, 0, 0)
            let frontCenter = SIMD3<Float>(0, 0, 0.01)
            precondition(camera.isVisible(frontCenter, at: camera.project(frontCenter, in: size), in: size, mesh: largeThinPlate))
            precondition(!camera.isVisible(backCenter, at: camera.project(backCenter, in: size), in: size, mesh: largeThinPlate),
                         "Back face of 100x100x0.01 thin plate must not bleed through")
        }

        print("Viewport projection and planar face picking tests passed")
    }
}
