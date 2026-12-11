import Compression
import Foundation

enum SolidWorksCFBFImporter {
    static let cfbfSignature: [UInt8] = [0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1]
    static let maxVertexCount = 5_000_000
    static let maxIndexCount = 15_000_000
    static let maxZlibOutputBytes = 64 * 1024 * 1024

    private static let endOfChain: UInt32 = 0xFFFF_FFFE
    private static let freeSector: UInt32 = 0xFFFF_FFFF
    private static let fatSectorTag: UInt32 = 0xFFFF_FFFD
    private static let difatSectorTag: UInt32 = 0xFFFF_FFFC
    private static let noStream: UInt32 = 0xFFFF_FFFF

    struct CFBFDirectoryEntry: Sendable {
        let index: Int
        let name: String
        var path: String
        let objectType: UInt8 // 0=empty, 1=storage, 2=stream, 5=root
        let leftSiblingID: UInt32
        let rightSiblingID: UInt32
        let childID: UInt32
        let startSector: UInt32
        let streamSize: UInt64
    }

    struct CFBFContainer: Sendable {
        let majorVersion: UInt16
        let sectorSize: Int
        let miniSectorSize: Int
        let miniStreamCutoff: UInt32
        let entries: [CFBFDirectoryEntry]
        let streamPayloads: [(name: String, path: String, data: Data)]
    }

    // MARK: - Public API

    static func importBody(from data: Data, fileName: String) throws -> ImportedBody {
        let container = try parseCFBF(from: data)
        let resolvedFormat = inferFormat(fileName: fileName, streams: container.streamPayloads.map(\.name))

        var streamInventory: [String] = []
        var warnings: [String] = []
        var extractedPositions: [Float] = []
        var extractedNormals: [Float] = []
        var extractedIndices: [UInt32] = []
        var allBlocksHaveNormals = true
        var extractedBlockCount = 0

        let prioritizedStreams = container.streamPayloads.sorted { lhs, rhs in
            streamScanPriority(lhs.name) < streamScanPriority(rhs.name)
        }

        for item in container.streamPayloads {
            let displayName = sanitizeStreamDisplayName(item.path.isEmpty ? item.name : item.path)
            if !displayName.isEmpty {
                streamInventory.append(displayName)
            }
            if let warning = proprietaryWarning(forStreamName: item.name) {
                if !warnings.contains(warning) {
                    warnings.append(warning)
                }
            }
        }

        for item in prioritizedStreams {
            let blocks = extractMeshBlocks(fromStream: item.data, streamName: item.name)
            for block in blocks {
                let baseVertex = UInt32(extractedPositions.count / 3)
                guard Int(baseVertex) + (block.positions.count / 3) <= maxVertexCount,
                      extractedIndices.count + block.indices.count <= maxIndexCount else {
                    continue
                }
                extractedPositions.append(contentsOf: block.positions)
                if let n = block.normals, n.count == block.positions.count {
                    extractedNormals.append(contentsOf: n)
                } else {
                    allBlocksHaveNormals = false
                }
                for idx in block.indices {
                    extractedIndices.append(baseVertex + idx)
                }
                extractedBlockCount += 1
            }
        }

        guard extractedBlockCount > 0, !extractedPositions.isEmpty, !extractedIndices.isEmpty else {
            let formatLabel = resolvedFormat == .solidWorksAssembly ? "SolidWorks 装配体（.sldasm）" : "SolidWorks 零件（.sldprt）"
            throw CADFormatImportError.noExtractableGeometry(
                format: formatLabel,
                streams: streamInventory,
                reason: "仅包含 SolidWorks 专有 Parasolid 实体或特征历史流，未发现可解码的嵌入式三角网格流。"
            )
        }

        if warnings.isEmpty {
            warnings.append("已提取嵌入式显示网格；SolidWorks 专有特征树与参数约束未转换为可编辑历史。")
        }

        let meshData = try ImportedMeshBuilder.build(
            positions: extractedPositions,
            normals: allBlocksHaveNormals && extractedNormals.count == extractedPositions.count ? extractedNormals : nil,
            indices: extractedIndices
        )

        let baseName = URL(fileURLWithPath: fileName).deletingPathExtension().lastPathComponent
        let bodyName = baseName.isEmpty ? "导入 SolidWorks 模型" : baseName

        return ImportedBody(
            name: bodyName,
            sourceFormat: resolvedFormat,
            visible: true,
            brepData: nil,
            meshData: meshData,
            warnings: warnings
        )
    }

    static func importFile(at url: URL) throws -> ImportedBody {
        let data = try Data(contentsOf: url)
        return try importBody(from: data, fileName: url.lastPathComponent)
    }

    // MARK: - CFBF Container Parser

    static func parseCFBF(from data: Data) throws -> CFBFContainer {
        guard !data.isEmpty else {
            throw CADFormatImportError.emptyFile("SolidWorks 文件为空。")
        }
        guard data.count >= 512 else {
            throw CADFormatImportError.corruptedFile("文件长度不足 512 字节，不是有效的 OLE2/CFBF 复合文档。")
        }

        let headerSig = Array(data.prefix(8))
        if headerSig != cfbfSignature {
            // SolidWorks 2015+ uses a proprietary non-OLE2 binary container with 0x00000004 at bytes 4..7.
            if data.count >= 8 && data[4] == 0x00 && data[5] == 0x00 && data[6] == 0x00 && data[7] == 0x04 {
                throw CADFormatImportError.corruptedFile("文件不是有效的 OLE2/CFBF 复合文档（检测到 SolidWorks 2015+ 专有非 CFBF 容器），无法直接读取 CFBF 流或嵌入式网格。")
            }
            throw CADFormatImportError.corruptedFile("文件签名无效，不是有效的 OLE2/CFBF 复合文档（期望 D0 CF 11 E0 A1 B1 1A E1）。")
        }

        let majorVersion = readUInt16LE(data, offset: 26)
        let byteOrder = readUInt16LE(data, offset: 28)
        let sectorShift = readUInt16LE(data, offset: 30)
        let miniSectorShift = readUInt16LE(data, offset: 32)

        guard byteOrder == 0xFFFE else {
            throw CADFormatImportError.corruptedFile("CFBF 字节序标记无效（0x\(String(byteOrder, radix: 16))）。")
        }
        guard (majorVersion == 3 && sectorShift == 9) || (majorVersion == 4 && sectorShift == 12) else {
            throw CADFormatImportError.corruptedFile("不支持的 CFBF 版本或扇区大小（v\(majorVersion)，shift=\(sectorShift)）。")
        }
        guard miniSectorShift == 6 else {
            throw CADFormatImportError.corruptedFile("不支持的 CFBF 迷你扇区大小（shift=\(miniSectorShift)）。")
        }

        let sectorSize = 1 << Int(sectorShift)
        let miniSectorSize = 1 << Int(miniSectorShift)
        guard data.count >= sectorSize else {
            throw CADFormatImportError.corruptedFile("CFBF 文件长度小于单个扇区大小（\(sectorSize) 字节），文件已截断。")
        }

        let totalSectorsInFile = (data.count - sectorSize) / sectorSize
        let numFATSectors = Int(readUInt32LE(data, offset: 44))
        let firstDirectorySector = readUInt32LE(data, offset: 48)
        let miniStreamCutoff = readUInt32LE(data, offset: 56)
        let firstMiniFATSector = readUInt32LE(data, offset: 60)
        let numMiniFATSectors = Int(readUInt32LE(data, offset: 64))
        let firstDIFATSector = readUInt32LE(data, offset: 68)
        let numDIFATSectors = Int(readUInt32LE(data, offset: 72))

        // Build DIFAT (109 header entries + optional DIFAT chain)
        var difatEntries: [UInt32] = []
        difatEntries.reserveCapacity(min(max(109, numFATSectors), 109 + totalSectorsInFile))
        for i in 0..<109 {
            let entry = readUInt32LE(data, offset: 76 + i * 4)
            if entry < difatSectorTag {
                difatEntries.append(entry)
            }
        }

        if numDIFATSectors > 0 && firstDIFATSector < difatSectorTag {
            var currentDIFAT = firstDIFATSector
            var visitedDIFAT: Set<UInt32> = []
            var steps = 0
            let entriesPerDIFATSector = (sectorSize / 4) - 1

            while currentDIFAT < difatSectorTag && steps < min(numDIFATSectors, totalSectorsInFile) {
                guard !visitedDIFAT.contains(currentDIFAT) else {
                    throw CADFormatImportError.corruptedFile("CFBF DIFAT 扇区链存在循环引用（扇区 \(currentDIFAT)）。")
                }
                guard Int(currentDIFAT) < totalSectorsInFile else {
                    throw CADFormatImportError.corruptedFile("CFBF DIFAT 扇区索引越界（扇区 \(currentDIFAT)）。")
                }
                visitedDIFAT.insert(currentDIFAT)
                let sectorOffset = (Int(currentDIFAT) + 1) * sectorSize
                guard sectorOffset + sectorSize <= data.count else {
                    throw CADFormatImportError.corruptedFile("CFBF DIFAT 扇区数据超出文件范围。")
                }
                for i in 0..<entriesPerDIFATSector {
                    let fatSec = readUInt32LE(data, offset: sectorOffset + i * 4)
                    if fatSec < difatSectorTag {
                        difatEntries.append(fatSec)
                    }
                }
                currentDIFAT = readUInt32LE(data, offset: sectorOffset + entriesPerDIFATSector * 4)
                steps += 1
            }
        }

        // Build FAT
        let fatCountLimit = numFATSectors > 0 ? min(numFATSectors, difatEntries.count) : difatEntries.count
        var fat: [UInt32] = []
        fat.reserveCapacity(min(fatCountLimit, totalSectorsInFile) * (sectorSize / 4))
        for i in 0..<fatCountLimit {
            let fatSec = difatEntries[i]
            guard Int(fatSec) < totalSectorsInFile else {
                throw CADFormatImportError.corruptedFile("CFBF FAT 扇区索引越界（扇区 \(fatSec)）。")
            }
            let offset = (Int(fatSec) + 1) * sectorSize
            guard offset + sectorSize <= data.count else {
                throw CADFormatImportError.corruptedFile("CFBF FAT 扇区数据被截断。")
            }
            let entryCount = sectorSize / 4
            for j in 0..<entryCount {
                fat.append(readUInt32LE(data, offset: offset + j * 4))
            }
        }

        func readFATChain(startSector: UInt32, expectedLength: UInt64?, label: String) throws -> Data {
            if startSector == endOfChain || startSector == freeSector {
                return Data()
            }
            if let expectedLength, expectedLength > UInt64(data.count) {
                throw CADFormatImportError.corruptedFile("CFBF \(label) 流声明长度（\(expectedLength) 字节）超出文件总大小。")
            }
            var result = Data()
            if let expectedLength, expectedLength < 64 * 1024 * 1024 {
                result.reserveCapacity(Int(expectedLength))
            }
            var current = startSector
            var visited: Set<UInt32> = []
            while current != endOfChain && current != freeSector {
                guard current < difatSectorTag else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) FAT 链遇到保留扇区标记（0x\(String(current, radix: 16))）。")
                }
                guard !visited.contains(current) else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) FAT 链存在循环引用（扇区 \(current)）。")
                }
                guard Int(current) < fat.count, Int(current) < totalSectorsInFile else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) FAT 链扇区索引越界（扇区 \(current)）。")
                }
                visited.insert(current)

                let offset = (Int(current) + 1) * sectorSize
                guard offset + sectorSize <= data.count else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) 扇区数据超出文件边界。")
                }

                if let expectedLength {
                    let remaining = Int(expectedLength) - result.count
                    if remaining <= 0 { break }
                    let take = min(sectorSize, remaining)
                    result.append(data.subdata(in: offset..<(offset + take)))
                } else {
                    result.append(data.subdata(in: offset..<(offset + sectorSize)))
                }
                current = fat[Int(current)]
            }
            if let expectedLength, UInt64(result.count) < expectedLength {
                throw CADFormatImportError.corruptedFile("CFBF \(label) 流数据提前结束（期望 \(expectedLength) 字节，实际 \(result.count) 字节）。")
            }
            return result
        }

        // Read Directory Stream
        let dirData = try readFATChain(startSector: firstDirectorySector, expectedLength: nil, label: "目录")
        guard dirData.count >= 128 else {
            throw CADFormatImportError.corruptedFile("CFBF 目录流长度不足 128 字节。")
        }

        let dirCount = dirData.count / 128
        var entries: [CFBFDirectoryEntry] = []
        entries.reserveCapacity(dirCount)

        for idx in 0..<dirCount {
            let base = idx * 128
            let nameByteLen = Int(readUInt16LE(dirData, offset: base + 64))
            let objectType = dirData[base + 66]
            let leftSibling = readUInt32LE(dirData, offset: base + 68)
            let rightSibling = readUInt32LE(dirData, offset: base + 72)
            let childID = readUInt32LE(dirData, offset: base + 76)
            let startSector = readUInt32LE(dirData, offset: base + 116)
            let streamSize: UInt64
            if majorVersion == 4 {
                streamSize = readUInt64LE(dirData, offset: base + 120)
            } else {
                streamSize = UInt64(readUInt32LE(dirData, offset: base + 120))
            }

            let clampedNameLen = min(64, nameByteLen)
            let decodedName: String
            if clampedNameLen >= 2 {
                let rawNameSlice = dirData.subdata(in: base..<(base + clampedNameLen))
                var str = String(data: rawNameSlice, encoding: .utf16LittleEndian) ?? ""
                while str.hasSuffix("\0") {
                    str.removeLast()
                }
                decodedName = str
            } else {
                decodedName = ""
            }

            entries.append(CFBFDirectoryEntry(
                index: idx,
                name: decodedName,
                path: decodedName,
                objectType: objectType,
                leftSiblingID: leftSibling,
                rightSiblingID: rightSibling,
                childID: childID,
                startSector: startSector,
                streamSize: streamSize
            ))
        }

        // Populate hierarchical paths from Root Entry (index 0) with strict cycle guard
        if !entries.isEmpty && entries[0].objectType == 5 {
            var visitedNodes: Set<Int> = []
            func assignPaths(nodeID: UInt32, parentPath: String) {
                guard nodeID != noStream else { return }
                let idx = Int(nodeID)
                guard idx >= 0, idx < entries.count, !visitedNodes.contains(idx) else { return }
                visitedNodes.insert(idx)

                let entry = entries[idx]
                if entry.objectType != 0 {
                    let fullPath = parentPath.isEmpty ? entry.name : "\(parentPath)/\(entry.name)"
                    entries[idx].path = fullPath
                    assignPaths(nodeID: entry.leftSiblingID, parentPath: parentPath)
                    assignPaths(nodeID: entry.rightSiblingID, parentPath: parentPath)
                    if entry.objectType == 1 || entry.objectType == 5 {
                        assignPaths(nodeID: entry.childID, parentPath: fullPath)
                    }
                }
            }
            visitedNodes.insert(0)
            assignPaths(nodeID: entries[0].childID, parentPath: "")
        }

        // Read MiniStream and MiniFAT
        let rootEntry = entries.first(where: { $0.objectType == 5 })
        let miniStreamData: Data
        if let rootEntry, rootEntry.streamSize > 0, rootEntry.startSector != endOfChain, rootEntry.startSector != freeSector {
            guard rootEntry.streamSize <= 256 * 1024 * 1024, rootEntry.streamSize <= UInt64(data.count) else {
                throw CADFormatImportError.corruptedFile("CFBF MiniStream 体积过大或超出文件范围（\(rootEntry.streamSize) 字节）。")
            }
            miniStreamData = try readFATChain(startSector: rootEntry.startSector, expectedLength: rootEntry.streamSize, label: "MiniStream")
        } else {
            miniStreamData = Data()
        }

        var miniFAT: [UInt32] = []
        if numMiniFATSectors > 0 && firstMiniFATSector < difatSectorTag {
            let miniFATData = try readFATChain(startSector: firstMiniFATSector, expectedLength: nil, label: "MiniFAT")
            let count = miniFATData.count / 4
            miniFAT.reserveCapacity(count)
            for i in 0..<count {
                miniFAT.append(readUInt32LE(miniFATData, offset: i * 4))
            }
        }

        func readMiniFATChain(startSector: UInt32, expectedLength: UInt64, label: String) throws -> Data {
            guard expectedLength <= UInt64(miniStreamData.count) else {
                throw CADFormatImportError.corruptedFile("CFBF \(label) 迷你流声明长度（\(expectedLength) 字节）超出 MiniStream 大小。")
            }
            var result = Data()
            result.reserveCapacity(Int(min(expectedLength, 64 * 1024 * 1024)))
            var current = startSector
            var visited: Set<UInt32> = []
            while current != endOfChain && current != freeSector {
                guard current < difatSectorTag else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) MiniFAT 链遇到保留扇区标记。")
                }
                guard !visited.contains(current) else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) MiniFAT 链存在循环引用（迷你扇区 \(current)）。")
                }
                guard Int(current) < miniFAT.count else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) MiniFAT 扇区索引越界（\(current)）。")
                }
                visited.insert(current)

                let offset = Int(current) * miniSectorSize
                guard offset + miniSectorSize <= miniStreamData.count else {
                    throw CADFormatImportError.corruptedFile("CFBF \(label) MiniStream 数据越界。")
                }
                let remaining = Int(expectedLength) - result.count
                if remaining <= 0 { break }
                let take = min(miniSectorSize, remaining)
                result.append(miniStreamData.subdata(in: offset..<(offset + take)))
                current = miniFAT[Int(current)]
            }
            if UInt64(result.count) < expectedLength {
                throw CADFormatImportError.corruptedFile("CFBF \(label) 迷你流数据提前结束。")
            }
            return result
        }

        var payloads: [(name: String, path: String, data: Data)] = []
        for entry in entries where entry.objectType == 2 {
            if entry.streamSize == 0 {
                payloads.append((entry.name, entry.path, Data()))
                continue
            }
            guard entry.streamSize <= 256 * 1024 * 1024 else {
                throw CADFormatImportError.corruptedFile("CFBF 流 \(entry.name) 体积过大（\(entry.streamSize) 字节）。")
            }
            let streamBytes: Data
            if entry.streamSize < UInt64(miniStreamCutoff) {
                streamBytes = try readMiniFATChain(startSector: entry.startSector, expectedLength: entry.streamSize, label: entry.name)
            } else {
                streamBytes = try readFATChain(startSector: entry.startSector, expectedLength: entry.streamSize, label: entry.name)
            }
            payloads.append((entry.name, entry.path, streamBytes))
        }

        return CFBFContainer(
            majorVersion: majorVersion,
            sectorSize: sectorSize,
            miniSectorSize: miniSectorSize,
            miniStreamCutoff: miniStreamCutoff,
            entries: entries,
            streamPayloads: payloads
        )
    }

    // MARK: - Best-Effort Mesh & Zlib Extraction

    private struct ExtractedMeshBlock {
        let positions: [Float]
        let normals: [Float]?
        let indices: [UInt32]
    }

    private static func extractMeshBlocks(fromStream streamData: Data, streamName: String) -> [ExtractedMeshBlock] {
        guard streamData.count >= 16 else { return [] }
        var blocks: [ExtractedMeshBlock] = []

        if let direct = parseMeshBlock(from: streamData) {
            blocks.append(direct)
            return blocks
        }

        // Scan for tagged blocks ("SWTM") inside raw stream
        let swtmBlocks = scanTaggedBlocks(in: streamData)
        if !swtmBlocks.isEmpty {
            return swtmBlocks
        }

        // Scan for RFC 1950 zlib-compressed sub-blocks (e.g. 0x78 0x9C, 0x78 0x01, 0x78 0xDA)
        // Strip 2-byte zlib header (plus 4-byte FDICT if bit 5 is set) before calling COMPRESSION_ZLIB raw deflate.
        var offset = 0
        let limit = streamData.count - 6
        while offset <= limit {
            let cmf = streamData[offset]
            let flg = streamData[offset + 1]
            let isZlibHeader = (cmf & 0x0F) == 8 && ((cmf >> 4) <= 7) && (((UInt16(cmf) << 8) | UInt16(flg)) % 31 == 0)
            if isZlibHeader {
                let hasDict = (flg & 0x20) != 0
                let rawStart = offset + (hasDict ? 6 : 2)
                if rawStart < streamData.count {
                    let slice = streamData[rawStart...]
                    if let decompressed = try? rawZlibRawDeflateDecompress(slice, maxOutputSize: maxZlibOutputBytes),
                       decompressed.count >= 16 {
                        if let parsed = parseMeshBlock(from: decompressed) {
                            blocks.append(parsed)
                        } else {
                            let tagged = scanTaggedBlocks(in: decompressed)
                            blocks.append(contentsOf: tagged)
                        }
                    }
                }
            }
            offset += 1
        }

        return blocks
    }

    private static func scanTaggedBlocks(in buffer: Data) -> [ExtractedMeshBlock] {
        guard buffer.count >= 12 else { return [] }
        var results: [ExtractedMeshBlock] = []
        let magic: [UInt8] = [0x53, 0x57, 0x54, 0x4D] // "SWTM"
        var offset = 0
        while offset + 12 <= buffer.count {
            if buffer[offset] == magic[0],
               buffer[offset + 1] == magic[1],
               buffer[offset + 2] == magic[2],
               buffer[offset + 3] == magic[3] {
                let sub = buffer.subdata(in: (offset + 4)..<buffer.count)
                if let parsed = parseMeshBlockPrefix(from: sub, allowTrailingBytes: true) {
                    results.append(parsed.block)
                    offset += 4 + parsed.bytesConsumed
                    continue
                }
            }
            offset += 1
        }
        return results
    }

    private static func parseMeshBlock(from buffer: Data) -> ExtractedMeshBlock? {
        if buffer.count >= 12,
           buffer[0] == 0x53, buffer[1] == 0x57, buffer[2] == 0x54, buffer[3] == 0x4D {
            let sub = buffer.subdata(in: 4..<buffer.count)
            return parseMeshBlockPrefix(from: sub, allowTrailingBytes: false)?.block
        }
        return parseMeshBlockPrefix(from: buffer, allowTrailingBytes: false)?.block
    }

    private static func parseMeshBlockPrefix(
        from buffer: Data,
        allowTrailingBytes: Bool
    ) -> (block: ExtractedMeshBlock, bytesConsumed: Int)? {
        guard buffer.count >= 16 else { return nil }

        // Layout A: [UInt32 vertexCount, UInt32 indexCount, Float32[3*V] positions, UInt32[I] indices]
        // Layout B: [UInt32 vertexCount, UInt32 indexCount, Float32[3*V] positions, Float32[3*V] normals, UInt32[I] indices]
        let vCount = Int(readUInt32LE(buffer, offset: 0))
        let iCount = Int(readUInt32LE(buffer, offset: 4))

        if vCount >= 3, vCount <= maxVertexCount,
           iCount >= 3, iCount <= maxIndexCount, iCount % 3 == 0 {
            let posBytes = vCount * 12
            let idxBytes = iCount * 4
            let layoutABytes = 8 + posBytes + idxBytes
            let layoutBBytes = 8 + posBytes * 2 + idxBytes

            if (allowTrailingBytes && layoutBBytes <= buffer.count) || (!allowTrailingBytes && layoutBBytes == buffer.count) {
                if let parsed = decodeValidatedMesh(
                    buffer: buffer,
                    posOffset: 8,
                    normOffset: 8 + posBytes,
                    idxOffset: 8 + posBytes * 2,
                    vertexCount: vCount,
                    indexCount: iCount
                ) {
                    return (parsed, layoutBBytes)
                }
            }

            if (allowTrailingBytes && layoutABytes <= buffer.count) || (!allowTrailingBytes && layoutABytes == buffer.count) {
                if let parsed = decodeValidatedMesh(
                    buffer: buffer,
                    posOffset: 8,
                    normOffset: nil,
                    idxOffset: 8 + posBytes,
                    vertexCount: vCount,
                    indexCount: iCount
                ) {
                    return (parsed, layoutABytes)
                }
            }
        }

        // Layout C: [UInt32 vertexCount, Float32[3*V] positions, UInt32 triCount, UInt32[3*triCount] indices]
        if vCount >= 3, vCount <= maxVertexCount {
            let posBytes = vCount * 12
            let triCountOffset = 4 + posBytes
            if triCountOffset + 4 <= buffer.count {
                let triCount = Int(readUInt32LE(buffer, offset: triCountOffset))
                let cIndexCount = triCount * 3
                if triCount >= 1, cIndexCount <= maxIndexCount {
                    let totalBytes = triCountOffset + 4 + cIndexCount * 4
                    if (allowTrailingBytes && totalBytes <= buffer.count) || (!allowTrailingBytes && totalBytes == buffer.count) {
                        if let parsed = decodeValidatedMesh(
                            buffer: buffer,
                            posOffset: 4,
                            normOffset: nil,
                            idxOffset: triCountOffset + 4,
                            vertexCount: vCount,
                            indexCount: cIndexCount
                        ) {
                            return (parsed, totalBytes)
                        }
                    }
                }
            }
        }

        return nil
    }

    private static func decodeValidatedMesh(
        buffer: Data,
        posOffset: Int,
        normOffset: Int?,
        idxOffset: Int,
        vertexCount: Int,
        indexCount: Int
    ) -> ExtractedMeshBlock? {
        let requiredEnd = idxOffset + indexCount * 4
        guard requiredEnd <= buffer.count else { return nil }

        var positions = [Float](repeating: 0, count: vertexCount * 3)
        var minX = Double.infinity, minY = Double.infinity, minZ = Double.infinity
        var maxX = -Double.infinity, maxY = -Double.infinity, maxZ = -Double.infinity

        for i in 0..<(vertexCount * 3) {
            let val = readFloat32LE(buffer, offset: posOffset + i * 4)
            guard val.isFinite, abs(val) <= 1e7, (val == 0 || abs(val) >= 1e-12) else {
                return nil
            }
            positions[i] = val
            let d = Double(val)
            switch i % 3 {
            case 0: minX = min(minX, d); maxX = max(maxX, d)
            case 1: minY = min(minY, d); maxY = max(maxY, d)
            default: minZ = min(minZ, d); maxZ = max(maxZ, d)
            }
        }

        var nonDegenerateAxes = 0
        if maxX - minX > 1e-6 { nonDegenerateAxes += 1 }
        if maxY - minY > 1e-6 { nonDegenerateAxes += 1 }
        if maxZ - minZ > 1e-6 { nonDegenerateAxes += 1 }
        guard nonDegenerateAxes >= 2 else { return nil }

        var normals: [Float]? = nil
        if let normOffset {
            var decodedNorms = [Float](repeating: 0, count: vertexCount * 3)
            for v in 0..<vertexCount {
                let base = v * 3
                let nx = readFloat32LE(buffer, offset: normOffset + base * 4)
                let ny = readFloat32LE(buffer, offset: normOffset + (base + 1) * 4)
                let nz = readFloat32LE(buffer, offset: normOffset + (base + 2) * 4)
                guard nx.isFinite, ny.isFinite, nz.isFinite,
                      (nx == 0 || abs(nx) >= 1e-6),
                      (ny == 0 || abs(ny) >= 1e-6),
                      (nz == 0 || abs(nz) >= 1e-6) else { return nil }
                let nLen = (Double(nx) * Double(nx) + Double(ny) * Double(ny) + Double(nz) * Double(nz)).squareRoot()
                guard nLen >= 0.5 && nLen <= 2.0 else { return nil }
                decodedNorms[base] = nx
                decodedNorms[base + 1] = ny
                decodedNorms[base + 2] = nz
            }
            normals = decodedNorms
        }

        var indices = [UInt32](repeating: 0, count: indexCount)
        for i in 0..<indexCount {
            let idx = readUInt32LE(buffer, offset: idxOffset + i * 4)
            guard Int(idx) < vertexCount else { return nil }
            indices[i] = idx
        }

        var nonZeroAreaTriangleCount = 0
        let triCount = indexCount / 3
        for t in 0..<triCount {
            let i0 = Int(indices[t * 3])
            let i1 = Int(indices[t * 3 + 1])
            let i2 = Int(indices[t * 3 + 2])
            let ax = Double(positions[i0 * 3]), ay = Double(positions[i0 * 3 + 1]), az = Double(positions[i0 * 3 + 2])
            let bx = Double(positions[i1 * 3]), by = Double(positions[i1 * 3 + 1]), bz = Double(positions[i1 * 3 + 2])
            let cx = Double(positions[i2 * 3]), cy = Double(positions[i2 * 3 + 1]), cz = Double(positions[i2 * 3 + 2])
            let abx = bx - ax, aby = by - ay, abz = bz - az
            let acx = cx - ax, acy = cy - ay, acz = cz - az
            let nx = aby * acz - abz * acy
            let ny = abz * acx - abx * acz
            let nz = abx * acy - aby * acx
            if (nx * nx + ny * ny + nz * nz) > 1e-18 {
                nonZeroAreaTriangleCount += 1
            }
        }
        guard nonZeroAreaTriangleCount > 0, nonZeroAreaTriangleCount * 2 >= triCount else { return nil }

        return ExtractedMeshBlock(positions: positions, normals: normals, indices: indices)
    }

    /// Raw deflate decompression for zlib sub-blocks whose 2-byte RFC 1950 header has already been stripped.
    private static func rawZlibRawDeflateDecompress(_ input: Data, maxOutputSize: Int) throws -> Data {
        try ThreeMFCodec.rawDeflateDecompress(input, maxOutputSize: maxOutputSize)
    }

    // MARK: - Classification & Helpers

    private static func inferFormat(fileName: String, streams: [String]) -> ImportedBodyFormat {
        let lowerName = fileName.lowercased()
        if lowerName.hasSuffix(".sldasm") {
            return .solidWorksAssembly
        }
        if streams.contains(where: {
            let l = $0.lowercased()
            return l == "mates" || l == "components" || l.contains("assembly")
        }) {
            return .solidWorksAssembly
        }
        return .solidWorksPart
    }

    private static func streamScanPriority(_ name: String) -> Int {
        let lower = name.lowercased()
        if lower.contains("tess") { return 0 }
        if lower.contains("displaylist") { return 1 }
        if lower.contains("mesh") || lower.contains("facet") { return 2 }
        if lower == "contents" { return 3 }
        return 4
    }

    private static func proprietaryWarning(forStreamName name: String) -> String? {
        let lower = name.lowercased()
        if lower == "history" || lower.contains("definition") || lower.hasPrefix("config-") || lower == "swxmlcontents" {
            return "未解析 SolidWorks 专有特征历史/配置流（\(sanitizeStreamDisplayName(name))），仅尝试提取可视网格。"
        }
        if lower == "mates" || lower == "components" {
            return "未解析 SolidWorks 装配体配合/组件关系流（\(sanitizeStreamDisplayName(name))）。"
        }
        if lower == "contents" || lower == "header2" || lower == "cmgr" {
            return "检测到 SolidWorks 专有二进制模型流（\(sanitizeStreamDisplayName(name))），参数化特征未重建。"
        }
        return nil
    }

    private static func sanitizeStreamDisplayName(_ raw: String) -> String {
        let filtered = raw.unicodeScalars.filter { scalar in
            scalar.value >= 0x20 && scalar.value != 0x7F
        }
        return String(String.UnicodeScalarView(filtered))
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

    private static func readFloat32LE(_ data: Data, offset: Int) -> Float {
        Float(bitPattern: readUInt32LE(data, offset: offset))
    }
}
