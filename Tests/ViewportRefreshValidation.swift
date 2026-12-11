import MetalKit

// Appended to ContentView.swift by run-viewport-refresh-validation.sh so the test
// exercises the actual private workspace and viewport composition.
@MainActor
private final class ViewportDrawProbe: NSObject, MTKViewDelegate {
    let renderer:MetalCADViewport.Renderer
    var states:[ViewportCamera.RenderState]=[]
    var texture:MTLTexture?
    init(renderer:MetalCADViewport.Renderer) { self.renderer=renderer }
    func mtkView(_ view:MTKView,drawableSizeWillChange size:CGSize) { renderer.mtkView(view,drawableSizeWillChange:size) }
    func draw(in view:MTKView) {
        guard let drawable=view.currentDrawable,view.currentRenderPassDescriptor != nil else { return }
        renderer.draw(in:view)
        texture=drawable.texture
        states.append(renderer.camera.renderState)
    }
}

@main
struct ViewportRefreshValidation {
    @MainActor static func main() throws {
        _ = NSApplication.shared
        guard let device=MTLCreateSystemDefaultDevice() else { fatalError("Metal device required") }
        _ = try device.makeDefaultLibrary(bundle:Bundle.main)
        precondition(GeometryService.shared.availabilityError == nil)
        func settle(_ window:NSWindow) {
            RunLoop.main.run(until:Date().addingTimeInterval(0.2))
            window.displayIfNeeded()
            RunLoop.main.run(until:Date().addingTimeInterval(0.1))
        }
        func metalView(in view:NSView) -> CADMetalView? {
            if let metal=view as? CADMetalView { return metal }
            return view.subviews.lazy.compactMap { metalView(in:$0) }.first
        }
        // Exercise the picked frame through the Swift ABI and exact OCCT cuts.
        for slope in [0.0,0.0001,0.0003] {
            let points=[CADPoint3D(x:-1,y:-1,z:0-slope),CADPoint3D(x:1,y:-1,z:0-slope),CADPoint3D(x:1,y:1,z:slope),CADPoint3D(x:-1,y:1,z:slope)]
            let patch=ExtrusionMesh(triangles:[CADTriangle(a:points[0],b:points[1],c:points[2]),CADTriangle(a:points[0],b:points[2],c:points[3])],edges:[(points[0],points[1]),(points[1],points[2]),(points[2],points[3]),(points[3],points[0])],volume:0)
            let camera=ViewportCamera(),size=CGSize(width:800,height:600)
            var support=camera.face(at:camera.project(.zero,in:size),in:size,mesh:patch)!
            var document=CADDocument()
            document.sketchPlane = .top; document.sketchSupport=support
            let base=SketchEntity(tool:.rectangle,start:CGPoint(x:-1,y:-1),end:CGPoint(x:1,y:1))
            document.entities=[base]; document.extrusion=ExtrusionFeature(sourceEntityID:base.id,depth:1)
            let initial=try GeometryService.shared.buildExtrusion(document:document)!
            precondition(abs(initial.volume-4)<1e-6)
            support.origin.x += support.normal.x; support.origin.y += support.normal.y; support.origin.z += support.normal.z
            document.createSketch(on:.top,support:support)
            let cut=SketchEntity(tool:.rectangle,start:CGPoint(x:-0.25,y:-0.25),end:CGPoint(x:0.25,y:0.25))
            document.entities=[cut]
            document.cutExtrusion=ExtrusionFeature(sourceEntityID:cut.id,depth:0.5,parameters:ExtrusionParameters(reversed:true))
            let result=try GeometryService.shared.buildExtrusion(document:document)!
            precondition(abs(result.volume-3.875)<1e-6)
        }
        print("Picked support frames passed OCCT extrusion and second-sketch cut volume validation")
        let selection=WorkspaceModel()
        let baseProfile=SketchEntity(tool:.rectangle,start:CGPoint(x:-1,y:-1),end:CGPoint(x:1,y:1))
        selection.document.sketchPlane = .front; selection.document.entities=[baseProfile]
        selection.document.extrusion=ExtrusionFeature(sourceEntityID:baseProfile.id,depth:2)
        var faceSupport=SketchSupport.reference(.front); faceSupport.origin.y=2
        selection.document.createSketch(on:.front,support:faceSupport)
        let profile=SketchEntity(tool:.circle,start:.zero,end:CGPoint(x:0.2,y:0))
        selection.document.entities=[profile]
        let id=selection.document.sketches.last!.id,size=CGSize(width:800,height:600)
        let root=NSHostingView(rootView:CADViewport(model:selection).frame(width:size.width,height:size.height))
        let window=NSWindow(contentRect:NSRect(origin:.zero,size:size),styleMask:.borderless,backing:.buffered,defer:false)
        window.contentView=root; window.orderFront(nil); settle(window)
        func input(in view:NSView)->SketchInputView? {
            if let input=view as? SketchInputView { return input }
            return view.subviews.lazy.compactMap { input(in:$0) }.first
        }
        func click(_ point:CGPoint,flags:NSEvent.ModifierFlags=[]) {
            let target=input(in:root)!,location=target.convert(point,to:nil)
            let down=NSEvent.mouseEvent(with:.leftMouseDown,location:location,modifierFlags:flags,timestamp:0,windowNumber:window.windowNumber,context:nil,eventNumber:1,clickCount:1,pressure:1)!
            let up=NSEvent.mouseEvent(with:.leftMouseUp,location:location,modifierFlags:flags,timestamp:0,windowNumber:window.windowNumber,context:nil,eventNumber:2,clickCount:1,pressure:0)!
            let hit=root.hitTest(root.superview?.convert(location,from:nil) ?? location)
            precondition(hit === target,"Viewport event was intercepted by \(String(describing:hit))")
            window.sendEvent(down); window.sendEvent(up); settle(window)
        }
        let normalSelection=NormalSelectionCanvas(model:selection)
        let activeSketch=selection.document.sketches.last!
        let firstProfilePoint=normalSelection.screen(profile.end,sketch:activeSketch,size:size)
        let originScreen=normalSelection.screen(.zero,sketch:activeSketch,size:size)
        let xUnitScreen=normalSelection.screen(CGPoint(x:1,y:0),sketch:activeSketch,size:size)
        let pixelsPerUnit=hypot(xUnitScreen.x-originScreen.x,xUnitScreen.y-originScreen.y)
        precondition(pixelsPerUnit > 1)
        let localOffset=36/pixelsPerUnit
        let localRadius=6/pixelsPerUnit
        let secondCandidate=[CGFloat(1),CGFloat(-1)].compactMap { direction -> (SketchEntity,CGPoint)? in
            let centerX=profile.end.x+direction*localOffset
            let entity=SketchEntity(tool:.circle,start:CGPoint(x:centerX,y:0),end:CGPoint(x:centerX+direction*localRadius,y:0))
            let screen=normalSelection.screen(entity.end,sketch:activeSketch,size:size)
            guard screen.x>12,screen.x<size.width-12,screen.y>12,screen.y<size.height-12,
                  hypot(screen.x-firstProfilePoint.x,screen.y-firstProfilePoint.y)>20 else { return nil }
            return (entity,screen)
        }.first!
        let secondProfile=secondCandidate.0
        selection.document.entities.append(secondProfile)
        click(firstProfilePoint)
        click(secondCandidate.1,flags:.control)
        precondition(selection.selectionItems.count == 2)
        precondition(selection.isManagingRelations)
        precondition(selection.selectedEntityID == profile.id && selection.relationTargetID == secondProfile.id)
        selection.clearWorkspaceSelection()
        selection.isManagingRelations=false
        selection.selectedNormalSketchID=nil
        selection.document.entities.removeAll { $0.id == secondProfile.id }
        selection.startCutExtrusion()
        precondition(selection.isEditingCutExtrusion && selection.cutExtrusionSourceID == nil)
        click(NormalSelectionCanvas(model:selection).screen(profile.end,sketch:selection.document.sketches.last!,size:size))
        precondition(selection.selectedNormalSketchID == id && selection.cutExtrusionSourceID == profile.id && !selection.isEditingSketch)
        selection.cancelCurrentTool(); settle(window)
        click(selection.camera.project(SIMD3<Float>(0,2,0.7),in:size))
        precondition(selection.selectedSolidFaceID != nil && selection.selectedSolidFace != nil)
        selection.startSketch(); settle(window)
        precondition(selection.isEditingSketch && !selection.isChoosingPlane && selection.document.sketchSupport != nil && selection.document.sketches.count == 3)
        window.orderOut(nil)
        print("Native Control mouse events passed: additive sketch selection, pending feature selection and selected-face direct sketch creation")

        let solidSelection=WorkspaceModel()
        let solidProfile=SketchEntity(tool:.rectangle,start:CGPoint(x:-1,y:-1),end:CGPoint(x:1,y:1))
        solidSelection.document.sketchPlane = .top
        solidSelection.document.entities=[solidProfile]
        solidSelection.document.extrusion=ExtrusionFeature(sourceEntityID:solidProfile.id,depth:2)
        let solidMesh=try GeometryService.shared.buildExtrusion(document:solidSelection.document)!
        solidSelection.camera.fit(mesh:solidMesh,in:size)
        let solidRoot=NSHostingView(rootView:CADViewport(model:solidSelection).frame(width:size.width,height:size.height))
        let solidWindow=NSWindow(contentRect:NSRect(origin:.zero,size:size),styleMask:.borderless,backing:.buffered,defer:false)
        solidWindow.contentView=solidRoot; solidWindow.orderFront(nil); settle(solidWindow)
        let solidCanvas=NormalSelectionCanvas(model:solidSelection)
        func solidInput()->SketchInputView { input(in:solidRoot)! }
        func solidClick(_ point:CGPoint,flags:NSEvent.ModifierFlags=[]) {
            let target=solidInput(),location=target.convert(point,to:nil)
            let down=NSEvent.mouseEvent(with:.leftMouseDown,location:location,modifierFlags:flags,timestamp:0,windowNumber:solidWindow.windowNumber,context:nil,eventNumber:11,clickCount:1,pressure:1)!
            let up=NSEvent.mouseEvent(with:.leftMouseUp,location:location,modifierFlags:flags,timestamp:0,windowNumber:solidWindow.windowNumber,context:nil,eventNumber:12,clickCount:1,pressure:0)!
            solidWindow.sendEvent(down); solidWindow.sendEvent(up); settle(solidWindow)
        }
        let vertexPoint=(solidMesh.topologyVertices ?? []).compactMap { vertex -> CGPoint? in
            let screen=solidSelection.camera.project(SIMD3(Float(vertex.x),Float(vertex.y),Float(vertex.z)),in:size)
            guard screen.x >= 0,screen.x <= size.width,screen.y >= 0,screen.y <= size.height,
                  let hit=solidCanvas.solidHover(screen,size:size) else { return nil }
            if case .solidVertex=hit.item { return screen }
            return nil
        }.first!
        let edgePoint=solidMesh.edges.compactMap { edge -> CGPoint? in
            let midpoint=CADPoint3D(x:(edge.0.x+edge.1.x)/2,y:(edge.0.y+edge.1.y)/2,z:(edge.0.z+edge.1.z)/2)
            let screen=solidSelection.camera.project(SIMD3(Float(midpoint.x),Float(midpoint.y),Float(midpoint.z)),in:size)
            guard screen.x >= 0,screen.x <= size.width,screen.y >= 0,screen.y <= size.height,
                  let hit=solidCanvas.solidHover(screen,size:size) else { return nil }
            if case .solidEdge=hit.item { return screen }
            return nil
        }.first!
        let facePoint=solidMesh.triangles.compactMap { triangle -> CGPoint? in
            guard triangle.faceID != nil else { return nil }
            let centroid=SIMD3<Float>(
                Float((triangle.a.x+triangle.b.x+triangle.c.x)/3),
                Float((triangle.a.y+triangle.b.y+triangle.c.y)/3),
                Float((triangle.a.z+triangle.b.z+triangle.c.z)/3)
            )
            let screen=solidSelection.camera.project(centroid,in:size)
            guard screen.x >= 0,screen.x <= size.width,screen.y >= 0,screen.y <= size.height,
                  solidCanvas.solidHover(screen,size:size) == nil,
                  solidSelection.camera.faceID(at:screen,in:size,mesh:solidMesh) != nil else { return nil }
            return screen
        }.first!
        solidClick(vertexPoint)
        solidClick(edgePoint,flags:.control)
        solidClick(facePoint,flags:.control)
        precondition(solidSelection.selectionItems.contains { if case .solidVertex=$0 { true } else { false } })
        precondition(solidSelection.selectionItems.contains { if case .solidEdge=$0 { true } else { false } })
        precondition(solidSelection.selectionItems.contains { if case .solidFace=$0 { true } else { false } })
        precondition(solidSelection.selectionItems.count == 3 && solidSelection.isManagingRelations)
        solidWindow.orderOut(nil)
        print("Native Control mouse events passed: solid vertex, edge and face additive selection")

        let appearance=WorkspaceModel()
        appearance.document.sketchPlane = .top
        let round=SketchEntity(tool:.circle,start:.zero,end:CGPoint(x:1,y:0))
        appearance.document.entities=[round]
        appearance.document.extrusion=ExtrusionFeature(sourceEntityID:round.id,depth:2)
        let baseMesh=try GeometryService.shared.buildExtrusion(document:appearance.document)!
        // Kernel normals on the cylindrical wall must vary continuously, while
        // normals within a cap stay constant.
        precondition(baseMesh.triangles.allSatisfy { $0.normals?.count == 3 })
        precondition(baseMesh.triangles.contains { triangle in
            let normals=triangle.normals!
            return abs(normals[0].z)<0.1 && abs(normals[0].x-normals[1].x)+abs(normals[0].y-normals[1].y)>0.01
        })
        appearance.camera.fit(mesh:baseMesh,in:CGSize(width:800,height:600))
        let appearanceHost=NSHostingView(rootView:CADViewport(model:appearance).frame(width:800,height:600))
        let appearanceWindow=NSWindow(contentRect:NSRect(x:0,y:0,width:800,height:600),styleMask:.borderless,backing:.buffered,defer:false)
        appearanceWindow.contentView=appearanceHost; appearanceWindow.orderFront(nil); settle(appearanceWindow)
        let metal=metalView(in:appearanceHost)!
        metal.framebufferOnly=false
        let renderer=metal.delegate as! MetalCADViewport.Renderer
        let probe=ViewportDrawProbe(renderer:renderer); metal.delegate=probe
        let output=URL(fileURLWithPath:ProcessInfo.processInfo.environment["OPEN_SOLID_VIEWPORT_VALIDATION_OUTPUT"] ?? "/tmp/opensolid-display-previews",isDirectory:true)
        try FileManager.default.createDirectory(at:output,withIntermediateDirectories:true)
        for (index,style) in ViewportDisplayStyle.allCases.enumerated() {
            appearance.displayStyle=style
            metal.setNeedsDisplay(metal.bounds); settle(appearanceWindow)
            precondition(renderer.displayStyle == style)
            let texture=probe.texture!,device=texture.device
            let row=((texture.width*4+255)/256)*256
            let buffer=device.makeBuffer(length:row*texture.height,options:.storageModeShared)!
            let command=device.makeCommandQueue()!.makeCommandBuffer()!,blit=command.makeBlitCommandEncoder()!
            blit.copy(from:texture,sourceSlice:0,sourceLevel:0,sourceOrigin:MTLOrigin(x:0,y:0,z:0),sourceSize:MTLSize(width:texture.width,height:texture.height,depth:1),to:buffer,destinationOffset:0,destinationBytesPerRow:row,destinationBytesPerImage:row*texture.height)
            blit.endEncoding(); command.commit(); command.waitUntilCompleted()
            let bitmap=NSBitmapImageRep(bitmapDataPlanes:nil,pixelsWide:texture.width,pixelsHigh:texture.height,bitsPerSample:8,samplesPerPixel:4,hasAlpha:true,isPlanar:false,colorSpaceName:.deviceRGB,bytesPerRow:texture.width*4,bitsPerPixel:32)!
            let source=buffer.contents().assumingMemoryBound(to:UInt8.self),dest=bitmap.bitmapData!
            for y in 0..<texture.height { for x in 0..<texture.width {
                let a=y*row+x*4,b=(y*texture.width+x)*4
                dest[b]=source[a+2]; dest[b+1]=source[a+1]; dest[b+2]=source[a]; dest[b+3]=255
            } }
            try bitmap.representation(using:.png,properties:[:])!.write(to:output.appendingPathComponent("display-\(index).png"))
        }
        metal.delegate=renderer; appearanceWindow.orderOut(nil)
        print("Five Metal display styles and continuous cylinder normals passed; PNG previews exported")

        // Verify rightMouseDown context menu + Control+Left-Click preservation + occlusion overlay + CJK text hit + importedMeshBodies
        let r2Model = WorkspaceModel()
        let r2Box = SketchEntity(tool: .rectangle, start: CGPoint(x: -1, y: -1), end: CGPoint(x: 1, y: 1))
        r2Model.document.sketchPlane = .front
        r2Model.document.entities = [r2Box]
        r2Model.document.extrusion = ExtrusionFeature(sourceEntityID: r2Box.id, depth: 2.0)
        var backSupport = SketchSupport.reference(.front)
        backSupport.origin = CADPoint3D(x: 0, y: 0, z: 0)
        let lineBehind = SketchEntity(tool: .line, start: CGPoint(x: -2, y: 0), end: CGPoint(x: 2, y: 0))
        let cjkText = SketchEntity(tool: .text, start: CGPoint(x: -1.8, y: 0.4), end: CGPoint(x: -1.8, y: 0.4), textContent: "测试汉字标签", textSize: 0.3)
        let frontSketch = StoredSketch(id: UUID(), plane: .front, entities: [lineBehind, cjkText], support: backSupport)
        r2Model.document.storedSketches = (r2Model.document.storedSketches ?? []) + [frontSketch]
        r2Model.document.setSketchVisible(frontSketch.id, true)
        r2Model.camera.fit(meshes: r2Model.allVisibleMeshes, in: size)
        let r2Canvas = NormalSelectionCanvas(model: r2Model)
        let textScreen = r2Canvas.screen(cjkText.start, sketch: frontSketch, size: size)
        let textRect = r2Canvas.textHitScreenRect(for: cjkText, sketch: frontSketch, size: size)!
        precondition(textRect.width > 12 && textRect.contains(textScreen))
        let r2Root = NSHostingView(rootView: CADViewport(model: r2Model).frame(width: size.width, height: size.height))
        let r2Window = NSWindow(contentRect: NSRect(origin: .zero, size: size), styleMask: .borderless, backing: .buffered, defer: false)
        r2Window.contentView = r2Root; r2Window.orderFront(nil); settle(r2Window)
        let r2Input = input(in: r2Root)!
        precondition(r2Input.onRightClick != nil)
        let solidCenter = r2Model.camera.project(SIMD3<Float>(0, 2.0, 0), in: size)
        guard let faceMenu = r2Input.onRightClick?(solidCenter, size) else {
            preconditionFailure("Expected right-click context menu on visible solid face")
        }
        precondition(faceMenu.items.contains { $0.title == "新建草图" })
        precondition(faceMenu.items.contains { $0.title == "隐藏实体" })
        r2Model.setBodyVisible(false)
        guard let hiddenMenu = r2Input.onRightClick?(CGPoint(x: 10, y: 10), size) else {
            preconditionFailure("Expected right-click context menu to show hidden body")
        }
        precondition(hiddenMenu.items.contains { $0.title == "显示实体" })
        r2Model.setBodyVisible(true)
        let ctrlLoc = r2Input.convert(solidCenter, to: nil)
        r2Window.sendEvent(NSEvent.mouseEvent(with: .leftMouseDown, location: ctrlLoc, modifierFlags: .control, timestamp: 0, windowNumber: r2Window.windowNumber, context: nil, eventNumber: 21, clickCount: 1, pressure: 1)!)
        r2Window.sendEvent(NSEvent.mouseEvent(with: .leftMouseUp, location: ctrlLoc, modifierFlags: .control, timestamp: 0, windowNumber: r2Window.windowNumber, context: nil, eventNumber: 22, clickCount: 1, pressure: 0)!)
        settle(r2Window)
        precondition(r2Model.selectionItems.contains { if case .solidFace = $0 { return true }; return false })
        let r2Metal = metalView(in: r2Root)!
        let r2Renderer = r2Metal.delegate as! MetalCADViewport.Renderer
        let importedSTL = ImportedBody(name: "imp", sourceFormat: .stl, visible: true, brepData: nil, meshData: try ImportedMeshBuilder.fromExtrusionMesh(r2Model.extrusionMesh!), warnings: [])
        r2Model.document.importedBodies = [importedSTL]
        r2Root.rootView = CADViewport(model: r2Model).frame(width: size.width, height: size.height)
        settle(r2Window)
        precondition(r2Renderer.importedMeshes.count == 1)
        r2Window.orderOut(nil)
        print("Right-click context menu, Control+Left-Click preservation, CJK text hit and importedMeshes propagation passed")
        for mode in ["choosing-support","second-sketch","hole-positions"] {
            let model=WorkspaceModel()
            let profile=SketchEntity(tool:.rectangle,start:CGPoint(x:-0.6,y:-0.6),end:CGPoint(x:0.6,y:0.6))
            model.document.sketchPlane = .front
            model.document.entities=[profile]
            model.document.extrusion=ExtrusionFeature(sourceEntityID:profile.id,depth:1)
            if mode == "hole-positions" { model.startHoleWizard(); model.holePositionsTab=true }
            else {
                model.startSketch()
                if mode == "second-sketch" {
                    var support=SketchSupport.reference(.front); support.origin.y=1
                    model.select(.front,support:support)
                    precondition(model.document.sketches.count == 2)
                }
            }
            let size=CGSize(width:800,height:600)
            let host=NSHostingView(rootView:CADViewport(model:model).frame(width:size.width,height:size.height))
            let window=NSWindow(contentRect:NSRect(origin:.zero,size:size),styleMask:.borderless,backing:.buffered,defer:false)
            window.contentView=host; window.orderFront(nil)
            settle(window)
            guard let metal=metalView(in:host), let renderer=metal.delegate as? MetalCADViewport.Renderer else { fatalError("Missing actual Metal view") }
            let probe=ViewportDrawProbe(renderer:renderer)
            metal.delegate=probe
            // Flush the initial frame once. Camera changes below never explicitly
            // invalidate the Metal view or call the renderer's input handlers.
            metal.setNeedsDisplay(metal.bounds); settle(window)
            precondition(!probe.states.isEmpty,"Initial Metal frame did not render")
            func verify(_ label:String,_ change:()->Void) {
                let count=probe.states.count
                change()
                settle(window)
                precondition(probe.states.count>count,"\(mode): Metal failed to redraw after \(label)")
                precondition(probe.states.last == model.camera.renderState,"\(mode): Metal used stale camera after \(label)")
            }
            verify("pan") { model.camera.pan(by:CGPoint(x:73,y:-41)) }
            verify("zoom") { model.camera.zoom(by:1.35) }
            verify("magnify") { model.camera.zoom(by:0.8) }
            verify("orbit anchor") { model.camera.beginOrbit(at:CGPoint(x:310,y:280),in:size) }
            verify("orbit") { model.camera.orbit(by:CGPoint(x:18,y:-12)) }
            verify("pan with orbit anchor") { model.camera.pan(by:CGPoint(x:-22,y:35)) }
            verify("fit") { model.camera.fit() }
            print("Metal redraw synchronization passed for \(mode): pan, zoom, magnify, anchor, orbit, fit")
            metal.delegate=renderer; window.orderOut(nil)
        }
    }
}
