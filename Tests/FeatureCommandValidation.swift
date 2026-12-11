@main
struct FeaturePreviewValidation {
    @MainActor static func main() throws {
        _ = NSApplication.shared
        precondition(GeometryService.shared.availabilityError == nil,GeometryService.shared.availabilityError ?? "")
        let profile=SketchEntity(tool:.rectangle,start:CGPoint(x:-2,y:-2),end:CGPoint(x:2,y:2))
        var document=CADDocument(); document.sketchPlane = .front; document.entities=[profile]
        let model=WorkspaceModel(); model.document=document
        model.startExtrusion(); precondition(model.isEditingExtrusion && model.extrusionSourceID == nil)
        model.selectNormalSketch(model.document.sketches[0].id,entityID:profile.id)
        precondition(model.extrusionSourceID == profile.id)
        model.extrusionDepth=2; model.extrusionParameters.endCondition = .midplane
        model.finishExtrusion(); precondition(model.document.extrusion?.parameters?.endCondition == .midplane)
        let initial=try GeometryService.shared.buildExtrusion(document:model.document)!
        precondition(abs(initial.volume-32)<1e-6)
        model.undo(); precondition(model.document.extrusion == nil)
        model.redo(); precondition(model.document.extrusion != nil)
        model.startExtrusion(editingExisting:true); model.extrusionDepth=7; model.cancelCurrentTool()
        precondition(model.document.extrusion?.depth == 2)
        model.startHoleWizard(); precondition(model.isEditingHoleWizard)
        model.holeDraft?.support=SketchSupport(origin:CADPoint3D(x:0,y:1,z:0),u:CADPoint3D(x:1,y:0,z:0),v:CADPoint3D(x:0,y:0,z:1),normal:CADPoint3D(x:0,y:1,z:0))
        model.holeDraft?.positions=[CGPoint(x:-0.6,y:0),CGPoint(x:0.6,y:0)]
        model.holeDraft?.diameter=0.4
        model.finishHoleWizard(); precondition(model.document.hole?.positions.count == 2)
        let bored=try GeometryService.shared.buildExtrusion(document:model.document)!
        precondition(abs(bored.volume-(32-2*Double.pi*0.04*2))<1e-6)
        model.undo(); precondition(model.document.hole == nil)
        model.redo(); precondition(model.document.hole != nil)
        model.startHoleWizard(editingExisting:true); model.holeDraft?.diameter=0.6; model.cancelCurrentTool()
        precondition(model.document.hole?.diameter == 0.4)
        model.document.hole=nil
        model.startLinearPattern(); model.patternParameters.secondDirection=true; model.patternParameters.secondAxis = .z
        model.patternInstanceCount=3; model.patternSpacing=5; model.patternParameters.secondCount=2; model.patternParameters.secondSpacing=5
        model.finishLinearPattern()
        let patterned=try GeometryService.shared.buildExtrusion(document:model.document)!
        precondition(abs(patterned.volume-192)<1e-6)
        print("Feature command integration passed: create, edit, cancel, undo, redo, holes and two-direction pattern")

        let history=WorkspaceModel()
        history.document=document
        history.selectNormalSketch(history.document.sketches[0].id,entityID:profile.id)
        history.startExtrusion(); history.extrusionDepth=2; history.finishExtrusion()
        let rootID=history.document.sketches[0].id
        precondition(!history.document.isSketchVisible(rootID))
        let addition=SketchEntity(tool:.rectangle,start:CGPoint(x:-1,y:-1),end:CGPoint(x:1,y:1))
        var support=SketchSupport.reference(.front); support.origin.y=2
        history.document.createSketch(on:.front,support:support); history.document.entities=[addition]
        let additionID=history.document.sketches.last!.id
        precondition(history.document.isSketchVisible(additionID))
        history.startExtrusion(); precondition(history.extrusionSourceID == nil)
        let normal=NormalSelectionCanvas(model:history),size=CGSize(width:1000,height:700)
        let edgePoint=normal.screen(CGPoint(x:0,y:-1),sketch:history.document.sketches.last!,size:size)
        precondition(normal.sketchHit(edgePoint,size:size)?.0 == additionID)
        history.selectNormalSketch(additionID,entityID:addition.id)
        history.extrusionDepth=1
        precondition(history.renderDocument == history.renderDocument,"Preview identity must remain stable between redraws")
        history.finishExtrusion()
        precondition(history.document.additionalFeatures?.count == 1)
        precondition(!history.document.isSketchVisible(additionID))
        precondition(normal.sketchHit(edgePoint,size:size) == nil)
        let additiveVolume=try GeometryService.shared.buildExtrusion(document:history.document)!.volume
        precondition(abs(additiveVolume-36)<1e-6)
        for x in [-0.5,0.5] {
            let cutter=SketchEntity(tool:.circle,start:CGPoint(x:x,y:0),end:CGPoint(x:x+0.15,y:0))
            support.origin.y=3
            history.document.createSketch(on:.front,support:support); history.document.entities=[cutter]
            history.selectedNormalSketchID=nil
            history.startCutExtrusion(); precondition(history.isEditingCutExtrusion && history.cutExtrusionSourceID == nil)
            history.selectNormalSketch(history.document.sketches.last!.id,entityID:cutter.id)
            history.cutExtrusionParameters=ExtrusionParameters(endCondition:.throughAll,reversed:true)
            history.finishCutExtrusion()
        }
        precondition(history.document.additionalFeatures?.count == 3)
        let finalVolume=try GeometryService.shared.buildExtrusion(document:history.document)!.volume
        precondition(abs(finalVolume-(36-2*Double.pi*0.15*0.15*3))<1e-6)
        history.undo(); precondition(history.document.additionalFeatures?.count == 2)
        history.redo(); precondition(history.document.additionalFeatures?.count == 3)
        let stepID=history.document.additionalFeatures![0].id
        history.editProfileStep(stepID); history.extrusionDepth=2; history.finishExtrusion()
        precondition(history.document.additionalFeatures?.count == 3 && history.document.additionalFeatures?[0].id == stepID)
        let rebuiltVolume=try GeometryService.shared.buildExtrusion(document:history.document)!.volume
        // The through-all tool starts 1e-5 beyond its support to avoid coincident faces.
        precondition(abs(rebuiltVolume-(40-2*Double.pi*0.15*0.15*3))<3e-6,"Unexpected rebuilt volume: \(rebuiltVolume), \(history.notice ?? "")")
        history.setSketchVisible(rootID,true); precondition(history.document.isSketchVisible(rootID))
        history.setSketchVisible(rootID,false); precondition(!history.document.isSketchVisible(rootID))
        history.undo(); precondition(history.document.isSketchVisible(rootID))
        history.setBodyVisible(false); precondition(history.document.bodyVisible == false)
        history.undo(); precondition(history.document.bodyVisible != false)
        history.selectedNormalSketchID=rootID; history.selectedEntityID=profile.id
        history.selectedSolidFace=SketchSupport.reference(.front); history.selectedSolidFaceID=7
        history.clearNormalSelection()
        precondition(history.selectedNormalSketchID == nil && history.selectedEntityID == nil)
        precondition(history.selectedSolidFace == nil && history.selectedSolidFaceID == nil)
        history.setSketchVisible(rootID,false); precondition(!history.document.isSketchVisible(rootID))
        history.setSketchVisible(rootID,true); precondition(history.document.isSketchVisible(rootID))
        history.setBodyVisible(false); precondition(history.document.bodyVisible == false)
        history.setBodyVisible(true); precondition(history.document.bodyVisible != false)
        let restored=try JSONDecoder().decode(CADDocument.self,from:JSONEncoder().encode(history.document))
        precondition(restored == history.document)
        let mesh=try GeometryService.shared.buildExtrusion(document:history.document)!
        precondition(mesh.triangles.allSatisfy { $0.faceID != nil })
        precondition(mesh.edgeIDs?.count == mesh.edges.count && !(mesh.topologyVertices ?? []).isEmpty)
        let vertex=mesh.topologyVertices![0],projected=history.camera.project(SIMD3(Float(vertex.x),Float(vertex.y),Float(vertex.z)),in:size)
        precondition(NormalSelectionCanvas(model:history).solidHover(projected,size:size)?.isPoint == true)
        let facePoint=history.camera.project(SIMD3<Float>(0,0,2),in:size)
        precondition(history.camera.faceID(at:facePoint,in:size,mesh:mesh) != nil)
        let direct=WorkspaceModel(); direct.document=document; direct.document.extrusion=ExtrusionFeature(sourceEntityID:profile.id,depth:2)
        direct.selectedSolidFace=support
        direct.startSketch(); precondition(direct.isEditingSketch && !direct.isChoosingPlane && direct.document.sketchSupport == support)
        print("Normal sketch selection, pending feature selection, additive/cut history, rebuild, visibility persistence and direct face sketch passed")

        let sketchEdit = WorkspaceModel()
        sketchEdit.document = document
        sketchEdit.document.extrusion = ExtrusionFeature(sourceEntityID: profile.id, depth: 2)
        sketchEdit.enterSketchEditing(selecting: profile.id)
        sketchEdit.setSketchParameter(.width, value: 5)
        let editedVolume = try GeometryService.shared.buildExtrusion(document: sketchEdit.document)!.volume
        precondition(abs(editedVolume - 40) < 1e-6)
        let savedEdit = try JSONDecoder().decode(CADDocument.self, from: JSONEncoder().encode(sketchEdit.document))
        let reopenedVolume = try GeometryService.shared.buildExtrusion(document: savedEdit)!.volume
        precondition(abs(reopenedVolume - editedVolume) < 1e-6)
        sketchEdit.undo()
        let undoneVolume = try GeometryService.shared.buildExtrusion(document: sketchEdit.document)!.volume
        precondition(abs(undoneVolume - 32) < 1e-6)
        sketchEdit.redo()
        let redoneVolume = try GeometryService.shared.buildExtrusion(document: sketchEdit.document)!.volume
        precondition(abs(redoneVolume - 40) < 1e-6)
        sketchEdit.enterSketchEditing(selecting: profile.id)
        sketchEdit.startDimensionEdit()
        sketchEdit.sketchDimensionValue = 6
        sketchEdit.finishDimensionEdit()
        precondition(sketchEdit.document.entities[0].drivingWidth == 6)
        let drivenVolume = try GeometryService.shared.buildExtrusion(document: sketchEdit.document)!.volume
        precondition(abs(drivenVolume - 48) < 1e-6)
        sketchEdit.setSketchParameter(.width, value: 7)
        precondition(sketchEdit.document.entities[0].drivingWidth == 7)
        let updatedDrivenVolume = try GeometryService.shared.buildExtrusion(document: sketchEdit.document)!.volume
        precondition(abs(updatedDrivenVolume - 56) < 1e-6)
        sketchEdit.manageRelations()
        precondition(sketchEdit.isManagingRelations && sketchEdit.isEditingSketch)
        sketchEdit.finishSketch()
        precondition(!sketchEdit.isManagingRelations)
        print("Used sketch parameter edit rebuilt the body and survived undo/redo")

        let rotated = SketchEntity(tool: .rectangle, start: .zero,
            end: CGPoint(x: 0, y: 2.8284271247461903),
            rectangleCorners: [.zero, CGPoint(x: 1.4142135623730951, y: 1.4142135623730951),
                CGPoint(x: 0, y: 2.8284271247461903), CGPoint(x: -1.4142135623730951, y: 1.4142135623730951)])
        let dimensions = WorkspaceModel()
        dimensions.document.sketchPlane = .front
        dimensions.document.entities = [rotated]
        dimensions.enterSketchEditing(selecting: rotated.id)
        dimensions.startDimensionEdit()
        precondition(abs(dimensions.sketchDimensionValue - 2) < 1e-6)
        dimensions.sketchDimensionValue = 3
        dimensions.finishDimensionEdit()
        precondition(abs(SketchParameter.width.value(in: dimensions.document.entities[0]) - 3) < 1e-6)
        precondition(abs(SketchParameter.height.value(in: dimensions.document.entities[0]) - 2) < 1e-6)

        let smartLine=SketchEntity(tool:.line,start:.zero,end:CGPoint(x:2,y:1))
        let smartDimensions=WorkspaceModel()
        smartDimensions.document.sketchPlane = .front
        smartDimensions.document.entities=[smartLine]
        smartDimensions.enterSketchEditing()
        smartDimensions.startDimensionEdit()
        smartDimensions.handleDimensionClick(at:CGPoint(x:1,y:0.5),screenPoint:CGPoint(x:100,y:100),tolerance:0.05)
        smartDimensions.updateDimensionPlacement(CGPoint(x:1,y:2.5))
        precondition(smartDimensions.dimensionDraft?.kind == .horizontal)
        smartDimensions.handleDimensionClick(at:CGPoint(x:10,y:10),screenPoint:CGPoint(x:220,y:160),tolerance:0.05)
        precondition(smartDimensions.dimensionEditorActive)
        smartDimensions.sketchDimensionValue=4
        smartDimensions.finishDimensionEdit()
        precondition(smartDimensions.document.sketchDimensions?.count == 1)
        precondition(abs(abs(smartDimensions.document.entities[0].end.x-smartDimensions.document.entities[0].start.x)-4)<1e-6)
        precondition(smartDimensions.document.sketchDimensions?.first?.labelPosition != nil)
        smartDimensions.undo()
        precondition(smartDimensions.document.sketchDimensions == nil)
        smartDimensions.redo()
        precondition(smartDimensions.document.sketchDimensions?.count == 1)

        let baseDistanceLine=SketchEntity(tool:.line,start:CGPoint(x:0,y:0),end:CGPoint(x:4,y:0),relations:[.fixed])
        let movingDistanceLine=SketchEntity(tool:.line,start:CGPoint(x:0,y:2),end:CGPoint(x:4,y:2))
        let pairDimensions=WorkspaceModel()
        pairDimensions.document.sketchPlane = .front
        pairDimensions.document.entities=[baseDistanceLine,movingDistanceLine]
        pairDimensions.enterSketchEditing()
        pairDimensions.startDimensionEdit()
        pairDimensions.handleDimensionClick(at:CGPoint(x:2,y:0),screenPoint:CGPoint(x:80,y:80),tolerance:0.05)
        pairDimensions.handleDimensionClick(at:CGPoint(x:2,y:2),screenPoint:CGPoint(x:80,y:120),tolerance:0.05)
        precondition(pairDimensions.dimensionSelections.count == 2)
        pairDimensions.updateDimensionPlacement(CGPoint(x:2,y:3))
        precondition(pairDimensions.dimensionDraft?.kind == .distance)
        pairDimensions.handleDimensionClick(at:CGPoint(x:8,y:8),screenPoint:CGPoint(x:200,y:180),tolerance:0.05)
        precondition(pairDimensions.dimensionEditorActive)
        pairDimensions.sketchDimensionValue=3
        pairDimensions.finishDimensionEdit()
        precondition(pairDimensions.document.sketchDimensions?.count == 1)
        precondition(abs(abs(pairDimensions.document.entities[1].start.y)-3)<1e-6)

        let circleDimension=WorkspaceModel()
        let smartCircle=SketchEntity(tool:.circle,start:.zero,end:CGPoint(x:1,y:0))
        circleDimension.document.sketchPlane = .front
        circleDimension.document.entities=[smartCircle]
        circleDimension.enterSketchEditing(selecting:smartCircle.id)
        circleDimension.startDimensionEdit()
        circleDimension.sketchDimensionValue=2
        circleDimension.finishDimensionEdit()
        precondition(abs(circleDimension.document.entities[0].drivingSize!-2)<1e-8)

        let arcDimension=WorkspaceModel()
        let smartArc=SketchEntity(tool:.arc,start:.zero,end:CGPoint(x:1,y:0),arcSweepRadians:.pi/2)
        arcDimension.document.sketchPlane = .front
        arcDimension.document.entities=[smartArc]
        arcDimension.enterSketchEditing(selecting:smartArc.id)
        arcDimension.startDimensionEdit()
        arcDimension.sketchDimensionValue=1.5
        arcDimension.finishDimensionEdit()
        precondition(abs(arcDimension.document.entities[0].drivingSize!-1.5)<1e-8)
        print("Interactive smart dimensions passed: line placement, two-line distance, circle radius and arc radius")

        let firstLine = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 1, y: 0))
        let secondLine = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 1), end: CGPoint(x: 2, y: 1))
        let relations = WorkspaceModel()
        relations.document.sketchPlane = .front
        relations.document.entities = [firstLine, secondLine]
        relations.enterSketchEditing(selecting: firstLine.id)
        relations.relationTargetID = secondLine.id
        relations.addSketchLink(.parallel)
        precondition(relations.document.sketchLinks?.count == 1)
        relations.undo()
        precondition(relations.document.sketchLinks == nil)
        relations.redo()
        precondition(relations.document.sketchLinks?.count == 1)
        relations.deleteSketchLink(relations.document.sketchLinks![0].id)
        precondition(relations.document.sketchLinks?.isEmpty == true)
        print("Rotated rectangle dimensions and relation add/delete/undo/redo passed")

        let relationMatrix=WorkspaceModel()
        let matrixPoint=SketchEntity(tool:.point,start:CGPoint(x:0,y:1),end:CGPoint(x:0,y:1))
        let matrixLine=SketchEntity(tool:.line,start:CGPoint(x:-2,y:0),end:CGPoint(x:2,y:0))
        relationMatrix.document.sketchPlane = .front
        relationMatrix.document.entities=[matrixPoint,matrixLine]
        relationMatrix.enterSketchEditing()
        relationMatrix.applyWorkspaceSelection(
            .sketchPoint(SketchPointReference(entityID:matrixPoint.id,position:.start)),
            additive:false
        )
        relationMatrix.applyWorkspaceSelection(.sketchEntity(matrixLine.id),additive:true)
        precondition(Set(relationMatrix.availableSelectedPairRelations.map(\.label)) == Set(["重合","中点"]))
        relationMatrix.addSketchLink(.pointOnLine)
        precondition(relationMatrix.document.sketchLinks?.first?.kind == .pointOnLine)

        let mixedRelations=WorkspaceModel()
        let mixedCircle=SketchEntity(tool:.circle,start:CGPoint(x:0,y:1),end:CGPoint(x:1,y:1))
        mixedRelations.document.sketchPlane = .front
        mixedRelations.document.entities=[matrixLine,mixedCircle]
        mixedRelations.enterSketchEditing()
        mixedRelations.applyWorkspaceSelection(.sketchEntity(matrixLine.id),additive:false)
        mixedRelations.applyWorkspaceSelection(.sketchEntity(mixedCircle.id),additive:true)
        precondition(mixedRelations.availableSelectedPairRelations.map(\.kind) == [.tangent])

        let offsetRelations=WorkspaceModel()
        let offsetCircle=SketchEntity(tool:.circle,start:.zero,end:CGPoint(x:1,y:0))
        offsetRelations.document.sketchPlane = .front
        offsetRelations.document.entities=[offsetCircle]
        offsetRelations.enterSketchEditing(selecting:offsetCircle.id)
        offsetRelations.sketchOffsetDistance=0.25
        offsetRelations.offsetSelectedSketchEntity()
        let offsetCopy=offsetRelations.document.entities.last!
        precondition(offsetCopy.id != offsetCircle.id)
        precondition(offsetRelations.document.sketchLinks?.contains(where:{$0.kind == .concentric}) == true)
        offsetRelations.applyWorkspaceSelection(.sketchEntity(offsetCircle.id),additive:false)
        offsetRelations.applyWorkspaceSelection(.sketchEntity(offsetCopy.id),additive:true)
        precondition(offsetRelations.selectedPairLinks.contains(where:{$0.kind == .concentric}))

        let inferredRelations=WorkspaceModel()
        var inferredCopy=offsetCircle
        inferredCopy.id=UUID()
        inferredCopy.end=CGPoint(x:2,y:0)
        inferredRelations.document.sketchPlane = .front
        inferredRelations.document.entities=[offsetCircle,inferredCopy]
        inferredRelations.enterSketchEditing()
        inferredRelations.applyWorkspaceSelection(.sketchEntity(offsetCircle.id),additive:false)
        inferredRelations.applyWorkspaceSelection(.sketchEntity(inferredCopy.id),additive:true)
        precondition(inferredRelations.selectedPairGeometricRelations.contains(where:{$0.contains("同心")}))

        let pointLineSnap=WorkspaceModel()
        let snapLine=SketchEntity(tool:.line,start:CGPoint(x:-2,y:0),end:CGPoint(x:2,y:0),relations:[.fixed])
        let snapPoint=SketchEntity(tool:.point,start:CGPoint(x:0,y:1),end:CGPoint(x:0,y:1))
        pointLineSnap.document.sketchPlane = .front
        pointLineSnap.document.entities=[snapLine,snapPoint]
        pointLineSnap.enterSketchEditing()
        pointLineSnap.previewSketchDrag(from:snapPoint.start,to:CGPoint(x:0,y:0.02),tolerance:0.05)
        pointLineSnap.finishSketchDrag()
        precondition(pointLineSnap.document.sketchLinks?.contains(where:{$0.kind == .pointOnLine}) == true)
        precondition(abs(pointLineSnap.document.entities.first(where:{$0.id == snapPoint.id})!.start.y)<1e-7)

        let pointPointSnap=WorkspaceModel()
        let fixedSnapPoint=SketchEntity(tool:.point,start:.zero,end:.zero,relations:[.fixed])
        let movingSnapPoint=SketchEntity(tool:.point,start:CGPoint(x:1,y:0),end:CGPoint(x:1,y:0))
        pointPointSnap.document.sketchPlane = .front
        pointPointSnap.document.entities=[fixedSnapPoint,movingSnapPoint]
        pointPointSnap.enterSketchEditing()
        pointPointSnap.previewSketchDrag(from:movingSnapPoint.start,to:CGPoint(x:0.02,y:0),tolerance:0.05)
        pointPointSnap.finishSketchDrag()
        precondition(pointPointSnap.document.sketchLinks?.contains(where:{$0.kind == .coincident}) == true)
        precondition(hypot(
            pointPointSnap.document.entities.first(where:{$0.id == movingSnapPoint.id})!.start.x,
            pointPointSnap.document.entities.first(where:{$0.id == movingSnapPoint.id})!.start.y
        )<1e-7)

        let reversePointLineSnap=WorkspaceModel()
        let fixedPoint=SketchEntity(tool:.point,start:CGPoint(x:0,y:0),end:CGPoint(x:0,y:0),relations:[.fixed])
        let bodyLine=SketchEntity(tool:.line,start:CGPoint(x:-2,y:0.2),end:CGPoint(x:2,y:0.2))
        reversePointLineSnap.document.sketchPlane = .front
        reversePointLineSnap.document.entities=[fixedPoint,bodyLine]
        reversePointLineSnap.enterSketchEditing()
        reversePointLineSnap.previewSketchDrag(from:CGPoint(x:0,y:0.2),to:CGPoint(x:0,y:0.02),tolerance:0.05)
        reversePointLineSnap.finishSketchDrag()
        precondition(reversePointLineSnap.document.sketchLinks?.contains(where:{$0.kind == .pointOnLine}) == true)
        let reverseLine=reversePointLineSnap.document.entities.first(where:{$0.id == bodyLine.id})!
        precondition(abs(reverseLine.start.y)<1e-7 && abs(reverseLine.end.y)<1e-7)

        let circleLineSnap=WorkspaceModel()
        let tangentLine=SketchEntity(tool:.line,start:CGPoint(x:-2,y:0),end:CGPoint(x:2,y:0),relations:[.fixed])
        let tangentCircle=SketchEntity(tool:.circle,start:CGPoint(x:0,y:1),end:CGPoint(x:0.8,y:1))
        circleLineSnap.document.sketchPlane = .front
        circleLineSnap.document.entities=[tangentLine,tangentCircle]
        circleLineSnap.enterSketchEditing()
        circleLineSnap.previewSketchDrag(from:tangentCircle.end,to:CGPoint(x:1,y:1),tolerance:0.05)
        circleLineSnap.finishSketchDrag()
        precondition(circleLineSnap.document.sketchLinks?.contains(where:{$0.kind == .tangent}) == true)
        let tangentResult=circleLineSnap.document.entities.first(where:{$0.id == tangentCircle.id})!
        precondition(abs(hypot(tangentResult.end.x-tangentResult.start.x,tangentResult.end.y-tangentResult.start.y)-1)<1e-7)

        let lineCircleSnap=WorkspaceModel()
        let fixedCircle=SketchEntity(tool:.circle,start:.zero,end:CGPoint(x:1,y:0),relations:[.fixed])
        let movingLine=SketchEntity(tool:.line,start:CGPoint(x:-2,y:0.8),end:CGPoint(x:2,y:0.8))
        lineCircleSnap.document.sketchPlane = .front
        lineCircleSnap.document.entities=[fixedCircle,movingLine]
        lineCircleSnap.enterSketchEditing()
        lineCircleSnap.previewSketchDrag(from:CGPoint(x:0,y:0.8),to:CGPoint(x:0,y:1.02),tolerance:0.05)
        lineCircleSnap.finishSketchDrag()
        precondition(lineCircleSnap.document.sketchLinks?.contains(where:{$0.kind == .tangent}) == true)
        let movedLine=lineCircleSnap.document.entities.first(where:{$0.id == movingLine.id})!
        precondition(abs(abs(movedLine.start.y)-1)<1e-7)
        print("Relation matrix, concentric offset recognition, point-line coincidence and bidirectional tangent drag passed")

        // M4 R1: Sketch fillet corner click, two-line click, conflict rejection, radius edit -> solid rebuild, undo/redo, closed loop extrude
        let filletModel = WorkspaceModel()
        let lBottom = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 2, y: 0))
        let lRight = SketchEntity(tool: .line, start: CGPoint(x: 2, y: 0), end: CGPoint(x: 2, y: 2))
        let lTop = SketchEntity(tool: .line, start: CGPoint(x: 2, y: 2), end: CGPoint(x: 0, y: 2))
        let lLeft = SketchEntity(tool: .line, start: CGPoint(x: 0, y: 2), end: CGPoint(x: 0, y: 0))
        filletModel.document.sketchPlane = .front
        filletModel.document.entities = [lBottom, lRight, lTop, lLeft]
        filletModel.document.sketchLinks = [
            SketchLink(kind: .coincident, first: SketchPointReference(entityID: lBottom.id, position: .end), second: SketchPointReference(entityID: lRight.id, position: .start)),
            SketchLink(kind: .coincident, first: SketchPointReference(entityID: lRight.id, position: .end), second: SketchPointReference(entityID: lTop.id, position: .start)),
            SketchLink(kind: .coincident, first: SketchPointReference(entityID: lTop.id, position: .end), second: SketchPointReference(entityID: lLeft.id, position: .start)),
            SketchLink(kind: .coincident, first: SketchPointReference(entityID: lLeft.id, position: .end), second: SketchPointReference(entityID: lBottom.id, position: .start))
        ]
        filletModel.enterSketchEditing()
        filletModel.sketchCornerMode = "圆角"
        filletModel.sketchCornerSize = 0.25
        // Corner click near (2,0)
        filletModel.applySketchCorner(at: CGPoint(x: 2, y: 0), scale: 120)
        precondition(filletModel.cornerFirstEntityID == nil)
        precondition(filletModel.sketchCornerMode == "圆角")
        precondition(filletModel.document.entities.count == 5)
        let firstArc = filletModel.document.entities.last!
        precondition(firstArc.tool == .arc && firstArc.filletInfo != nil)
        // Two-line sequential click near (2,2)
        filletModel.applySketchCorner(at: CGPoint(x: 2, y: 1.0), scale: 120)
        precondition(filletModel.cornerFirstEntityID == lRight.id)
        precondition(filletModel.cornerFirstClickPoint != nil)
        filletModel.applySketchCorner(at: CGPoint(x: 1.0, y: 2.0), scale: 120)
        precondition(filletModel.cornerFirstEntityID == nil)
        precondition(filletModel.document.entities.count == 6)
        // Exit corner mode keeps sketch editing active
        filletModel.exitSketchCornerMode()
        precondition(filletModel.sketchCornerMode == nil && filletModel.isEditingSketch)
        // Extrude closed filleted loop
        filletModel.selectedEntityID = firstArc.id
        precondition(filletModel.canExtrude)
        filletModel.startExtrusion()
        filletModel.extrusionDepth = 1.5
        filletModel.finishExtrusion()
        let initialFilletVol = try GeometryService.shared.buildExtrusion(document: filletModel.document)!.volume
        precondition(initialFilletVol > 0)
        // Edit fillet arc radius -> triggers re-trim + solid rebuild + undo/redo
        filletModel.enterSketchEditing(selecting: firstArc.id)
        filletModel.setSketchParameter(.radius, value: 0.4)
        let updatedArc = filletModel.document.entities.first { $0.id == firstArc.id }!
        precondition(abs(updatedArc.arcRadius - 0.4) < 1e-6)
        let updatedFilletVol = try GeometryService.shared.buildExtrusion(document: filletModel.document)!.volume
        precondition(updatedFilletVol < initialFilletVol)
        filletModel.undo()
        precondition(abs(filletModel.document.entities.first { $0.id == firstArc.id }!.arcRadius - 0.25) < 1e-6)
        filletModel.redo()
        precondition(abs(filletModel.document.entities.first { $0.id == firstArc.id }!.arcRadius - 0.4) < 1e-6)
        // Conflict rejection on .fixed adjacent line (zero mutation)
        let fixedConflictModel = WorkspaceModel()
        let fA = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 2, y: 0), relations: [.fixed])
        let fB = SketchEntity(tool: .line, start: CGPoint(x: 2, y: 0), end: CGPoint(x: 2, y: 2))
        fixedConflictModel.document.sketchPlane = .front
        fixedConflictModel.document.entities = [fA, fB]
        fixedConflictModel.enterSketchEditing()
        fixedConflictModel.sketchCornerMode = "圆角"
        fixedConflictModel.sketchCornerSize = 0.2
        fixedConflictModel.applySketchCorner(at: CGPoint(x: 2, y: 0), scale: 120)
        precondition(fixedConflictModel.document.entities.count == 2)
        precondition(fixedConflictModel.notice?.contains("固定") == true)
        // Smart Dimension .angle
        let angleModel = WorkspaceModel()
        let angA = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 2, y: 0), relations: [.fixed])
        let angB = SketchEntity(tool: .line, start: .zero, end: CGPoint(x: 1, y: 1))
        angleModel.document.sketchPlane = .front
        angleModel.document.entities = [angA, angB]
        angleModel.enterSketchEditing()
        angleModel.startDimensionEdit()
        angleModel.handleDimensionClick(at: CGPoint(x: 1, y: 0), screenPoint: CGPoint(x: 80, y: 80), tolerance: 0.05)
        angleModel.handleDimensionClick(at: CGPoint(x: 0.5, y: 0.5), screenPoint: CGPoint(x: 90, y: 90), tolerance: 0.05)
        angleModel.updateDimensionPlacement(CGPoint(x: 1.5, y: 0.75))
        precondition(angleModel.dimensionDraft?.kind == .angle)
        angleModel.handleDimensionClick(at: CGPoint(x: 1.5, y: 0.75), screenPoint: CGPoint(x: 100, y: 100), tolerance: 0.05)
        precondition(angleModel.dimensionEditorActive && angleModel.dimensionIsAngle)
        angleModel.sketchDimensionValue = 60
        angleModel.finishDimensionEdit()
        precondition(angleModel.document.sketchDimensions?.first?.kind == .angle)
        precondition(angleModel.sketchAnalysis.degreesOfFreedom >= 0)
        print("M4 R1 sketch fillet, conflict rejection, radius edit rebuild, closed-loop extrusion and angular dimension passed")

        // M4 R2: Unified ordered history (Boss -> Hole -> Boss -> Pattern -> Cut), suppress/reorder, PersistentFaceRef propagation & broken ref + v6 JSON roundtrip
        let histModel = WorkspaceModel()
        let baseRect = SketchEntity(tool: .rectangle, start: CGPoint(x: -1, y: -1), end: CGPoint(x: 1, y: 1))
        histModel.document.sketchPlane = .top
        histModel.document.entities = [baseRect]
        histModel.enterSketchEditing(selecting: baseRect.id)
        histModel.startExtrusion()
        histModel.extrusionDepth = 2.0
        histModel.finishExtrusion()
        let baseFeatureID = histModel.document.effectiveFeatures[0].id
        let histBaseMesh = histModel.extrusionMesh!
        let topFaceID = histBaseMesh.triangles.first(where: { $0.a.z > 1.99 && $0.b.z > 1.99 && $0.c.z > 1.99 })!.faceID!
        let topSupportRef = histModel.faceRef(for: topFaceID, in: histModel.document)!
        let topFaceDesc = histModel.historyOutcome(for: histModel.document)!.faceDescriptors.first(where: { $0.faceID == topFaceID })!
        let topSupport = SketchSupport(origin: topFaceDesc.origin, u: topFaceDesc.u, v: topFaceDesc.v, normal: topFaceDesc.normal)
        // Hole on top face
        histModel.startHoleWizard()
        histModel.holeDraft = HoleFeature(support: topSupport, positions: [CGPoint(x: -0.4, y: -0.4)], type: .simple, diameter: 0.25, depth: 0.6, throughAll: false, supportRef: topSupportRef)
        histModel.finishHoleWizard()
        // Second Boss on top face
        histModel.isChoosingPlane = true
        histModel.select(.top, support: topSupport, supportRef: topSupportRef)
        let boss2SketchID = histModel.document.activeSketchID!
        let boss2Rect = SketchEntity(tool: .rectangle, start: CGPoint(x: 0.1, y: 0.1), end: CGPoint(x: 0.6, y: 0.6))
        histModel.addSketchEntity(boss2Rect)
        histModel.selectedEntityID = boss2Rect.id
        histModel.startExtrusion()
        histModel.extrusionDepth = 0.8
        histModel.finishExtrusion()
        // Linear Pattern + Cut Extrusion
        histModel.startLinearPattern()
        histModel.patternAxis = .x
        histModel.patternInstanceCount = 2
        histModel.patternSpacing = 2.5
        histModel.finishLinearPattern()
        let cutCircle = SketchEntity(tool: .circle, start: CGPoint(x: 0.35, y: 0.35), end: CGPoint(x: 0.45, y: 0.35))
        histModel.activateSketch(boss2SketchID)
        histModel.enterSketchEditing()
        histModel.addSketchEntity(cutCircle)
        histModel.selectedEntityID = cutCircle.id
        histModel.startCutExtrusion()
        histModel.cutExtrusionDepth = 0.5
        histModel.finishCutExtrusion()
        precondition(histModel.document.effectiveFeatures.map(\.kind) == [.bossExtrude, .holeWizard, .bossExtrude, .linearPattern, .cutExtrude])
        let fullHistVol = histModel.extrusionMesh!.volume
        precondition(fullHistVol > 0)
        // Propagate supportRef when base Boss depth increases from 2.0 to 3.0
        histModel.editFeatureStep(baseFeatureID)
        histModel.extrusionDepth = 3.0
        histModel.finishExtrusion()
        let propagatedSupport = histModel.document.sketches.first(where: { $0.id == boss2SketchID })!.support!
        precondition(abs(propagatedSupport.origin.z - 3.0) < 1e-4)
        // Suppress & unsuppress step
        let secondBossID = histModel.document.effectiveFeatures[2].id
        histModel.setFeatureSuppressed(secondBossID, true)
        precondition(histModel.document.effectiveFeatures[2].isSuppressed)
        precondition(histModel.extrusionMesh!.volume < fullHistVol * 1.5)
        histModel.setFeatureSuppressed(secondBossID, false)
        // Reorder guard: cannot move hole/boss2 before baseFeatureID
        histModel.moveFeatureStep(secondBossID, delta: -2)
        precondition(histModel.document.effectiveFeatures[0].id == baseFeatureID)
        precondition(histModel.notice?.contains("不能将特征移动") == true)
        // Broken supportRef surfaces explicit status & survives v6 JSON roundtrip
        histModel.setFeatureSuppressed(baseFeatureID, true)
        precondition(histModel.supportStatus(for: boss2SketchID)?.isResolved == false)
        histModel.setFeatureSuppressed(baseFeatureID, false)
        // Visibility + undo/redo + v6 JSON roundtrip
        histModel.setBodyVisible(false)
        precondition(histModel.document.bodyVisible == false && histModel.visibleBodyMesh == nil)
        histModel.undo()
        precondition(histModel.document.bodyVisible != false && histModel.visibleBodyMesh != nil)
        histModel.setBodyVisible(false)
        var savedV6 = histModel.document
        savedV6.formatVersion = 6
        let v6Data = try JSONEncoder().encode(savedV6)
        let decodedV6 = try JSONDecoder().decode(CADDocument.self, from: v6Data)
        precondition(decodedV6.formatVersion == 6 && decodedV6.effectiveFeatures.count == 5 && decodedV6.bodyVisible == false)
        print("M4 R2 unified history, PersistentFaceRef propagation, broken ref diagnostics, visibility undo/redo and v6 JSON passed")

        // M4 R2 self-split supportRef regression: cutExtrude splitting its own face-supported sketch succeeds, while unused downstream broken supportRef fails explicitly
        let splitModel = WorkspaceModel()
        let splitBase = SketchEntity(tool: .rectangle, start: CGPoint(x: -1, y: -1), end: CGPoint(x: 1, y: 1))
        splitModel.document.sketchPlane = .top
        splitModel.document.entities = [splitBase]
        splitModel.enterSketchEditing(selecting: splitBase.id)
        splitModel.startExtrusion()
        splitModel.extrusionDepth = 2.0
        splitModel.finishExtrusion()
        let splitBaseMesh = splitModel.extrusionMesh!
        let splitTopFaceID = splitBaseMesh.triangles.first(where: { $0.a.z > 1.99 && $0.b.z > 1.99 && $0.c.z > 1.99 })!.faceID!
        let splitTopRef = splitModel.faceRef(for: splitTopFaceID, in: splitModel.document)!
        let splitTopDesc = splitModel.historyOutcome(for: splitModel.document)!.faceDescriptors.first(where: { $0.faceID == splitTopFaceID })!
        let splitTopSupport = SketchSupport(origin: splitTopDesc.origin, u: splitTopDesc.u, v: splitTopDesc.v, normal: splitTopDesc.normal)
        splitModel.isChoosingPlane = true
        splitModel.select(.top, support: splitTopSupport, supportRef: splitTopRef)
        let splitChannel = SketchEntity(tool: .rectangle, start: CGPoint(x: -0.25, y: -1.2), end: CGPoint(x: 0.25, y: 1.2))
        splitModel.addSketchEntity(splitChannel)
        splitModel.selectedEntityID = splitChannel.id
        splitModel.startCutExtrusion()
        splitModel.cutExtrusionDepth = 1.0
        splitModel.finishCutExtrusion()
        precondition(!splitModel.isEditingCutExtrusion, "Cut splitting its own support face should commit cleanly: \(splitModel.notice ?? "")")
        precondition(splitModel.document.effectiveFeatures.count == 2)
        precondition(splitModel.extrusionMesh!.volume < splitBaseMesh.volume)
        // Now verify an unused downstream sketch on the already-split face blocks a subsequent feature commit explicitly
        let unusedSketch = StoredSketch(
            id: UUID(),
            plane: .top,
            entities: [SketchEntity(tool: .circle, start: CGPoint(x: 0.6, y: 0), end: CGPoint(x: 0.7, y: 0))],
            support: splitTopSupport,
            supportRef: splitTopRef
        )
        var brokenCandidate = splitModel.document
        brokenCandidate.storedSketches = (brokenCandidate.storedSketches ?? []) + [unusedSketch]
        var brokenThrown = false
        do {
            _ = try splitModel.validateFeatureCommit(brokenCandidate)
        } catch {
            brokenThrown = true
        }
        precondition(brokenThrown, "Unused downstream sketch with split supportRef must still fail validateFeatureCommit explicitly")
        print("M4 R2 self-splitting cutExtrude commit and downstream broken supportRef guard passed")

        // M4 R2.1: NormalSelectionCanvas wireframe occlusion bypass for .text, .point and .line + sketchHit
        let wireModel = WorkspaceModel()
        let wireBox = SketchEntity(tool: .rectangle, start: CGPoint(x: -1, y: -1), end: CGPoint(x: 1, y: 1))
        wireModel.document.sketchPlane = .front
        wireModel.document.entities = [wireBox]
        wireModel.document.extrusion = ExtrusionFeature(sourceEntityID: wireBox.id, depth: 2.0)
        var wireBackSupport = SketchSupport.reference(.front)
        wireBackSupport.origin = CADPoint3D(x: 0, y: 0, z: 0)
        let wirePoint = SketchEntity(tool: .point, start: CGPoint(x: 0.1, y: 0.1), end: CGPoint(x: 0.1, y: 0.1))
        let wireText = SketchEntity(tool: .text, start: CGPoint(x: -0.2, y: -0.2), end: CGPoint(x: -0.2, y: -0.2), textContent: "背面文本", textSize: 0.25)
        let wireBackSketch = StoredSketch(id: UUID(), plane: .front, entities: [wirePoint, wireText], support: wireBackSupport)
        wireModel.document.storedSketches = [wireBackSketch]
        wireModel.document.setSketchVisible(wireBackSketch.id, true)
        let wireSize = CGSize(width: 800, height: 600)
        wireModel.camera.fit(meshes: wireModel.allVisibleMeshes, in: wireSize)
        let wireCanvas = NormalSelectionCanvas(model: wireModel)
        let ptScreen = wireCanvas.screen(wirePoint.start, sketch: wireBackSketch, size: wireSize)
        let txtScreen = wireCanvas.screen(wireText.start, sketch: wireBackSketch, size: wireSize)
        wireModel.displayStyle = .shaded
        precondition(!wireCanvas.visible(wireCanvas.world(wirePoint.start, sketch: wireBackSketch), at: ptScreen, size: wireSize))
        precondition(!wireCanvas.visible(wireCanvas.world(wireText.start, sketch: wireBackSketch), at: txtScreen, size: wireSize))
        wireModel.displayStyle = .wireframe
        precondition(wireCanvas.visible(wireCanvas.world(wirePoint.start, sketch: wireBackSketch), at: ptScreen, size: wireSize))
        precondition(wireCanvas.visible(wireCanvas.world(wireText.start, sketch: wireBackSketch), at: txtScreen, size: wireSize))
        precondition(wireCanvas.sketchHit(ptScreen, size: wireSize)?.1 == wirePoint.id)
        print("M4 R2.1 wireframe occlusion bypass for point, text and sketchHit passed")

        // M4 R3: Multi-format CADExchangeService roundtrip + error handling
        let exchangeDir = URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true).appendingPathComponent("opensolid-exchange-validation-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: exchangeDir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: exchangeDir) }
        var exportDoc = CADDocument()
        exportDoc.sketchPlane = .front
        let boxSketch = SketchEntity(tool: .rectangle, start: CGPoint(x: -1, y: -1), end: CGPoint(x: 1, y: 1))
        exportDoc.entities = [boxSketch]
        exportDoc.extrusion = ExtrusionFeature(sourceEntityID: boxSketch.id, depth: 2.0)
        for format in CADExportFormat.allCases {
            let fileURL = exchangeDir.appendingPathComponent("part.\(format.fileExtension)")
            try CADExchangeService.exportDocument(exportDoc, format: format, to: fileURL)
            let imported = try CADExchangeService.importFile(at: fileURL)
            precondition((imported.meshData?.triangleCount ?? 0) > 0)
            if format == .step || format == .iges {
                precondition(imported.brepData != nil)
            }
        }
        // Mesh-only document rejects STEP export with clear error
        var meshOnlyDoc = CADDocument()
        meshOnlyDoc.importedBodies = [try CADExchangeService.importFile(at: exchangeDir.appendingPathComponent("part.stl"))]
        var stepRejected = false
        do {
            try CADExchangeService.exportDocument(meshOnlyDoc, format: .step, to: exchangeDir.appendingPathComponent("fail.step"))
        } catch {
            stepRejected = true
        }
        precondition(stepRejected)
        // Invalid .sldprt throws clear error
        let badSW = exchangeDir.appendingPathComponent("broken.sldprt")
        try Data("not-a-cfbf-file".utf8).write(to: badSW)
        var swRejected = false
        do {
            _ = try CADExchangeService.importFile(at: badSW)
        } catch {
            swRejected = true
        }
        precondition(swRejected)
        print("M4 R3 CADExchangeService STEP/IGES/STL/OBJ/3MF roundtrip and SolidWorks error handling passed")

        try FileManager.default.createDirectory(atPath:"/tmp/opensolid-feature-panels",withIntermediateDirectories:true)
        for mode in ["extrusion","revolution","hole-type","hole-positions","pattern"] {
            for width in [180,244,420] {
                let m=WorkspaceModel(); m.document=document; m.sidebarWidth=CGFloat(width)
                m.isEditingExtrusion=mode == "extrusion"; m.extrusionSourceID=profile.id
                m.isEditingRevolution=mode == "revolution"; m.revolutionSourceID=profile.id
                m.isEditingLinearPattern=mode == "pattern"
                m.isEditingHoleWizard=mode.hasPrefix("hole")
                m.holeDraft=HoleFeature(support:.reference(.front),positions:[CGPoint(x:0.2,y:0.3),CGPoint(x:0.8,y:0.6)],type:.counterbore)
                m.holePositionsTab=mode == "hole-positions"
                m.showFeaturePreview=false
                let root=PropertyManager(model:m).frame(width:CGFloat(width),height:900).background(Color(red:0.88,green:0.89,blue:0.90)).environment(\.colorScheme,.light)
                let view=NSHostingView(rootView:root)
                view.frame=NSRect(x:0,y:0,width:width,height:900)
                let window=NSWindow(contentRect:NSRect(x:0,y:0,width:width,height:900),styleMask:.borderless,backing:.buffered,defer:false)
                window.appearance=NSAppearance(named:.aqua)
                window.contentView=view
                window.orderBack(nil)
                view.layoutSubtreeIfNeeded()
                RunLoop.main.run(until:Date().addingTimeInterval(0.15))
                window.displayIfNeeded()
                guard let rep=view.bitmapImageRepForCachingDisplay(in:view.bounds) else { fatalError("No bitmap") }
                view.cacheDisplay(in:view.bounds,to:rep)
                guard let png=rep.representation(using:.png,properties:[:]) else { fatalError("No PNG") }
                try png.write(to:URL(fileURLWithPath:"/tmp/opensolid-feature-panels/\(mode)-\(width).png"))
                window.orderOut(nil)
            }
        }
        print("Native feature panel previews rendered at 180, 244, 420 pt")
    }
}
