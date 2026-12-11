import Foundation
import CoreGraphics

@main
struct FeatureParameterTests {
    static func main() throws {
        let id=UUID()
        let legacy=try JSONDecoder().decode(ExtrusionFeature.self,from:Data("{\"sourceEntityID\":\"\(id.uuidString)\",\"depth\":2}".utf8))
        precondition(legacy.parameters == nil && legacy.depth == 2)
        let legacyRevolve=try JSONDecoder().decode(RevolutionFeature.self,from:Data("{\"sourceEntityID\":\"\(id.uuidString)\",\"axis\":\"竖直轴\"}".utf8))
        precondition(legacyRevolve.parameters == nil)
        var e=ExtrusionParameters(reversed:true,startOffset:-0.4,secondDirection:true,secondDepth:3,thinWall:true,wallThickness:0.2)
        precondition(e.isValid)
        e.endCondition = .midplane
        precondition(!e.isValid)
        e.secondDirection=false
        precondition(e.isValid)
        var r=RevolutionParameters(angle:270,secondDirection:true,secondAngle:90)
        precondition(r.isValid)
        r.secondAngle=91
        precondition(!r.isValid)
        r.angle = .nan
        precondition(!r.isValid)
        var pattern=LinearPatternParameters(reversed:true,secondDirection:true,secondAxis:.y,secondCount:5,secondSpacing:2)
        precondition(pattern.isValid(primaryAxis:.x,primaryCount:10))
        precondition(!pattern.isValid(primaryAxis:.y,primaryCount:10))
        pattern.secondCount=50
        precondition(!pattern.isValid(primaryAxis:.x,primaryCount:6))
        let support=SketchSupport.reference(.top)
        var hole=HoleFeature(support:support,positions:[CGPoint(x:1,y:2),CGPoint(x:3,y:4)],type:.counterbore,diameter:0.4,depth:2,headDiameter:0.8,headDepth:0.2)
        precondition(hole.isValid)
        hole.headDiameter=0.3
        precondition(!hole.isValid)
        hole.headDiameter=0.8
        var document=CADDocument()
        document.sketchPlane = .front
        document.entities=[SketchEntity(id:id,tool:.rectangle,start:.zero,end:CGPoint(x:4,y:4))]
        document.extrusion=ExtrusionFeature(sourceEntityID:id,depth:2,parameters:e)
        document.hole=hole
        let restored=try JSONDecoder().decode(CADDocument.self,from:JSONEncoder().encode(document))
        precondition(restored == document && restored.formatVersion == 6)
        document.hole=nil
        document.linearPattern=LinearPatternFeature(instanceCount:3,spacing:5,axis:.x,parameters:pattern)
        let patterned=try JSONDecoder().decode(CADDocument.self,from:JSONEncoder().encode(document))
        precondition(patterned == document)

        // Legacy v1–v5 JSON decoding remains backward compatible
        for legacyVersion in 1...5 {
            let legacyJSON = """
            {
              "formatVersion": \(legacyVersion),
              "name": "旧版本\(legacyVersion)",
              "sketchPlane": "前视基准面",
              "entities": [
                {
                  "id": "\(id.uuidString)",
                  "tool": "矩形",
                  "start": [0, 0],
                  "end": [4, 4]
                }
              ],
              "extrusion": {
                "sourceEntityID": "\(id.uuidString)",
                "depth": 2
              }
            }
            """
            let decodedLegacy = try JSONDecoder().decode(CADDocument.self, from: Data(legacyJSON.utf8))
            precondition(decodedLegacy.formatVersion == legacyVersion)
            precondition(decodedLegacy.effectiveFeatures.count == 1)
            precondition(decodedLegacy.effectiveFeatures[0].kind == .bossExtrude)
        }
        print("Feature parameter validation, legacy migration and persistence tests passed")
    }
}
