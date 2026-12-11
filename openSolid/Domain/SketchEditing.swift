import Foundation
import CoreGraphics

enum SketchRelationKind: String, Codable, CaseIterable, Identifiable {
    case horizontal = "水平"
    case vertical = "竖直"
    case fixed = "固定"
    var id: String { rawValue }
}

/// Pure geometry edits. Each drag is evaluated against the original entity,
/// avoiding accumulated numerical drift during mouse movement.
enum SketchEditing {
    enum Handle: Equatable { case body, start, end, radius, arcEnd, ellipseMinor, splinePoint(Int), corner(Int), polygonVertex(Int) }

    static func handle(at point: CGPoint, entity: SketchEntity, tolerance: CGFloat) -> Handle {
        func near(_ target: CGPoint) -> Bool { hypot(point.x-target.x, point.y-target.y) <= tolerance }
        if let vertices = entity.rectangleCorners {
            if let index = vertices.firstIndex(where: { near($0) }) { return .corner(index) }
            return .body
        }
        if entity.polygonCircleMode != nil {
            if near(entity.start) { return .start }
            if let index = entity.polygonVertices.firstIndex(where: { near($0) }) { return .polygonVertex(index) }
            return .body
        }
        if entity.tool == .spline, let points=entity.splinePoints,
           let index=points.firstIndex(where: { near($0) }) { return .splinePoint(index) }
        if near(entity.start) { return .start }
        if entity.tool == .ellipse, let minor=entity.ellipseMinorEnd, near(minor) { return .ellipseMinor }
        if entity.tool == .arc {
            if near(entity.arcEndPoint) { return .arcEnd }
            if near(entity.end) { return .end }
            return .radius
        }
        if entity.tool == .circle { return .radius }
        if near(entity.end) { return .end }
        return .body
    }

    static func drag(_ original: SketchEntity, handle: Handle, from start: CGPoint, to end: CGPoint) -> SketchEntity {
        guard !(original.relations ?? []).contains(.fixed) else { return original }
        var result = original
        let dx = end.x-start.x, dy = end.y-start.y
        switch handle {
        case .body:
            result.start = CGPoint(x: original.start.x+dx, y: original.start.y+dy)
            result.end = CGPoint(x: original.end.x+dx, y: original.end.y+dy)
            result.rectangleCorners = original.rectangleCorners?.map { CGPoint(x: $0.x+dx,y: $0.y+dy) }
            if let minor=original.ellipseMinorEnd { result.ellipseMinorEnd=CGPoint(x:minor.x+dx,y:minor.y+dy) }
            if let center=original.slotArcCenter { result.slotArcCenter=CGPoint(x:center.x+dx,y:center.y+dy) }
            if let points=original.splinePoints { result.splinePoints=points.map { CGPoint(x:$0.x+dx,y:$0.y+dy) } }
        case .start:
            result.start = CGPoint(x: original.start.x+dx, y: original.start.y+dy)
            if original.tool == .circle || original.tool == .arc || original.tool == .ellipse || original.tool == .point || original.tool == .text || original.polygonCircleMode != nil {
                result.end = CGPoint(x: original.end.x+dx, y: original.end.y+dy)
            }
            if original.tool == .spline, var points=original.splinePoints, !points.isEmpty { points[0]=result.start; result.splinePoints=points }
        case .end:
            result.end = CGPoint(x: original.end.x+dx, y: original.end.y+dy)
            if original.tool == .spline, var points=original.splinePoints, !points.isEmpty { points[points.count-1]=result.end; result.splinePoints=points }
            if original.tool == .ellipse, let minor=original.ellipseMinorEnd {
                let angle=atan2(result.end.y-original.start.y,result.end.x-original.start.x)
                let radius=hypot(minor.x-original.start.x,minor.y-original.start.y)
                let oldCross=(original.end.x-original.start.x)*(minor.y-original.start.y)-(original.end.y-original.start.y)*(minor.x-original.start.x)
                let sign:CGFloat=oldCross >= 0 ? 1 : -1
                result.ellipseMinorEnd=CGPoint(x:original.start.x-sign*radius*sin(angle),y:original.start.y+sign*radius*cos(angle))
            }
        case .ellipseMinor:
            guard original.tool == .ellipse, original.ellipseMinorEnd != nil else { return original }
            let u=CGPoint(x:original.end.x-original.start.x,y:original.end.y-original.start.y)
            let length=hypot(u.x,u.y)
            guard length>1e-8 else { return original }
            let normal=CGPoint(x:-u.y/length,y:u.x/length)
            let projection=(end.x-original.start.x)*normal.x+(end.y-original.start.y)*normal.y
            guard abs(projection)>1e-8 else { return original }
            result.ellipseMinorEnd=CGPoint(x:original.start.x+normal.x*projection,y:original.start.y+normal.y*projection)
        case .splinePoint(let index):
            guard original.tool == .spline, var points=original.splinePoints, points.indices.contains(index) else { return original }
            points[index]=CGPoint(x:points[index].x+dx,y:points[index].y+dy)
            result.splinePoints=points
            result.start=points[0]
            result.end=points[points.count-1]
        case .arcEnd:
            let first = atan2(original.end.y-original.start.y,original.end.x-original.start.x)
            let last = atan2(end.y-original.start.y,end.x-original.start.x)
            let sweep = original.arcSweep >= 0 ? SketchArcGeometry.positive(last-first) : -SketchArcGeometry.positive(first-last)
            if abs(sweep) > 1e-8 { result.arcSweepRadians = Double(sweep) }
        case .radius:
            if original.tool == .arc {
                let factor = hypot(end.x-original.start.x,end.y-original.start.y)/max(original.arcRadius,1e-8)
                result.end = CGPoint(x: original.start.x+(original.end.x-original.start.x)*factor,y: original.start.y+(original.end.y-original.start.y)*factor)
            } else { result.end = end }
        case .polygonVertex(let index):
            let vertices = original.polygonVertices
            guard vertices.indices.contains(index) else { return original }
            let target = CGPoint(x: vertices[index].x+dx-original.start.x,y: vertices[index].y+dy-original.start.y)
            let count = CGFloat(vertices.count)
            let radius = hypot(target.x,target.y)*(original.polygonCircleMode == .inscribed ? cos(.pi/count) : 1)
            guard radius > 1e-8 else { return original }
            let angle = atan2(target.y,target.x)-CGFloat(index)*2 * .pi/count-(original.polygonCircleMode == .inscribed ? .pi/count : 0)
            result.end = CGPoint(x: original.start.x+radius*cos(angle),y: original.start.y+radius*sin(angle))
        case .corner(let index):
            guard var vertices = original.rectangleCorners, vertices.count == 4 else { return original }
            let opposite = (index+2)%4, next = (opposite+1)%4, previous = (opposite+3)%4
            let anchor = vertices[opposite]
            let u = CGPoint(x: vertices[next].x-anchor.x,y: vertices[next].y-anchor.y)
            let v = CGPoint(x: vertices[previous].x-anchor.x,y: vertices[previous].y-anchor.y)
            let target = CGPoint(x: vertices[index].x+dx-anchor.x,y: vertices[index].y+dy-anchor.y)
            let determinant = u.x*v.y-u.y*v.x
            guard abs(determinant) > 1e-12 else { return original }
            let su = (target.x*v.y-target.y*v.x)/determinant
            let sv = (u.x*target.y-u.y*target.x)/determinant
            guard abs(su) > 1e-8, abs(sv) > 1e-8 else { return original }
            vertices[next] = CGPoint(x: anchor.x+su*u.x,y: anchor.y+su*u.y)
            vertices[previous] = CGPoint(x: anchor.x+sv*v.x,y: anchor.y+sv*v.y)
            vertices[index] = CGPoint(x: anchor.x+su*u.x+sv*v.x,y: anchor.y+su*u.y+sv*v.y)
            result.rectangleCorners = vertices
            result.start = vertices[0]
            result.end = vertices[2]
        }
        return enforce(result, anchorEnd: handle == .start)
    }

    static func enforce(_ entity: SketchEntity, anchorEnd: Bool = false) -> SketchEntity {
        var result = entity
        if entity.tool == .point {
            for relation in entity.relations ?? [] {
                if relation == .horizontal { result.start.y = 0 }
                if relation == .vertical { result.start.x = 0 }
            }
            result.end=result.start
            return result
        }
        if entity.tool == .circle || entity.tool == .arc {
            var dx: CGFloat = 0, dy: CGFloat = 0
            for relation in entity.relations ?? [] {
                if relation == .horizontal { dy = -result.start.y }
                if relation == .vertical { dx = -result.start.x }
            }
            result.start = CGPoint(x: result.start.x+dx,y: result.start.y+dy)
            result.end = CGPoint(x: result.end.x+dx,y: result.end.y+dy)
            return result
        }
        guard entity.tool == .line else { return result }
        for relation in entity.relations ?? [] {
            switch relation {
            case .horizontal:
                if anchorEnd { result.start.y = result.end.y } else { result.end.y = result.start.y }
            case .vertical:
                if anchorEnd { result.start.x = result.end.x } else { result.end.x = result.start.x }
            case .fixed: break
            }
        }
        return result
    }
}

enum SketchCircleMethod: String, CaseIterable, Identifiable {
    case center = "圆心圆"
    case perimeter = "周边圆（三点）"
    var id: String { rawValue }
}

enum SketchRectangleMethod: String, CaseIterable, Identifiable {
    case corner = "边角矩形"
    case center = "中心矩形"
    case threePointCorner = "三点边角矩形"
    case threePointCenter = "三点中心矩形"
    case parallelogram = "平行四边形"
    var requiresThreePoints: Bool { self != .corner && self != .center }
    var id: String { rawValue }
}

enum SketchConstruction {
    static func circle(through a: CGPoint, _ b: CGPoint, _ c: CGPoint) -> SketchEntity? {
        // Translate before solving to avoid cancellation at large coordinates.
        let bx = b.x-a.x, by = b.y-a.y, cx = c.x-a.x, cy = c.y-a.y
        let determinant = 2*(bx*cy-by*cx)
        let scale = max(bx*bx+by*by, cx*cx+cy*cy)
        guard scale > 1e-16, abs(determinant) > scale*1e-10 else { return nil }
        let bb = bx*bx+by*by, cc = cx*cx+cy*cy
        let center = CGPoint(x: a.x+(cy*bb-by*cc)/determinant, y: a.y+(bx*cc-cx*bb)/determinant)
        guard center.x.isFinite, center.y.isFinite else { return nil }
        return SketchEntity(tool: .circle, start: center, end: a)
    }

    static func rectangle(through a: CGPoint, _ b: CGPoint, _ c: CGPoint, method: SketchRectangleMethod) -> SketchEntity? {
        let dx = b.x-a.x, dy = b.y-a.y, length = hypot(dx, dy)
        guard length > 1e-8 else { return nil }
        var vertices: [CGPoint]
        if method == .parallelogram {
            let vx = c.x-b.x, vy = c.y-b.y
            guard abs(dx*vy-dy*vx) > length*hypot(vx, vy)*1e-8 else { return nil }
            vertices = [a,b,c,CGPoint(x: a.x+vx,y: a.y+vy)]
        } else {
            let nx = -dy/length, ny = dx/length
            let height = (c.x-b.x)*nx+(c.y-b.y)*ny
            guard abs(height) > 1e-8 else { return nil }
            if method == .threePointCenter {
                vertices = [CGPoint(x: a.x-dx-nx*height,y: a.y-dy-ny*height),
                            CGPoint(x: b.x-nx*height,y: b.y-ny*height),
                            CGPoint(x: b.x+nx*height,y: b.y+ny*height),
                            CGPoint(x: a.x-dx+nx*height,y: a.y-dy+ny*height)]
            } else {
                vertices = [a,b,CGPoint(x: b.x+nx*height,y: b.y+ny*height),CGPoint(x: a.x+nx*height,y: a.y+ny*height)]
            }
        }
        var entity = SketchEntity(tool: .rectangle, start: vertices[0], end: vertices[2])
        entity.rectangleCorners = vertices
        return entity
    }

    static func rectangle(from start: CGPoint, to end: CGPoint, method: SketchRectangleMethod) -> SketchEntity {
        let corner = method == .center ? CGPoint(x: 2*start.x-end.x, y: 2*start.y-end.y) : start
        return SketchEntity(tool: .rectangle, start: corner, end: end)
    }
}

enum SketchParameter: String, Identifiable {
    case startX = "X 坐标"
    case startY = "Y 坐标"
    case endX = "终点 X"
    case endY = "终点 Y"
    case length = "长度"
    case angle = "角度（°）"
    case radius = "半径"
    case majorRadius = "主轴半径"
    case minorRadius = "次轴半径"
    case diameter = "圆直径"
    case sweep = "圆弧角度（°）"
    case width = "宽度"
    case slotWidth = "槽宽"
    case centerX = "圆心 X"
    case centerY = "圆心 Y"
    case height = "高度"
    var id: String { rawValue }

    static func fields(for tool: SketchTool) -> [Self] {
        switch tool {
        case .circle: [.startX, .startY, .radius]
        case .ellipse: [.startX,.startY,.majorRadius,.minorRadius,.angle]
        case .arc: [.startX, .startY, .radius, .sweep]
        case .slot: [.startX, .startY, .length, .slotWidth, .angle]
        case .point: [.startX,.startY]
        case .spline: [.startX,.startY,.endX,.endY]
        case .text: [.startX,.startY]
        case .line: [.length, .angle, .startX, .startY, .endX, .endY]
        case .rectangle: [.width, .height, .angle, .startX, .startY]
        case .polygon: [.startX, .startY, .diameter, .angle]
        case .select: []
        }
    }

    static func fields(for entity: SketchEntity) -> [Self] {
        if entity.tool == .slot, entity.slotArcCenter != nil { return [.centerX,.centerY,.radius,.sweep,.slotWidth] }
        return fields(for: entity.tool)
    }

    func value(in entity: SketchEntity) -> Double {
        switch self {
        case .startX: return Double(entity.start.x)
        case .startY: return Double(entity.start.y)
        case .endX: return Double(entity.end.x)
        case .endY: return Double(entity.end.y)
        case .length:
            if let center=entity.slotArcCenter, let sweep=entity.slotArcSweepRadians {
                let radius=Double(hypot(entity.start.x-center.x,entity.start.y-center.y))
                return radius*abs(sweep)+(entity.slotWidth ?? 0)
            }
            return entity.tool == .slot ? Double(hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y))+(entity.slotWidth ?? 0) : Double(hypot(entity.end.x-entity.start.x, entity.end.y-entity.start.y))
        case .radius: return entity.tool == .slot && entity.slotArcCenter != nil ? Double(hypot(entity.start.x-entity.slotArcCenter!.x,entity.start.y-entity.slotArcCenter!.y)) : Double(hypot(entity.end.x-entity.start.x, entity.end.y-entity.start.y))
        case .majorRadius: return Double(hypot(entity.end.x-entity.start.x, entity.end.y-entity.start.y))
        case .minorRadius: return Double(SketchEllipseGeometry.minorRadius(entity))
        case .sweep: return Double((entity.tool == .slot ? entity.slotArcSweepRadians ?? 0 : entity.arcSweep)*180 / .pi)
        case .slotWidth: return entity.slotWidth ?? 0
        case .centerX: return Double(entity.slotArcCenter?.x ?? 0)
        case .centerY: return Double(entity.slotArcCenter?.y ?? 0)
        case .diameter: return 2*Double(hypot(entity.end.x-entity.start.x,entity.end.y-entity.start.y))
        case .width, .height:
            let vertices = entity.rectangleVertices
            let index = self == .width ? 1 : 3
            return Double(hypot(vertices[index].x-vertices[0].x, vertices[index].y-vertices[0].y))
        case .angle:
            if entity.tool == .rectangle {
                let vertices = entity.rectangleVertices
                return Double(atan2(vertices[1].y-vertices[0].y,vertices[1].x-vertices[0].x)*180 / .pi)
            }
            return Double(atan2(entity.end.y-entity.start.y, entity.end.x-entity.start.x)*180 / .pi)
        }
    }

    func applying(_ value: Double, to entity: SketchEntity) -> SketchEntity? {
        guard value.isFinite, !(entity.relations ?? []).contains(.fixed) else { return nil }
        guard (self != .length && self != .radius && self != .majorRadius && self != .minorRadius && self != .diameter && self != .width && self != .height && self != .slotWidth) || value > 1e-8 else { return nil }
        if self == .angle && ((entity.relations ?? []).contains(.horizontal) || (entity.relations ?? []).contains(.vertical)) { return nil }
        var result = entity
        if entity.tool == .ellipse {
            let dx=entity.end.x-entity.start.x,dy=entity.end.y-entity.start.y
            let major=hypot(dx,dy),angle=atan2(dy,dx)
            let minor=SketchEllipseGeometry.minorRadius(entity)
            if self == .startX || self == .startY {
                if self == .startX { result.start.x=value } else { result.start.y=value }
                let delta=CGPoint(x:result.start.x-entity.start.x,y:result.start.y-entity.start.y)
                result.end=CGPoint(x:entity.end.x+delta.x,y:entity.end.y+delta.y)
                if let old=entity.ellipseMinorEnd { result.ellipseMinorEnd=CGPoint(x:old.x+delta.x,y:old.y+delta.y) }
            } else if self == .majorRadius { result.end=CGPoint(x:entity.start.x+CGFloat(value)*cos(angle),y:entity.start.y+CGFloat(value)*sin(angle)) }
            else if self == .minorRadius { result.ellipseMinorEnd=CGPoint(x:entity.start.x-CGFloat(value)*sin(angle),y:entity.start.y+CGFloat(value)*cos(angle)) }
            else if self == .angle {
                let theta=CGFloat(value) * .pi / 180
                result.end=CGPoint(x:entity.start.x+major*cos(theta),y:entity.start.y+major*sin(theta))
                result.ellipseMinorEnd=CGPoint(x:entity.start.x-minor*sin(theta),y:entity.start.y+minor*cos(theta))
            }
            return result
        }
        if entity.tool == .spline, var points=entity.splinePoints, !points.isEmpty {
            switch self {
            case .startX: points[0].x=value
            case .startY: points[0].y=value
            case .endX: points[points.count-1].x=value
            case .endY: points[points.count-1].y=value
            default: return nil
            }
            result.splinePoints=points; result.start=points[0]; result.end=points[points.count-1]
            return result
        }
        if entity.tool == .text, self == .startX || self == .startY {
            let dx=self == .startX ? CGFloat(value)-entity.start.x : 0
            let dy=self == .startY ? CGFloat(value)-entity.start.y : 0
            result.start=CGPoint(x:entity.start.x+dx,y:entity.start.y+dy)
            result.end=CGPoint(x:entity.end.x+dx,y:entity.end.y+dy)
            return result
        }
        if entity.tool == .slot {
            if let center=entity.slotArcCenter, entity.slotArcSweepRadians != nil {
                let dx=entity.start.x-center.x, dy=entity.start.y-center.y
                let radius=hypot(dx,dy), angle=atan2(dy,dx)
                if self == .centerX || self == .centerY {
                    var moved=center
                    if self == .centerX { moved.x=value } else { moved.y=value }
                    let tx=moved.x-center.x,ty=moved.y-center.y
                    result.slotArcCenter=moved
                    result.start=CGPoint(x:entity.start.x+tx,y:entity.start.y+ty)
                    result.end=CGPoint(x:entity.end.x+tx,y:entity.end.y+ty)
                } else if self == .radius {
                    guard value > (entity.slotWidth ?? 0)/2 else { return nil }
                    let factor=CGFloat(value)/max(radius,1e-8)
                    result.start=CGPoint(x:center.x+dx*factor,y:center.y+dy*factor)
                    result.end=CGPoint(x:center.x+(entity.end.x-center.x)*factor,y:center.y+(entity.end.y-center.y)*factor)
                } else if self == .sweep {
                    guard abs(value) > 1e-8, abs(value) < 360 else { return nil }
                    result.slotArcSweepRadians=value * .pi/180
                    result.end=CGPoint(x:center.x+radius*cos(angle+CGFloat(result.slotArcSweepRadians!)),y:center.y+radius*sin(angle+CGFloat(result.slotArcSweepRadians!)))
                } else if self == .slotWidth {
                    guard value < 2*radius else { return nil }
                    result.slotWidth=value
                }
                return result
            }
            let dx = entity.end.x-entity.start.x, dy = entity.end.y-entity.start.y
            let length = hypot(dx,dy), angle = atan2(dy,dx)
            if self == .startX || self == .startY {
                if self == .startX { result.start.x = value } else { result.start.y = value }
                result.end.x += result.start.x-entity.start.x; result.end.y += result.start.y-entity.start.y
            } else if self == .slotWidth {
                guard value < Double(length)+(entity.slotWidth ?? 0) else { return nil }
                result.slotWidth = value
            }
            else if self == .length {
                let centerDistance = max(1e-8,CGFloat(value)-CGFloat(entity.slotWidth ?? 0))
                result.end = CGPoint(x:entity.start.x+centerDistance*cos(angle),y:entity.start.y+centerDistance*sin(angle))
            } else if self == .angle {
                result.end = CGPoint(x:entity.start.x+length*cos(CGFloat(value) * .pi / 180),y:entity.start.y+length*sin(CGFloat(value) * .pi / 180))
            }
            return result
        }
        if entity.tool == .rectangle {
            var vertices = entity.rectangleVertices
            let origin = vertices[0]
            switch self {
            case .startX, .startY:
                let dx = self == .startX ? value-entity.start.x : 0
                let dy = self == .startY ? value-entity.start.y : 0
                vertices = vertices.map { CGPoint(x: $0.x+dx,y: $0.y+dy) }
            case .width, .height:
                let old = self.value(in: entity)
                guard old > 1e-8 else { return nil }
                let factor = value/old
                let u = CGPoint(x: vertices[1].x-origin.x,y: vertices[1].y-origin.y)
                let v = CGPoint(x: vertices[3].x-origin.x,y: vertices[3].y-origin.y)
                let ux = u.x*(self == .width ? factor : 1), uy = u.y*(self == .width ? factor : 1)
                let vx = v.x*(self == .height ? factor : 1), vy = v.y*(self == .height ? factor : 1)
                vertices = [origin,CGPoint(x: origin.x+ux,y: origin.y+uy),CGPoint(x: origin.x+ux+vx,y: origin.y+uy+vy),CGPoint(x: origin.x+vx,y: origin.y+vy)]
            case .angle:
                let rotation = (value-self.value(in: entity)) * .pi/180
                vertices = vertices.map {
                    let x = $0.x-origin.x, y = $0.y-origin.y
                    return CGPoint(x: origin.x+x*cos(rotation)-y*sin(rotation),y: origin.y+x*sin(rotation)+y*cos(rotation))
                }
            default: return nil
            }
            result.start = vertices[0]
            result.end = vertices[2]
            if entity.rectangleCorners != nil || self == .angle { result.rectangleCorners = vertices }
            return result
        }
        switch self {
        case .startX, .startY:
            let delta = value-self.value(in: entity)
            if self == .startX {
                result.start.x = value
                if entity.tool == .circle || entity.tool == .arc || entity.tool == .point || entity.polygonCircleMode != nil { result.end.x += delta }
            } else {
                result.start.y = value
                if entity.tool == .circle || entity.tool == .arc || entity.tool == .point || entity.polygonCircleMode != nil { result.end.y += delta }
            }
        case .minorRadius, .majorRadius: return nil
        case .sweep:
            guard entity.tool == .arc, abs(value) > 1e-8, abs(value) < 360 else { return nil }
            result.arcSweepRadians = value * .pi/180
        case .width, .height, .slotWidth, .centerX, .centerY: return nil
        case .endX: result.end.x = value
        case .endY: result.end.y = value
        case .length, .radius, .diameter, .angle:
            let length = self == .angle ? SketchParameter.length.value(in: entity) : (self == .diameter ? value/2 : value)
            let angle = self == .angle ? value * .pi/180 : atan2(entity.end.y-entity.start.y, entity.end.x-entity.start.x)
            result.end = CGPoint(x: entity.start.x+length*cos(angle), y: entity.start.y+length*sin(angle))
        }
        return SketchEditing.enforce(result)
    }
}


enum SketchPolygonCircleMode: String, Codable, CaseIterable, Identifiable {
    case inscribed = "内切圆"
    case circumscribed = "外接圆"
    var id: String { rawValue }
}

enum SketchLineMethod: String, CaseIterable, Identifiable {
    case segment = "直线"
    case midpoint = "中点线"
    case centerline = "中心线"
    var id: String { rawValue }
}

extension SketchConstruction {
    static func line(from first: CGPoint, to second: CGPoint, method: SketchLineMethod) -> SketchEntity {
        let start = method == .midpoint ? CGPoint(x: 2*first.x-second.x,y: 2*first.y-second.y) : first
        return SketchEntity(tool: .line,start: start,end: second,isConstruction: method == .centerline)
    }
}

extension SketchConstruction {
    /// Clip an infinite line against a viewport without arbitrary extension factors.
    static func clippedLine(from start: CGPoint, to end: CGPoint, in rect: CGRect) -> (CGPoint,CGPoint)? {
        let dx = end.x-start.x, dy = end.y-start.y
        guard hypot(dx,dy) > 1e-12 else { return nil }
        var lower = -CGFloat.infinity, upper = CGFloat.infinity
        for (origin,direction,minimum,maximum) in [(start.x,dx,rect.minX,rect.maxX),(start.y,dy,rect.minY,rect.maxY)] {
            if abs(direction) < 1e-12 {
                guard origin >= minimum && origin <= maximum else { return nil }
            } else {
                let a = (minimum-origin)/direction, b = (maximum-origin)/direction
                lower = max(lower,min(a,b)); upper = min(upper,max(a,b))
            }
        }
        guard lower <= upper, lower.isFinite, upper.isFinite else { return nil }
        return (CGPoint(x: start.x+lower*dx,y: start.y+lower*dy),CGPoint(x: start.x+upper*dx,y: start.y+upper*dy))
    }
}

struct SketchFilletMetadata: Codable, Equatable {
    var firstLineID: UUID
    var secondLineID: UUID
    var cornerPoint: CGPoint
    var radius: Double
}

enum SketchCornerConflictReason: Equatable {
    case fixedNeighbor(UUID)
    case drivingSize(UUID)
    case dimensionConstraint(UUID)
    case tangentAttachmentDependency(UUID)
    case conflictingLink(UUID, SketchLink.Kind)

    var message: String {
        switch self {
        case .fixedNeighbor:
            return "邻边包含固定约束，请先解除固定后再创建圆角／倒角。"
        case .drivingSize:
            return "邻边包含驱动尺寸约束，请先解除尺寸后再创建圆角／倒角。"
        case .dimensionConstraint:
            return "邻边关联了智能尺寸约束，请先删除相关尺寸后再创建圆角／倒角。"
        case .tangentAttachmentDependency:
            return "邻边存在相切圆弧依赖，无法直接裁剪创建圆角／倒角。"
        case .conflictingLink(_, let kind):
            return "邻边存在“\(kind.rawValue)”约束关系，请先解除后再创建圆角／倒角。"
        }
    }
}

struct SketchCornerConstraintValidation: Equatable {
    var consumedLinkIDs: [UUID]
    var conflict: SketchCornerConflictReason?
    var isAllowed: Bool { conflict == nil }
}

/// A corner edit preserves line identifiers; callers check relationships before committing.
enum SketchCornerGeometry {
    static func create(first: SketchEntity, second: SketchEntity, corner: CGPoint, size: CGFloat, fillet: Bool) -> (SketchEntity, SketchEntity, SketchEntity)? {
        create(first: first, second: second, corner: corner, size: size, fillet: fillet, firstHint: nil, secondHint: nil)
    }

    static func create(
        first: SketchEntity,
        second: SketchEntity,
        corner: CGPoint,
        size: CGFloat,
        fillet: Bool,
        firstHint: CGPoint?,
        secondHint: CGPoint?
    ) -> (SketchEntity, SketchEntity, SketchEntity)? {
        guard size.isFinite, size > 0,
              corner.x.isFinite, corner.y.isFinite,
              first.tool == .line, first.isInfinite != true,
              second.tool == .line, second.isInfinite != true,
              let firstRay = chooseRay(for: first, from: corner, hint: firstHint),
              let secondRay = chooseRay(for: second, from: corner, hint: secondHint) else {
            return nil
        }
        return buildCorner(
            first: first,
            firstRay: firstRay,
            second: second,
            secondRay: secondRay,
            corner: corner,
            size: size,
            fillet: fillet
        )
    }

    static func validateCornerConstraints(
        first: SketchEntity,
        second: SketchEntity,
        corner: CGPoint,
        firstHint: CGPoint? = nil,
        secondHint: CGPoint? = nil,
        entities: [SketchEntity],
        links: [SketchLink],
        dimensions: [SketchDimensionConstraint]
    ) -> SketchCornerConstraintValidation {
        if (first.relations ?? []).contains(.fixed) {
            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .fixedNeighbor(first.id))
        }
        if (second.relations ?? []).contains(.fixed) {
            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .fixedNeighbor(second.id))
        }
        if first.drivingSize != nil {
            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .drivingSize(first.id))
        }
        if second.drivingSize != nil {
            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .drivingSize(second.id))
        }
        if let dim = dimensions.first(where: { $0.references(first.id) || $0.references(second.id) }) {
            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .dimensionConstraint(dim.id))
        }
        if let sourceID = first.tangentAttachment?.sourceEntityID ?? second.tangentAttachment?.sourceEntityID ??
            entities.first(where: { $0.tangentAttachment?.sourceEntityID == first.id || $0.tangentAttachment?.sourceEntityID == second.id })?.tangentAttachment?.sourceEntityID {
            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .tangentAttachmentDependency(sourceID))
        }

        let firstTrimmedPos: SketchPointReference.Position
        if let ray = chooseRay(for: first, from: corner, hint: firstHint) {
            firstTrimmedPos = ray.keepEnd ? .start : .end
        } else {
            let dStart = hypot(corner.x - first.start.x, corner.y - first.start.y)
            let dEnd = hypot(corner.x - first.end.x, corner.y - first.end.y)
            firstTrimmedPos = dStart <= dEnd ? .start : .end
        }

        let secondTrimmedPos: SketchPointReference.Position
        if let ray = chooseRay(for: second, from: corner, hint: secondHint) {
            secondTrimmedPos = ray.keepEnd ? .start : .end
        } else {
            let dStart = hypot(corner.x - second.start.x, corner.y - second.start.y)
            let dEnd = hypot(corner.x - second.end.x, corner.y - second.end.y)
            secondTrimmedPos = dStart <= dEnd ? .start : .end
        }

        let firstTrimmedRef = SketchPointReference(entityID: first.id, position: firstTrimmedPos)
        let secondTrimmedRef = SketchPointReference(entityID: second.id, position: secondTrimmedPos)
        let firstTrimmedPoint = firstTrimmedPos == .start ? first.start : first.end
        let secondTrimmedPoint = secondTrimmedPos == .start ? second.start : second.end

        var consumedLinkIDs: [UUID] = []
        for link in links {
            let touchesFirst = link.first.entityID == first.id || link.second.entityID == first.id || link.axisEntityID == first.id
            let touchesSecond = link.first.entityID == second.id || link.second.entityID == second.id || link.axisEntityID == second.id
            guard touchesFirst || touchesSecond else { continue }

            if link.kind == .coincident {
                let joinsTrimmedEndpoints =
                    (link.first == firstTrimmedRef && link.second == secondTrimmedRef) ||
                    (link.first == secondTrimmedRef && link.second == firstTrimmedRef)
                if joinsTrimmedEndpoints,
                   hypot(firstTrimmedPoint.x - corner.x, firstTrimmedPoint.y - corner.y) < 1e-5,
                   hypot(secondTrimmedPoint.x - corner.x, secondTrimmedPoint.y - corner.y) < 1e-5 {
                    consumedLinkIDs.append(link.id)
                    continue
                }
                if link.first == firstTrimmedRef || link.second == firstTrimmedRef ||
                    link.first == secondTrimmedRef || link.second == secondTrimmedRef {
                    return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .conflictingLink(link.id, .coincident))
                }
                // Far-end coincident links are preserved safely when trimming at `corner`.
                continue
            }

            return SketchCornerConstraintValidation(consumedLinkIDs: [], conflict: .conflictingLink(link.id, link.kind))
        }

        return SketchCornerConstraintValidation(consumedLinkIDs: consumedLinkIDs, conflict: nil)
    }

    static func updateFilletRadius(
        arcID: UUID,
        newRadius: Double,
        filletInfo: SketchFilletMetadata,
        in entities: [SketchEntity]
    ) -> (entities: [SketchEntity], metadata: SketchFilletMetadata)? {
        guard newRadius.isFinite, newRadius > 1e-6,
              let arcIndex = entities.firstIndex(where: { $0.id == arcID && $0.tool == .arc }),
              let firstIndex = entities.firstIndex(where: { $0.id == filletInfo.firstLineID && $0.tool == .line && $0.isInfinite != true }),
              let secondIndex = entities.firstIndex(where: { $0.id == filletInfo.secondLineID && $0.tool == .line && $0.isInfinite != true }),
              firstIndex != secondIndex else {
            return nil
        }

        let arc = entities[arcIndex]
        let first = entities[firstIndex]
        let second = entities[secondIndex]
        guard !(first.relations ?? []).contains(.fixed), !(second.relations ?? []).contains(.fixed) else {
            return nil
        }

        // Recompute the current infinite-line intersection `C` of `first` and `second`.
        let r = CGPoint(x: first.end.x - first.start.x, y: first.end.y - first.start.y)
        let s = CGPoint(x: second.end.x - second.start.x, y: second.end.y - second.start.y)
        let rLen = hypot(r.x, r.y)
        let sLen = hypot(s.x, s.y)
        guard rLen > 1e-8, sLen > 1e-8 else { return nil }
        let den = r.x * s.y - r.y * s.x
        guard abs(den) > 1e-6 * rLen * sLen else { return nil }
        let q = CGPoint(x: second.start.x - first.start.x, y: second.start.y - first.start.y)
        let t = (q.x * s.y - q.y * s.x) / den
        let corner = CGPoint(x: first.start.x + t * r.x, y: first.start.y + t * r.y)
        guard corner.x.isFinite, corner.y.isFinite else { return nil }

        guard let firstRay = chooseRayForRadiusUpdate(line: first, corner: corner, arc: arc, oldCorner: filletInfo.cornerPoint),
              let secondRay = chooseRayForRadiusUpdate(line: second, corner: corner, arc: arc, oldCorner: filletInfo.cornerPoint) else {
            return nil
        }

        guard let (trimmedFirst, trimmedSecond, builtArc) = buildCorner(
            first: first,
            firstRay: firstRay,
            second: second,
            secondRay: secondRay,
            corner: corner,
            size: CGFloat(newRadius),
            fillet: true
        ) else {
            return nil
        }

        var updated = entities
        updated[firstIndex] = trimmedFirst
        updated[secondIndex] = trimmedSecond
        var updatedArc = arc
        updatedArc.start = builtArc.start
        updatedArc.end = builtArc.end
        updatedArc.arcSweepRadians = builtArc.arcSweepRadians
        updatedArc.drivingSize = newRadius
        updated[arcIndex] = updatedArc

        let updatedMetadata = SketchFilletMetadata(
            firstLineID: filletInfo.firstLineID,
            secondLineID: filletInfo.secondLineID,
            cornerPoint: corner,
            radius: newRadius
        )
        return (updated, updatedMetadata)
    }

    private struct RayChoice {
        var direction: CGPoint
        var length: CGFloat
        var keepEnd: Bool
    }

    private static func unit(_ from: CGPoint, _ to: CGPoint) -> CGPoint {
        let dx = to.x - from.x, dy = to.y - from.y
        let n = max(hypot(dx, dy), 1e-12)
        return CGPoint(x: dx / n, y: dy / n)
    }

    private static func chooseRay(for line: SketchEntity, from corner: CGPoint, hint: CGPoint?) -> RayChoice? {
        let dx = line.end.x - line.start.x, dy = line.end.y - line.start.y
        let lenSq = dx * dx + dy * dy
        guard lenSq > 1e-16 else { return nil }
        let dStart = hypot(corner.x - line.start.x, corner.y - line.start.y)
        let dEnd = hypot(corner.x - line.end.x, corner.y - line.end.y)
        let t = ((corner.x - line.start.x) * dx + (corner.y - line.start.y) * dy) / lenSq
        let isInterior = t > 1e-6 && t < 1 - 1e-6 && dStart > 1e-6 && dEnd > 1e-6

        let keepEnd: Bool
        if isInterior {
            let uEnd = unit(corner, line.end)
            if let hint {
                let hx = hint.x - corner.x, hy = hint.y - corner.y
                let hLen = hypot(hx, hy)
                let proj = hx * uEnd.x + hy * uEnd.y
                if hLen > 1e-9, abs(proj) > 1e-9 * hLen {
                    keepEnd = proj > 0
                } else {
                    keepEnd = dEnd >= dStart
                }
            } else {
                keepEnd = dEnd >= dStart
            }
        } else {
            keepEnd = dStart < dEnd
        }

        let target = keepEnd ? line.end : line.start
        let rayLength = keepEnd ? dEnd : dStart
        guard rayLength > 1e-6 else { return nil }
        return RayChoice(direction: unit(corner, target), length: rayLength, keepEnd: keepEnd)
    }

    private static func chooseRayForRadiusUpdate(
        line: SketchEntity,
        corner: CGPoint,
        arc: SketchEntity,
        oldCorner: CGPoint
    ) -> RayChoice? {
        let arcP0 = arc.end
        let arcP1 = arc.arcEndPoint
        let startArcDist = min(hypot(line.start.x - arcP0.x, line.start.y - arcP0.y),
                               hypot(line.start.x - arcP1.x, line.start.y - arcP1.y))
        let endArcDist = min(hypot(line.end.x - arcP0.x, line.end.y - arcP0.y),
                             hypot(line.end.x - arcP1.x, line.end.y - arcP1.y))

        let trimIsStart: Bool
        if min(startArcDist, endArcDist) < 1e-4 && abs(startArcDist - endArcDist) > 1e-4 {
            trimIsStart = startArcDist < endArcDist
        } else {
            let dStartCorner = hypot(corner.x - line.start.x, corner.y - line.start.y)
            let dEndCorner = hypot(corner.x - line.end.x, corner.y - line.end.y)
            let segLen = hypot(line.end.x - line.start.x, line.end.y - line.start.y)
            if dStartCorner + dEndCorner <= segLen + 1e-5 {
                // Intersection lies inside the segment; use oldCorner to identify which end was trimmed.
                let dStartOld = hypot(oldCorner.x - line.start.x, oldCorner.y - line.start.y)
                let dEndOld = hypot(oldCorner.x - line.end.x, oldCorner.y - line.end.y)
                trimIsStart = dStartOld <= dEndOld
            } else {
                trimIsStart = dStartCorner <= dEndCorner
            }
        }

        let keepEnd = trimIsStart
        let farEnd = keepEnd ? line.end : line.start
        let trimEnd = keepEnd ? line.start : line.end
        // Verify the intersection has not crossed beyond farEnd (which would invert the segment).
        let toFarFromCorner = CGPoint(x: farEnd.x - corner.x, y: farEnd.y - corner.y)
        let toFarFromTrim = CGPoint(x: farEnd.x - trimEnd.x, y: farEnd.y - trimEnd.y)
        guard (toFarFromCorner.x * toFarFromTrim.x + toFarFromCorner.y * toFarFromTrim.y) > 1e-6 else {
            return nil
        }

        let rayLength = hypot(toFarFromCorner.x, toFarFromCorner.y)
        guard rayLength > 1e-6 else { return nil }
        return RayChoice(direction: unit(corner, farEnd), length: rayLength, keepEnd: keepEnd)
    }

    private static func buildCorner(
        first: SketchEntity,
        firstRay: RayChoice,
        second: SketchEntity,
        secondRay: RayChoice,
        corner: CGPoint,
        size: CGFloat,
        fillet: Bool
    ) -> (SketchEntity, SketchEntity, SketchEntity)? {
        let a = firstRay.direction
        let b = secondRay.direction
        let crossAB = a.x * b.y - a.y * b.x
        guard abs(crossAB) > 1e-6 else { return nil }

        let dot = max(-1.0, min(1.0, a.x * b.x + a.y * b.y))
        let angle = atan2(abs(crossAB), dot)
        let length = fillet ? size / tan(angle / 2) : size
        guard length > 1e-6, length < min(firstRay.length, secondRay.length) - 1e-6 else { return nil }

        let p = CGPoint(x: corner.x + a.x * length, y: corner.y + a.y * length)
        let q = CGPoint(x: corner.x + b.x * length, y: corner.y + b.y * length)

        func trim(_ entity: SketchEntity, keepEnd: Bool, to tangent: CGPoint) -> SketchEntity {
            var result = entity
            if keepEnd { result.start = tangent } else { result.end = tangent }
            return result
        }

        let connector: SketchEntity
        if !fillet {
            connector = SketchEntity(tool: .line, start: p, end: q)
        } else {
            let bisector = CGPoint(x: a.x + b.x, y: a.y + b.y)
            let bisectorLength = hypot(bisector.x, bisector.y)
            guard bisectorLength > 1e-9 else { return nil }
            let sinHalf = max(sin(angle / 2), 1e-9)
            let radius = length * tan(angle / 2)
            let centerDistance = radius / sinHalf
            let centerPoint = CGPoint(
                x: corner.x + bisector.x / bisectorLength * centerDistance,
                y: corner.y + bisector.y / bisectorLength * centerDistance
            )
            let startAngle = atan2(p.y - centerPoint.y, p.x - centerPoint.x)
            let endAngle = atan2(q.y - centerPoint.y, q.x - centerPoint.x)
            var sweep = endAngle - startAngle
            let cross = (p.x - centerPoint.x) * (q.y - centerPoint.y) - (p.y - centerPoint.y) * (q.x - centerPoint.x)
            if cross > 0 && sweep < 0 { sweep += 2 * .pi }
            if cross < 0 && sweep > 0 { sweep -= 2 * .pi }
            connector = SketchEntity(tool: .arc, start: centerPoint, end: p, arcSweepRadians: Double(sweep))
        }

        return (trim(first, keepEnd: firstRay.keepEnd, to: p), trim(second, keepEnd: secondRay.keepEnd, to: q), connector)
    }
}
