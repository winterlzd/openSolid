import Foundation

enum CADFormatImportError: Error, LocalizedError, Equatable, Sendable {
    case emptyFile(String)
    case corruptedFile(String)
    case unsupportedFormat(String)
    case invalidGeometry(String)
    case noExtractableGeometry(format: String, streams: [String], reason: String)

    var errorDescription: String? {
        switch self {
        case .emptyFile(let message):
            return message
        case .corruptedFile(let message):
            return message
        case .unsupportedFormat(let message):
            return message
        case .invalidGeometry(let message):
            return message
        case .noExtractableGeometry(let format, let streams, let reason):
            let streamList = streams.isEmpty ? "无" : streams.prefix(24).joined(separator: "、")
            let suffix = streams.count > 24 ? " 等共 \(streams.count) 个流" : ""
            return "\(format) 文件未包含可提取的三维网格或几何数据：\(reason) 已检测到的 CFBF 流：\(streamList)\(suffix)。"
        }
    }
}

typealias CADExchangeError = CADFormatImportError

enum ImportedMeshBuilder {
    private struct QuantizedPointKey: Hashable {
        let x: Int64
        let y: Int64
        let z: Int64

        init(_ px: Float, _ py: Float, _ pz: Float) {
            let scale: Double = 100_000.0
            self.x = Int64((Double(px) * scale).rounded())
            self.y = Int64((Double(py) * scale).rounded())
            self.z = Int64((Double(pz) * scale).rounded())
        }
    }

    private struct SpatialEdgeKey: Hashable {
        let a: QuantizedPointKey
        let b: QuantizedPointKey

        init(_ p0: QuantizedPointKey, _ p1: QuantizedPointKey) {
            if (p0.x, p0.y, p0.z) <= (p1.x, p1.y, p1.z) {
                self.a = p0
                self.b = p1
            } else {
                self.a = p1
                self.b = p0
            }
        }
    }

    private struct SpatialEdgeRecord {
        let p0: (Float, Float, Float)
        let p1: (Float, Float, Float)
        var normals: [(Double, Double, Double)]
    }

    static func build(
        positions: [Float],
        normals providedNormals: [Float]?,
        indices: [UInt32],
        sharpAngleDegrees: Double = 25.0
    ) throws -> ImportedMeshData {
        guard !positions.isEmpty, positions.count % 3 == 0 else {
            throw CADFormatImportError.invalidGeometry("网格顶点数据为空或长度不是 3 的倍数。")
        }
        guard !indices.isEmpty, indices.count % 3 == 0 else {
            throw CADFormatImportError.invalidGeometry("网格索引数据为空或长度不是 3 的倍数。")
        }

        let vertexCount = positions.count / 3
        let triangleCount = indices.count / 3

        for value in positions {
            guard value.isFinite, abs(Double(value)) <= 1e12 else {
                throw CADFormatImportError.invalidGeometry("网格包含非有限或超出合理范围（±1e12）的顶点坐标。")
            }
        }
        if let providedNormals {
            guard providedNormals.count == positions.count else {
                throw CADFormatImportError.invalidGeometry("网格法线数量与顶点数量不一致。")
            }
            for value in providedNormals {
                guard value.isFinite else {
                    throw CADFormatImportError.invalidGeometry("网格包含非有限法线向量。")
                }
            }
        }

        for index in indices {
            guard Int(index) < vertexCount else {
                throw CADFormatImportError.corruptedFile("网格三角形顶点索引越界（索引 \(index) >= 顶点数 \(vertexCount)）。")
            }
        }

        var accumNormals = [Double](repeating: 0.0, count: positions.count)
        var faceNormals = [(Double, Double, Double)](repeating: (0, 0, 1), count: triangleCount)
        var edgeMap: [SpatialEdgeKey: SpatialEdgeRecord] = [:]
        edgeMap.reserveCapacity(triangleCount * 2)

        var signedVolume6 = 0.0
        var validTriangleCount = 0

        let pointKeys: [QuantizedPointKey] = (0..<vertexCount).map { idx in
            QuantizedPointKey(positions[idx * 3], positions[idx * 3 + 1], positions[idx * 3 + 2])
        }

        for t in 0..<triangleCount {
            let i0 = Int(indices[t * 3])
            let i1 = Int(indices[t * 3 + 1])
            let i2 = Int(indices[t * 3 + 2])

            let ax = Double(positions[i0 * 3])
            let ay = Double(positions[i0 * 3 + 1])
            let az = Double(positions[i0 * 3 + 2])
            let bx = Double(positions[i1 * 3])
            let by = Double(positions[i1 * 3 + 1])
            let bz = Double(positions[i1 * 3 + 2])
            let cx = Double(positions[i2 * 3])
            let cy = Double(positions[i2 * 3 + 1])
            let cz = Double(positions[i2 * 3 + 2])

            let abx = bx - ax, aby = by - ay, abz = bz - az
            let acx = cx - ax, acy = cy - ay, acz = cz - az

            let nx = aby * acz - abz * acy
            let ny = abz * acx - abx * acz
            let nz = abx * acy - aby * acx
            let nLen = (nx * nx + ny * ny + nz * nz).squareRoot()

            let unitNormal: (Double, Double, Double)
            if nLen > 1e-20 {
                unitNormal = (nx / nLen, ny / nLen, nz / nLen)
                validTriangleCount += 1
            } else {
                unitNormal = (0.0, 0.0, 0.0)
            }
            faceNormals[t] = unitNormal

            accumNormals[i0 * 3] += nx
            accumNormals[i0 * 3 + 1] += ny
            accumNormals[i0 * 3 + 2] += nz
            accumNormals[i1 * 3] += nx
            accumNormals[i1 * 3 + 1] += ny
            accumNormals[i1 * 3 + 2] += nz
            accumNormals[i2 * 3] += nx
            accumNormals[i2 * 3 + 1] += ny
            accumNormals[i2 * 3 + 2] += nz

            let crossBCx = by * cz - bz * cy
            let crossBCy = bz * cx - bx * cz
            let crossBCz = bx * cy - by * cx
            signedVolume6 += ax * crossBCx + ay * crossBCy + az * crossBCz

            let triIndices = [i0, i1, i2]
            for edgeIdx in 0..<3 {
                let u = triIndices[edgeIdx]
                let v = triIndices[(edgeIdx + 1) % 3]
                let ku = pointKeys[u]
                let kv = pointKeys[v]
                if ku == kv { continue }
                let eKey = SpatialEdgeKey(ku, kv)
                if var existing = edgeMap[eKey] {
                    if nLen > 1e-20 {
                        existing.normals.append(unitNormal)
                    }
                    edgeMap[eKey] = existing
                } else {
                    let p0 = (positions[u * 3], positions[u * 3 + 1], positions[u * 3 + 2])
                    let p1 = (positions[v * 3], positions[v * 3 + 1], positions[v * 3 + 2])
                    let initNormals = nLen > 1e-20 ? [unitNormal] : []
                    edgeMap[eKey] = SpatialEdgeRecord(p0: p0, p1: p1, normals: initNormals)
                }
            }
        }

        guard validTriangleCount > 0 else {
            throw CADFormatImportError.invalidGeometry("所有三角面片均已退化（面积为零），无法构成有效三维网格。")
        }

        let finalNormals: [Float]
        if let providedNormals {
            var normalized = [Float](repeating: 0, count: providedNormals.count)
            for v in 0..<vertexCount {
                let base = v * 3
                var nx = Double(providedNormals[base])
                var ny = Double(providedNormals[base + 1])
                var nz = Double(providedNormals[base + 2])
                var len = (nx * nx + ny * ny + nz * nz).squareRoot()
                if len <= 1e-12 {
                    nx = accumNormals[base]
                    ny = accumNormals[base + 1]
                    nz = accumNormals[base + 2]
                    len = (nx * nx + ny * ny + nz * nz).squareRoot()
                }
                if len > 1e-12 {
                    normalized[base] = Float(nx / len)
                    normalized[base + 1] = Float(ny / len)
                    normalized[base + 2] = Float(nz / len)
                } else {
                    normalized[base] = 0
                    normalized[base + 1] = 0
                    normalized[base + 2] = 1
                }
            }
            finalNormals = normalized
        } else {
            var computed = [Float](repeating: 0, count: positions.count)
            for v in 0..<vertexCount {
                let base = v * 3
                let nx = accumNormals[base]
                let ny = accumNormals[base + 1]
                let nz = accumNormals[base + 2]
                let len = (nx * nx + ny * ny + nz * nz).squareRoot()
                if len > 1e-12 {
                    computed[base] = Float(nx / len)
                    computed[base + 1] = Float(ny / len)
                    computed[base + 2] = Float(nz / len)
                } else {
                    computed[base] = 0
                    computed[base + 1] = 0
                    computed[base + 2] = 1
                }
            }
            finalNormals = computed
        }

        let cosThreshold = cos(sharpAngleDegrees * Double.pi / 180.0)
        var edgeSegments: [Float] = []
        edgeSegments.reserveCapacity(edgeMap.count * 2)

        for record in edgeMap.values {
            var isFeatureEdge = false
            if record.normals.count == 1 || record.normals.count > 2 {
                isFeatureEdge = true
            } else if record.normals.count == 2 {
                let n0 = record.normals[0]
                let n1 = record.normals[1]
                let dotVal = n0.0 * n1.0 + n0.1 * n1.1 + n0.2 * n1.2
                if dotVal < cosThreshold {
                    isFeatureEdge = true
                }
            }
            if isFeatureEdge {
                edgeSegments.append(record.p0.0)
                edgeSegments.append(record.p0.1)
                edgeSegments.append(record.p0.2)
                edgeSegments.append(record.p1.0)
                edgeSegments.append(record.p1.1)
                edgeSegments.append(record.p1.2)
            }
        }

        let volume = abs(signedVolume6) / 6.0
        return ImportedMeshData(
            positions: positions,
            normals: finalNormals,
            indices: indices,
            edgeSegments: edgeSegments,
            volume: volume
        )
    }

    static func fromExtrusionMesh(_ mesh: ExtrusionMesh) throws -> ImportedMeshData {
        guard !mesh.triangles.isEmpty else {
            throw CADFormatImportError.invalidGeometry("当前实体没有可导出的三角网格。")
        }
        var positions: [Float] = []
        var normals: [Float] = []
        var indices: [UInt32] = []
        positions.reserveCapacity(mesh.triangles.count * 9)
        normals.reserveCapacity(mesh.triangles.count * 9)
        indices.reserveCapacity(mesh.triangles.count * 3)

        for tri in mesh.triangles {
            let pts = [tri.a, tri.b, tri.c]
            let ab = CADPoint3D(x: tri.b.x - tri.a.x, y: tri.b.y - tri.a.y, z: tri.b.z - tri.a.z)
            let ac = CADPoint3D(x: tri.c.x - tri.a.x, y: tri.c.y - tri.a.y, z: tri.c.z - tri.a.z)
            let fx = ab.y * ac.z - ab.z * ac.y
            let fy = ab.z * ac.x - ab.x * ac.z
            let fz = ab.x * ac.y - ab.y * ac.x
            let fLen = (fx * fx + fy * fy + fz * fz).squareRoot()
            let fallbackNormal: CADPoint3D = fLen > 1e-12
                ? CADPoint3D(x: fx / fLen, y: fy / fLen, z: fz / fLen)
                : CADPoint3D(x: 0, y: 0, z: 1)

            for idx in 0..<3 {
                let p = pts[idx]
                let n = (tri.normals != nil && tri.normals!.count == 3) ? tri.normals![idx] : fallbackNormal
                indices.append(UInt32(positions.count / 3))
                positions.append(Float(p.x))
                positions.append(Float(p.y))
                positions.append(Float(p.z))
                normals.append(Float(n.x))
                normals.append(Float(n.y))
                normals.append(Float(n.z))
            }
        }

        return try build(positions: positions, normals: normals, indices: indices)
    }
}

enum STLCodec {
    static func importMesh(from data: Data) throws -> ImportedMeshData {
        guard !data.isEmpty else {
            throw CADFormatImportError.emptyFile("STL 文件为空。")
        }

        if data.count >= 84 {
            let triCount = readUInt32LE(data, offset: 80)
            let expectedSize = UInt64(84) &+ UInt64(triCount) &* 50
            if UInt64(data.count) == expectedSize {
                return try parseBinarySTL(data, triangleCount: Int(triCount))
            }
        }

        if looksLikeASCIISTL(data) {
            return try parseASCIISTL(data)
        }

        if data.count >= 84 {
            let triCount = readUInt32LE(data, offset: 80)
            throw CADFormatImportError.corruptedFile("二进制 STL 文件长度（\(data.count) 字节）与声明的三角面片数（\(triCount)）不匹配，文件可能已截断或损坏。")
        }
        throw CADFormatImportError.corruptedFile("STL 文件长度不足且不是有效的 ASCII STL 文本。")
    }

    static func importBody(from data: Data, name: String) throws -> ImportedBody {
        let mesh = try importMesh(from: data)
        return ImportedBody(
            name: name.isEmpty ? "导入 STL 网格" : name,
            sourceFormat: .stl,
            visible: true,
            brepData: nil,
            meshData: mesh,
            warnings: []
        )
    }

    static func importFile(at url: URL) throws -> ImportedBody {
        let data = try Data(contentsOf: url)
        let name = url.deletingPathExtension().lastPathComponent
        return try importBody(from: data, name: name)
    }

    static func exportBinary(_ mesh: ImportedMeshData, headerText: String = "openSolid Binary STL") throws -> Data {
        let triCount = mesh.indices.count / 3
        guard triCount > 0, mesh.positions.count % 3 == 0 else {
            throw CADFormatImportError.invalidGeometry("没有可用于导出二进制 STL 的三角面片。")
        }
        let vertexCount = mesh.positions.count / 3

        var out = Data()
        out.reserveCapacity(84 + triCount * 50)

        var headerBytes = [UInt8](repeating: 0x20, count: 80)
        let encodedHeader = Array(headerText.utf8)
        let copyCount = min(80, encodedHeader.count)
        for i in 0..<copyCount {
            headerBytes[i] = encodedHeader[i]
        }
        out.append(contentsOf: headerBytes)
        appendUInt32LE(UInt32(triCount), to: &out)

        for t in 0..<triCount {
            let i0 = Int(mesh.indices[t * 3])
            let i1 = Int(mesh.indices[t * 3 + 1])
            let i2 = Int(mesh.indices[t * 3 + 2])
            guard i0 < vertexCount, i1 < vertexCount, i2 < vertexCount else {
                throw CADFormatImportError.invalidGeometry("导出 STL 时发现越界顶点索引。")
            }
            let p0 = (mesh.positions[i0 * 3], mesh.positions[i0 * 3 + 1], mesh.positions[i0 * 3 + 2])
            let p1 = (mesh.positions[i1 * 3], mesh.positions[i1 * 3 + 1], mesh.positions[i1 * 3 + 2])
            let p2 = (mesh.positions[i2 * 3], mesh.positions[i2 * 3 + 1], mesh.positions[i2 * 3 + 2])
            let n = computeFaceNormal(p0, p1, p2)

            appendFloat32LE(n.0, to: &out)
            appendFloat32LE(n.1, to: &out)
            appendFloat32LE(n.2, to: &out)
            appendFloat32LE(p0.0, to: &out)
            appendFloat32LE(p0.1, to: &out)
            appendFloat32LE(p0.2, to: &out)
            appendFloat32LE(p1.0, to: &out)
            appendFloat32LE(p1.1, to: &out)
            appendFloat32LE(p1.2, to: &out)
            appendFloat32LE(p2.0, to: &out)
            appendFloat32LE(p2.1, to: &out)
            appendFloat32LE(p2.2, to: &out)
            appendUInt16LE(0, to: &out)
        }
        return out
    }

    static func exportBinary(_ mesh: ExtrusionMesh, headerText: String = "openSolid Binary STL") throws -> Data {
        let imported = try ImportedMeshBuilder.fromExtrusionMesh(mesh)
        return try exportBinary(imported, headerText: headerText)
    }

    static func exportASCII(_ mesh: ImportedMeshData, solidName: String = "openSolid") throws -> Data {
        let triCount = mesh.indices.count / 3
        guard triCount > 0, mesh.positions.count % 3 == 0 else {
            throw CADFormatImportError.invalidGeometry("没有可用于导出 ASCII STL 的三角面片。")
        }
        let vertexCount = mesh.positions.count / 3
        let safeName = solidName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "openSolid" : solidName
            .replacingOccurrences(of: "\n", with: "_")
            .replacingOccurrences(of: "\r", with: "_")

        var lines: [String] = []
        lines.reserveCapacity(triCount * 7 + 2)
        lines.append("solid \(safeName)")

        for t in 0..<triCount {
            let i0 = Int(mesh.indices[t * 3])
            let i1 = Int(mesh.indices[t * 3 + 1])
            let i2 = Int(mesh.indices[t * 3 + 2])
            guard i0 < vertexCount, i1 < vertexCount, i2 < vertexCount else {
                throw CADFormatImportError.invalidGeometry("导出 STL 时发现越界顶点索引。")
            }
            let p0 = (mesh.positions[i0 * 3], mesh.positions[i0 * 3 + 1], mesh.positions[i0 * 3 + 2])
            let p1 = (mesh.positions[i1 * 3], mesh.positions[i1 * 3 + 1], mesh.positions[i1 * 3 + 2])
            let p2 = (mesh.positions[i2 * 3], mesh.positions[i2 * 3 + 1], mesh.positions[i2 * 3 + 2])
            let n = computeFaceNormal(p0, p1, p2)

            lines.append(String(format: "  facet normal %.7g %.7g %.7g", n.0, n.1, n.2))
            lines.append("    outer loop")
            lines.append(String(format: "      vertex %.7g %.7g %.7g", p0.0, p0.1, p0.2))
            lines.append(String(format: "      vertex %.7g %.7g %.7g", p1.0, p1.1, p1.2))
            lines.append(String(format: "      vertex %.7g %.7g %.7g", p2.0, p2.1, p2.2))
            lines.append("    endloop")
            lines.append("  endfacet")
        }
        lines.append("endsolid \(safeName)")
        guard let data = (lines.joined(separator: "\n") + "\n").data(using: .utf8) else {
            throw CADFormatImportError.invalidGeometry("无法编码 ASCII STL 文本。")
        }
        return data
    }

    static func exportASCII(_ mesh: ExtrusionMesh, solidName: String = "openSolid") throws -> Data {
        let imported = try ImportedMeshBuilder.fromExtrusionMesh(mesh)
        return try exportASCII(imported, solidName: solidName)
    }

    // MARK: - Private Helpers

    private static func parseBinarySTL(_ data: Data, triangleCount: Int) throws -> ImportedMeshData {
        guard triangleCount > 0 else {
            throw CADFormatImportError.invalidGeometry("二进制 STL 文件包含 0 个三角面片。")
        }
        guard triangleCount <= 20_000_000 else {
            throw CADFormatImportError.corruptedFile("二进制 STL 面片数量过大（\(triangleCount)），超出安全限制。")
        }

        var positions: [Float] = []
        var normals: [Float] = []
        var indices: [UInt32] = []
        positions.reserveCapacity(triangleCount * 9)
        normals.reserveCapacity(triangleCount * 9)
        indices.reserveCapacity(triangleCount * 3)

        for t in 0..<triangleCount {
            let base = 84 + t * 50
            let fnx = readFloat32LE(data, offset: base)
            let fny = readFloat32LE(data, offset: base + 4)
            let fnz = readFloat32LE(data, offset: base + 8)

            let v0x = readFloat32LE(data, offset: base + 12)
            let v0y = readFloat32LE(data, offset: base + 16)
            let v0z = readFloat32LE(data, offset: base + 20)
            let v1x = readFloat32LE(data, offset: base + 24)
            let v1y = readFloat32LE(data, offset: base + 28)
            let v1z = readFloat32LE(data, offset: base + 32)
            let v2x = readFloat32LE(data, offset: base + 36)
            let v2y = readFloat32LE(data, offset: base + 40)
            let v2z = readFloat32LE(data, offset: base + 44)

            guard v0x.isFinite, v0y.isFinite, v0z.isFinite,
                  v1x.isFinite, v1y.isFinite, v1z.isFinite,
                  v2x.isFinite, v2y.isFinite, v2z.isFinite else {
                throw CADFormatImportError.invalidGeometry("二进制 STL 第 \(t) 个三角面片包含非有限顶点坐标。")
            }

            let normal: (Float, Float, Float)
            if fnx.isFinite, fny.isFinite, fnz.isFinite {
                let len = (Double(fnx) * Double(fnx) + Double(fny) * Double(fny) + Double(fnz) * Double(fnz)).squareRoot()
                if len > 1e-12 {
                    normal = (Float(Double(fnx) / len), Float(Double(fny) / len), Float(Double(fnz) / len))
                } else {
                    normal = computeFaceNormal((v0x, v0y, v0z), (v1x, v1y, v1z), (v2x, v2y, v2z))
                }
            } else {
                normal = computeFaceNormal((v0x, v0y, v0z), (v1x, v1y, v1z), (v2x, v2y, v2z))
            }

            let baseVertex = UInt32(t * 3)
            indices.append(baseVertex)
            indices.append(baseVertex + 1)
            indices.append(baseVertex + 2)

            positions.append(v0x); positions.append(v0y); positions.append(v0z)
            positions.append(v1x); positions.append(v1y); positions.append(v1z)
            positions.append(v2x); positions.append(v2y); positions.append(v2z)

            for _ in 0..<3 {
                normals.append(normal.0); normals.append(normal.1); normals.append(normal.2)
            }
        }

        return try ImportedMeshBuilder.build(positions: positions, normals: normals, indices: indices)
    }

    private static func looksLikeASCIISTL(_ data: Data) -> Bool {
        let probe = data.prefix(min(data.count, 512))
        for byte in probe {
            if byte == 0 { return false }
        }
        guard let head = String(data: probe, encoding: .utf8) ?? String(data: probe, encoding: .isoLatin1) else {
            return false
        }
        let trimmed = head.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard trimmed.hasPrefix("solid") else { return false }
        return true
    }

    private static func parseASCIISTL(_ data: Data) throws -> ImportedMeshData {
        guard let text = String(data: data, encoding: .utf8) ?? String(data: data, encoding: .isoLatin1) else {
            throw CADFormatImportError.corruptedFile("无法以文本方式解码 ASCII STL 文件。")
        }

        var positions: [Float] = []
        var normals: [Float] = []
        var indices: [UInt32] = []

        var inSolid = false
        var sawEndSolid = false
        var inFacet = false
        var inLoop = false
        var currentNormal: (Float, Float, Float)? = nil
        var currentVertices: [(Float, Float, Float)] = []

        let lines = text.split(whereSeparator: \.isNewline)
        for rawLine in lines {
            let trimmed = rawLine.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty { continue }
            let tokens = trimmed.split(whereSeparator: { $0 == " " || $0 == "\t" })
            guard let keyword = tokens.first?.lowercased() else { continue }

            switch keyword {
            case "solid":
                inSolid = true
            case "endsolid":
                if inFacet || inLoop {
                    throw CADFormatImportError.corruptedFile("ASCII STL 在未结束的 facet/loop 块中遇到 endsolid。")
                }
                sawEndSolid = true
            case "facet":
                if !inSolid || inFacet {
                    throw CADFormatImportError.corruptedFile("ASCII STL facet 结构无效。")
                }
                guard tokens.count >= 5, tokens[1].lowercased() == "normal",
                      let nx = Float(tokens[2]), let ny = Float(tokens[3]), let nz = Float(tokens[4]),
                      nx.isFinite, ny.isFinite, nz.isFinite else {
                    throw CADFormatImportError.corruptedFile("ASCII STL facet normal 数值无效。")
                }
                inFacet = true
                currentNormal = (nx, ny, nz)
                currentVertices.removeAll(keepingCapacity: true)
            case "outer":
                guard inFacet, !inLoop, tokens.count >= 2, tokens[1].lowercased() == "loop" else {
                    throw CADFormatImportError.corruptedFile("ASCII STL outer loop 语法无效。")
                }
                inLoop = true
            case "vertex":
                guard inLoop, tokens.count >= 4,
                      let vx = Float(tokens[1]), let vy = Float(tokens[2]), let vz = Float(tokens[3]),
                      vx.isFinite, vy.isFinite, vz.isFinite else {
                    throw CADFormatImportError.corruptedFile("ASCII STL vertex 坐标无效或非有限值。")
                }
                currentVertices.append((vx, vy, vz))
            case "endloop":
                guard inLoop else {
                    throw CADFormatImportError.corruptedFile("ASCII STL 遇到未匹配的 endloop。")
                }
                inLoop = false
            case "endfacet":
                guard inFacet, !inLoop, currentVertices.count == 3 else {
                    throw CADFormatImportError.corruptedFile("ASCII STL facet 顶点数不是 3 或结构未闭合。")
                }
                let p0 = currentVertices[0]
                let p1 = currentVertices[1]
                let p2 = currentVertices[2]
                let rawN = currentNormal ?? (0, 0, 0)
                let nLen = (Double(rawN.0) * Double(rawN.0) + Double(rawN.1) * Double(rawN.1) + Double(rawN.2) * Double(rawN.2)).squareRoot()
                let finalN: (Float, Float, Float) = nLen > 1e-12
                    ? (Float(Double(rawN.0) / nLen), Float(Double(rawN.1) / nLen), Float(Double(rawN.2) / nLen))
                    : computeFaceNormal(p0, p1, p2)

                let baseIndex = UInt32(positions.count / 3)
                indices.append(baseIndex)
                indices.append(baseIndex + 1)
                indices.append(baseIndex + 2)

                positions.append(p0.0); positions.append(p0.1); positions.append(p0.2)
                positions.append(p1.0); positions.append(p1.1); positions.append(p1.2)
                positions.append(p2.0); positions.append(p2.1); positions.append(p2.2)

                for _ in 0..<3 {
                    normals.append(finalN.0); normals.append(finalN.1); normals.append(finalN.2)
                }
                inFacet = false
                currentNormal = nil
                currentVertices.removeAll(keepingCapacity: true)
            default:
                throw CADFormatImportError.corruptedFile("ASCII STL 包含无法识别的关键字：\(keyword)。")
            }
        }

        if inFacet || inLoop {
            throw CADFormatImportError.corruptedFile("ASCII STL 文件在 facet/loop 结束前意外截断。")
        }
        guard !indices.isEmpty else {
            throw CADFormatImportError.invalidGeometry("ASCII STL 文件不包含有效三角面片。")
        }
        if !sawEndSolid && !inSolid {
            throw CADFormatImportError.corruptedFile("ASCII STL 文件缺少 solid/endsolid 标记。")
        }

        return try ImportedMeshBuilder.build(positions: positions, normals: normals, indices: indices)
    }

    private static func computeFaceNormal(
        _ a: (Float, Float, Float),
        _ b: (Float, Float, Float),
        _ c: (Float, Float, Float)
    ) -> (Float, Float, Float) {
        let abx = Double(b.0) - Double(a.0)
        let aby = Double(b.1) - Double(a.1)
        let abz = Double(b.2) - Double(a.2)
        let acx = Double(c.0) - Double(a.0)
        let acy = Double(c.1) - Double(a.1)
        let acz = Double(c.2) - Double(a.2)
        let nx = aby * acz - abz * acy
        let ny = abz * acx - abx * acz
        let nz = abx * acy - aby * acx
        let len = (nx * nx + ny * ny + nz * nz).squareRoot()
        if len > 1e-12 {
            return (Float(nx / len), Float(ny / len), Float(nz / len))
        }
        return (0, 0, 1)
    }

    private static func readUInt32LE(_ data: Data, offset: Int) -> UInt32 {
        UInt32(data[offset])
        | (UInt32(data[offset + 1]) << 8)
        | (UInt32(data[offset + 2]) << 16)
        | (UInt32(data[offset + 3]) << 24)
    }

    private static func readFloat32LE(_ data: Data, offset: Int) -> Float {
        Float(bitPattern: readUInt32LE(data, offset: offset))
    }

    private static func appendUInt16LE(_ value: UInt16, to data: inout Data) {
        var le = value.littleEndian
        withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
    }

    private static func appendUInt32LE(_ value: UInt32, to data: inout Data) {
        var le = value.littleEndian
        withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
    }

    private static func appendFloat32LE(_ value: Float, to data: inout Data) {
        appendUInt32LE(value.bitPattern, to: &data)
    }
}
