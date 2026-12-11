import Compression
import Foundation

@main
struct FormatExchangeTests {
    static func main() throws {
        func assertNear(_ a: Double, _ b: Double, tol: Double = 1e-4, _ msg: String = "") {
            precondition(abs(a - b) <= tol, "Expected \(b), got \(a): \(msg)")
        }
        func assertNearVec(_ a: CADPoint3D, _ b: CADPoint3D, tol: Double = 1e-4, _ msg: String = "") {
            assertNear(a.x, b.x, tol: tol, msg + " (x)")
            assertNear(a.y, b.y, tol: tol, msg + " (y)")
            assertNear(a.z, b.z, tol: tol, msg + " (z)")
        }

        // Canonical [0..2] x [0..3] x [0..4] box (volume = 24.0)
        let boxPositions: [Float] = [
            0, 0, 0, // 0
            2, 0, 0, // 1
            2, 3, 0, // 2
            0, 3, 0, // 3
            0, 0, 4, // 4
            2, 0, 4, // 5
            2, 3, 4, // 6
            0, 3, 4  // 7
        ]
        let boxIndices: [UInt32] = [
            0, 2, 1, 0, 3, 2, // bottom (z=0)
            4, 5, 6, 4, 6, 7, // top (z=4)
            0, 1, 5, 0, 5, 4, // front (y=0)
            2, 3, 7, 2, 7, 6, // back (y=3)
            0, 4, 7, 0, 7, 3, // left (x=0)
            1, 2, 6, 1, 6, 5  // right (x=2)
        ]
        let boxMesh = try ImportedMeshBuilder.build(positions: boxPositions, normals: nil, indices: boxIndices)
        precondition(boxMesh.vertexCount == 8)
        precondition(boxMesh.triangleCount == 12)
        precondition(boxMesh.edgeSegments.count == 12 * 6, "Box should have 12 sharp edges, got \(boxMesh.edgeSegments.count / 6)")
        assertNear(boxMesh.volume, 24.0, tol: 1e-4, "box volume")

        // 1. STL Binary roundtrip & "solid..." binary header disambiguation
        do {
            let binarySTL = try STLCodec.exportBinary(boxMesh)
            precondition(binarySTL.count == 84 + 12 * 50)
            let importedBin = try STLCodec.importBody(from: binarySTL, name: "BoxBin")
            precondition(importedBin.sourceFormat == .stl)
            let m = importedBin.meshData!
            precondition(m.triangleCount == 12)
            precondition(m.vertexCount == 36)
            assertNearVec(m.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "bin STL min")
            assertNearVec(m.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "bin STL max")
            assertNear(m.volume, 24.0, tol: 1e-4, "bin STL volume")
            precondition(m.edgeSegments.count == 12 * 6, "Spatial sharp-edge detection on STL triangle soup")
            precondition(m.toExtrusionMesh().triangles.count == 12)

            // Binary STL whose 80-byte header begins with "solid " must still parse as Binary
            let trickyBinarySTL = try STLCodec.exportBinary(boxMesh, headerText: "solid binary header with solid prefix")
            let trickyMesh = try STLCodec.importMesh(from: trickyBinarySTL)
            precondition(trickyMesh.triangleCount == 12)
            assertNearVec(trickyMesh.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "tricky bin STL max")
        }

        // 2. STL ASCII roundtrip & error cases
        do {
            let asciiSTL = try STLCodec.exportASCII(boxMesh, solidName: "TestBox")
            let importedASCII = try STLCodec.importBody(from: asciiSTL, name: "BoxASCII")
            let m = importedASCII.meshData!
            precondition(m.triangleCount == 12)
            assertNearVec(m.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "ASCII STL min")
            assertNearVec(m.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "ASCII STL max")
            assertNear(m.volume, 24.0, tol: 1e-4, "ASCII STL volume")

            // Empty & truncated STL errors
            do {
                _ = try STLCodec.importMesh(from: Data())
                preconditionFailure("Expected emptyFile error")
            } catch CADFormatImportError.emptyFile {}

            do {
                _ = try STLCodec.importMesh(from: Data(repeating: 0x01, count: 100))
                preconditionFailure("Expected corruptedFile error for truncated binary STL")
            } catch CADFormatImportError.corruptedFile {}

            let badASCII = Data("solid broken\n  facet normal 0 0 1\n    outer loop\n      vertex 0 0 0\n".utf8)
            do {
                _ = try STLCodec.importMesh(from: badASCII)
                preconditionFailure("Expected corruptedFile error for truncated ASCII STL")
            } catch CADFormatImportError.corruptedFile {}

            // ASCII STL with DOS CRLF, scientific notation, extra whitespace/tabs
            let sciCRLF = [
                "  solid   SciBox  ",
                "\tfacet   normal   0.0e0   0.0E+0   -1.0e+00 ",
                "   outer   loop  ",
                "     vertex   0.0e0   0.0E+0   0.0 ",
                "     vertex   2.0e+00   3.0e+00   0 ",
                "     vertex   2.0e0   0   0 ",
                "   endloop ",
                " endfacet ",
                "facet normal 0 0 1",
                "  outer loop",
                "    vertex 0 0 4.0e+00",
                "    vertex 2.0e0 0 4.0",
                "    vertex 2.0 3.0 4.0",
                "  endloop",
                "endfacet",
                "endsolid SciBox",
                ""
            ].joined(separator: "\r\n")
            let sciMesh = try STLCodec.importMesh(from: Data(sciCRLF.utf8))
            precondition(sciMesh.triangleCount == 2)
            assertNearVec(sciMesh.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "STL CRLF sci min")
            assertNearVec(sciMesh.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "STL CRLF sci max")

            // Binary STL with 0 triangles, NaN vertex, and ASCII Inf/NaN
            do {
                _ = try STLCodec.importMesh(from: Data(repeating: 0, count: 84))
                preconditionFailure("Expected invalidGeometry for 0-triangle binary STL")
            } catch CADFormatImportError.invalidGeometry {}

            // Huge finite coordinate (1e20) must throw .invalidGeometry without Int64 overflow trap
            let hugeCoordASCII = """
            solid huge
              facet normal 0 0 1
                outer loop
                  vertex 1e20 0 0
                  vertex 0 1 0
                  vertex 0 0 0
                endloop
              endfacet
            endsolid huge
            """
            do {
                _ = try STLCodec.importMesh(from: Data(hugeCoordASCII.utf8))
                preconditionFailure("Expected invalidGeometry for 1e20 finite coordinate")
            } catch CADFormatImportError.invalidGeometry {}

            do {
                _ = try ImportedMeshBuilder.build(
                    positions: [1e20, 0, 0,  0, 1, 0,  0, 0, 0],
                    normals: nil,
                    indices: [0, 1, 2]
                )
                preconditionFailure("Expected invalidGeometry for 1e20 coordinate in ImportedMeshBuilder")
            } catch CADFormatImportError.invalidGeometry {}

            var nanBin = try STLCodec.exportBinary(boxMesh)
            let nanBits = Float.nan.bitPattern
            nanBin[84 + 12] = UInt8(nanBits & 0xFF)
            nanBin[84 + 13] = UInt8((nanBits >> 8) & 0xFF)
            nanBin[84 + 14] = UInt8((nanBits >> 16) & 0xFF)
            nanBin[84 + 15] = UInt8((nanBits >> 24) & 0xFF)
            do {
                _ = try STLCodec.importMesh(from: nanBin)
                preconditionFailure("Expected invalidGeometry for NaN binary STL")
            } catch CADFormatImportError.invalidGeometry {}

            let infASCII = Data("solid bad\nfacet normal 0 0 1\nouter loop\nvertex inf 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid bad\n".utf8)
            do {
                _ = try STLCodec.importMesh(from: infASCII)
                preconditionFailure("Expected corruptedFile for Inf ASCII STL")
            } catch CADFormatImportError.corruptedFile {}
        }

        // 3. OBJ N-gon, negative relative indices, v/vt/vn, & roundtrip
        do {
            let objText = """
            # Sample quad box with mixed formats and negative relative indices
            o QuadBox
            v 0 0 0
            v 2 0 0
            v 2 3 0
            v 0 3 0
            v 0 0 4
            v 2 0 4
            v 2 3 4
            v 0 3 4
            vt 0 0
            vt 1 1
            f -8 -6 -7
            f -8 -5 -6
            f 5/1 6/2 7/1 8/2
            f 1 2 6 5
            f 3 4 8 7
            f 1 5 8 4
            f 2 3 7 6
            """
            let parsedBody = try OBJCodec.importBody(from: Data(objText.utf8), name: "")
            precondition(parsedBody.name == "QuadBox")
            precondition(parsedBody.sourceFormat == .obj)
            let m = parsedBody.meshData!
            precondition(m.vertexCount == 8)
            precondition(m.triangleCount == 12)
            assertNearVec(m.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "OBJ min")
            assertNearVec(m.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "OBJ max")
            assertNear(m.volume, 24.0, tol: 1e-4, "OBJ volume")

            let exportedOBJ = try OBJCodec.exportOBJ(m, objectName: "ExportedBox")
            let objString = String(data: exportedOBJ, encoding: .utf8)!
            precondition(objString.contains("# openSolid OBJ Export"))
            precondition(objString.contains("o ExportedBox"))
            precondition(objString.contains("vn "))
            precondition(objString.contains("//"))

            let roundtripOBJ = try OBJCodec.importMesh(from: exportedOBJ)
            precondition(roundtripOBJ.vertexCount == 8)
            precondition(roundtripOBJ.triangleCount == 12)
            assertNearVec(roundtripOBJ.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "OBJ rt min")
            assertNearVec(roundtripOBJ.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "OBJ rt max")

            // Out-of-bounds index rejection, zero index, NaN vertex, and 6-gon + v//vn
            let badOBJ = Data("v 0 0 0\nf 1 2 3\n".utf8)
            do {
                _ = try OBJCodec.importMesh(from: badOBJ)
                preconditionFailure("Expected out-of-bounds index error")
            } catch CADFormatImportError.corruptedFile {}

            for badText in [
                "v 0 0 0\nv 1 0 0\nv 0 1 0\nf -1 -2 -4\n",
                "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 0 1 2\n"
            ] {
                do {
                    _ = try OBJCodec.importMesh(from: Data(badText.utf8))
                    preconditionFailure("Expected OBJ index error")
                } catch CADFormatImportError.corruptedFile {}
            }
            do {
                _ = try OBJCodec.importMesh(from: Data("v nan 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n".utf8))
                preconditionFailure("Expected invalidGeometry for NaN OBJ vertex")
            } catch CADFormatImportError.invalidGeometry {}

            var hexVerts = ""
            for i in 0..<6 {
                let a = Double(i) * Double.pi / 3.0
                hexVerts += "v \(cos(a)) \(sin(a)) 0\n"
            }
            for i in 0..<6 {
                let a = Double(i) * Double.pi / 3.0
                hexVerts += "v \(cos(a)) \(sin(a)) 2\n"
            }
            let hexOBJ = (hexVerts + "vn 0 0 -1\nvn 0 0 1\nf -12//-2 -7//-2 -8//-2 -9//-2 -10//-2 -11//-2\nf 7//-1 8//-1 9//-1 10//-1 11//-1 12//-1\n")
                .replacingOccurrences(of: "\n", with: "\r\n")
            let hexMesh = try OBJCodec.importMesh(from: Data(hexOBJ.utf8))
            precondition(hexMesh.triangleCount == 8, "Two 6-gons should triangulate to 8 triangles")
            assertNear(hexMesh.boundingBoxMin.z, 0.0, tol: 1e-4, "OBJ 6-gon minZ")
            assertNear(hexMesh.boundingBoxMax.z, 2.0, tol: 1e-4, "OBJ 6-gon maxZ")
        }

        // 4. 3MF roundtrip (ZIP + CRC-32 + XML)
        do {
            let exported3MF = try ThreeMFCodec.exportThreeMF(boxMesh, objectName: "Box3MF")
            let body3MF = try ThreeMFCodec.importBody(from: exported3MF, name: "")
            precondition(body3MF.sourceFormat == .threeMF)
            precondition(body3MF.name == "Box3MF")
            let m = body3MF.meshData!
            precondition(m.vertexCount == 8)
            precondition(m.triangleCount == 12)
            assertNearVec(m.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "3MF rt min")
            assertNearVec(m.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "3MF rt max")
            assertNear(m.volume, 24.0, tol: 1e-4, "3MF rt volume")

            // Corrupt 1 byte inside compressed payload -> must fail CRC-32 check
            var corrupted3MF = exported3MF
            let midIdx = corrupted3MF.count / 2
            corrupted3MF[midIdx] ^= 0xFF
            do {
                _ = try ThreeMFCodec.importMesh(from: corrupted3MF)
                preconditionFailure("Expected CRC-32 or deflate corruption error")
            } catch CADFormatImportError.corruptedFile {}
        }

        // 5. 3MF Data Descriptor ZIP (`flags & 0x0008`), `<components>` transforms, & unit scaling (`centimeter` -> `millimeter`)
        do {
            let relsXML = """
            <?xml version="1.0" encoding="UTF-8"?>
            <Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
              <Relationship Target="/3D/custom.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
            </Relationships>
            """
            let modelXML = """
            <?xml version="1.0" encoding="UTF-8"?>
            <model unit="centimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
              <resources>
                <object id="1" type="model" name="UnitCube">
                  <mesh>
                    <vertices>
                      <vertex x="0" y="0" z="0"/>
                      <vertex x="1" y="0" z="0"/>
                      <vertex x="1" y="1" z="0"/>
                      <vertex x="0" y="1" z="0"/>
                      <vertex x="0" y="0" z="1"/>
                      <vertex x="1" y="0" z="1"/>
                      <vertex x="1" y="1" z="1"/>
                      <vertex x="0" y="1" z="1"/>
                    </vertices>
                    <triangles>
                      <triangle v1="0" v2="2" v3="1"/><triangle v1="0" v2="3" v3="2"/>
                      <triangle v1="4" v2="5" v3="6"/><triangle v1="4" v2="6" v3="7"/>
                      <triangle v1="0" v2="1" v3="5"/><triangle v1="0" v2="5" v3="4"/>
                      <triangle v1="2" v2="3" v3="7"/><triangle v1="2" v2="7" v3="6"/>
                      <triangle v1="0" v2="4" v3="7"/><triangle v1="0" v2="7" v3="3"/>
                      <triangle v1="1" v2="2" v3="6"/><triangle v1="1" v2="6" v3="5"/>
                    </triangles>
                  </mesh>
                </object>
                <object id="2" type="model" name="ScaledBoxAssembly">
                  <components>
                    <component objectid="1" transform="2 0 0 0 3 0 0 0 4 10 20 30"/>
                  </components>
                </object>
              </resources>
              <build>
                <item objectid="2" transform="1 0 0 0 1 0 0 0 1 5 0 0"/>
              </build>
            </model>
            """

            let ddZIP = try makeDataDescriptorZIP(entries: [
                ("_rels/.rels", Data(relsXML.utf8)),
                ("3D/custom.model", Data(modelXML.utf8))
            ])
            let ddBody = try ThreeMFCodec.importBody(from: ddZIP, name: "Custom")
            let m = ddBody.meshData!
            // Unit cube [0..1]^3 -> component scale (2,3,4) + translate (10,20,30) -> item translate (5,0,0)
            // => [15..17] x [20..23] x [30..34] cm -> *10 for mm => [150..170] x [200..230] x [300..340]
            precondition(m.vertexCount == 8)
            precondition(m.triangleCount == 12)
            assertNearVec(m.boundingBoxMin, CADPoint3D(x: 150, y: 200, z: 300), "3MF DD min")
            assertNearVec(m.boundingBoxMax, CADPoint3D(x: 170, y: 230, z: 340), "3MF DD max")
            assertNear(m.volume, 20.0 * 30.0 * 40.0, tol: 1e-1, "3MF DD scaled volume")

            // 6. 3MF ZIP64 EOCD Locator + ZIP64 EOCD (synthetic archive with 0xFFFFFFFF cdOffset in standard EOCD)
            let z64ZIP = try makeZIP64EOCDArchive(entries: [
                ("_rels/.rels", Data(relsXML.utf8)),
                ("3D/custom.model", Data(modelXML.utf8))
            ])
            let z64Body = try ThreeMFCodec.importBody(from: z64ZIP, name: "Zip64")
            precondition(z64Body.meshData?.vertexCount == 8)
            precondition(z64Body.meshData?.triangleCount == 12)
            assertNearVec(z64Body.meshData!.boundingBoxMin, CADPoint3D(x: 150, y: 200, z: 300), "3MF ZIP64 min")
            assertNearVec(z64Body.meshData!.boundingBoxMax, CADPoint3D(x: 170, y: 230, z: 340), "3MF ZIP64 max")

            // 7. 3MF mirrored component (det < 0), inch/meter units, & missing 3dmodel.model
            let mirroredInchXML = """
            <?xml version="1.0" encoding="UTF-8"?>
            <model unit="inch" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
              <resources>
                <object id="1" type="model" name="UnitCube">
                  <mesh>
                    <vertices>
                      <vertex x="0" y="0" z="0"/><vertex x="1" y="0" z="0"/>
                      <vertex x="1" y="1" z="0"/><vertex x="0" y="1" z="0"/>
                      <vertex x="0" y="0" z="1"/><vertex x="1" y="0" z="1"/>
                      <vertex x="1" y="1" z="1"/><vertex x="0" y="1" z="1"/>
                    </vertices>
                    <triangles>
                      <triangle v1="0" v2="2" v3="1"/><triangle v1="0" v2="3" v3="2"/>
                      <triangle v1="4" v2="5" v3="6"/><triangle v1="4" v2="6" v3="7"/>
                      <triangle v1="0" v2="1" v3="5"/><triangle v1="0" v2="5" v3="4"/>
                      <triangle v1="2" v2="3" v3="7"/><triangle v1="2" v2="7" v3="6"/>
                      <triangle v1="0" v2="4" v3="7"/><triangle v1="0" v2="7" v3="3"/>
                      <triangle v1="1" v2="2" v3="6"/><triangle v1="1" v2="6" v3="5"/>
                    </triangles>
                  </mesh>
                </object>
                <object id="2" type="model" name="MirroredComp">
                  <components>
                    <component objectid="1" transform="-1 0 0 0 1 0 0 0 1 0 0 0"/>
                  </components>
                </object>
              </resources>
              <build>
                <item objectid="2" transform="1 0 0 0 1 0 0 0 1 2 0 0"/>
              </build>
            </model>
            """
            let mirroredZIP = try makeDataDescriptorZIP(entries: [
                ("_rels/.rels", Data(relsXML.utf8)),
                ("3D/custom.model", Data(mirroredInchXML.utf8))
            ])
            let mirroredMesh = try ThreeMFCodec.importMesh(from: mirroredZIP)
            assertNearVec(mirroredMesh.boundingBoxMin, CADPoint3D(x: 25.4, y: 0, z: 0), tol: 1e-2, "3MF mirrored inch min")
            assertNearVec(mirroredMesh.boundingBoxMax, CADPoint3D(x: 50.8, y: 25.4, z: 25.4), tol: 1e-2, "3MF mirrored inch max")
            assertNear(mirroredMesh.volume, 25.4 * 25.4 * 25.4, tol: 1.0, "3MF mirrored inch volume")

            let meterXML = mirroredInchXML.replacingOccurrences(of: "unit=\"inch\"", with: "unit=\"meter\"")
                .replacingOccurrences(of: "<item objectid=\"2\" transform=\"1 0 0 0 1 0 0 0 1 2 0 0\"/>", with: "<item objectid=\"1\"/>")
            let meterZIP = try makeDataDescriptorZIP(entries: [
                ("_rels/.rels", Data(relsXML.utf8)),
                ("3D/custom.model", Data(meterXML.utf8))
            ])
            let meterMesh = try ThreeMFCodec.importMesh(from: meterZIP)
            assertNearVec(meterMesh.boundingBoxMax, CADPoint3D(x: 1000, y: 1000, z: 1000), tol: 1e-1, "3MF meter max")

            let missingModelZIP = try makeDataDescriptorZIP(entries: [("_rels/.rels", Data(relsXML.utf8))])
            do {
                _ = try ThreeMFCodec.importMesh(from: missingModelZIP)
                preconditionFailure("Expected corruptedFile for missing 3dmodel.model")
            } catch CADFormatImportError.corruptedFile {}

            // ZIP64 entry with UInt64.max compressedSize / localHeaderOffset must throw .corruptedFile without SIGTRAP
            for (cSize, lOffset) in [(UInt64.max, UInt64(0)), (UInt64(10), UInt64.max)] {
                let craftedZ64 = makeCraftedZIP64EntryArchive(compressedSize64: cSize, localHeaderOffset64: lOffset)
                do {
                    _ = try ThreeMFCodec.importMesh(from: craftedZ64)
                    preconditionFailure("Expected corruptedFile for crafted UInt64.max ZIP64 entry")
                } catch CADFormatImportError.corruptedFile {}
            }
        }

        print("FormatExchangeTests (STL binary/ASCII, OBJ, 3MF ZIP/ZIP64/CRC32/DataDescriptor/components/units) passed")
    }

    private static func makeZIP64EOCDArchive(entries: [(String, Data)]) throws -> Data {
        func appendU16(_ v: UInt16, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        func appendU32(_ v: UInt32, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        func appendU64(_ v: UInt64, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        var zip = Data()
        var cd = Data()
        for (name, raw) in entries {
            let nameBytes = Array(name.utf8)
            let crc = ThreeMFCodec.crc32IEEE(raw)
            let compressed = try ThreeMFCodec.rawDeflateCompress(raw)
            let localOffset = UInt32(zip.count)

            appendU32(0x04034b50, &zip)
            appendU16(45, &zip)
            appendU16(0x0800, &zip)
            appendU16(8, &zip)
            appendU16(0, &zip)
            appendU16(0x5421, &zip)
            appendU32(crc, &zip)
            appendU32(UInt32(compressed.count), &zip)
            appendU32(UInt32(raw.count), &zip)
            appendU16(UInt16(nameBytes.count), &zip)
            appendU16(0, &zip)
            zip.append(contentsOf: nameBytes)
            zip.append(compressed)

            appendU32(0x02014b50, &cd)
            appendU16(45, &cd)
            appendU16(45, &cd)
            appendU16(0x0800, &cd)
            appendU16(8, &cd)
            appendU16(0, &cd)
            appendU16(0x5421, &cd)
            appendU32(crc, &cd)
            appendU32(UInt32(compressed.count), &cd)
            appendU32(UInt32(raw.count), &cd)
            appendU16(UInt16(nameBytes.count), &cd)
            appendU16(0, &cd)
            appendU16(0, &cd)
            appendU16(0, &cd)
            appendU16(0, &cd)
            appendU32(0, &cd)
            appendU32(localOffset, &cd)
            cd.append(contentsOf: nameBytes)
        }
        let cdOffset = UInt64(zip.count)
        let cdSize = UInt64(cd.count)
        zip.append(cd)

        let zip64EOCDOffset = UInt64(zip.count)
        appendU32(0x06064b50, &zip)
        appendU64(44, &zip)
        appendU16(45, &zip)
        appendU16(45, &zip)
        appendU32(0, &zip)
        appendU32(0, &zip)
        appendU64(UInt64(entries.count), &zip)
        appendU64(UInt64(entries.count), &zip)
        appendU64(cdSize, &zip)
        appendU64(cdOffset, &zip)

        appendU32(0x07064b50, &zip)
        appendU32(0, &zip)
        appendU64(zip64EOCDOffset, &zip)
        appendU32(1, &zip)

        appendU32(0x06054b50, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(UInt16(entries.count), &zip)
        appendU16(UInt16(entries.count), &zip)
        appendU32(UInt32(cdSize), &zip)
        appendU32(0xFFFF_FFFF, &zip)
        appendU16(0, &zip)
        return zip
    }

    private static func makeCraftedZIP64EntryArchive(compressedSize64: UInt64, localHeaderOffset64: UInt64) -> Data {
        func appendU16(_ v: UInt16, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        func appendU32(_ v: UInt32, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        func appendU64(_ v: UInt64, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        var zip = Data()
        let nameBytes = Array("3D/3dmodel.model".utf8)
        // Minimal valid local header at offset 0
        appendU32(0x04034b50, &zip)
        appendU16(45, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(0x5421, &zip)
        appendU32(0, &zip)
        appendU32(0, &zip)
        appendU32(0, &zip)
        appendU16(UInt16(nameBytes.count), &zip)
        appendU16(0, &zip)
        zip.append(contentsOf: nameBytes)

        let cdOffset = UInt32(zip.count)
        var extra = Data()
        appendU16(0x0001, &extra)
        appendU16(24, &extra)
        appendU64(10, &extra) // uncompressedSize64
        appendU64(compressedSize64, &extra)
        appendU64(localHeaderOffset64, &extra)

        appendU32(0x02014b50, &zip)
        appendU16(45, &zip)
        appendU16(45, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(0x5421, &zip)
        appendU32(0, &zip)
        appendU32(0xFFFF_FFFF, &zip) // compressedSize -> ZIP64 extra
        appendU32(0xFFFF_FFFF, &zip) // uncompressedSize -> ZIP64 extra
        appendU16(UInt16(nameBytes.count), &zip)
        appendU16(UInt16(extra.count), &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU32(0, &zip)
        appendU32(0xFFFF_FFFF, &zip) // localHeaderOffset -> ZIP64 extra
        zip.append(contentsOf: nameBytes)
        zip.append(extra)
        let cdSize = UInt32(zip.count) - cdOffset

        appendU32(0x06054b50, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(1, &zip)
        appendU16(1, &zip)
        appendU32(cdSize, &zip)
        appendU32(cdOffset, &zip)
        appendU16(0, &zip)
        return zip
    }

    private static func makeDataDescriptorZIP(entries: [(String, Data)]) throws -> Data {
        func appendU16(_ v: UInt16, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        func appendU32(_ v: UInt32, _ d: inout Data) {
            var le = v.littleEndian; withUnsafeBytes(of: &le) { d.append(contentsOf: $0) }
        }
        struct CDRec {
            let name: [UInt8]
            let crc: UInt32
            let cSize: UInt32
            let uSize: UInt32
            let localOffset: UInt32
        }

        var zip = Data()
        var cdRecs: [CDRec] = []

        for (name, raw) in entries {
            let nameBytes = Array(name.utf8)
            let crc = ThreeMFCodec.crc32IEEE(raw)
            let compressed = try ThreeMFCodec.rawDeflateCompress(raw)
            let localOffset = UInt32(zip.count)

            // Local header with Data Descriptor flag (0x0008) and zeroed crc/sizes
            appendU32(0x04034b50, &zip)
            appendU16(20, &zip)
            appendU16(0x0808, &zip) // Bit 3 (Data Descriptor) + Bit 11 (UTF-8)
            appendU16(8, &zip) // DEFLATED
            appendU16(0, &zip)
            appendU16(0x5421, &zip)
            appendU32(0, &zip) // zeroed crc
            appendU32(0, &zip) // zeroed compressedSize
            appendU32(0, &zip) // zeroed uncompressedSize
            appendU16(UInt16(nameBytes.count), &zip)
            appendU16(0, &zip)
            zip.append(contentsOf: nameBytes)
            zip.append(compressed)

            // Data descriptor after payload
            appendU32(0x08074b50, &zip)
            appendU32(crc, &zip)
            appendU32(UInt32(compressed.count), &zip)
            appendU32(UInt32(raw.count), &zip)

            cdRecs.append(CDRec(
                name: nameBytes,
                crc: crc,
                cSize: UInt32(compressed.count),
                uSize: UInt32(raw.count),
                localOffset: localOffset
            ))
        }

        let cdOffset = UInt32(zip.count)
        for rec in cdRecs {
            appendU32(0x02014b50, &zip)
            appendU16(20, &zip)
            appendU16(20, &zip)
            appendU16(0x0808, &zip)
            appendU16(8, &zip)
            appendU16(0, &zip)
            appendU16(0x5421, &zip)
            appendU32(rec.crc, &zip)
            appendU32(rec.cSize, &zip)
            appendU32(rec.uSize, &zip)
            appendU16(UInt16(rec.name.count), &zip)
            appendU16(0, &zip)
            appendU16(0, &zip)
            appendU16(0, &zip)
            appendU16(0, &zip)
            appendU32(0, &zip)
            appendU32(rec.localOffset, &zip)
            zip.append(contentsOf: rec.name)
        }
        let cdSize = UInt32(zip.count) - cdOffset

        appendU32(0x06054b50, &zip)
        appendU16(0, &zip)
        appendU16(0, &zip)
        appendU16(UInt16(cdRecs.count), &zip)
        appendU16(UInt16(cdRecs.count), &zip)
        appendU32(cdSize, &zip)
        appendU32(cdOffset, &zip)
        appendU16(0, &zip)

        return zip
    }
}
