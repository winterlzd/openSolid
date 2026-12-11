import Compression
import Foundation

@main
struct SolidWorksImportTests {
    static func main() throws {
        func assertNear(_ a: Double, _ b: Double, tol: Double = 1e-4, _ msg: String = "") {
            precondition(abs(a - b) <= tol, "Expected \(b), got \(a): \(msg)")
        }
        func assertNearVec(_ a: CADPoint3D, _ b: CADPoint3D, tol: Double = 1e-4, _ msg: String = "") {
            assertNear(a.x, b.x, tol: tol, msg)
            assertNear(a.y, b.y, tol: tol, msg)
            assertNear(a.z, b.z, tol: tol, msg)
        }

        let boxPositions: [Float] = [
            0, 0, 0, 2, 0, 0, 2, 3, 0, 0, 3, 0,
            0, 0, 4, 2, 0, 4, 2, 3, 4, 0, 3, 4
        ]
        let boxIndices: [UInt32] = [
            0, 2, 1, 0, 3, 2,
            4, 5, 6, 4, 6, 7,
            0, 1, 5, 0, 5, 4,
            2, 3, 7, 2, 7, 6,
            0, 4, 7, 0, 7, 3,
            1, 2, 6, 1, 6, 5
        ]
        let rawMeshPayload = encodeRawMeshBlock(positions: boxPositions, indices: boxIndices, tag: "SWTM")

        // 1. Synthetic CFBF v3 (512B sectors, MiniFAT + regular FAT) with embedded raw tessellation + History/Header2
        do {
            // Pad Tessellation slightly with 0 trailing bytes? No, keep SWTM tagged or >4096 bytes so it uses regular FAT!
            var largeTessellation = rawMeshPayload
            largeTessellation.append(Data(repeating: 0, count: 4200)) // >= 4096 cutoff -> stored in regular FAT

            let v3Data = buildSyntheticCFBF(
                majorVersion: 3,
                streams: [
                    ("Header2", Data("SW_HDR2_OPAQUE".utf8)), // < 4096 -> stored in MiniFAT!
                    ("History", Data("PROPRIETARY_FEATURE_HISTORY".utf8)), // < 4096 -> stored in MiniFAT!
                    ("Tessellation", largeTessellation)
                ]
            )
            let body = try SolidWorksCFBFImporter.importBody(from: v3Data, fileName: "Bracket.sldprt")
            precondition(body.sourceFormat == .solidWorksPart)
            precondition(body.name == "Bracket")
            let mesh = body.meshData!
            precondition(mesh.vertexCount == 8)
            precondition(mesh.triangleCount == 12)
            assertNearVec(mesh.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "v3 min")
            assertNearVec(mesh.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "v3 max")
            assertNear(mesh.volume, 24.0, tol: 1e-4, "v3 volume")
            precondition(!body.warnings.isEmpty, "Expected proprietary history warning")
            precondition(body.warnings.joined(separator: " ").contains("History"))
        }

        // 2. Synthetic CFBF v4 (4096B sectors) with zlib-compressed (0x78 0x9C + raw deflate) tessellation + Config-0
        do {
            let untaggedMesh = encodeRawMeshBlock(positions: boxPositions, indices: boxIndices, tag: nil)
            let zlibBlock = try wrapZlibRFC1950(untaggedMesh)
            var displayStream = Data("SW_DL_PREFIX\0\0\0\0".utf8)
            displayStream.append(zlibBlock)
            displayStream.append(Data(repeating: 0xAA, count: 64))

            let v4Data = buildSyntheticCFBF(
                majorVersion: 4,
                streams: [
                    ("Config-0", Data("OPAQUE_CONFIG_DATA".utf8)),
                    ("DisplayList__0", displayStream)
                ]
            )
            let body = try SolidWorksCFBFImporter.importBody(from: v4Data, fileName: "HousingV4.SLDPRT")
            precondition(body.sourceFormat == .solidWorksPart)
            let mesh = body.meshData!
            precondition(mesh.vertexCount == 8)
            precondition(mesh.triangleCount == 12)
            assertNearVec(mesh.boundingBoxMin, CADPoint3D(x: 0, y: 0, z: 0), "v4 zlib min")
            assertNearVec(mesh.boundingBoxMax, CADPoint3D(x: 2, y: 3, z: 4), "v4 zlib max")
            assertNear(mesh.volume, 24.0, tol: 1e-4, "v4 zlib volume")
            precondition(body.warnings.joined(separator: " ").contains("Config-0"))
        }

        // 3. Proprietary-only .sldprt & .sldasm -> readable structured error listing streams
        do {
            let propPart = buildSyntheticCFBF(
                majorVersion: 3,
                streams: [
                    ("Contents", Data(repeating: 0x55, count: 5120)),
                    ("Header2", Data("HEADER2".utf8)),
                    ("History", Data("HISTORY".utf8)),
                    ("Config-0", Data("CFG0".utf8))
                ]
            )
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: propPart, fileName: "Proprietary.sldprt")
                preconditionFailure("Expected noExtractableGeometry error for proprietary-only part")
            } catch let err as CADFormatImportError {
                guard case .noExtractableGeometry(let format, let streams, _) = err else {
                    preconditionFailure("Unexpected error case: \(err)")
                }
                precondition(format.contains("零件"))
                precondition(streams.contains("Contents"))
                precondition(streams.contains("History"))
                precondition(streams.contains("Config-0"))
                let desc = err.localizedDescription
                precondition(desc.contains("Contents") && desc.contains("History"))
            }

            let propAsm = buildSyntheticCFBF(
                majorVersion: 3,
                streams: [
                    ("Contents", Data(repeating: 0x33, count: 4096)),
                    ("Mates", Data("MATES_DATA".utf8)),
                    ("Components", Data("COMP_DATA".utf8))
                ]
            )
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: propAsm, fileName: "Assembly.sldasm")
                preconditionFailure("Expected noExtractableGeometry error for proprietary-only assembly")
            } catch let err as CADFormatImportError {
                guard case .noExtractableGeometry(let format, let streams, _) = err else {
                    preconditionFailure("Unexpected error case: \(err)")
                }
                precondition(format.contains("装配体"))
                precondition(streams.contains("Mates") && streams.contains("Components"))
            }
        }

        // 4. Truncated, non-CFBF, SW2015+ non-CFBF, and cyclic-FAT corrupt files -> .corruptedFile without crash
        do {
            // Empty
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: Data(), fileName: "empty.sldprt")
                preconditionFailure("Expected emptyFile")
            } catch CADFormatImportError.emptyFile {}

            // Truncated < 512B
            do {
                var truncated = Data(SolidWorksCFBFImporter.cfbfSignature)
                truncated.append(Data(repeating: 0, count: 100))
                _ = try SolidWorksCFBFImporter.importBody(from: truncated, fileName: "trunc.sldprt")
                preconditionFailure("Expected corruptedFile for truncated CFBF")
            } catch CADFormatImportError.corruptedFile {}

            // Non-CFBF random bytes
            do {
                let nonCFBF = Data(repeating: 0xAB, count: 1024)
                _ = try SolidWorksCFBFImporter.importBody(from: nonCFBF, fileName: "random.sldprt")
                preconditionFailure("Expected corruptedFile for non-CFBF")
            } catch CADFormatImportError.corruptedFile {}

            // Cyclic FAT chain on directory sector (sector 1 points back to sector 1)
            var cyclicCFBF = buildSyntheticCFBF(
                majorVersion: 3,
                streams: [("History", Data("abc".utf8))]
            )
            // Sector 0 is FAT sector at byte offset (0 + 1) * 512 = 512.
            // Corrupt FAT entry for firstDirectorySector to self-loop!
            let dirSec = Int(cyclicCFBF[48]) | (Int(cyclicCFBF[49]) << 8) | (Int(cyclicCFBF[50]) << 16) | (Int(cyclicCFBF[51]) << 24)
            writeU32(UInt32(dirSec), to: &cyclicCFBF, at: 512 + dirSec * 4)
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: cyclicCFBF, fileName: "cyclic.sldprt")
                preconditionFailure("Expected corruptedFile for cyclic FAT")
            } catch CADFormatImportError.corruptedFile {}

            // Crafted large SWTM vertexCount/indexCount header with small payload must not OOM
            var craftedSWTM = Data("SWTM".utf8)
            appendU32(5_000_000, &craftedSWTM)
            appendU32(15_000_000, &craftedSWTM)
            craftedSWTM.append(Data(repeating: 0, count: 64))
            let craftedCFBF = buildSyntheticCFBF(
                majorVersion: 3,
                streams: [("Tessellation", craftedSWTM), ("History", Data("H".utf8))]
            )
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: craftedCFBF, fileName: "crafted.sldprt")
                preconditionFailure("Expected noExtractableGeometry for crafted oversized SWTM header")
            } catch CADFormatImportError.noExtractableGeometry {}

            // Crafted CFBF with numFATSectors = 0xFFFFFFFF must not OOM
            var hugeFatCFBF = buildSyntheticCFBF(majorVersion: 3, streams: [("History", Data("H".utf8))])
            writeU32(0xFFFF_FFFF, to: &hugeFatCFBF, at: 44)
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: hugeFatCFBF, fileName: "hugefat.sldprt")
                preconditionFailure("Expected corruptedFile or noExtractableGeometry without OOM")
            } catch CADFormatImportError.corruptedFile {
            } catch CADFormatImportError.noExtractableGeometry {}

            // Crafted CFBF v4 with rootEntry.streamSize = UInt64.max must throw .corruptedFile without SIGTRAP
            var hugeRootCFBF = buildSyntheticCFBF(majorVersion: 4, streams: [("History", Data("H".utf8))])
            let dirSecV4 = Int(hugeRootCFBF[48]) | (Int(hugeRootCFBF[49]) << 8) | (Int(hugeRootCFBF[50]) << 16) | (Int(hugeRootCFBF[51]) << 24)
            let rootEntryOffset = (dirSecV4 + 1) * 4096
            writeU32(0xFFFF_FFFF, to: &hugeRootCFBF, at: rootEntryOffset + 120)
            writeU32(0xFFFF_FFFF, to: &hugeRootCFBF, at: rootEntryOffset + 124)
            writeU32(0, to: &hugeRootCFBF, at: rootEntryOffset + 116) // valid startSector != endOfChain
            do {
                _ = try SolidWorksCFBFImporter.importBody(from: hugeRootCFBF, fileName: "hugeroot.sldprt")
                preconditionFailure("Expected corruptedFile for UInt64.max rootEntry.streamSize")
            } catch CADFormatImportError.corruptedFile {}
        }

        print("SolidWorksImportTests (CFBF v3/v4, zlib tessellation, proprietary errors, cyclic-FAT corruption) passed")
    }

    // MARK: - Synthetic Test Helpers

    private static func encodeRawMeshBlock(positions: [Float], indices: [UInt32], tag: String?) -> Data {
        var data = Data()
        if let tag {
            data.append(contentsOf: tag.utf8)
        }
        appendU32(UInt32(positions.count / 3), &data)
        appendU32(UInt32(indices.count), &data)
        for f in positions {
            appendU32(f.bitPattern, &data)
        }
        for idx in indices {
            appendU32(idx, &data)
        }
        return data
    }

    private static func wrapZlibRFC1950(_ raw: Data) throws -> Data {
        let compressed = try ThreeMFCodec.rawDeflateCompress(raw)
        var zlib = Data([0x78, 0x9C]) // CMF=0x78 (deflate, 32K window), FLG=0x9C ((0x789C % 31) == 0)
        zlib.append(compressed)
        let adler = adler32(raw)
        var be = adler.bigEndian
        withUnsafeBytes(of: &be) { zlib.append(contentsOf: $0) }
        return zlib
    }

    private static func adler32(_ data: Data) -> UInt32 {
        let mod: UInt32 = 65521
        var a: UInt32 = 1
        var b: UInt32 = 0
        for byte in data {
            a = (a + UInt32(byte)) % mod
            b = (b + a) % mod
        }
        return (b << 16) | a
    }

    /// Minimal compliant MS-CFB writer supporting both v3 (512B) and v4 (4096B) with MiniFAT + FAT.
    private static func buildSyntheticCFBF(majorVersion: UInt16, streams: [(String, Data)]) -> Data {
        let sectorSize = majorVersion == 4 ? 4096 : 512
        let sectorShift: UInt16 = majorVersion == 4 ? 12 : 9
        let miniSectorSize = 64
        let miniCutoff = 4096
        let freeSec: UInt32 = 0xFFFF_FFFF
        let endChain: UInt32 = 0xFFFF_FFFE
        let fatSecTag: UInt32 = 0xFFFF_FFFD
        let noStream: UInt32 = 0xFFFF_FFFF

        var miniStream = Data()
        var miniFAT: [UInt32] = []

        struct StreamAlloc {
            let name: String
            let size: UInt64
            let isMini: Bool
            let startSector: UInt32
            let regularPayload: Data?
        }

        // First allocate mini-streams (< 4096B) into MiniStream/MiniFAT
        var allocs: [StreamAlloc] = []
        for (name, payload) in streams {
            if payload.count > 0 && payload.count < miniCutoff {
                let startMini = UInt32(miniFAT.count)
                let neededMini = (payload.count + miniSectorSize - 1) / miniSectorSize
                for i in 0..<neededMini {
                    let next = (i == neededMini - 1) ? endChain : UInt32(miniFAT.count + 1)
                    miniFAT.append(next)
                }
                miniStream.append(payload)
                let pad = neededMini * miniSectorSize - payload.count
                if pad > 0 { miniStream.append(Data(repeating: 0, count: pad)) }
                allocs.append(StreamAlloc(name: name, size: UInt64(payload.count), isMini: true, startSector: startMini, regularPayload: nil))
            } else {
                allocs.append(StreamAlloc(name: name, size: UInt64(payload.count), isMini: false, startSector: endChain, regularPayload: payload))
            }
        }

        // Sector 0: FAT (reserve 1 or more FAT sectors; synthetic tests fit in 1 FAT sector: 128 or 1024 entries)
        // Sector 1: Directory
        // Sector 2..: MiniFAT, MiniStream, and regular streams
        var sectors: [Data] = []
        var fat: [UInt32] = []

        func allocChain(for payload: Data) -> UInt32 {
            if payload.isEmpty { return endChain }
            let count = (payload.count + sectorSize - 1) / sectorSize
            let start = UInt32(sectors.count)
            for i in 0..<count {
                let sliceStart = i * sectorSize
                let sliceEnd = min(payload.count, sliceStart + sectorSize)
                var sec = payload.subdata(in: sliceStart..<sliceEnd)
                if sec.count < sectorSize {
                    sec.append(Data(repeating: 0, count: sectorSize - sec.count))
                }
                sectors.append(sec)
                fat.append(i == count - 1 ? endChain : UInt32(sectors.count))
            }
            return start
        }

        // Reserve Sector 0 (FAT)
        sectors.append(Data(repeating: 0, count: sectorSize))
        fat.append(fatSecTag)

        // Allocate MiniFAT sectors if needed
        let firstMiniFATSector: UInt32
        let numMiniFATSectors: UInt32
        if !miniFAT.isEmpty {
            var miniFATBytes = Data()
            for entry in miniFAT {
                appendU32(entry, &miniFATBytes)
            }
            firstMiniFATSector = allocChain(for: miniFATBytes)
            numMiniFATSectors = UInt32((miniFATBytes.count + sectorSize - 1) / sectorSize)
        } else {
            firstMiniFATSector = endChain
            numMiniFATSectors = 0
        }

        // Allocate MiniStream in regular FAT
        let miniStreamStart = allocChain(for: miniStream)

        // Allocate regular streams in regular FAT
        var finalAllocs: [StreamAlloc] = []
        for a in allocs {
            if a.isMini {
                finalAllocs.append(a)
            } else {
                let start = allocChain(for: a.regularPayload ?? Data())
                finalAllocs.append(StreamAlloc(name: a.name, size: a.size, isMini: false, startSector: start, regularPayload: nil))
            }
        }

        // Build Directory Entries (Root + streams linked as right-sibling chain)
        var dirBytes = Data()
        func appendDirEntry(
            name: String,
            objectType: UInt8,
            left: UInt32,
            right: UInt32,
            child: UInt32,
            startSector: UInt32,
            size: UInt64
        ) {
            var entry = Data(repeating: 0, count: 128)
            var utf16 = Data()
            for cu in name.utf16 {
                var le = cu.littleEndian
                withUnsafeBytes(of: &le) { utf16.append(contentsOf: $0) }
            }
            utf16.append(contentsOf: [0, 0])
            let clamped = utf16.prefix(64)
            entry.replaceSubrange(0..<clamped.count, with: clamped)
            let nameLen = UInt16(clamped.count)
            entry[64] = UInt8(nameLen & 0xFF)
            entry[65] = UInt8(nameLen >> 8)
            entry[66] = objectType
            entry[67] = 1 // black
            writeU32(left, to: &entry, at: 68)
            writeU32(right, to: &entry, at: 72)
            writeU32(child, to: &entry, at: 76)
            writeU32(startSector, to: &entry, at: 116)
            if majorVersion == 4 {
                writeU32(UInt32(size & 0xFFFF_FFFF), to: &entry, at: 120)
                writeU32(UInt32(size >> 32), to: &entry, at: 124)
            } else {
                writeU32(UInt32(size), to: &entry, at: 120)
            }
            dirBytes.append(entry)
        }

        let firstChild: UInt32 = finalAllocs.isEmpty ? noStream : 1
        appendDirEntry(
            name: "Root Entry",
            objectType: 5,
            left: noStream,
            right: noStream,
            child: firstChild,
            startSector: miniStreamStart,
            size: UInt64(miniStream.count)
        )
        for i in finalAllocs.indices {
            let right: UInt32 = (i + 1 < finalAllocs.count) ? UInt32(i + 2) : noStream
            appendDirEntry(
                name: finalAllocs[i].name,
                objectType: 2,
                left: noStream,
                right: right,
                child: noStream,
                startSector: finalAllocs[i].startSector,
                size: finalAllocs[i].size
            )
        }
        while dirBytes.count % sectorSize != 0 {
            dirBytes.append(0)
        }
        let firstDirectorySector = allocChain(for: dirBytes)
        let numDirectorySectors = UInt32(dirBytes.count / sectorSize)

        // Write FAT into Sector 0
        var fatBytes = Data()
        for entry in fat {
            appendU32(entry, &fatBytes)
        }
        while fatBytes.count < sectorSize {
            appendU32(freeSec, &fatBytes)
        }
        sectors[0] = fatBytes

        // Build Header (padded to sectorSize)
        var header = Data(repeating: 0, count: sectorSize)
        header.replaceSubrange(0..<8, with: SolidWorksCFBFImporter.cfbfSignature)
        header[24] = 0x3E; header[25] = 0x00 // minor version 62
        header[26] = UInt8(majorVersion & 0xFF); header[27] = UInt8(majorVersion >> 8)
        header[28] = 0xFE; header[29] = 0xFF // byte order 0xFFFE
        header[30] = UInt8(sectorShift & 0xFF); header[31] = UInt8(sectorShift >> 8)
        header[32] = 0x06; header[33] = 0x00 // mini sector shift = 6 (64B)
        if majorVersion == 4 {
            writeU32(numDirectorySectors, to: &header, at: 40) // numDirectorySectors
        }
        writeU32(1, to: &header, at: 44) // numFATSectors
        writeU32(firstDirectorySector, to: &header, at: 48) // firstDirectorySector
        writeU32(UInt32(miniCutoff), to: &header, at: 56)
        writeU32(firstMiniFATSector, to: &header, at: 60)
        writeU32(numMiniFATSectors, to: &header, at: 64)
        writeU32(endChain, to: &header, at: 68) // firstDIFATSector
        writeU32(0, to: &header, at: 72) // numDIFATSectors
        // DIFAT[0] = 0 (FAT is sector 0), remaining 108 entries = FREESECT
        writeU32(0, to: &header, at: 76)
        for i in 1..<109 {
            writeU32(freeSec, to: &header, at: 76 + i * 4)
        }

        var output = header
        for sec in sectors {
            output.append(sec)
        }
        return output
    }

    private static func appendU32(_ value: UInt32, _ data: inout Data) {
        var le = value.littleEndian
        withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
    }

    private static func writeU32(_ value: UInt32, to data: inout Data, at offset: Int) {
        data[offset] = UInt8(value & 0xFF)
        data[offset + 1] = UInt8((value >> 8) & 0xFF)
        data[offset + 2] = UInt8((value >> 16) & 0xFF)
        data[offset + 3] = UInt8((value >> 24) & 0xFF)
    }
}
