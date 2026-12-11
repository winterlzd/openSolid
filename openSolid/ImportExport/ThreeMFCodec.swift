import Compression
import Foundation

enum ThreeMFCodec {
    private static let maxUncompressedEntrySize = 256 * 1024 * 1024

    // MARK: - Public API

    static func importMesh(from data: Data) throws -> ImportedMeshData {
        try parseThreeMF(from: data).mesh
    }

    static func importBody(from data: Data, name: String) throws -> ImportedBody {
        let parsed = try parseThreeMF(from: data)
        let resolvedName = !name.isEmpty ? name : (parsed.modelName ?? "导入 3MF 网格")
        return ImportedBody(
            name: resolvedName,
            sourceFormat: .threeMF,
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

    static func exportThreeMF(_ mesh: ImportedMeshData, objectName: String = "openSolid") throws -> Data {
        let vertexCount = mesh.positions.count / 3
        let triCount = mesh.indices.count / 3
        guard vertexCount > 0, mesh.positions.count % 3 == 0, triCount > 0, mesh.indices.count % 3 == 0 else {
            throw CADFormatImportError.invalidGeometry("没有可用于导出 3MF 的有效网格数据。")
        }

        for value in mesh.positions {
            guard value.isFinite else {
                throw CADFormatImportError.invalidGeometry("导出 3MF 时发现非有限顶点坐标。")
            }
        }
        for idx in mesh.indices {
            guard Int(idx) < vertexCount else {
                throw CADFormatImportError.invalidGeometry("导出 3MF 时发现越界三角形索引。")
            }
        }

        let safeName = xmlEscape(objectName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "openSolid" : objectName)

        let contentTypesXML = """
        <?xml version="1.0" encoding="UTF-8"?>
        <Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
          <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
          <Default Extension="model" ContentType="application/vnd.microsoft.package-packaging.3dmanufacturing-3dmodel+xml"/>
        </Types>
        """

        let relsXML = """
        <?xml version="1.0" encoding="UTF-8"?>
        <Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
          <Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
        </Relationships>
        """

        var modelLines: [String] = []
        modelLines.reserveCapacity(vertexCount + triCount + 16)
        modelLines.append("<?xml version=\"1.0\" encoding=\"UTF-8\"?>")
        modelLines.append("<model unit=\"millimeter\" xml:lang=\"en-US\" xmlns=\"http://schemas.microsoft.com/3dmanufacturing/core/2015/02\">")
        modelLines.append("  <resources>")
        modelLines.append("    <object id=\"1\" type=\"model\" name=\"\(safeName)\">")
        modelLines.append("      <mesh>")
        modelLines.append("        <vertices>")
        for v in 0..<vertexCount {
            let base = v * 3
            modelLines.append(String(format: "          <vertex x=\"%.7g\" y=\"%.7g\" z=\"%.7g\"/>", mesh.positions[base], mesh.positions[base + 1], mesh.positions[base + 2]))
        }
        modelLines.append("        </vertices>")
        modelLines.append("        <triangles>")
        for t in 0..<triCount {
            let base = t * 3
            modelLines.append("          <triangle v1=\"\(mesh.indices[base])\" v2=\"\(mesh.indices[base + 1])\" v3=\"\(mesh.indices[base + 2])\"/>")
        }
        modelLines.append("        </triangles>")
        modelLines.append("      </mesh>")
        modelLines.append("    </object>")
        modelLines.append("  </resources>")
        modelLines.append("  <build>")
        modelLines.append("    <item objectid=\"1\"/>")
        modelLines.append("  </build>")
        modelLines.append("</model>")
        let modelXML = modelLines.joined(separator: "\n") + "\n"

        guard let ctData = contentTypesXML.data(using: .utf8),
              let relsData = relsXML.data(using: .utf8),
              let modelData = modelXML.data(using: .utf8) else {
            throw CADFormatImportError.invalidGeometry("无法将 3MF XML 编码为 UTF-8。")
        }

        return try buildZIPArchive(entries: [
            ("[Content_Types].xml", ctData),
            ("_rels/.rels", relsData),
            ("3D/3dmodel.model", modelData)
        ])
    }

    static func exportThreeMF(_ mesh: ExtrusionMesh, objectName: String = "openSolid") throws -> Data {
        let imported = try ImportedMeshBuilder.fromExtrusionMesh(mesh)
        return try exportThreeMF(imported, objectName: objectName)
    }

    // MARK: - 3MF Parsing

    nonisolated private struct AffineMatrix3x4: Sendable {
        // Row-major 4x3 matrix matching 3MF Core Spec §3.3:
        // [ m00 m01 m02 ]
        // [ m10 m11 m12 ]
        // [ m20 m21 m22 ]
        // [ m30 m31 m32 ]
        var m00: Double, m01: Double, m02: Double
        var m10: Double, m11: Double, m12: Double
        var m20: Double, m21: Double, m22: Double
        var m30: Double, m31: Double, m32: Double

        static let identity = AffineMatrix3x4(
            m00: 1, m01: 0, m02: 0,
            m10: 0, m11: 1, m12: 0,
            m20: 0, m21: 0, m22: 1,
            m30: 0, m31: 0, m32: 0
        )

        static func parse(_ raw: String) throws -> AffineMatrix3x4 {
            let parts = raw.split(whereSeparator: { $0 == " " || $0 == "\t" || $0 == "\n" || $0 == "\r" })
            guard parts.count == 12 else {
                throw CADFormatImportError.corruptedFile("3MF transform 属性格式无效（期望 12 个数值，实际 \(parts.count) 个）。")
            }
            var vals: [Double] = []
            vals.reserveCapacity(12)
            for p in parts {
                guard let v = Double(p), v.isFinite else {
                    throw CADFormatImportError.corruptedFile("3MF transform 包含非有限或无效数值：\(p)。")
                }
                vals.append(v)
            }
            return AffineMatrix3x4(
                m00: vals[0], m01: vals[1], m02: vals[2],
                m10: vals[3], m11: vals[4], m12: vals[5],
                m20: vals[6], m21: vals[7], m22: vals[8],
                m30: vals[9], m31: vals[10], m32: vals[11]
            )
        }

        func apply(_ x: Double, _ y: Double, _ z: Double) -> (Double, Double, Double) {
            (
                m00 * x + m10 * y + m20 * z + m30,
                m01 * x + m11 * y + m21 * z + m31,
                m02 * x + m12 * y + m22 * z + m32
            )
        }

        /// Row-vector composition: `(p * self) * parent`.
        func concatenated(with parent: AffineMatrix3x4) -> AffineMatrix3x4 {
            AffineMatrix3x4(
                m00: m00 * parent.m00 + m01 * parent.m10 + m02 * parent.m20,
                m01: m00 * parent.m01 + m01 * parent.m11 + m02 * parent.m21,
                m02: m00 * parent.m02 + m01 * parent.m12 + m02 * parent.m22,

                m10: m10 * parent.m00 + m11 * parent.m10 + m12 * parent.m20,
                m11: m10 * parent.m01 + m11 * parent.m11 + m12 * parent.m21,
                m12: m10 * parent.m02 + m11 * parent.m12 + m12 * parent.m22,

                m20: m20 * parent.m00 + m21 * parent.m10 + m22 * parent.m20,
                m21: m20 * parent.m01 + m21 * parent.m11 + m22 * parent.m21,
                m22: m20 * parent.m02 + m21 * parent.m12 + m22 * parent.m22,

                m30: m30 * parent.m00 + m31 * parent.m10 + m32 * parent.m20 + parent.m30,
                m31: m30 * parent.m01 + m31 * parent.m11 + m32 * parent.m21 + parent.m31,
                m32: m30 * parent.m02 + m31 * parent.m12 + m32 * parent.m22 + parent.m32
            )
        }

        var linearDeterminant: Double {
            m00 * (m11 * m22 - m12 * m21)
            - m01 * (m10 * m22 - m12 * m20)
            + m02 * (m10 * m21 - m11 * m20)
        }
    }

    nonisolated private struct Raw3MFMesh: Sendable {
        var vertices: [(Double, Double, Double)] = []
        var triangles: [(Int, Int, Int)] = []
    }

    nonisolated private struct Raw3MFComponent: Sendable {
        var objectID: String
        var transform: AffineMatrix3x4
        var path: String?
    }

    nonisolated private struct Raw3MFObject: Sendable {
        var id: String
        var name: String?
        var mesh: Raw3MFMesh?
        var components: [Raw3MFComponent] = []
    }

    nonisolated private struct Raw3MFBuildItem: Sendable {
        var objectID: String
        var transform: AffineMatrix3x4
    }

    nonisolated private struct ParsedModelDocument: Sendable {
        var unitScaleToMM: Double = 1.0
        var objects: [String: Raw3MFObject] = [:]
        var objectOrder: [String] = []
        var buildItems: [Raw3MFBuildItem] = []
    }

    nonisolated private final class RelsXMLDelegate: NSObject, XMLParserDelegate, @unchecked Sendable {
        var modelTarget: String?

        nonisolated func parser(
            _ parser: XMLParser,
            didStartElement elementName: String,
            namespaceURI: String?,
            qualifiedName qName: String?,
            attributes attributeDict: [String: String]
        ) {
            let local = localElementName(elementName)
            guard local == "relationship" else { return }
            let typeAttr = (attributeDict["Type"] ?? attributeDict["type"] ?? "").lowercased()
            let targetAttr = attributeDict["Target"] ?? attributeDict["target"]
            if typeAttr.contains("3dmodel"), let targetAttr, !targetAttr.isEmpty {
                modelTarget = normalizeZIPPath(targetAttr)
            }
        }
    }

    nonisolated private final class ModelXMLDelegate: NSObject, XMLParserDelegate, @unchecked Sendable {
        var document = ParsedModelDocument()
        var parseFailure: CADFormatImportError?

        private var currentObject: Raw3MFObject?
        private var currentMesh: Raw3MFMesh?
        private var inVertices = false
        private var inTriangles = false
        private var inComponents = false
        private var inBuild = false

        nonisolated func parser(
            _ parser: XMLParser,
            didStartElement elementName: String,
            namespaceURI: String?,
            qualifiedName qName: String?,
            attributes attributeDict: [String: String]
        ) {
            guard parseFailure == nil else { return }
            let local = localElementName(elementName)

            switch local {
            case "model":
                let unit = (attributeDict["unit"] ?? "millimeter").lowercased()
                switch unit {
                case "micron": document.unitScaleToMM = 0.001
                case "millimeter": document.unitScaleToMM = 1.0
                case "centimeter": document.unitScaleToMM = 10.0
                case "inch": document.unitScaleToMM = 25.4
                case "foot": document.unitScaleToMM = 304.8
                case "meter": document.unitScaleToMM = 1000.0
                default:
                    parseFailure = .unsupportedFormat("不支持的 3MF 单位：\(unit)。")
                }

            case "object":
                guard let id = attributeDict["id"], !id.isEmpty else {
                    parseFailure = .corruptedFile("3MF <object> 缺少 id 属性。")
                    return
                }
                currentObject = Raw3MFObject(id: id, name: attributeDict["name"])

            case "mesh":
                guard currentObject != nil else { return }
                currentMesh = Raw3MFMesh()

            case "vertices":
                if currentMesh != nil { inVertices = true }

            case "vertex":
                guard inVertices, currentMesh != nil else { return }
                guard let xs = attributeDict["x"], let ys = attributeDict["y"], let zs = attributeDict["z"],
                      let x = Double(xs), let y = Double(ys), let z = Double(zs),
                      x.isFinite, y.isFinite, z.isFinite else {
                    parseFailure = .invalidGeometry("3MF <vertex> 坐标无效或包含非有限值。")
                    return
                }
                currentMesh?.vertices.append((x, y, z))

            case "triangles":
                if currentMesh != nil { inTriangles = true }

            case "triangle":
                guard inTriangles, currentMesh != nil else { return }
                guard let v1s = attributeDict["v1"], let v2s = attributeDict["v2"], let v3s = attributeDict["v3"],
                      let v1 = Int(v1s), let v2 = Int(v2s), let v3 = Int(v3s) else {
                    parseFailure = .corruptedFile("3MF <triangle> 索引无效。")
                    return
                }
                currentMesh?.triangles.append((v1, v2, v3))

            case "components":
                if currentObject != nil { inComponents = true }

            case "component":
                guard inComponents, currentObject != nil else { return }
                guard let objID = attributeDict["objectid"], !objID.isEmpty else {
                    parseFailure = .corruptedFile("3MF <component> 缺少 objectid 属性。")
                    return
                }
                let matrix: AffineMatrix3x4
                if let tStr = attributeDict["transform"], !tStr.isEmpty {
                    do {
                        matrix = try AffineMatrix3x4.parse(tStr)
                    } catch let err as CADFormatImportError {
                        parseFailure = err
                        return
                    } catch {
                        parseFailure = .corruptedFile("3MF <component> transform 无效。")
                        return
                    }
                } else {
                    matrix = .identity
                }
                let extPath = attributeDict["path"] ?? attributeDict["p:path"]
                currentObject?.components.append(Raw3MFComponent(objectID: objID, transform: matrix, path: extPath))

            case "build":
                inBuild = true

            case "item":
                guard inBuild else { return }
                guard let objID = attributeDict["objectid"], !objID.isEmpty else {
                    parseFailure = .corruptedFile("3MF <item> 缺少 objectid 属性。")
                    return
                }
                let matrix: AffineMatrix3x4
                if let tStr = attributeDict["transform"], !tStr.isEmpty {
                    do {
                        matrix = try AffineMatrix3x4.parse(tStr)
                    } catch let err as CADFormatImportError {
                        parseFailure = err
                        return
                    } catch {
                        parseFailure = .corruptedFile("3MF <item> transform 无效。")
                        return
                    }
                } else {
                    matrix = .identity
                }
                document.buildItems.append(Raw3MFBuildItem(objectID: objID, transform: matrix))

            default:
                break
            }
        }

        nonisolated func parser(
            _ parser: XMLParser,
            didEndElement elementName: String,
            namespaceURI: String?,
            qualifiedName qName: String?
        ) {
            let local = localElementName(elementName)
            switch local {
            case "vertices":
                inVertices = false
            case "triangles":
                inTriangles = false
            case "mesh":
                if let mesh = currentMesh {
                    currentObject?.mesh = mesh
                    currentMesh = nil
                }
            case "components":
                inComponents = false
            case "object":
                if let obj = currentObject {
                    document.objects[obj.id] = obj
                    document.objectOrder.append(obj.id)
                    currentObject = nil
                }
            case "build":
                inBuild = false
            default:
                break
            }
        }
    }

    private static func parseThreeMF(from data: Data) throws -> (mesh: ImportedMeshData, modelName: String?) {
        guard !data.isEmpty else {
            throw CADFormatImportError.emptyFile("3MF 文件为空。")
        }

        let entries = try readZIPArchive(from: data)
        var entryLookup: [String: Data] = [:]
        for (path, bytes) in entries {
            entryLookup[normalizeZIPPath(path).lowercased()] = bytes
        }

        var modelPath: String? = nil
        if let relsData = entryLookup["_rels/.rels"] {
            let relsDelegate = RelsXMLDelegate()
            let relsParser = XMLParser(data: relsData)
            relsParser.shouldProcessNamespaces = true
            relsParser.delegate = relsDelegate
            _ = relsParser.parse()
            if let target = relsDelegate.modelTarget {
                modelPath = target.lowercased()
            }
        }

        let modelData: Data
        if let modelPath, let found = entryLookup[modelPath] {
            modelData = found
        } else if let standard = entryLookup["3d/3dmodel.model"] {
            modelData = standard
        } else if let fallback = entries.first(where: { $0.0.lowercased().hasSuffix(".model") })?.1 {
            modelData = fallback
        } else {
            throw CADFormatImportError.corruptedFile("3MF 压缩包中缺少 3D/3dmodel.model 模型文件。")
        }

        let modelDoc = try parseModelXML(modelData)

        // Pre-parse any external model parts referenced by Production Extension p:path
        var externalModels: [String: ParsedModelDocument] = [:]
        for obj in modelDoc.objects.values {
            for comp in obj.components {
                if let extPath = comp.path {
                    let key = normalizeZIPPath(extPath).lowercased()
                    if externalModels[key] == nil, let extData = entryLookup[key] {
                        externalModels[key] = try parseModelXML(extData)
                    }
                }
            }
        }

        var positions: [Float] = []
        var indices: [UInt32] = []
        var firstObjectName: String? = nil

        func emitObject(
            id: String,
            in doc: ParsedModelDocument,
            docKey: String,
            worldTransform: AffineMatrix3x4,
            visiting: inout Set<String>
        ) throws {
            let visitKey = "\(docKey)#\(id)"
            guard !visiting.contains(visitKey) else {
                throw CADFormatImportError.corruptedFile("3MF 组件存在循环引用（对象 ID：\(id)）。")
            }
            guard let obj = doc.objects[id] else {
                throw CADFormatImportError.corruptedFile("3MF 引用的对象不存在（对象 ID：\(id)）。")
            }
            if firstObjectName == nil, let n = obj.name, !n.isEmpty {
                firstObjectName = n
            }

            visiting.insert(visitKey)
            defer { visiting.remove(visitKey) }

            if let rawMesh = obj.mesh, !rawMesh.vertices.isEmpty, !rawMesh.triangles.isEmpty {
                let baseIndex = UInt32(positions.count / 3)
                let scale = modelDoc.unitScaleToMM
                let flipWinding = worldTransform.linearDeterminant < 0

                positions.reserveCapacity(positions.count + rawMesh.vertices.count * 3)
                for (vx, vy, vz) in rawMesh.vertices {
                    let (tx, ty, tz) = worldTransform.apply(vx, vy, vz)
                    let sx = Float(tx * scale)
                    let sy = Float(ty * scale)
                    let sz = Float(tz * scale)
                    guard sx.isFinite, sy.isFinite, sz.isFinite else {
                        throw CADFormatImportError.invalidGeometry("3MF 变换后的顶点坐标超出有限范围。")
                    }
                    positions.append(sx)
                    positions.append(sy)
                    positions.append(sz)
                }

                indices.reserveCapacity(indices.count + rawMesh.triangles.count * 3)
                for (v1, v2, v3) in rawMesh.triangles {
                    guard v1 >= 0, v1 < rawMesh.vertices.count,
                          v2 >= 0, v2 < rawMesh.vertices.count,
                          v3 >= 0, v3 < rawMesh.vertices.count else {
                        throw CADFormatImportError.corruptedFile("3MF 三角形顶点索引越界（对象 ID：\(id)）。")
                    }
                    if flipWinding {
                        indices.append(baseIndex + UInt32(v1))
                        indices.append(baseIndex + UInt32(v3))
                        indices.append(baseIndex + UInt32(v2))
                    } else {
                        indices.append(baseIndex + UInt32(v1))
                        indices.append(baseIndex + UInt32(v2))
                        indices.append(baseIndex + UInt32(v3))
                    }
                }
            }

            for comp in obj.components {
                let combined = comp.transform.concatenated(with: worldTransform)
                if let extPath = comp.path {
                    let key = normalizeZIPPath(extPath).lowercased()
                    if let extDoc = externalModels[key] {
                        try emitObject(id: comp.objectID, in: extDoc, docKey: key, worldTransform: combined, visiting: &visiting)
                        continue
                    }
                }
                try emitObject(id: comp.objectID, in: doc, docKey: docKey, worldTransform: combined, visiting: &visiting)
            }
        }

        var visiting: Set<String> = []
        if !modelDoc.buildItems.isEmpty {
            for item in modelDoc.buildItems {
                try emitObject(id: item.objectID, in: modelDoc, docKey: "root", worldTransform: item.transform, visiting: &visiting)
            }
        } else {
            for objID in modelDoc.objectOrder {
                try emitObject(id: objID, in: modelDoc, docKey: "root", worldTransform: .identity, visiting: &visiting)
            }
        }

        guard !positions.isEmpty, !indices.isEmpty else {
            throw CADFormatImportError.invalidGeometry("3MF 文件未包含有效的三角网格对象。")
        }

        let builtMesh = try ImportedMeshBuilder.build(positions: positions, normals: nil, indices: indices)
        return (builtMesh, firstObjectName)
    }

    private static func parseModelXML(_ data: Data) throws -> ParsedModelDocument {
        let delegate = ModelXMLDelegate()
        let parser = XMLParser(data: data)
        parser.shouldProcessNamespaces = true
        parser.delegate = delegate
        guard parser.parse() else {
            if let failure = delegate.parseFailure {
                throw failure
            }
            let desc = parser.parserError?.localizedDescription ?? "XML 解析失败"
            throw CADFormatImportError.corruptedFile("3MF 模型 XML 解析错误：\(desc)。")
        }
        if let failure = delegate.parseFailure {
            throw failure
        }
        return delegate.document
    }

    // MARK: - Pure-Swift ZIP Reader & Writer

    private static func readZIPArchive(from data: Data) throws -> [(String, Data)] {
        guard data.count >= 22 else {
            throw CADFormatImportError.corruptedFile("3MF ZIP 文件过小，缺少中央目录结尾记录（EOCD）。")
        }

        let searchStart = max(0, data.count - 65_557)
        var eocdOffset: Int? = nil
        var cursor = data.count - 22
        while cursor >= searchStart {
            if readUInt32LE(data, offset: cursor) == 0x06054b50 {
                let commentLen = Int(readUInt16LE(data, offset: cursor + 20))
                if cursor + 22 + commentLen == data.count {
                    eocdOffset = cursor
                    break
                }
            }
            cursor -= 1
        }

        guard let eocd = eocdOffset else {
            throw CADFormatImportError.corruptedFile("3MF 文件不是有效的 ZIP 压缩包（未找到 EOCD 记录）。")
        }

        let diskNumber = readUInt16LE(data, offset: eocd + 4)
        let cdDisk = readUInt16LE(data, offset: eocd + 6)
        guard diskNumber == 0, cdDisk == 0 else {
            throw CADFormatImportError.unsupportedFormat("不支持分卷 ZIP 3MF 压缩包。")
        }

        var entryCount = Int(readUInt16LE(data, offset: eocd + 10))
        var cdSize = Int(readUInt32LE(data, offset: eocd + 12))
        var cdOffset = Int(readUInt32LE(data, offset: eocd + 16))
        var cdBoundaryEnd = eocd

        if entryCount == 0xFFFF || cdSize == 0xFFFFFFFF || cdOffset == 0xFFFFFFFF {
            let locatorOffset = eocd - 20
            guard locatorOffset >= 0, readUInt32LE(data, offset: locatorOffset) == 0x07064b50 else {
                throw CADFormatImportError.corruptedFile("3MF ZIP64 压缩包缺少 ZIP64 EOCD 定位记录。")
            }
            let zip64EOCDOffset64 = readUInt64LE(data, offset: locatorOffset + 8)
            guard zip64EOCDOffset64 <= UInt64(locatorOffset), Int(zip64EOCDOffset64) + 56 <= locatorOffset else {
                throw CADFormatImportError.corruptedFile("3MF ZIP64 EOCD 偏移越界。")
            }
            let z64 = Int(zip64EOCDOffset64)
            guard readUInt32LE(data, offset: z64) == 0x06064b50 else {
                throw CADFormatImportError.corruptedFile("3MF ZIP64 EOCD 签名无效。")
            }
            let totalEntries64 = readUInt64LE(data, offset: z64 + 32)
            let cdSize64 = readUInt64LE(data, offset: z64 + 40)
            let cdOffset64 = readUInt64LE(data, offset: z64 + 48)
            guard totalEntries64 <= 1_000_000,
                  cdSize64 <= UInt64(z64),
                  cdOffset64 <= UInt64(z64),
                  cdSize64 <= UInt64(z64) - cdOffset64 else {
                throw CADFormatImportError.corruptedFile("3MF ZIP64 中央目录偏移或大小越界。")
            }
            entryCount = Int(totalEntries64)
            cdSize = Int(cdSize64)
            cdOffset = Int(cdOffset64)
            cdBoundaryEnd = z64
        }

        guard cdOffset >= 0, cdSize >= 0, cdOffset + cdSize <= cdBoundaryEnd else {
            throw CADFormatImportError.corruptedFile("3MF ZIP 中央目录偏移或大小越界。")
        }

        var entries: [(String, Data)] = []
        entries.reserveCapacity(entryCount)

        var cdCursor = cdOffset
        let cdEnd = cdOffset + cdSize
        for _ in 0..<entryCount {
            guard cdCursor + 46 <= cdEnd else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 中央目录记录被截断。")
            }
            guard readUInt32LE(data, offset: cdCursor) == 0x02014b50 else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 中央目录签名无效。")
            }

            let flags = readUInt16LE(data, offset: cdCursor + 8)
            let method = readUInt16LE(data, offset: cdCursor + 10)
            let expectedCRC = readUInt32LE(data, offset: cdCursor + 16)
            var compressedSize64 = UInt64(readUInt32LE(data, offset: cdCursor + 20))
            var uncompressedSize64 = UInt64(readUInt32LE(data, offset: cdCursor + 24))
            let nameLen = Int(readUInt16LE(data, offset: cdCursor + 28))
            let extraLen = Int(readUInt16LE(data, offset: cdCursor + 30))
            let commentLen = Int(readUInt16LE(data, offset: cdCursor + 32))
            var localHeaderOffset64 = UInt64(readUInt32LE(data, offset: cdCursor + 42))

            let recordEnd = cdCursor + 46 + nameLen + extraLen + commentLen
            guard recordEnd <= cdEnd else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 中央目录文件名或扩展区越界。")
            }

            if uncompressedSize64 == 0xFFFF_FFFF || compressedSize64 == 0xFFFF_FFFF || localHeaderOffset64 == 0xFFFF_FFFF {
                let extraStart = cdCursor + 46 + nameLen
                let extraEnd = extraStart + extraLen
                var exCursor = extraStart
                while exCursor + 4 <= extraEnd {
                    let tag = readUInt16LE(data, offset: exCursor)
                    let blockSize = Int(readUInt16LE(data, offset: exCursor + 2))
                    let blockDataStart = exCursor + 4
                    let blockDataEnd = blockDataStart + blockSize
                    guard blockDataEnd <= extraEnd else { break }
                    if tag == 0x0001 {
                        var fieldCursor = blockDataStart
                        if uncompressedSize64 == 0xFFFF_FFFF && blockDataEnd - fieldCursor >= 8 {
                            uncompressedSize64 = readUInt64LE(data, offset: fieldCursor)
                            fieldCursor += 8
                        }
                        if compressedSize64 == 0xFFFF_FFFF && blockDataEnd - fieldCursor >= 8 {
                            compressedSize64 = readUInt64LE(data, offset: fieldCursor)
                            fieldCursor += 8
                        }
                        if localHeaderOffset64 == 0xFFFF_FFFF && blockDataEnd - fieldCursor >= 8 {
                            localHeaderOffset64 = readUInt64LE(data, offset: fieldCursor)
                        }
                        break
                    }
                    exCursor = blockDataEnd
                }
            }

            let nameData = data.subdata(in: (cdCursor + 46)..<(cdCursor + 46 + nameLen))
            let fileName = String(data: nameData, encoding: .utf8) ?? String(data: nameData, encoding: .isoLatin1) ?? ""
            cdCursor = recordEnd

            if (flags & 0x0001) != 0 {
                throw CADFormatImportError.unsupportedFormat("不支持加密的 3MF ZIP 条目（\(fileName)）。")
            }

            guard cdBoundaryEnd >= 30, localHeaderOffset64 <= UInt64(cdBoundaryEnd - 30) else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 本地文件头偏移越界（\(fileName)）。")
            }
            let localHeaderOffset = Int(localHeaderOffset64)
            guard readUInt32LE(data, offset: localHeaderOffset) == 0x04034b50 else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 本地文件头签名无效（\(fileName)）。")
            }

            let localNameLen = Int(readUInt16LE(data, offset: localHeaderOffset + 26))
            let localExtraLen = Int(readUInt16LE(data, offset: localHeaderOffset + 28))
            let localHeaderFixedEnd = localHeaderOffset + 30
            guard localNameLen <= data.count - localHeaderFixedEnd,
                  localExtraLen <= data.count - localHeaderFixedEnd - localNameLen else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 本地文件头长度越界（\(fileName)）。")
            }
            let payloadStart = localHeaderFixedEnd + localNameLen + localExtraLen
            // Note: When flags & 0x0008 (Data Descriptor) is set, the local header sizes are 0,
            // so we intentionally trust Central Directory compressedSize & expectedCRC.
            guard compressedSize64 <= UInt64(data.count - payloadStart) else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 条目数据超出文件范围（\(fileName)）。")
            }
            let compressedSize = Int(compressedSize64)
            let payloadEnd = payloadStart + compressedSize

            if fileName.hasSuffix("/") {
                continue
            }
            guard uncompressedSize64 <= UInt64(maxUncompressedEntrySize) else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 条目解压后体积超出安全上限（\(fileName)）。")
            }
            let uncompressedSize = Int(uncompressedSize64)
            _ = uncompressedSize

            let compressedSlice = data.subdata(in: payloadStart..<payloadEnd)
            let decompressed: Data
            switch method {
            case 0: // STORED
                decompressed = compressedSlice
            case 8: // DEFLATED (raw deflate)
                decompressed = try rawDeflateDecompress(compressedSlice, maxOutputSize: maxUncompressedEntrySize)
            default:
                throw CADFormatImportError.unsupportedFormat("3MF ZIP 条目使用了不支持的压缩方法（\(method)：\(fileName)）。")
            }

            let actualCRC = crc32IEEE(decompressed)
            guard actualCRC == expectedCRC else {
                throw CADFormatImportError.corruptedFile("3MF ZIP 条目 \(fileName) CRC-32 校验失败。")
            }
            entries.append((fileName, decompressed))
        }

        return entries
    }

    private static func buildZIPArchive(entries: [(String, Data)]) throws -> Data {
        struct WrittenEntry {
            let nameBytes: [UInt8]
            let method: UInt16
            let crc: UInt32
            let compressedSize: UInt32
            let uncompressedSize: UInt32
            let localHeaderOffset: UInt32
        }

        var archive = Data()
        var directoryRecords: [WrittenEntry] = []
        directoryRecords.reserveCapacity(entries.count)

        for (name, rawData) in entries {
            let nameBytes = Array(name.utf8)
            let crc = crc32IEEE(rawData)
            let uncompressedSize = UInt32(rawData.count)
            let deflated = try rawDeflateCompress(rawData)

            let useDeflate = deflated.count < rawData.count
            let method: UInt16 = useDeflate ? 8 : 0
            let payload = useDeflate ? deflated : rawData
            let compressedSize = UInt32(payload.count)
            let localOffset = UInt32(archive.count)

            // Local File Header
            appendUInt32LE(0x04034b50, to: &archive)
            appendUInt16LE(20, to: &archive) // version needed to extract
            appendUInt16LE(0x0800, to: &archive) // UTF-8 filename flag
            appendUInt16LE(method, to: &archive)
            appendUInt16LE(0, to: &archive) // mod time
            appendUInt16LE(0x5421, to: &archive) // mod date
            appendUInt32LE(crc, to: &archive)
            appendUInt32LE(compressedSize, to: &archive)
            appendUInt32LE(uncompressedSize, to: &archive)
            appendUInt16LE(UInt16(nameBytes.count), to: &archive)
            appendUInt16LE(0, to: &archive) // extra length
            archive.append(contentsOf: nameBytes)
            archive.append(payload)

            directoryRecords.append(WrittenEntry(
                nameBytes: nameBytes,
                method: method,
                crc: crc,
                compressedSize: compressedSize,
                uncompressedSize: uncompressedSize,
                localHeaderOffset: localOffset
            ))
        }

        let cdOffset = UInt32(archive.count)
        for rec in directoryRecords {
            appendUInt32LE(0x02014b50, to: &archive)
            appendUInt16LE(20, to: &archive) // version made by
            appendUInt16LE(20, to: &archive) // version needed
            appendUInt16LE(0x0800, to: &archive) // UTF-8 flag
            appendUInt16LE(rec.method, to: &archive)
            appendUInt16LE(0, to: &archive)
            appendUInt16LE(0x5421, to: &archive)
            appendUInt32LE(rec.crc, to: &archive)
            appendUInt32LE(rec.compressedSize, to: &archive)
            appendUInt32LE(rec.uncompressedSize, to: &archive)
            appendUInt16LE(UInt16(rec.nameBytes.count), to: &archive)
            appendUInt16LE(0, to: &archive) // extra
            appendUInt16LE(0, to: &archive) // comment
            appendUInt16LE(0, to: &archive) // disk number
            appendUInt16LE(0, to: &archive) // internal attrs
            appendUInt32LE(0, to: &archive) // external attrs
            appendUInt32LE(rec.localHeaderOffset, to: &archive)
            archive.append(contentsOf: rec.nameBytes)
        }
        let cdSize = UInt32(archive.count) - cdOffset

        // End of Central Directory
        appendUInt32LE(0x06054b50, to: &archive)
        appendUInt16LE(0, to: &archive)
        appendUInt16LE(0, to: &archive)
        appendUInt16LE(UInt16(directoryRecords.count), to: &archive)
        appendUInt16LE(UInt16(directoryRecords.count), to: &archive)
        appendUInt32LE(cdSize, to: &archive)
        appendUInt32LE(cdOffset, to: &archive)
        appendUInt16LE(0, to: &archive)

        return archive
    }

    // MARK: - Compression & CRC-32

    static func rawDeflateDecompress(_ input: Data, maxOutputSize: Int) throws -> Data {
        if input.isEmpty { return Data() }

        let dummyPtr = UnsafeMutablePointer<UInt8>.allocate(capacity: 1)
        defer { dummyPtr.deallocate() }
        var stream = compression_stream(
            dst_ptr: dummyPtr,
            dst_size: 0,
            src_ptr: UnsafePointer(dummyPtr),
            src_size: 0,
            state: nil
        )
        let initStatus = compression_stream_init(&stream, COMPRESSION_STREAM_DECODE, COMPRESSION_ZLIB)
        guard initStatus == COMPRESSION_STATUS_OK else {
            throw CADFormatImportError.corruptedFile("无法初始化 Deflate 解压缩流。")
        }
        defer { compression_stream_destroy(&stream) }

        let chunkSize = 64 * 1024
        var chunk = [UInt8](repeating: 0, count: chunkSize)
        var output = Data()

        let resultStatus: compression_status = input.withUnsafeBytes { rawBuf in
            guard let basePtr = rawBuf.bindMemory(to: UInt8.self).baseAddress else {
                return COMPRESSION_STATUS_ERROR
            }
            stream.src_ptr = basePtr
            stream.src_size = input.count

            while true {
                let status: compression_status = chunk.withUnsafeMutableBufferPointer { dstBuf in
                    stream.dst_ptr = dstBuf.baseAddress!
                    stream.dst_size = chunkSize
                    let flags = stream.src_size == 0 ? Int32(COMPRESSION_STREAM_FINALIZE.rawValue) : 0
                    let s = compression_stream_process(&stream, flags)
                    let produced = chunkSize - stream.dst_size
                    if produced > 0 {
                        output.append(dstBuf.baseAddress!, count: produced)
                    }
                    return s
                }

                if output.count > maxOutputSize {
                    return COMPRESSION_STATUS_ERROR
                }
                if status == COMPRESSION_STATUS_END {
                    return COMPRESSION_STATUS_END
                }
                if status == COMPRESSION_STATUS_ERROR {
                    return COMPRESSION_STATUS_ERROR
                }
                if status == COMPRESSION_STATUS_OK && stream.dst_size > 0 && stream.src_size == 0 {
                    // No more input and decoder didn't reach stream end
                    return COMPRESSION_STATUS_ERROR
                }
            }
        }

        guard resultStatus == COMPRESSION_STATUS_END else {
            throw CADFormatImportError.corruptedFile("3MF Deflate 流解压失败或数据损坏。")
        }
        return output
    }

    static func rawDeflateCompress(_ input: Data) throws -> Data {
        if input.isEmpty { return Data() }

        let dummyPtr = UnsafeMutablePointer<UInt8>.allocate(capacity: 1)
        defer { dummyPtr.deallocate() }
        var stream = compression_stream(
            dst_ptr: dummyPtr,
            dst_size: 0,
            src_ptr: UnsafePointer(dummyPtr),
            src_size: 0,
            state: nil
        )
        let initStatus = compression_stream_init(&stream, COMPRESSION_STREAM_ENCODE, COMPRESSION_ZLIB)
        guard initStatus == COMPRESSION_STATUS_OK else {
            throw CADFormatImportError.invalidGeometry("无法初始化 Deflate 压缩流。")
        }
        defer { compression_stream_destroy(&stream) }

        let chunkSize = 64 * 1024
        var chunk = [UInt8](repeating: 0, count: chunkSize)
        var output = Data()

        let resultStatus: compression_status = input.withUnsafeBytes { rawBuf in
            guard let basePtr = rawBuf.bindMemory(to: UInt8.self).baseAddress else {
                return COMPRESSION_STATUS_ERROR
            }
            stream.src_ptr = basePtr
            stream.src_size = input.count

            while true {
                let status: compression_status = chunk.withUnsafeMutableBufferPointer { dstBuf in
                    stream.dst_ptr = dstBuf.baseAddress!
                    stream.dst_size = chunkSize
                    let s = compression_stream_process(&stream, Int32(COMPRESSION_STREAM_FINALIZE.rawValue))
                    let produced = chunkSize - stream.dst_size
                    if produced > 0 {
                        output.append(dstBuf.baseAddress!, count: produced)
                    }
                    return s
                }
                if status == COMPRESSION_STATUS_END || status == COMPRESSION_STATUS_ERROR {
                    return status
                }
            }
        }

        guard resultStatus == COMPRESSION_STATUS_END else {
            throw CADFormatImportError.invalidGeometry("3MF Deflate 数据压缩失败。")
        }
        return output
    }

    private static let crc32Table: [UInt32] = {
        (0..<256).map { idx in
            var c = UInt32(idx)
            for _ in 0..<8 {
                if (c & 1) != 0 {
                    c = 0xEDB88320 ^ (c >> 1)
                } else {
                    c >>= 1
                }
            }
            return c
        }
    }()

    static func crc32IEEE(_ data: Data) -> UInt32 {
        var crc: UInt32 = 0xFFFF_FFFF
        for byte in data {
            let tableIndex = Int((crc ^ UInt32(byte)) & 0xFF)
            crc = crc32Table[tableIndex] ^ (crc >> 8)
        }
        return crc ^ 0xFFFF_FFFF
    }

    // MARK: - Helpers

    nonisolated private static func localElementName(_ raw: String) -> String {
        if let colon = raw.lastIndex(of: ":") {
            return String(raw[raw.index(after: colon)...]).lowercased()
        }
        return raw.lowercased()
    }

    nonisolated private static func normalizeZIPPath(_ raw: String) -> String {
        var normalized = raw.replacingOccurrences(of: "\\", with: "/")
        while normalized.hasPrefix("/") {
            normalized.removeFirst()
        }
        return normalized
    }

    private static func xmlEscape(_ text: String) -> String {
        text
            .replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;")
            .replacingOccurrences(of: "\"", with: "&quot;")
            .replacingOccurrences(of: "'", with: "&apos;")
    }

    private static func readUInt16LE(_ data: Data, offset: Int) -> UInt16 {
        UInt16(data[offset]) | (UInt16(data[offset + 1]) << 8)
    }

    private static func readUInt32LE(_ data: Data, offset: Int) -> UInt32 {
        UInt32(data[offset])
        | (UInt32(data[offset + 1]) << 8)
        | (UInt32(data[offset + 2]) << 16)
        | (UInt32(data[offset + 3]) << 24)
    }

    private static func readUInt64LE(_ data: Data, offset: Int) -> UInt64 {
        let lo = UInt64(readUInt32LE(data, offset: offset))
        let hi = UInt64(readUInt32LE(data, offset: offset + 4))
        return lo | (hi << 32)
    }

    private static func appendUInt16LE(_ value: UInt16, to data: inout Data) {
        var le = value.littleEndian
        withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
    }

    private static func appendUInt32LE(_ value: UInt32, to data: inout Data) {
        var le = value.littleEndian
        withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
    }
}
