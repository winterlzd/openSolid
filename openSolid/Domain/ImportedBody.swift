import Foundation

enum ImportedBodyFormat: String, Codable, Equatable, Hashable, CaseIterable {
    case step = "STEP"
    case iges = "IGES"
    case stl = "STL"
    case obj = "OBJ"
    case threeMF = "3MF"
    case solidWorksPart = "SLDPRT"
    case solidWorksAssembly = "SLDASM"
}

struct ImportedMeshData: Codable, Equatable {
    var positions: [Float]
    var normals: [Float]
    var indices: [UInt32]
    var edgeSegments: [Float]
    var boundingBoxMin: CADPoint3D
    var boundingBoxMax: CADPoint3D
    var volume: Double
    var triangleCount: Int
    var vertexCount: Int

    init(
        positions: [Float],
        normals: [Float],
        indices: [UInt32],
        edgeSegments: [Float],
        boundingBoxMin: CADPoint3D,
        boundingBoxMax: CADPoint3D,
        volume: Double,
        triangleCount: Int,
        vertexCount: Int
    ) {
        self.positions = positions
        self.normals = normals
        self.indices = indices
        self.edgeSegments = edgeSegments
        self.boundingBoxMin = boundingBoxMin
        self.boundingBoxMax = boundingBoxMax
        self.volume = volume
        self.triangleCount = triangleCount
        self.vertexCount = vertexCount
    }

    init(
        positions: [Float],
        normals: [Float],
        indices: [UInt32],
        edgeSegments: [Float],
        volume: Double
    ) {
        let vCount = positions.count / 3
        let tCount = indices.count / 3
        var minPt = CADPoint3D(x: 0, y: 0, z: 0)
        var maxPt = CADPoint3D(x: 0, y: 0, z: 0)
        if vCount > 0 {
            minPt = CADPoint3D(
                x: Double(positions[0]),
                y: Double(positions[1]),
                z: Double(positions[2])
            )
            maxPt = minPt
            for i in 1..<vCount {
                let x = Double(positions[i * 3])
                let y = Double(positions[i * 3 + 1])
                let z = Double(positions[i * 3 + 2])
                minPt.x = min(minPt.x, x)
                minPt.y = min(minPt.y, y)
                minPt.z = min(minPt.z, z)
                maxPt.x = max(maxPt.x, x)
                maxPt.y = max(maxPt.y, y)
                maxPt.z = max(maxPt.z, z)
            }
        }
        self.init(
            positions: positions,
            normals: normals,
            indices: indices,
            edgeSegments: edgeSegments,
            boundingBoxMin: minPt,
            boundingBoxMax: maxPt,
            volume: volume,
            triangleCount: tCount,
            vertexCount: vCount
        )
    }

    func toExtrusionMesh() -> ExtrusionMesh {
        let posCount = positions.count / 3
        let triCount = min(triangleCount, indices.count / 3)
        let hasNormals = normals.count == positions.count
        var triangles: [CADTriangle] = []
        triangles.reserveCapacity(triCount)

        for t in 0..<triCount {
            let i0 = Int(indices[t * 3])
            let i1 = Int(indices[t * 3 + 1])
            let i2 = Int(indices[t * 3 + 2])
            guard i0 >= 0, i0 < posCount, i1 >= 0, i1 < posCount, i2 >= 0, i2 < posCount else {
                continue
            }
            let a = CADPoint3D(x: Double(positions[i0 * 3]), y: Double(positions[i0 * 3 + 1]), z: Double(positions[i0 * 3 + 2]))
            let b = CADPoint3D(x: Double(positions[i1 * 3]), y: Double(positions[i1 * 3 + 1]), z: Double(positions[i1 * 3 + 2]))
            let c = CADPoint3D(x: Double(positions[i2 * 3]), y: Double(positions[i2 * 3 + 1]), z: Double(positions[i2 * 3 + 2]))
            let triNormals: [CADPoint3D]?
            if hasNormals {
                triNormals = [
                    CADPoint3D(x: Double(normals[i0 * 3]), y: Double(normals[i0 * 3 + 1]), z: Double(normals[i0 * 3 + 2])),
                    CADPoint3D(x: Double(normals[i1 * 3]), y: Double(normals[i1 * 3 + 1]), z: Double(normals[i1 * 3 + 2])),
                    CADPoint3D(x: Double(normals[i2 * 3]), y: Double(normals[i2 * 3 + 1]), z: Double(normals[i2 * 3 + 2]))
                ]
            } else {
                triNormals = nil
            }
            // Imported mesh-only bodies omit faceID so they do not pollute B-Rep face picking.
            triangles.append(CADTriangle(a: a, b: b, c: c, normals: triNormals, faceID: nil))
        }

        let edgeCount = edgeSegments.count / 6
        var edges: [(CADPoint3D, CADPoint3D)] = []
        edges.reserveCapacity(edgeCount)
        for e in 0..<edgeCount {
            let base = e * 6
            let p0 = CADPoint3D(x: Double(edgeSegments[base]), y: Double(edgeSegments[base + 1]), z: Double(edgeSegments[base + 2]))
            let p1 = CADPoint3D(x: Double(edgeSegments[base + 3]), y: Double(edgeSegments[base + 4]), z: Double(edgeSegments[base + 5]))
            edges.append((p0, p1))
        }

        return ExtrusionMesh(triangles: triangles, edges: edges, volume: volume, topologyVertices: nil, edgeIDs: nil)
    }
}

struct ImportedBody: Codable, Identifiable, Equatable {
    var id: UUID = UUID()
    var name: String
    var sourceFormat: ImportedBodyFormat
    var visible: Bool = true
    var brepData: Data? = nil
    var meshData: ImportedMeshData? = nil
    var warnings: [String] = []

    enum CodingKeys: String, CodingKey {
        case id, name, sourceFormat, visible, brepData, meshData, warnings
    }

    init(
        id: UUID = UUID(),
        name: String,
        sourceFormat: ImportedBodyFormat,
        visible: Bool = true,
        brepData: Data? = nil,
        meshData: ImportedMeshData? = nil,
        warnings: [String] = []
    ) {
        self.id = id
        self.name = name
        self.sourceFormat = sourceFormat
        self.visible = visible
        self.brepData = brepData
        self.meshData = meshData
        self.warnings = warnings
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decodeIfPresent(UUID.self, forKey: .id) ?? UUID()
        name = try container.decode(String.self, forKey: .name)
        sourceFormat = try container.decode(ImportedBodyFormat.self, forKey: .sourceFormat)
        visible = try container.decodeIfPresent(Bool.self, forKey: .visible) ?? true
        brepData = try container.decodeIfPresent(Data.self, forKey: .brepData)
        meshData = try container.decodeIfPresent(ImportedMeshData.self, forKey: .meshData)
        warnings = try container.decodeIfPresent([String].self, forKey: .warnings) ?? []
    }
}
