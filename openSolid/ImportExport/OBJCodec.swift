import Foundation

enum OBJCodec {
    private struct VertexNormalPair: Hashable {
        let vIndex: Int
        let vnIndex: Int
    }

    static func importMesh(from data: Data) throws -> ImportedMeshData {
        try parseOBJ(from: data).mesh
    }

    static func importBody(from data: Data, name: String) throws -> ImportedBody {
        let parsed = try parseOBJ(from: data)
        let resolvedName = !name.isEmpty ? name : (parsed.objectName ?? "导入 OBJ 网格")
        return ImportedBody(
            name: resolvedName,
            sourceFormat: .obj,
            visible: true,
            brepData: nil,
            meshData: parsed.mesh,
            warnings: []
        )
    }

    static func importFile(at url: URL) throws -> ImportedBody {
        let data = try Data(contentsOf: url)
        let name = url.deletingPathExtension().lastPathComponent
        return try importBody(from: data, name: name)
    }

    static func exportOBJ(_ mesh: ImportedMeshData, objectName: String = "openSolid") throws -> Data {
        let vertexCount = mesh.positions.count / 3
        let triCount = mesh.indices.count / 3
        guard vertexCount > 0, mesh.positions.count % 3 == 0, triCount > 0, mesh.indices.count % 3 == 0 else {
            throw CADFormatImportError.invalidGeometry("没有可用于导出 OBJ 的有效网格数据。")
        }

        let safeName = sanitizeObjectName(objectName)
        let hasNormals = mesh.normals.count == mesh.positions.count
        var lines: [String] = []
        lines.reserveCapacity(2 + vertexCount * 2 + triCount)
        lines.append("# openSolid OBJ Export")
        lines.append("o \(safeName)")

        for v in 0..<vertexCount {
            let base = v * 3
            let x = mesh.positions[base]
            let y = mesh.positions[base + 1]
            let z = mesh.positions[base + 2]
            guard x.isFinite, y.isFinite, z.isFinite else {
                throw CADFormatImportError.invalidGeometry("导出 OBJ 时发现非有限顶点坐标。")
            }
            lines.append(String(format: "v %.7g %.7g %.7g", x, y, z))
        }

        for v in 0..<vertexCount {
            let base = v * 3
            let nx: Float = hasNormals ? mesh.normals[base] : 0
            let ny: Float = hasNormals ? mesh.normals[base + 1] : 0
            let nz: Float = hasNormals ? mesh.normals[base + 2] : 1
            guard nx.isFinite, ny.isFinite, nz.isFinite else {
                throw CADFormatImportError.invalidGeometry("导出 OBJ 时发现非有限法线向量。")
            }
            lines.append(String(format: "vn %.7g %.7g %.7g", nx, ny, nz))
        }

        for t in 0..<triCount {
            let i0 = Int(mesh.indices[t * 3])
            let i1 = Int(mesh.indices[t * 3 + 1])
            let i2 = Int(mesh.indices[t * 3 + 2])
            guard i0 < vertexCount, i1 < vertexCount, i2 < vertexCount else {
                throw CADFormatImportError.invalidGeometry("导出 OBJ 时发现越界索引。")
            }
            let p0 = i0 + 1
            let p1 = i1 + 1
            let p2 = i2 + 1
            lines.append("f \(p0)//\(p0) \(p1)//\(p1) \(p2)//\(p2)")
        }

        guard let data = (lines.joined(separator: "\n") + "\n").data(using: .utf8) else {
            throw CADFormatImportError.invalidGeometry("无法编码 OBJ 文本。")
        }
        return data
    }

    static func exportOBJ(_ mesh: ExtrusionMesh, objectName: String = "openSolid") throws -> Data {
        let imported = try ImportedMeshBuilder.fromExtrusionMesh(mesh)
        return try exportOBJ(imported, objectName: objectName)
    }

    // MARK: - Private Parsing

    private static func parseOBJ(from data: Data) throws -> (mesh: ImportedMeshData, objectName: String?) {
        guard !data.isEmpty else {
            throw CADFormatImportError.emptyFile("OBJ 文件为空。")
        }
        guard let rawText = String(data: data, encoding: .utf8) ?? String(data: data, encoding: .isoLatin1) else {
            throw CADFormatImportError.corruptedFile("无法以文本方式解码 OBJ 文件。")
        }

        var rawVertices: [(Float, Float, Float)] = []
        var rawNormals: [(Float, Float, Float)] = []
        var faces: [[VertexNormalPair]] = []
        var objectName: String? = nil
        var anyFaceUsesNormals = false

        let rawLines = rawText.components(separatedBy: .newlines)
        var logicalLine = ""

        func processLine(_ line: String) throws {
            let noComment: Substring
            if let hashIdx = line.firstIndex(of: "#") {
                noComment = line[..<hashIdx]
            } else {
                noComment = Substring(line)
            }
            let trimmed = noComment.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { return }

            let tokens = trimmed.split(whereSeparator: { $0 == " " || $0 == "\t" })
            guard let cmd = tokens.first else { return }

            switch cmd {
            case "v":
                guard tokens.count >= 4,
                      let x = Float(tokens[1]), let y = Float(tokens[2]), let z = Float(tokens[3]),
                      x.isFinite, y.isFinite, z.isFinite else {
                    throw CADFormatImportError.invalidGeometry("OBJ 顶点坐标（v）格式无效或包含非有限数值。")
                }
                rawVertices.append((x, y, z))

            case "vn":
                guard tokens.count >= 4,
                      let nx = Float(tokens[1]), let ny = Float(tokens[2]), let nz = Float(tokens[3]),
                      nx.isFinite, ny.isFinite, nz.isFinite else {
                    throw CADFormatImportError.invalidGeometry("OBJ 法线向量（vn）格式无效或包含非有限数值。")
                }
                rawNormals.append((nx, ny, nz))

            case "vt":
                break

            case "o", "g":
                if objectName == nil && tokens.count >= 2 {
                    let name = tokens.dropFirst().joined(separator: " ").trimmingCharacters(in: .whitespacesAndNewlines)
                    if !name.isEmpty {
                        objectName = name
                    }
                }

            case "f":
                guard tokens.count >= 4 else {
                    throw CADFormatImportError.corruptedFile("OBJ 面片（f）顶点数少于 3。")
                }
                var polygon: [VertexNormalPair] = []
                polygon.reserveCapacity(tokens.count - 1)
                for token in tokens.dropFirst() {
                    let parts = token.split(separator: "/", omittingEmptySubsequences: false)
                    guard !parts.isEmpty, let vRaw = Int(parts[0]) else {
                        throw CADFormatImportError.corruptedFile("OBJ 面片顶点索引无效：\(token)。")
                    }
                    let vIdx = try resolveOBJIndex(vRaw, count: rawVertices.count, kind: "顶点")

                    var vnIdx = -1
                    if parts.count >= 3 && !parts[2].isEmpty {
                        guard let vnRaw = Int(parts[2]) else {
                            throw CADFormatImportError.corruptedFile("OBJ 面片法线索引无效：\(token)。")
                        }
                        vnIdx = try resolveOBJIndex(vnRaw, count: rawNormals.count, kind: "法线")
                        anyFaceUsesNormals = true
                    }
                    polygon.append(VertexNormalPair(vIndex: vIdx, vnIndex: vnIdx))
                }
                faces.append(polygon)

            default:
                break
            }
        }

        for line in rawLines {
            let trimmedRight = line.replacingOccurrences(of: "\r", with: "")
            if trimmedRight.hasSuffix("\\") {
                logicalLine += String(trimmedRight.dropLast()) + " "
                continue
            }
            let fullLine = logicalLine.isEmpty ? trimmedRight : logicalLine + trimmedRight
            logicalLine = ""
            try processLine(fullLine)
        }
        if !logicalLine.isEmpty {
            try processLine(logicalLine)
        }

        guard !rawVertices.isEmpty else {
            throw CADFormatImportError.invalidGeometry("OBJ 文件未包含任何顶点（v）。")
        }
        guard !faces.isEmpty else {
            throw CADFormatImportError.invalidGeometry("OBJ 文件未包含任何面片（f）。")
        }

        if !anyFaceUsesNormals {
            var positions: [Float] = []
            positions.reserveCapacity(rawVertices.count * 3)
            for v in rawVertices {
                positions.append(v.0); positions.append(v.1); positions.append(v.2)
            }
            var indices: [UInt32] = []
            indices.reserveCapacity(faces.count * 3)
            for poly in faces {
                for k in 1..<(poly.count - 1) {
                    indices.append(UInt32(poly[0].vIndex))
                    indices.append(UInt32(poly[k].vIndex))
                    indices.append(UInt32(poly[k + 1].vIndex))
                }
            }
            let mesh = try ImportedMeshBuilder.build(positions: positions, normals: nil, indices: indices)
            return (mesh, objectName)
        }

        // Check if every vertex maps to at most one vnIndex; if so, preserve exact rawVertices ordering.
        var perVertexNormal = [Int](repeating: -2, count: rawVertices.count)
        var oneToOneNormals = true
        for poly in faces {
            for pair in poly {
                let current = perVertexNormal[pair.vIndex]
                if current == -2 {
                    perVertexNormal[pair.vIndex] = pair.vnIndex
                } else if current != pair.vnIndex {
                    oneToOneNormals = false
                    break
                }
            }
            if !oneToOneNormals { break }
        }

        if oneToOneNormals && perVertexNormal.allSatisfy({ $0 >= 0 }) {
            var positions: [Float] = []
            var normals: [Float] = []
            positions.reserveCapacity(rawVertices.count * 3)
            normals.reserveCapacity(rawVertices.count * 3)
            for idx in 0..<rawVertices.count {
                let v = rawVertices[idx]
                positions.append(v.0); positions.append(v.1); positions.append(v.2)
                let vn = rawNormals[perVertexNormal[idx]]
                normals.append(vn.0); normals.append(vn.1); normals.append(vn.2)
            }
            var indices: [UInt32] = []
            indices.reserveCapacity(faces.count * 3)
            for poly in faces {
                for k in 1..<(poly.count - 1) {
                    indices.append(UInt32(poly[0].vIndex))
                    indices.append(UInt32(poly[k].vIndex))
                    indices.append(UInt32(poly[k + 1].vIndex))
                }
            }
            let mesh = try ImportedMeshBuilder.build(positions: positions, normals: normals, indices: indices)
            return (mesh, objectName)
        }

        var pairToNewIndex: [VertexNormalPair: UInt32] = [:]
        var positions: [Float] = []
        var normals: [Float] = []
        var indices: [UInt32] = []
        var hasAllPairNormals = true

        for poly in faces {
            for pair in poly where pair.vnIndex < 0 {
                hasAllPairNormals = false
                break
            }
            if !hasAllPairNormals { break }
        }

        func intern(_ pair: VertexNormalPair) -> UInt32 {
            if let existing = pairToNewIndex[pair] {
                return existing
            }
            let newIdx = UInt32(positions.count / 3)
            pairToNewIndex[pair] = newIdx
            let v = rawVertices[pair.vIndex]
            positions.append(v.0); positions.append(v.1); positions.append(v.2)
            if hasAllPairNormals {
                let vn = rawNormals[pair.vnIndex]
                normals.append(vn.0); normals.append(vn.1); normals.append(vn.2)
            }
            return newIdx
        }

        for poly in faces {
            let triVerts = poly.map { intern($0) }
            for k in 1..<(triVerts.count - 1) {
                indices.append(triVerts[0])
                indices.append(triVerts[k])
                indices.append(triVerts[k + 1])
            }
        }

        let mesh = try ImportedMeshBuilder.build(
            positions: positions,
            normals: hasAllPairNormals ? normals : nil,
            indices: indices
        )
        return (mesh, objectName)
    }

    private static func resolveOBJIndex(_ rawIndex: Int, count: Int, kind: String) throws -> Int {
        guard rawIndex != 0 else {
            throw CADFormatImportError.corruptedFile("OBJ \(kind)索引不能为 0。")
        }
        let resolved = rawIndex > 0 ? (rawIndex - 1) : (count + rawIndex)
        guard resolved >= 0, resolved < count else {
            throw CADFormatImportError.corruptedFile("OBJ \(kind)索引越界（\(rawIndex)，总数 \(count)）。")
        }
        return resolved
    }

    private static func sanitizeObjectName(_ name: String) -> String {
        let cleaned = name
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "\n", with: "_")
            .replacingOccurrences(of: "\r", with: "_")
        return cleaned.isEmpty ? "openSolid" : cleaned
    }
}
