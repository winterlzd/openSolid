import AppKit
import CoreGraphics
import Foundation
import MetalKit
import simd
import Observation
import SwiftUI

enum ViewportDisplayStyle: String, CaseIterable, Identifiable {
    case shadedWithEdges = "带边线上色"
    case shaded = "上色"
    case hiddenLinesRemoved = "消除隐藏线"
    case hiddenLinesVisible = "隐藏线可见"
    case wireframe = "线框"
    var id: String { rawValue }
    var symbol: String {
        switch self {
        case .shadedWithEdges: "cube.fill"
        case .shaded: "cube"
        case .hiddenLinesRemoved: "cube.transparent"
        case .hiddenLinesVisible: "cube.transparent.fill"
        case .wireframe: "square.3.layers.3d"
        }
    }
}

@MainActor
@Observable
final class ViewportCamera {
    private(set) var yaw: Float = -.pi / 4
    private(set) var elevation: Float = .pi / 6
    private(set) var zoom: CGFloat = 1
    private(set) var pan = CGPoint.zero
    private(set) var standardViewIndex = 0
    private var orbitPivot: SIMD3<Float>?
    private var orbitPivotScreen = CGPoint.zero

    /// A value input for the representable: changes to an observable reference alone
    /// can be skipped by SwiftUI when all stored view inputs compare unchanged.
    struct RenderState: Equatable {
        var yaw: Float
        var elevation: Float
        var zoom: CGFloat
        var pan: CGPoint
        var orbitPivot: SIMD3<Float>?
        var orbitPivotScreen: CGPoint
    }

    var renderState: RenderState {
        RenderState(yaw:yaw,elevation:elevation,zoom:zoom,pan:pan,
                    orbitPivot:orbitPivot,orbitPivotScreen:orbitPivotScreen)
    }

    func beginOrbit(at screen: CGPoint, in size: CGSize, pivotWorld: SIMD3<Float>? = nil) {
        let scale = max(Float(min(size.width,size.height) * 0.39 * zoom),1e-8)
        let relativeScreen: CGPoint
        let baseWorld: SIMD3<Float>
        if let currentPivot=orbitPivot {
            relativeScreen = CGPoint(x: screen.x - orbitPivotScreen.x, y: screen.y - orbitPivotScreen.y)
            baseWorld=currentPivot
        } else {
            relativeScreen = CGPoint(x: screen.x - size.width * 0.5 - pan.x, y: screen.y - size.height * 0.5 - pan.y)
            baseWorld = .zero
        }
        orbitPivotScreen = screen
        if let pivotWorld { orbitPivot = pivotWorld; return }
        let horizontal=Float(relativeScreen.x)/scale
        let vertical = -Float(relativeScreen.y)/scale
        let depth = -vertical*sin(elevation)
        let x = horizontal*cos(yaw)+depth*sin(yaw)
        let y = -horizontal*sin(yaw)+depth*cos(yaw)
        let z = vertical*cos(elevation)
        orbitPivot = baseWorld + SIMD3(x, y, z)
    }

    func beginOrbit(at screen: CGPoint, in size: CGSize, mesh: ExtrusionMesh?, snapTolerance: CGFloat = 9) {
        beginOrbit(at: screen, in: size, meshes: mesh.map { [$0] } ?? [], snapTolerance: snapTolerance)
    }

    func beginOrbit(at screen: CGPoint, in size: CGSize, meshes: [ExtrusionMesh], snapTolerance: CGFloat = 9) {
        if let anchor = nearestAnchor(at: screen, in: size, meshes: meshes, snapTolerance: snapTolerance) {
            beginOrbit(at: anchor.screen, in: size, pivotWorld: anchor.world)
        } else {
            beginOrbit(at: screen, in: size)
        }
    }

    func nearestAnchor(
        at screen: CGPoint,
        in size: CGSize,
        mesh: ExtrusionMesh?,
        snapTolerance: CGFloat = 9
    ) -> (world: SIMD3<Float>, screen: CGPoint)? {
        nearestAnchor(at: screen, in: size, meshes: mesh.map { [$0] } ?? [], snapTolerance: snapTolerance)
    }

    func nearestAnchor(
        at screen: CGPoint,
        in size: CGSize,
        meshes: [ExtrusionMesh],
        snapTolerance: CGFloat = 9
    ) -> (world: SIMD3<Float>, screen: CGPoint)? {
        var closest: (distance: CGFloat, world: SIMD3<Float>, screen: CGPoint)?
        for mesh in meshes {
            for edge in mesh.edges {
                let worldA = SIMD3(Float(edge.0.x), Float(edge.0.y), Float(edge.0.z))
                let worldB = SIMD3(Float(edge.1.x), Float(edge.1.y), Float(edge.1.z))
                let a = project(worldA, in: size), b = project(worldB, in: size)
                let dx = b.x - a.x, dy = b.y - a.y, squared = dx * dx + dy * dy
                guard squared > 1e-8 else { continue }
                let t = max(0, min(1, ((screen.x - a.x) * dx + (screen.y - a.y) * dy) / squared))
                let nearest = CGPoint(x: a.x + t * dx, y: a.y + t * dy)
                let distance = hypot(screen.x - nearest.x, screen.y - nearest.y)
                if closest == nil || distance < closest!.distance {
                    closest = (distance, worldA + (worldB - worldA) * Float(t), nearest)
                }
            }
            for vertex in mesh.topologyVertices ?? [] {
                let world = SIMD3(Float(vertex.x), Float(vertex.y), Float(vertex.z))
                let p = project(world, in: size)
                let distance = hypot(screen.x - p.x, screen.y - p.y)
                if closest == nil || distance < closest!.distance {
                    closest = (distance, world, p)
                }
            }
        }
        guard let closest, closest.distance <= snapTolerance else { return nil }
        return (closest.world, closest.screen)
    }

    func endOrbit() { }

    func orbit(by delta: CGPoint) {
        yaw -= Float(delta.x) * 0.008
        elevation = min(.pi / 2 - 0.035, max(0.035, elevation - Float(delta.y) * 0.008))
    }

    func pan(by delta: CGPoint) {
        pan.x += delta.x
        pan.y += delta.y
        if orbitPivot != nil { orbitPivotScreen.x += delta.x; orbitPivotScreen.y += delta.y }
    }

    func zoom(by factor: CGFloat) {
        zoom = min(12, max(0.12, zoom * factor))
    }

    func fit() {
        orbitPivot = nil
        orbitPivotScreen = .zero
        zoom = 1
        pan = .zero
    }

    func fit(mesh: ExtrusionMesh?, in size: CGSize) {
        fit(meshes: mesh.map { [$0] } ?? [], in: size)
    }

    func fit(meshes: [ExtrusionMesh], in size: CGSize) {
        guard !meshes.isEmpty, size.width > 0, size.height > 0 else {
            fit()
            return
        }

        orbitPivot = nil
        orbitPivotScreen = .zero
        zoom = 1
        pan = .zero

        var minX = CGFloat.infinity
        var maxX = -CGFloat.infinity
        var minY = CGFloat.infinity
        var maxY = -CGFloat.infinity
        var hasPoint = false

        @MainActor func include(_ point: CADPoint3D) {
            let projected = project(SIMD3(Float(point.x), Float(point.y), Float(point.z)), in: size)
            minX = min(minX, projected.x)
            maxX = max(maxX, projected.x)
            minY = min(minY, projected.y)
            maxY = max(maxY, projected.y)
            hasPoint = true
        }

        for mesh in meshes {
            for edge in mesh.edges {
                include(edge.0)
                include(edge.1)
            }
            for triangle in mesh.triangles {
                include(triangle.a)
                include(triangle.b)
                include(triangle.c)
            }
            for vertex in mesh.topologyVertices ?? [] {
                include(vertex)
            }
        }

        guard hasPoint else { return }
        let boundsWidth = max(maxX - minX, 1)
        let boundsHeight = max(maxY - minY, 1)
        zoom = min(12, max(0.12, min(size.width * 0.72 / boundsWidth, size.height * 0.72 / boundsHeight)))
        pan = CGPoint(
            x: (size.width * 0.5 - (minX + maxX) * 0.5) * zoom,
            y: (size.height * 0.5 - (minY + maxY) * 0.5) * zoom
        )
    }

    func reset() {
        yaw = -.pi / 4
        elevation = .pi / 6
        standardViewIndex = 0
        fit()
    }

    func showNextStandardView() {
        standardViewIndex = (standardViewIndex + 1) % 4
        switch standardViewIndex {
        case 1: align(to: .front)
        case 2: align(to: .top)
        case 3: align(to: .right)
        default: reset()
        }
    }

    func align(to plane: ReferencePlane) {
        switch plane {
        case .top:
            standardViewIndex = 2
            yaw = 0
            elevation = .pi / 2 - 0.01
        case .front:
            standardViewIndex = 1
            yaw = 0
            elevation = 0.01
        case .right:
            standardViewIndex = 3
            yaw = .pi / 2
            elevation = 0.01
        }
        fit()
    }

    func sketchTransform(plane: ReferencePlane, support: SketchSupport?, in size: CGSize) -> CGAffineTransform {
        let origin: SIMD3<Float>
        let u: SIMD3<Float>
        let v: SIMD3<Float>
        if let support {
            origin=SIMD3(Float(support.origin.x),Float(support.origin.y),Float(support.origin.z))
            u=SIMD3(Float(support.u.x),Float(support.u.y),Float(support.u.z))
            v=SIMD3(Float(support.v.x),Float(support.v.y),Float(support.v.z))
        } else {
            origin = .zero
            switch plane {
            case .front: u=SIMD3(1,0,0); v=SIMD3(0,0,1)
            case .top: u=SIMD3(1,0,0); v=SIMD3(0,1,0)
            case .right: u=SIMD3(0,1,0); v=SIMD3(0,0,1)
            }
        }
        let o=project(origin,in:size),pu=project(origin+u,in:size),pv=project(origin+v,in:size)
        let scale=max(min(size.width,size.height)*0.39*zoom,1)
        let center=CGPoint(x:size.width/2+pan.x,y:size.height/2+pan.y)
        let a=(pu.x-o.x)/scale,b=(pu.y-o.y)/scale,c=(o.x-pv.x)/scale,d=(o.y-pv.y)/scale
        return CGAffineTransform(a:a,b:b,c:c,d:d,tx:o.x-a*center.x-c*center.y,ty:o.y-b*center.x-d*center.y)
    }

    func align(to support: SketchSupport) {
        fit()
        let n=support.normal
        yaw=Float(atan2(n.x,n.y))
        elevation=Float(asin(max(-1,min(1,n.z))))
    }

    func isCoplanar(_ triangle: CADTriangle, with support: SketchSupport) -> Bool {
        [triangle.a,triangle.b,triangle.c].allSatisfy { p in
            abs((p.x-support.origin.x)*support.normal.x+(p.y-support.origin.y)*support.normal.y+(p.z-support.origin.z)*support.normal.z)<1e-6
        }
    }

    func faceID(at point:CGPoint,in size:CGSize,mesh:ExtrusionMesh?)->Int? {
        var closest:(Float,Int)?
        for triangle in mesh?.triangles ?? [] {
            guard let id=triangle.faceID else { continue }
            let world=[triangle.a,triangle.b,triangle.c].map { SIMD3<Float>(Float($0.x),Float($0.y),Float($0.z)) }
            let p=world.map { project($0,in:size) },a=p[0],b=p[1],c=p[2]
            let den=(b.y-c.y)*(a.x-c.x)+(c.x-b.x)*(a.y-c.y)
            guard abs(den)>1e-6 else { continue }
            let w0=((b.y-c.y)*(point.x-c.x)+(c.x-b.x)*(point.y-c.y))/den
            let w1=((c.y-a.y)*(point.x-c.x)+(a.x-c.x)*(point.y-c.y))/den
            guard w0>=(-1e-6),w1>=(-1e-6),w0+w1<=1+1e-6 else { continue }
            let z=depth(of:world[0]*Float(w0)+world[1]*Float(w1)+world[2]*Float(1-w0-w1))
            if closest == nil || z<closest!.0 { closest=(z,id) }
        }
        return closest?.1
    }

    /// Test a projected reference against the frontmost solid triangle. The
    /// tolerance (`0.0002` relative to view-depth scale) blocks bleed-through on
    /// thin features while admitting points lying on the face itself (including edges).
    func isVisible(_ world: SIMD3<Float>, at point: CGPoint, in size: CGSize, mesh: ExtrusionMesh?) -> Bool {
        isVisible(world, at: point, in: size, meshes: mesh.map { [$0] } ?? [])
    }

    func isVisible(_ world: SIMD3<Float>, at point: CGPoint, in size: CGSize, meshes: [ExtrusionMesh]) -> Bool {
        let scene = makeOcclusionScene(meshes: meshes, in: size)
        return scene.isVisible(world, at: point, camera: self)
    }

    func visibleOverlaySegments(
        from worldStart: SIMD3<Float>,
        to worldEnd: SIMD3<Float>,
        in size: CGSize,
        mesh: ExtrusionMesh?,
        isHiddenLinesVisible: Bool = false,
        maxSegmentPoints: CGFloat = 8
    ) -> (visible: [(CGPoint, CGPoint)], occluded: [(CGPoint, CGPoint)]) {
        visibleOverlaySegments(
            from: worldStart,
            to: worldEnd,
            in: size,
            meshes: mesh.map { [$0] } ?? [],
            isHiddenLinesVisible: isHiddenLinesVisible,
            maxSegmentPoints: maxSegmentPoints
        )
    }

    func visibleOverlaySegments(
        from worldStart: SIMD3<Float>,
        to worldEnd: SIMD3<Float>,
        in size: CGSize,
        meshes: [ExtrusionMesh],
        isHiddenLinesVisible: Bool = false,
        maxSegmentPoints: CGFloat = 8
    ) -> (visible: [(CGPoint, CGPoint)], occluded: [(CGPoint, CGPoint)]) {
        let scene = makeOcclusionScene(meshes: meshes, in: size)
        return visibleOverlaySegments(
            from: worldStart,
            to: worldEnd,
            in: size,
            scene: scene,
            isHiddenLinesVisible: isHiddenLinesVisible,
            maxSegmentPoints: maxSegmentPoints
        )
    }

    func visibleOverlaySegments(
        worldSegments: [(SIMD3<Float>, SIMD3<Float>)],
        in size: CGSize,
        meshes: [ExtrusionMesh],
        isHiddenLinesVisible: Bool = false,
        maxSegmentPoints: CGFloat = 8
    ) -> (visible: [(CGPoint, CGPoint)], occluded: [(CGPoint, CGPoint)]) {
        let scene = makeOcclusionScene(meshes: meshes, in: size)
        var visible: [(CGPoint, CGPoint)] = []
        var occluded: [(CGPoint, CGPoint)] = []
        for (worldStart, worldEnd) in worldSegments {
            let result = visibleOverlaySegments(
                from: worldStart,
                to: worldEnd,
                in: size,
                scene: scene,
                isHiddenLinesVisible: isHiddenLinesVisible,
                maxSegmentPoints: maxSegmentPoints
            )
            visible.append(contentsOf: result.visible)
            occluded.append(contentsOf: result.occluded)
        }
        return (visible, occluded)
    }

    func nearestVisibleVertex(
        at point: CGPoint,
        in size: CGSize,
        mesh: ExtrusionMesh?,
        occludingMeshes: [ExtrusionMesh] = [],
        tolerance: CGFloat = 5
    ) -> (index: Int, screen: CGPoint, world: SIMD3<Float>)? {
        guard let mesh, let vertices = mesh.topologyVertices, !vertices.isEmpty else { return nil }
        var candidates: [(distance: CGFloat, index: Int, screen: CGPoint, world: SIMD3<Float>)] = []
        for (index, vertex) in vertices.enumerated() {
            let world = SIMD3<Float>(Float(vertex.x), Float(vertex.y), Float(vertex.z))
            let screen = project(world, in: size)
            let distance = hypot(screen.x - point.x, screen.y - point.y)
            if distance <= tolerance {
                candidates.append((distance, index, screen, world))
            }
        }
        guard !candidates.isEmpty else { return nil }
        candidates.sort {
            if abs($0.distance - $1.distance) < 1e-9 { return $0.index < $1.index }
            return $0.distance < $1.distance
        }
        let scene = makeOcclusionScene(meshes: [mesh] + occludingMeshes, in: size)
        for candidate in candidates {
            if scene.isVisible(candidate.world, at: candidate.screen, camera: self) {
                return (candidate.index, candidate.screen, candidate.world)
            }
        }
        return nil
    }

    private struct ProjectedOcclusionTriangle {
        var v0: SIMD3<Float>
        var v1: SIMD3<Float>
        var v2: SIMD3<Float>
        var s0: CGPoint
        var s1: CGPoint
        var s2: CGPoint
        var minX: CGFloat
        var maxX: CGFloat
        var minY: CGFloat
        var maxY: CGFloat
        var denominator: CGFloat
    }

    private struct OcclusionScene {
        var triangles: [ProjectedOcclusionTriangle]
        var depthBias: Float

        @MainActor
        func isVisible(_ world: SIMD3<Float>, at point: CGPoint, camera: ViewportCamera) -> Bool {
            if triangles.isEmpty { return true }
            let referenceDepth = camera.viewDepth(of: world)
            let eps: CGFloat = 0.01
            for tri in triangles {
                if point.x < tri.minX - eps || point.x > tri.maxX + eps ||
                   point.y < tri.minY - eps || point.y > tri.maxY + eps {
                    continue
                }
                let a = tri.s0, b = tri.s1, c = tri.s2
                let w0 = ((b.y - c.y) * (point.x - c.x) + (c.x - b.x) * (point.y - c.y)) / tri.denominator
                let w1 = ((c.y - a.y) * (point.x - c.x) + (a.x - c.x) * (point.y - c.y)) / tri.denominator
                guard w0 >= -1e-6, w1 >= -1e-6, w0 + w1 <= 1 + 1e-6 else { continue }
                let surface = tri.v0 * Float(w0) + tri.v1 * Float(w1) + tri.v2 * Float(1 - w0 - w1)
                if camera.viewDepth(of: surface) - depthBias > referenceDepth {
                    return false
                }
            }
            return true
        }
    }

    private func makeOcclusionScene(meshes: [ExtrusionMesh], in size: CGSize) -> OcclusionScene {
        var projectedTriangles: [ProjectedOcclusionTriangle] = []
        var minP = SIMD3<Float>(repeating: .infinity)
        var maxP = SIMD3<Float>(repeating: -.infinity)
        var minD = Float.infinity
        var maxD = -Float.infinity

        for mesh in meshes {
            projectedTriangles.reserveCapacity(projectedTriangles.count + mesh.triangles.count)
            for triangle in mesh.triangles {
                let v0 = SIMD3<Float>(Float(triangle.a.x), Float(triangle.a.y), Float(triangle.a.z))
                let v1 = SIMD3<Float>(Float(triangle.b.x), Float(triangle.b.y), Float(triangle.b.z))
                let v2 = SIMD3<Float>(Float(triangle.c.x), Float(triangle.c.y), Float(triangle.c.z))
                minP = simd_min(minP, simd_min(v0, simd_min(v1, v2)))
                maxP = simd_max(maxP, simd_max(v0, simd_max(v1, v2)))
                let d0 = viewDepth(of: v0), d1 = viewDepth(of: v1), d2 = viewDepth(of: v2)
                minD = min(minD, min(d0, min(d1, d2)))
                maxD = max(maxD, max(d0, max(d1, d2)))
                let s0 = project(v0, in: size)
                let s1 = project(v1, in: size)
                let s2 = project(v2, in: size)
                let denominator = (s1.y - s2.y) * (s0.x - s2.x) + (s2.x - s1.x) * (s0.y - s2.y)
                guard abs(denominator) > 1e-6 else { continue }
                projectedTriangles.append(
                    ProjectedOcclusionTriangle(
                        v0: v0, v1: v1, v2: v2,
                        s0: s0, s1: s1, s2: s2,
                        minX: min(s0.x, min(s1.x, s2.x)),
                        maxX: max(s0.x, max(s1.x, s2.x)),
                        minY: min(s0.y, min(s1.y, s2.y)),
                        maxY: max(s0.y, max(s1.y, s2.y)),
                        denominator: denominator
                    )
                )
            }
        }

        let extent: Float
        let maxCoord: Float
        if minP.x.isFinite && maxP.x.isFinite {
            let boxExtent = max(maxP.x - minP.x, max(maxP.y - minP.y, maxP.z - minP.z))
            let depthExtent = (minD.isFinite && maxD.isFinite) ? (maxD - minD) : 0
            extent = max(Float(1e-3), max(boxExtent, depthExtent))
            let absBounds = simd_max(simd_abs(minP), simd_abs(maxP))
            maxCoord = max(Float(1), max(absBounds.x, max(absBounds.y, absBounds.z)))
        } else {
            extent = 1
            maxCoord = 1
        }
        // Keep 0.0002 bias at unit scale while bounding growth on large-aspect thin
        // plates to Float32 coordinate rounding (~2e-6 * maxCoord) so back faces do
        // not bleed through.
        let depthBias = Float(0.0002) * min(Float(1), extent) + Float(2e-6) * maxCoord
        return OcclusionScene(triangles: projectedTriangles, depthBias: depthBias)
    }

    private func visibleOverlaySegments(
        from worldStart: SIMD3<Float>,
        to worldEnd: SIMD3<Float>,
        in size: CGSize,
        scene: OcclusionScene,
        isHiddenLinesVisible: Bool,
        maxSegmentPoints: CGFloat
    ) -> (visible: [(CGPoint, CGPoint)], occluded: [(CGPoint, CGPoint)]) {
        let screenStart = project(worldStart, in: size)
        let screenEnd = project(worldEnd, in: size)
        if scene.triangles.isEmpty {
            return ([(screenStart, screenEnd)], [])
        }
        let stepLimit = max(1, maxSegmentPoints)
        let length = hypot(screenEnd.x - screenStart.x, screenEnd.y - screenStart.y)
        let count = max(1, Int(ceil(length / stepLimit)))
        var visible: [(CGPoint, CGPoint)] = []
        var occluded: [(CGPoint, CGPoint)] = []
        visible.reserveCapacity(count)

        for index in 0..<count {
            let t0 = Float(index) / Float(count)
            let t1 = Float(index + 1) / Float(count)
            let tMid = (t0 + t1) * 0.5
            let p0 = CGPoint(
                x: screenStart.x + (screenEnd.x - screenStart.x) * CGFloat(t0),
                y: screenStart.y + (screenEnd.y - screenStart.y) * CGFloat(t0)
            )
            let p1 = CGPoint(
                x: screenStart.x + (screenEnd.x - screenStart.x) * CGFloat(t1),
                y: screenStart.y + (screenEnd.y - screenStart.y) * CGFloat(t1)
            )
            let midScreen = CGPoint(x: (p0.x + p1.x) * 0.5, y: (p0.y + p1.y) * 0.5)
            let midWorld = worldStart + (worldEnd - worldStart) * tMid
            if scene.isVisible(midWorld, at: midScreen, camera: self) {
                visible.append((p0, p1))
            } else if isHiddenLinesVisible {
                occluded.append((p0, p1))
            }
        }
        return (visible, occluded)
    }

    func face(at point: CGPoint,in size: CGSize,mesh: ExtrusionMesh?) -> SketchSupport? {
        guard let mesh else { return nil }
        var nearest: (Float,SketchSupport)?
        var frontmost=Float.infinity
        for triangle in mesh.triangles {
            let world=[triangle.a,triangle.b,triangle.c].map { SIMD3(Float($0.x),Float($0.y),Float($0.z)) }
            let screen=world.map { project($0,in:size) }
            let a=screen[0],b=screen[1],c=screen[2]
            let den=(b.y-c.y)*(a.x-c.x)+(c.x-b.x)*(a.y-c.y)
            guard abs(den)>1e-6 else { continue }
            let w0=((b.y-c.y)*(point.x-c.x)+(c.x-b.x)*(point.y-c.y))/den
            let w1=((c.y-a.y)*(point.x-c.x)+(a.x-c.x)*(point.y-c.y))/den
            guard w0 >= -1e-6,w1 >= -1e-6,w0+w1 <= 1+1e-6 else { continue }
            let hit=world[0]*Float(w0)+world[1]*Float(w1)+world[2]*Float(1-w0-w1)
            let hitDepth=depth(of:hit)
            frontmost=min(frontmost,hitDepth)
            guard nearest == nil || hitDepth < nearest!.0 else { continue }
            let preciseWorld=[triangle.a,triangle.b,triangle.c].map { SIMD3<Double>($0.x,$0.y,$0.z) }
            let cross=simd_cross(preciseWorld[1]-preciseWorld[0],preciseWorld[2]-preciseWorld[0])
            guard simd_length(cross)>1e-8 else { continue }
            var n=simd_normalize(cross)
            if n.z < -1e-6 || (abs(n.z)<1e-6 && n.y < 0) { n = -n }
            let angle=atan2(n.x,n.y)
            // Build the frame in double precision with a cross product; Float
            // inverse trigonometry loses small tilts near a normal pole.
            let u=SIMD3<Double>(cos(angle),-sin(angle),0)
            let v=simd_normalize(simd_cross(u,n))
            func cad(_ p:SIMD3<Double>)->CADPoint3D { CADPoint3D(x:Double(p.x),y:Double(p.y),z:Double(p.z)) }
            // Choose the point on the support nearest the world origin so local
            // coordinates match an aligned camera without a viewport-size dependency.
            let origin=n*simd_dot(n,preciseWorld[0])
            let support=SketchSupport(origin:cad(origin),u:cad(u),v:cad(v),normal:cad(n))
            // A curved tessellation patch has no closed planar kernel-edge boundary.
            let boundary=mesh.edges.filter { edge in
                [edge.0,edge.1].allSatisfy { p in
                    abs((p.x-support.origin.x)*support.normal.x+(p.y-support.origin.y)*support.normal.y+(p.z-support.origin.z)*support.normal.z)<1e-6
                }
            }
            guard boundary.count >= 3 else { continue }
            nearest=(hitDepth,support)
        }
        guard let nearest, nearest.0 <= frontmost+1e-6 else { return nil }
        return nearest.1
    }

    func project(_ point: SIMD3<Float>, in size: CGSize) -> CGPoint {
        let cosYaw = cos(yaw)
        let sinYaw = sin(yaw)
        let relative = orbitPivot.map { point-SIMD3($0.x,$0.y,$0.z) } ?? point
        let horizontal = relative.x * cosYaw - relative.y * sinYaw
        let depth = relative.x * sinYaw + relative.y * cosYaw
        let vertical = -depth * sin(elevation) + relative.z * cos(elevation)
        let scale = min(size.width, size.height) * 0.39 * zoom
        if orbitPivot != nil {
            return CGPoint(x:orbitPivotScreen.x+CGFloat(horizontal)*scale,y:orbitPivotScreen.y-CGFloat(vertical)*scale)
        }
        return CGPoint(x:size.width*0.5+CGFloat(horizontal)*scale+pan.x,
                       y:size.height*0.5-CGFloat(vertical)*scale+pan.y)
    }

    func unproject(_ screen: CGPoint, viewDepth targetDepth: Float? = nil, in size: CGSize) -> SIMD3<Float> {
        let scale = max(Float(min(size.width, size.height) * 0.39 * zoom), 1e-8)
        let baseScreen: CGPoint
        let baseWorld: SIMD3<Float>
        if let currentPivot = orbitPivot {
            baseScreen = orbitPivotScreen
            baseWorld = currentPivot
        } else {
            baseScreen = CGPoint(x: size.width * 0.5 + pan.x, y: size.height * 0.5 + pan.y)
            baseWorld = .zero
        }
        let horizontal = Float(screen.x - baseScreen.x) / scale
        let vertical = -Float(screen.y - baseScreen.y) / scale
        let relativeDepth = (targetDepth ?? viewDepth(of: baseWorld)) - viewDepth(of: baseWorld)
        let cy = cos(yaw), sy = sin(yaw)
        let ce = cos(elevation), se = sin(elevation)
        let depthAxis = -vertical * se + relativeDepth * ce
        let rz = vertical * ce + relativeDepth * se
        let rx = horizontal * cy + depthAxis * sy
        let ry = -horizontal * sy + depthAxis * cy
        return baseWorld + SIMD3(rx, ry, rz)
    }

    func unproject(_ screen: CGPoint, ontoPlaneOrigin origin: SIMD3<Float>, normal: SIMD3<Float>, in size: CGSize) -> SIMD3<Float>? {
        let viewDirection = SIMD3<Float>(sin(yaw) * cos(elevation), cos(yaw) * cos(elevation), sin(elevation))
        let denom = simd_dot(viewDirection, normal)
        guard abs(denom) > 1e-6 else { return nil }
        let p0 = unproject(screen, viewDepth: 0, in: size)
        let t = simd_dot(origin - p0, normal) / denom
        return p0 + viewDirection * t
    }

    func viewDepth(of point: SIMD3<Float>) -> Float {
        let depthAxis = point.x * sin(yaw) + point.y * cos(yaw)
        return depthAxis * cos(elevation) + point.z * sin(elevation)
    }

    fileprivate struct DepthMapping: Sendable {
        var center: Float = 0
        var scale: Float = 0.12

        nonisolated init(center: Float = 0, scale: Float = 0.12) {
            self.center = center
            self.scale = scale
        }

        func ndcDepth(for viewDepth: Float) -> Float {
            min(0.98, max(0.02, 0.5 - (viewDepth - center) * scale))
        }
    }

    fileprivate func depthMapping(for meshes: [ExtrusionMesh]) -> DepthMapping {
        var minD = Float.infinity
        var maxD = -Float.infinity
        for mesh in meshes {
            for tri in mesh.triangles {
                for p in [tri.a, tri.b, tri.c] {
                    let d = viewDepth(of: SIMD3<Float>(Float(p.x), Float(p.y), Float(p.z)))
                    minD = min(minD, d)
                    maxD = max(maxD, d)
                }
            }
            for edge in mesh.edges {
                for p in [edge.0, edge.1] {
                    let d = viewDepth(of: SIMD3<Float>(Float(p.x), Float(p.y), Float(p.z)))
                    minD = min(minD, d)
                    maxD = max(maxD, d)
                }
            }
        }
        guard minD.isFinite, maxD.isFinite else { return DepthMapping() }
        if minD >= -3.75 && maxD <= 3.75 {
            return DepthMapping(center: 0, scale: 0.12)
        }
        let span = max(maxD - minD, 1e-3)
        return DepthMapping(center: (minD + maxD) * 0.5, scale: 0.88 / span)
    }

    private func depth(of point: SIMD3<Float>, mapping: DepthMapping? = nil) -> Float {
        (mapping ?? DepthMapping()).ndcDepth(for: viewDepth(of: point))
    }

    func corners(of plane: ReferencePlane, in size: CGSize) -> [CGPoint] {
        worldCorners(of: plane).map { project($0 * 0.72, in: size) }
    }

    func labelPosition(for plane: ReferencePlane, in size: CGSize) -> CGPoint {
        project(labelPoint(of: plane) * 0.72, in: size)
    }

    fileprivate func lineVertices(in size: CGSize, choosingPlane: Bool, sketchPlane: ReferencePlane?, showOrigin: Bool) -> [GPUVertex] {
        var result: [GPUVertex] = []
        let blue = SIMD4<Float>(0.08, 0.30, 0.98, 0.98)
        let muted = SIMD4<Float>(0.30, 0.42, 0.60, 0.75)
        let planes: [ReferencePlane] = choosingPlane ? ReferencePlane.allCases : (sketchPlane.map { [$0] } ?? [])

        for plane in planes {
            let points = corners(of: plane, in: size)
            guard points.count == 4 else { continue }
            for index in 0..<4 {
                result.append(vertex(at: points[index], in: size, color: blue))
                result.append(vertex(at: points[(index + 1) % 4], in: size, color: blue))
            }
        }

        if showOrigin {
            let center = project(SIMD3<Float>(0, 0, 0), in: size)
            let axis = CGFloat(7) * zoom
            result.append(vertex(at: CGPoint(x: center.x - axis, y: center.y), in: size, color: muted))
            result.append(vertex(at: CGPoint(x: center.x + axis, y: center.y), in: size, color: muted))
            result.append(vertex(at: CGPoint(x: center.x, y: center.y - axis), in: size, color: muted))
            result.append(vertex(at: CGPoint(x: center.x, y: center.y + axis), in: size, color: muted))
        }
        return result
    }

    fileprivate func triangleVertices(for mesh: ExtrusionMesh?, in size: CGSize, mapping: DepthMapping? = nil) -> [GPUVertex] {
        guard let mesh else { return [] }
        let resolvedMapping = mapping ?? DepthMapping()
        return mesh.triangles.flatMap { triangle in
            let points=[triangle.a,triangle.b,triangle.c].map { SIMD3<Float>(Float($0.x),Float($0.y),Float($0.z)) }
            let normal=simd_cross(points[1]-points[0],points[2]-points[0])
            let n=simd_length(normal)>1e-8 ? simd_normalize(normal) : SIMD3<Float>(0,0,1)
            // A single material with diffuse illumination, independent of triangle order.
            let light=simd_normalize(SIMD3<Float>(-0.35,0.45,0.82))
            return points.enumerated().map { index,point in
                let supplied=triangle.normals?[index]
                let vn=supplied.map { SIMD3<Float>(Float($0.x),Float($0.y),Float($0.z)) } ?? n
                let shade:Float=0.52+0.48*max(0,simd_dot(vn,light))
                let color=SIMD4<Float>(0.68*shade,0.73*shade,0.80*shade,1)
                return vertex(at:project(point,in:size),in:size,color:color,depth:depth(of:point,mapping:resolvedMapping))
            }
        }
    }

    fileprivate func edgeVertices(for mesh: ExtrusionMesh?, in size: CGSize, dashed:Bool=false, mapping: DepthMapping? = nil) -> [GPUVertex] {
        guard let mesh else { return [] }
        let resolvedMapping = mapping ?? DepthMapping()
        let color = dashed ? SIMD4<Float>(0.48,0.50,0.54,1) : SIMD4<Float>(0.13,0.20,0.29,1)
        // Curved faces have view-dependent silhouettes in addition to OCCT edges.
        struct SegmentKey: Hashable { let a: [Int64]; let b: [Int64] }
        func key(_ point:CADPoint3D)->[Int64] { [point.x,point.y,point.z].map { Int64(($0*1e8).rounded()) } }
        var segments:[SegmentKey:(CADPoint3D,CADPoint3D,Bool,Bool)]=[:]
        let direction=SIMD3<Float>(sin(yaw)*cos(elevation),cos(yaw)*cos(elevation),sin(elevation))
        for triangle in mesh.triangles {
            let points=[triangle.a,triangle.b,triangle.c]
            let vectors=points.map { SIMD3<Float>(Float($0.x),Float($0.y),Float($0.z)) }
            let front=simd_dot(simd_cross(vectors[1]-vectors[0],vectors[2]-vectors[0]),direction)>0
            for i in 0..<3 {
                let a=points[i],b=points[(i+1)%3],ka=key(a),kb=key(b)
                let id=ka.lexicographicallyPrecedes(kb) ? SegmentKey(a:ka,b:kb) : SegmentKey(a:kb,b:ka)
                if let prior=segments[id] { segments[id]=(prior.0,prior.1,prior.2 || front,prior.3 || !front) }
                else { segments[id]=(a,b,front,!front) }
            }
        }
        let silhouettes=segments.values.filter { $0.2 && $0.3 }.map { ($0.0,$0.1) }
        return (mesh.edges+silhouettes).flatMap { start, end -> [GPUVertex] in
            let a=SIMD3<Float>(Float(start.x),Float(start.y),Float(start.z)),b=SIMD3<Float>(Float(end.x),Float(end.y),Float(end.z))
            @MainActor func make(_ world:SIMD3<Float>)->GPUVertex { vertex(at:project(world,in:size),in:size,color:color,depth:max(0.001,depth(of:world,mapping:resolvedMapping)-0.00002)) }
            guard dashed else { return [make(a),make(b)] }
            let pa=project(a,in:size),pb=project(b,in:size)
            let length=max(hypot(pb.x-pa.x,pb.y-pa.y),1)
            return stride(from:CGFloat(0),to:length,by:8).flatMap { offset -> [GPUVertex] in
                let t0=Float(offset/length),t1=Float(min(offset+4,length)/length)
                return [make(a+(b-a)*t0),make(a+(b-a)*t1)]
            }
        }
    }

    private func worldCorners(of plane: ReferencePlane) -> [SIMD3<Float>] {
        switch plane {
        case .front:
            [SIMD3(-1, 0, -1), SIMD3(1, 0, -1), SIMD3(1, 0, 1), SIMD3(-1, 0, 1)]
        case .top:
            [SIMD3(-1, -1, 0), SIMD3(1, -1, 0), SIMD3(1, 1, 0), SIMD3(-1, 1, 0)]
        case .right:
            [SIMD3(0, -1, -1), SIMD3(0, 1, -1), SIMD3(0, 1, 1), SIMD3(0, -1, 1)]
        }
    }

    private func labelPoint(of plane: ReferencePlane) -> SIMD3<Float> {
        switch plane {
        case .front: SIMD3(-0.72, 0, -0.62)
        case .top: SIMD3(-0.72, -0.65, 0)
        case .right: SIMD3(0, 0.72, -0.62)
        }
    }
}

private struct GPUVertex {
    var position: SIMD3<Float>
    var color: SIMD4<Float>
}

private func vertex(at point: CGPoint, in size: CGSize, color: SIMD4<Float>, depth: Float = 0) -> GPUVertex {
    let width = max(size.width, 1)
    let height = max(size.height, 1)
    return GPUVertex(
        position: SIMD3(Float(point.x / width * 2 - 1), Float(1 - point.y / height * 2), depth),
        color: color
    )
}

@MainActor
protocol ViewportInputDelegate: AnyObject {
    func viewportDragBegan(at point: CGPoint, size: CGSize)
    func viewportDragEnded()
    func viewportDragged(_ delta: CGPoint, shiftHeld: Bool)
    func viewportScrolled(_ event: NSEvent)
    func viewportMagnified(_ amount: CGFloat)
}

final class CADMetalView: MTKView {
    weak var inputDelegate: ViewportInputDelegate?
    var onRightClick: ((CGPoint, CGSize) -> NSMenu?)?
    private var previousDragPoint: CGPoint?

    override var acceptsFirstResponder: Bool { true }

    override func rightMouseDown(with event: NSEvent) {
        let local = convert(event.locationInWindow, from: nil)
        let flipped = CGPoint(x: local.x, y: bounds.height - local.y)
        if let menu = onRightClick?(flipped, bounds.size) {
            NSMenu.popUpContextMenu(menu, with: event, for: self)
            return
        }
        super.rightMouseDown(with: event)
    }

    override func otherMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        previousDragPoint = convert(event.locationInWindow, from: nil)
        inputDelegate?.viewportDragBegan(at: CGPoint(x:previousDragPoint!.x,y:bounds.height-previousDragPoint!.y),size:bounds.size)
    }

    override func otherMouseDragged(with event: NSEvent) {
        let point = convert(event.locationInWindow, from: nil)
        if let previousDragPoint {
            inputDelegate?.viewportDragged(
                CGPoint(x: point.x - previousDragPoint.x, y: point.y - previousDragPoint.y),
                shiftHeld: event.modifierFlags.contains(.shift)
            )
        }
        previousDragPoint = point
    }

    override func otherMouseUp(with event: NSEvent) {
        previousDragPoint = nil
        inputDelegate?.viewportDragEnded()
    }

    override func scrollWheel(with event: NSEvent) {
        inputDelegate?.viewportScrolled(event)
    }

    override func magnify(with event: NSEvent) {
        inputDelegate?.viewportMagnified(event.magnification)
    }
}

typealias MetalViewportRenderer = MetalCADViewport.Renderer

struct MetalCADViewport: NSViewRepresentable {
    @Bindable var camera: ViewportCamera
    var cameraState: ViewportCamera.RenderState
    var choosingPlane: Bool
    var sketchPlane: ReferencePlane?
    var showOrigin: Bool
    var extrusionMesh: ExtrusionMesh?
    var displayStyle: ViewportDisplayStyle = .shaded
    var importedMeshes: [ExtrusionMesh] = []
    var onRightClick: ((CGPoint, CGSize) -> NSMenu?)? = nil

    func makeCoordinator() -> Renderer {
        let renderer = Renderer(
            camera: camera,
            choosingPlane: choosingPlane,
            sketchPlane: sketchPlane,
            showOrigin: showOrigin,
            extrusionMesh: extrusionMesh,
            importedMeshes: importedMeshes
        )
        renderer.displayStyle = displayStyle
        return renderer
    }

    func makeNSView(context: Context) -> CADMetalView {
        let view = CADMetalView(frame: .zero, device: MTLCreateSystemDefaultDevice())
        view.colorPixelFormat = .bgra8Unorm
        view.depthStencilPixelFormat = .depth32Float
        view.clearColor = MTLClearColor(red: 0.94, green: 0.945, blue: 0.95, alpha: 1)
        view.sampleCount = 1
        view.framebufferOnly = true
        view.isPaused = true
        view.enableSetNeedsDisplay = true
        view.inputDelegate = context.coordinator
        view.delegate = context.coordinator
        view.onRightClick = onRightClick
        context.coordinator.attach(to: view)
        return view
    }

    func updateNSView(_ view: CADMetalView, context: Context) {
        context.coordinator.camera = camera
        context.coordinator.choosingPlane = choosingPlane
        context.coordinator.sketchPlane = sketchPlane
        context.coordinator.showOrigin = showOrigin
        context.coordinator.displayStyle = displayStyle
        context.coordinator.extrusionMesh = extrusionMesh
        context.coordinator.importedMeshes = importedMeshes
        view.onRightClick = onRightClick
        view.setNeedsDisplay(view.bounds)
    }

    @MainActor
    final class Renderer: NSObject, MTKViewDelegate, ViewportInputDelegate {
        var camera: ViewportCamera
        var choosingPlane: Bool
        var sketchPlane: ReferencePlane?
        var showOrigin: Bool
        var extrusionMesh: ExtrusionMesh?
        var importedMeshes: [ExtrusionMesh] = []
        var displayStyle: ViewportDisplayStyle = .shaded
        private weak var view: CADMetalView?
        private let device: MTLDevice?
        private let queue: MTLCommandQueue?
        private var pipeline: MTLRenderPipelineState?
        private var depthState: MTLDepthStencilState?
        private var hiddenDepthState: MTLDepthStencilState?
        private var wireDepthState: MTLDepthStencilState?
        private var depthOnlyPipeline: MTLRenderPipelineState?

        init(
            camera: ViewportCamera,
            choosingPlane: Bool,
            sketchPlane: ReferencePlane?,
            showOrigin: Bool,
            extrusionMesh: ExtrusionMesh?,
            importedMeshes: [ExtrusionMesh] = []
        ) {
            self.camera = camera
            self.choosingPlane = choosingPlane
            self.sketchPlane = sketchPlane
            self.showOrigin = showOrigin
            self.extrusionMesh = extrusionMesh
            self.importedMeshes = importedMeshes
            device = MTLCreateSystemDefaultDevice()
            queue = device?.makeCommandQueue()
            super.init()
            makePipeline()
        }

        func attach(to view: CADMetalView) {
            self.view = view
            view.inputDelegate = self
            view.delegate = self
        }

        func mtkView(_ view: MTKView, drawableSizeWillChange size: CGSize) {
            view.setNeedsDisplay(view.bounds)
        }

        func draw(in view: MTKView) {
            guard
                let device,
                let queue,
                let pipeline,
                let pass = view.currentRenderPassDescriptor,
                let drawable = view.currentDrawable,
                let commandBuffer = queue.makeCommandBuffer(),
                let encoder = commandBuffer.makeRenderCommandEncoder(descriptor: pass)
            else { return }

            var allMeshes: [ExtrusionMesh] = []
            if let extrusionMesh { allMeshes.append(extrusionMesh) }
            allMeshes.append(contentsOf: importedMeshes)
            let mapping = camera.depthMapping(for: allMeshes)
            let size = view.bounds.size
            var vertices = gradientVertices(in: size)
            let triangleStart = vertices.count
            for mesh in allMeshes {
                vertices.append(contentsOf: camera.triangleVertices(for: mesh, in: size, mapping: mapping))
            }
            let lineStart = vertices.count
            vertices.append(contentsOf: camera.lineVertices(in: size, choosingPlane: choosingPlane, sketchPlane: sketchPlane, showOrigin: showOrigin))
            let edgeStart = vertices.count
            if displayStyle != .shaded {
                for mesh in allMeshes {
                    vertices.append(contentsOf: camera.edgeVertices(for: mesh, in: size, mapping: mapping))
                }
            }
            let hiddenStart = vertices.count
            if displayStyle == .hiddenLinesVisible {
                for mesh in allMeshes {
                    vertices.append(contentsOf: camera.edgeVertices(for: mesh, in: size, dashed: true, mapping: mapping))
                }
            }
            guard let buffer = device.makeBuffer(bytes: vertices, length: MemoryLayout<GPUVertex>.stride * vertices.count) else {
                encoder.endEncoding()
                return
            }

            encoder.setRenderPipelineState(pipeline)
            if let depthState { encoder.setDepthStencilState(depthState) }
            encoder.setVertexBuffer(buffer, offset: 0, index: 0)
            encoder.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: triangleStart)
            if displayStyle != .wireframe {
                if displayStyle == .hiddenLinesRemoved || displayStyle == .hiddenLinesVisible {
                    if let depthOnlyPipeline { encoder.setRenderPipelineState(depthOnlyPipeline) }
                }
                encoder.drawPrimitives(type: .triangle, vertexStart: triangleStart, vertexCount: lineStart - triangleStart)
                encoder.setRenderPipelineState(pipeline)
            }
            encoder.drawPrimitives(type:.line,vertexStart:lineStart,vertexCount:edgeStart-lineStart)
            if displayStyle == .wireframe { encoder.setDepthStencilState(wireDepthState) }
            encoder.drawPrimitives(type:.line,vertexStart:edgeStart,vertexCount:hiddenStart-edgeStart)
            if displayStyle == .hiddenLinesVisible {
                encoder.setDepthStencilState(hiddenDepthState)
                encoder.drawPrimitives(type:.line,vertexStart:hiddenStart,vertexCount:vertices.count-hiddenStart)
            }
            encoder.endEncoding()
            commandBuffer.present(drawable)
            commandBuffer.commit()
        }

        func viewportDragBegan(at point: CGPoint, size: CGSize) {
            var allMeshes: [ExtrusionMesh] = []
            if let extrusionMesh { allMeshes.append(extrusionMesh) }
            allMeshes.append(contentsOf: importedMeshes)
            camera.beginOrbit(at: point, in: size, meshes: allMeshes)
        }

        func viewportDragEnded() { camera.endOrbit(); redraw() }

        func viewportDragged(_ delta: CGPoint, shiftHeld: Bool) {
            if shiftHeld { camera.pan(by: delta) }
            else { camera.orbit(by: delta) }
            redraw()
        }

        func viewportScrolled(_ event: NSEvent) {
            if event.hasPreciseScrollingDeltas {
                camera.pan(by: CGPoint(x: event.scrollingDeltaX, y: event.scrollingDeltaY))
            } else {
                camera.zoom(by: exp(event.scrollingDeltaY * 0.003))
            }
            redraw()
        }

        func viewportMagnified(_ amount: CGFloat) {
            camera.zoom(by: 1 + amount)
            redraw()
        }

        private func redraw() {
            view?.setNeedsDisplay(view?.bounds ?? .zero)
        }

        private func makePipeline() {
            guard let device, let library = device.makeDefaultLibrary() else {
                NSLog("openSolid could not load the default Metal shader library.")
                return
            }
            do {
                let descriptor = MTLRenderPipelineDescriptor()
                descriptor.vertexFunction = library.makeFunction(name: "viewport_vertex")
                descriptor.fragmentFunction = library.makeFunction(name: "viewport_fragment")
                descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm
                descriptor.depthAttachmentPixelFormat = .depth32Float
                pipeline = try device.makeRenderPipelineState(descriptor: descriptor)
                descriptor.colorAttachments[0].writeMask = []
                depthOnlyPipeline = try device.makeRenderPipelineState(descriptor: descriptor)
                let depthDescriptor = MTLDepthStencilDescriptor()
                depthDescriptor.depthCompareFunction = .lessEqual
                depthDescriptor.isDepthWriteEnabled = true
                depthState = device.makeDepthStencilState(descriptor: depthDescriptor)
                depthDescriptor.isDepthWriteEnabled=false
                depthDescriptor.depthCompareFunction = .greater
                hiddenDepthState=device.makeDepthStencilState(descriptor:depthDescriptor)
                depthDescriptor.depthCompareFunction = .always
                wireDepthState=device.makeDepthStencilState(descriptor:depthDescriptor)
            } catch {
                NSLog("openSolid Metal viewport pipeline failed: %@", error.localizedDescription)
            }
        }
    }
}

struct MetalViewportSurface: View {
    @Bindable var camera: ViewportCamera
    var choosingPlane: Bool
    var sketchPlane: ReferencePlane?
    var showOrigin: Bool
    var extrusionMesh: ExtrusionMesh?
    var displayStyle: ViewportDisplayStyle = .shaded
    var importedMeshes: [ExtrusionMesh] = []
    var onRightClick: ((CGPoint, CGSize) -> NSMenu?)? = nil

    var body: some View {
        let cameraState = camera.renderState
        Group {
            if MTLCreateSystemDefaultDevice() != nil {
                MetalCADViewport(
                    camera: camera,
                    cameraState: cameraState,
                    choosingPlane: choosingPlane,
                    sketchPlane: sketchPlane,
                    showOrigin: showOrigin,
                    extrusionMesh: extrusionMesh,
                    displayStyle: displayStyle,
                    importedMeshes: importedMeshes,
                    onRightClick: onRightClick
                )
            } else {
                ZStack {
                    LinearGradient(colors: [.gray.opacity(0.2), .white], startPoint: .top, endPoint: .bottom)
                    ContentUnavailableView("Metal 不可用", systemImage: "exclamationmark.triangle", description: Text("此 Mac 没有可用的 Metal 图形设备。"))
                }
            }
        }
    }
}

private func gradientVertices(in size: CGSize) -> [GPUVertex] {
    let top = SIMD4<Float>(0.80, 0.81, 0.82, 1)
    let bottom = SIMD4<Float>(1, 1, 1, 1)
    let topLeft = vertex(at: CGPoint(x: 0, y: 0), in: size, color: top, depth: 1)
    let topRight = vertex(at: CGPoint(x: size.width, y: 0), in: size, color: top, depth: 1)
    let bottomLeft = vertex(at: CGPoint(x: 0, y: size.height), in: size, color: bottom, depth: 1)
    let bottomRight = vertex(at: CGPoint(x: size.width, y: size.height), in: size, color: bottom, depth: 1)
    return [topLeft, topRight, bottomLeft, bottomLeft, topRight, bottomRight]
}
