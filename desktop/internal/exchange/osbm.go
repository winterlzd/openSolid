package exchange

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	osbmMagic              = "OSBM"
	osbmVersion     uint16 = 1
	osbmHeaderBytes        = 24 // magic[4] + version(u16) + flags(u16) + docRevision(u64) + stringCount(u32) + bodyCount(u32)

	// OSBMFlagFloat32Coords encodes vertex positions, normals, and edge points as
	// IEEE-754 float32 for direct GPU buffer upload. When unset, float64 is used.
	OSBMFlagFloat32Coords uint16 = 1 << 0

	osbmNoIndex       uint32 = ^uint32(0)
	osbmMaxStrings           = 1 << 20
	osbmMaxBodies            = 4096
	osbmMaxVertices          = 4 << 20
	osbmMaxIndices           = 12 << 20
	osbmMaxEdgePoints        = 4 << 20
	osbmMaxFaceGroups        = 1 << 18
	osbmMaxEdgeGroups        = 1 << 18
)

// OSBMFaceMeta carries OSBM-specific per-face provenance that supplements cad.FaceGroup.
type OSBMFaceMeta struct {
	SplitCount uint32
	HalfAngle  float64
}

// OSBMBody wraps a decoded cad.Tessellation together with its OSBM v1 metadata.
type OSBMBody struct {
	Tessellation    *cad.Tessellation
	FaceMeta        map[cad.TopoID]OSBMFaceMeta
	TriFaceGroupIdx []uint32
	EdgeClosed      []bool
}

// OSBMDocument holds the decoded contents of one OSBM v1 stream.
type OSBMDocument struct {
	Version     uint16
	Flags       uint16
	DocRevision uint64
	Strings     []string
	Bodies      []*OSBMBody
}

// Tessellations returns the decoded cad.Tessellation slice for direct rendering or cad usage.
func (d *OSBMDocument) Tessellations() []*cad.Tessellation {
	if d == nil {
		return nil
	}
	out := make([]*cad.Tessellation, len(d.Bodies))
	for i, b := range d.Bodies {
		if b != nil {
			out[i] = b.Tessellation
		}
	}
	return out
}

// EncodeOSBM encodes one or more cad.Tessellation bodies into the OSBM v1
// little-endian binary wire format with a deduplicated UTF-8 string table.
func EncodeOSBM(docRevision uint64, float32Coords bool, bodies ...*cad.Tessellation) ([]byte, error) {
	return EncodeOSBMBodies(docRevision, float32Coords, wrapTessellations(bodies)...)
}

func wrapTessellations(bodies []*cad.Tessellation) []*OSBMBody {
	out := make([]*OSBMBody, len(bodies))
	for i, t := range bodies {
		if t != nil {
			out[i] = &OSBMBody{Tessellation: t}
		}
	}
	return out
}

// Preserve triangle order and sharp edges. Only bit-identical position/normal
// pairs can share an index, including across logical face boundaries.
func indexVertices(ctx context.Context, t *cad.Tessellation) (positions, normals []float64, indices []uint32) {
	count := len(t.Positions) / 3
	vertices := make(map[[6]uint64]uint32, count/6)
	positions = make([]float64, 0, count/2)
	normals = make([]float64, 0, count/2)
	indices = make([]uint32, count)
	for vi := range indices {
		if vi%8192 == 0 && ctx.Err() != nil {
			return nil, nil, nil
		}
		off := vi * 3
		p, n := t.Positions[off:off+3], t.Normals[off:off+3]
		key := [6]uint64{
			math.Float64bits(p[0]), math.Float64bits(p[1]), math.Float64bits(p[2]),
			math.Float64bits(n[0]), math.Float64bits(n[1]), math.Float64bits(n[2]),
		}
		idx, ok := vertices[key]
		if !ok {
			idx = uint32(len(positions) / 3)
			vertices[key] = idx
			positions = append(positions, p...)
			normals = append(normals, n...)
		}
		indices[vi] = idx
	}
	return
}

// ViewportTriangles packs the two large numeric arrays for the desktop bridge.
// The snapshot already carries face spans, edges and the triangle count.
// Layout: XYZ float64, normal XYZ float64, then 3 uint32 indices per triangle.
func ViewportTriangles(t *cad.Tessellation) []byte {
	return ViewportTrianglesContext(context.Background(), t)
}

func ViewportTrianglesContext(ctx context.Context, t *cad.Tessellation) []byte {
	if ctx.Err() != nil || t == nil || t.Triangles <= 0 || t.Triangles > osbmMaxIndices/3 || len(t.Positions) != t.Triangles*9 || len(t.Normals) != len(t.Positions) {
		return nil
	}
	p, n, indices := indexVertices(ctx, t)
	if indices == nil {
		return nil
	}
	data := make([]byte, 0, 16*len(p)+4*len(indices))
	for _, values := range [][]float64{p, n} {
		for i, value := range values {
			if i%32768 == 0 && ctx.Err() != nil {
				return nil
			}
			data = binary.LittleEndian.AppendUint64(data, math.Float64bits(value))
		}
	}
	for i, index := range indices {
		if i%32768 == 0 && ctx.Err() != nil {
			return nil
		}
		data = binary.LittleEndian.AppendUint32(data, index)
	}
	return data
}

// EncodeOSBMBodies encodes OSBMBody slices (carrying optional SplitCount/HalfAngle
// metadata) into an OSBM v1 binary stream.
func EncodeOSBMBodies(docRevision uint64, float32Coords bool, bodies ...*OSBMBody) ([]byte, error) {
	if len(bodies) > osbmMaxBodies {
		return nil, fmt.Errorf("OSBM body count %d exceeds limit %d", len(bodies), osbmMaxBodies)
	}

	st := newOSBMStringTable()
	type preparedBody struct {
		bodyStrIdx      uint32
		tess            *cad.Tessellation
		meta            map[cad.TopoID]OSBMFaceMeta
		positions       []float64 // unique vertex positions (3*vertexCount)
		normals         []float64 // unique vertex normals (3*vertexCount)
		indices         []uint32
		triFaceGroupIdx []uint32
		faceIdxByID     map[cad.TopoID]uint32
		edgePoints      []float64
		edgeOffsets     []uint32
		edgeCounts      []uint32
		edgeClosed      []bool
	}

	prepared := make([]preparedBody, len(bodies))
	for bi, b := range bodies {
		if b == nil || b.Tessellation == nil {
			return nil, fmt.Errorf("OSBM body %d is nil", bi)
		}
		t := b.Tessellation
		if len(t.Positions)%9 != 0 || len(t.Normals) != len(t.Positions) {
			return nil, fmt.Errorf("OSBM body %q has mismatched positions/normals lengths (%d/%d)", t.BodyID, len(t.Positions), len(t.Normals))
		}
		triCount := len(t.Positions) / 9
		if t.Triangles > 0 && t.Triangles != triCount {
			return nil, fmt.Errorf("OSBM body %q triangle count %d does not match positions (%d)", t.BodyID, t.Triangles, triCount)
		}

		pb := preparedBody{
			bodyStrIdx:  st.intern(t.BodyID),
			tess:        t,
			meta:        b.FaceMeta,
			faceIdxByID: make(map[cad.TopoID]uint32, len(t.FaceGroups)),
		}

		// Intern all FaceGroup and EdgeGroup strings up front so the string table
		// precedes BodyChunks in the wire stream.
		for fi, fg := range t.FaceGroups {
			st.intern(string(fg.ID))
			st.intern(fg.FeatureID)
			if fg.ID != "" {
				pb.faceIdxByID[fg.ID] = uint32(fi)
			}
		}
		for _, eg := range t.EdgeGroups {
			st.intern(string(eg.ID))
			st.intern(eg.FeatureID)
		}

		pb.positions, pb.normals, pb.indices = indexVertices(context.Background(), t)

		// Build per-triangle FaceGroup index table.
		pb.triFaceGroupIdx = make([]uint32, triCount)
		for ti := range pb.triFaceGroupIdx {
			pb.triFaceGroupIdx[ti] = osbmNoIndex
		}
		if len(b.TriFaceGroupIdx) == triCount {
			copy(pb.triFaceGroupIdx, b.TriFaceGroupIdx)
		} else {
			for fi, fg := range t.FaceGroups {
				if fg.TriStart < 0 || fg.TriCount < 0 || fg.TriStart+fg.TriCount > triCount {
					return nil, fmt.Errorf("OSBM body %q face group %d out of bounds [%d..%d) of %d", t.BodyID, fi, fg.TriStart, fg.TriStart+fg.TriCount, triCount)
				}
				for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount; ti++ {
					pb.triFaceGroupIdx[ti] = uint32(fi)
				}
			}
		}

		// Pack edge polyline points sequentially and track (offset, count, closed).
		pb.edgeOffsets = make([]uint32, len(t.EdgeGroups))
		pb.edgeCounts = make([]uint32, len(t.EdgeGroups))
		pb.edgeClosed = make([]bool, len(t.EdgeGroups))
		for ei, eg := range t.EdgeGroups {
			pb.edgeOffsets[ei] = uint32(len(pb.edgePoints) / 3)
			pb.edgeCounts[ei] = uint32(len(eg.Points))
			for _, pt := range eg.Points {
				pb.edgePoints = append(pb.edgePoints, pt.X, pt.Y, pt.Z)
			}
			closed := eg.CurveKind == "circle" || (len(eg.Points) >= 2 && eg.Points[0].Dist(eg.Points[len(eg.Points)-1]) < 1e-6)
			if ei < len(b.EdgeClosed) {
				closed = b.EdgeClosed[ei]
			}
			pb.edgeClosed[ei] = closed
		}

		prepared[bi] = pb
	}

	if len(st.items) > osbmMaxStrings {
		return nil, fmt.Errorf("OSBM string table count %d exceeds limit %d", len(st.items), osbmMaxStrings)
	}

	var flags uint16
	if float32Coords {
		flags |= OSBMFlagFloat32Coords
	}

	var buf bytes.Buffer
	buf.WriteString(osbmMagic)
	writeU16(&buf, osbmVersion)
	writeU16(&buf, flags)
	writeU64(&buf, docRevision)
	writeU32(&buf, uint32(len(st.items)))
	writeU32(&buf, uint32(len(prepared)))

	for _, s := range st.items {
		if len(s) > math.MaxUint16 {
			return nil, fmt.Errorf("OSBM string exceeds uint16 length (%d)", len(s))
		}
		writeU16(&buf, uint16(len(s)))
		buf.WriteString(s)
	}

	writeCoords := func(vals []float64) {
		if float32Coords {
			for _, v := range vals {
				writeU32(&buf, math.Float32bits(float32(v)))
			}
			return
		}
		for _, v := range vals {
			writeF64(&buf, v)
		}
	}

	for _, pb := range prepared {
		t := pb.tess
		vertexCount := uint32(len(pb.positions) / 3)
		indexCount := uint32(len(pb.indices))
		edgePointCount := uint32(len(pb.edgePoints) / 3)
		faceGroupCount := uint32(len(t.FaceGroups))
		edgeGroupCount := uint32(len(t.EdgeGroups))

		writeU32(&buf, pb.bodyStrIdx)
		writeU32(&buf, vertexCount)
		writeU32(&buf, indexCount)
		writeU32(&buf, edgePointCount)
		writeU32(&buf, faceGroupCount)
		writeU32(&buf, edgeGroupCount)

		writeF64(&buf, t.Volume)
		writeF64(&buf, t.Area)
		writeVec3F64(&buf, t.Center)

		writeCoords(pb.positions)
		writeCoords(pb.normals)
		for _, idx := range pb.indices {
			writeU32(&buf, idx)
		}
		for _, fgIdx := range pb.triFaceGroupIdx {
			writeU32(&buf, fgIdx)
		}

		for _, fg := range t.FaceGroups {
			meta := pb.meta[fg.ID]
			writeU32(&buf, st.intern(string(fg.ID)))
			writeU32(&buf, st.intern(fg.FeatureID))
			buf.WriteByte(encodeSurfaceKind(fg.SurfaceKind))
			buf.WriteByte(boolU8(fg.Planar))
			buf.WriteByte(boolU8(fg.Disconnected))
			buf.WriteByte(0)
			writeU32(&buf, meta.SplitCount)
			writeU32(&buf, uint32(fg.TriStart))
			writeU32(&buf, uint32(fg.TriCount))
			writeF64(&buf, fg.Area)
			writeVec3F64(&buf, fg.Origin)
			writeVec3F64(&buf, fg.Normal)
			writeF64(&buf, fg.Radius)
			writeF64(&buf, meta.HalfAngle)
		}

		for ei, eg := range t.EdgeGroups {
			f0, f1 := osbmNoIndex, osbmNoIndex
			if idx, ok := pb.faceIdxByID[eg.FaceIDs[0]]; ok {
				f0 = idx
			}
			if idx, ok := pb.faceIdxByID[eg.FaceIDs[1]]; ok {
				f1 = idx
			}
			writeU32(&buf, st.intern(string(eg.ID)))
			writeU32(&buf, st.intern(eg.FeatureID))
			buf.WriteByte(encodeCurveKind(eg.CurveKind))
			buf.WriteByte(boolU8(eg.Convex))
			buf.WriteByte(boolU8(pb.edgeClosed[ei]))
			buf.WriteByte(0)
			writeU32(&buf, f0)
			writeU32(&buf, f1)
			writeU32(&buf, pb.edgeOffsets[ei])
			writeU32(&buf, pb.edgeCounts[ei])
			writeF64(&buf, eg.Length)
			writeVec3F64(&buf, eg.Start)
			writeVec3F64(&buf, eg.End)
			writeVec3F64(&buf, eg.Center)
			writeVec3F64(&buf, eg.Normal)
			writeF64(&buf, eg.Radius)
		}

		writeCoords(pb.edgePoints)
	}

	return buf.Bytes(), nil
}

// DecodeOSBM decodes an OSBM v1 payload into an OSBMDocument containing
// cad.Tessellation bodies and associated OSBM metadata.
func DecodeOSBM(data []byte) (*OSBMDocument, error) {
	if len(data) < osbmHeaderBytes {
		return nil, fmt.Errorf("OSBM header truncated (%d bytes)", len(data))
	}
	if string(data[:4]) != osbmMagic {
		return nil, fmt.Errorf("invalid OSBM magic %q", string(data[:4]))
	}
	le := binary.LittleEndian
	version := le.Uint16(data[4:6])
	if version != osbmVersion {
		return nil, fmt.Errorf("unsupported OSBM version %d", version)
	}
	flags := le.Uint16(data[6:8])
	docRevision := le.Uint64(data[8:16])
	stringCount := le.Uint32(data[16:20])
	bodyCount := le.Uint32(data[20:24])
	if stringCount > osbmMaxStrings || bodyCount > osbmMaxBodies {
		return nil, fmt.Errorf("OSBM header counts exceed limits (strings=%d bodies=%d)", stringCount, bodyCount)
	}

	r := bytes.NewReader(data[osbmHeaderBytes:])
	strings := make([]string, stringCount)
	for i := range strings {
		slen, err := readU16(r)
		if err != nil {
			return nil, fmt.Errorf("OSBM string[%d] length: %w", i, err)
		}
		if int(slen) > r.Len() {
			return nil, fmt.Errorf("OSBM string[%d] truncated (need %d, have %d)", i, slen, r.Len())
		}
		raw := make([]byte, slen)
		if _, err := io.ReadFull(r, raw); err != nil {
			return nil, fmt.Errorf("OSBM string[%d] body: %w", i, err)
		}
		if !utf8.Valid(raw) {
			return nil, fmt.Errorf("OSBM string[%d] invalid UTF-8", i)
		}
		strings[i] = string(raw)
	}

	getStr := func(idx uint32) (string, error) {
		if int(idx) >= len(strings) {
			return "", fmt.Errorf("OSBM string index %d out of range (%d)", idx, len(strings))
		}
		return strings[idx], nil
	}

	float32Coords := flags&OSBMFlagFloat32Coords != 0
	coordSize := 8
	if float32Coords {
		coordSize = 4
	}
	readCoordSlice := func(count int) ([]float64, error) {
		if count == 0 {
			return nil, nil
		}
		need := count * coordSize
		if need > r.Len() {
			return nil, fmt.Errorf("OSBM coordinate block truncated (need %d bytes, have %d)", need, r.Len())
		}
		out := make([]float64, count)
		if float32Coords {
			var b [4]byte
			for i := range out {
				if _, err := io.ReadFull(r, b[:]); err != nil {
					return nil, err
				}
				out[i] = float64(math.Float32frombits(le.Uint32(b[:])))
			}
			return out, nil
		}
		var b [8]byte
		for i := range out {
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return nil, err
			}
			out[i] = math.Float64frombits(le.Uint64(b[:]))
		}
		return out, nil
	}

	doc := &OSBMDocument{
		Version:     version,
		Flags:       flags,
		DocRevision: docRevision,
		Strings:     strings,
		Bodies:      make([]*OSBMBody, bodyCount),
	}

	for bi := 0; bi < int(bodyCount); bi++ {
		var hdr [6]uint32
		if err := binary.Read(r, le, &hdr); err != nil {
			return nil, fmt.Errorf("OSBM body[%d] header: %w", bi, err)
		}
		bodyStrIdx, vertexCount, indexCount, edgePointCount, faceGroupCount, edgeGroupCount :=
			hdr[0], hdr[1], hdr[2], hdr[3], hdr[4], hdr[5]

		bodyID, err := getStr(bodyStrIdx)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] id: %w", bi, err)
		}
		if vertexCount > osbmMaxVertices || indexCount > osbmMaxIndices || edgePointCount > osbmMaxEdgePoints ||
			faceGroupCount > osbmMaxFaceGroups || edgeGroupCount > osbmMaxEdgeGroups {
			return nil, fmt.Errorf("OSBM body[%d] counts exceed limits", bi)
		}
		if indexCount%3 != 0 {
			return nil, fmt.Errorf("OSBM body[%d] indexCount %d not divisible by 3", bi, indexCount)
		}

		vol, err := readF64(r)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] volume: %w", bi, err)
		}
		area, err := readF64(r)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] area: %w", bi, err)
		}
		center, err := readVec3F64(r)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] center: %w", bi, err)
		}

		posIndexed, err := readCoordSlice(int(vertexCount) * 3)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] positions: %w", bi, err)
		}
		normIndexed, err := readCoordSlice(int(vertexCount) * 3)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] normals: %w", bi, err)
		}

		if int(indexCount)*4 > r.Len() {
			return nil, fmt.Errorf("OSBM body[%d] indices truncated", bi)
		}
		indices := make([]uint32, indexCount)
		if err := binary.Read(r, le, indices); err != nil {
			return nil, fmt.Errorf("OSBM body[%d] indices: %w", bi, err)
		}

		triCount := int(indexCount) / 3
		if triCount*4 > r.Len() {
			return nil, fmt.Errorf("OSBM body[%d] triFaceGroupIdx truncated", bi)
		}
		triFaceGroupIdx := make([]uint32, triCount)
		if err := binary.Read(r, le, triFaceGroupIdx); err != nil {
			return nil, fmt.Errorf("OSBM body[%d] triFaceGroupIdx: %w", bi, err)
		}

		faceGroups := make([]cad.FaceGroup, faceGroupCount)
		faceMeta := make(map[cad.TopoID]OSBMFaceMeta, faceGroupCount)
		for fi := 0; fi < int(faceGroupCount); fi++ {
			topoIdx, err := readU32(r)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] face[%d]: %w", bi, fi, err)
			}
			featIdx, err := readU32(r)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] face[%d]: %w", bi, fi, err)
			}
			topoStr, err := getStr(topoIdx)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] face[%d] topoId: %w", bi, fi, err)
			}
			featStr, err := getStr(featIdx)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] face[%d] featureId: %w", bi, fi, err)
			}
			var flags4 [4]byte
			if _, err := io.ReadFull(r, flags4[:]); err != nil {
				return nil, fmt.Errorf("OSBM body[%d] face[%d] flags: %w", bi, fi, err)
			}
			splitCount, err := readU32(r)
			if err != nil {
				return nil, err
			}
			triStart, err := readU32(r)
			if err != nil {
				return nil, err
			}
			fgTriCount, err := readU32(r)
			if err != nil {
				return nil, err
			}
			fgArea, err := readF64(r)
			if err != nil {
				return nil, err
			}
			origin, err := readVec3F64(r)
			if err != nil {
				return nil, err
			}
			normal, err := readVec3F64(r)
			if err != nil {
				return nil, err
			}
			radius, err := readF64(r)
			if err != nil {
				return nil, err
			}
			halfAngle, err := readF64(r)
			if err != nil {
				return nil, err
			}
			if int(triStart)+int(fgTriCount) > triCount {
				return nil, fmt.Errorf("OSBM body[%d] face[%d] triangle range [%d..%d) exceeds %d", bi, fi, triStart, triStart+fgTriCount, triCount)
			}
			topoID := cad.TopoID(topoStr)
			faceGroups[fi] = cad.FaceGroup{
				ID:           topoID,
				FeatureID:    featStr,
				SurfaceKind:  decodeSurfaceKind(flags4[0]),
				Planar:       flags4[1] != 0,
				Disconnected: flags4[2] != 0,
				TriStart:     int(triStart),
				TriCount:     int(fgTriCount),
				Area:         fgArea,
				Origin:       origin,
				Normal:       normal,
				Radius:       radius,
			}
			if splitCount != 0 || halfAngle != 0 {
				faceMeta[topoID] = OSBMFaceMeta{SplitCount: splitCount, HalfAngle: halfAngle}
			}
		}

		for ti, fgIdx := range triFaceGroupIdx {
			if fgIdx != osbmNoIndex && int(fgIdx) >= len(faceGroups) {
				return nil, fmt.Errorf("OSBM body[%d] triangle %d face group index %d out of range (%d)", bi, ti, fgIdx, len(faceGroups))
			}
		}

		type rawEdge struct {
			eg          cad.EdgeGroup
			faceIdx     [2]uint32
			pointOffset uint32
			pointCount  uint32
			closed      bool
		}
		rawEdges := make([]rawEdge, edgeGroupCount)
		for ei := 0; ei < int(edgeGroupCount); ei++ {
			topoIdx, err := readU32(r)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] edge[%d]: %w", bi, ei, err)
			}
			featIdx, err := readU32(r)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] edge[%d]: %w", bi, ei, err)
			}
			topoStr, err := getStr(topoIdx)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] edge[%d] topoId: %w", bi, ei, err)
			}
			featStr, err := getStr(featIdx)
			if err != nil {
				return nil, fmt.Errorf("OSBM body[%d] edge[%d] featureId: %w", bi, ei, err)
			}
			var flags4 [4]byte
			if _, err := io.ReadFull(r, flags4[:]); err != nil {
				return nil, fmt.Errorf("OSBM body[%d] edge[%d] flags: %w", bi, ei, err)
			}
			fg0, err := readU32(r)
			if err != nil {
				return nil, err
			}
			fg1, err := readU32(r)
			if err != nil {
				return nil, err
			}
			ptOff, err := readU32(r)
			if err != nil {
				return nil, err
			}
			ptCnt, err := readU32(r)
			if err != nil {
				return nil, err
			}
			length, err := readF64(r)
			if err != nil {
				return nil, err
			}
			start, err := readVec3F64(r)
			if err != nil {
				return nil, err
			}
			endPt, err := readVec3F64(r)
			if err != nil {
				return nil, err
			}
			ecenter, err := readVec3F64(r)
			if err != nil {
				return nil, err
			}
			enorm, err := readVec3F64(r)
			if err != nil {
				return nil, err
			}
			eradius, err := readF64(r)
			if err != nil {
				return nil, err
			}
			if uint64(ptOff)+uint64(ptCnt) > uint64(edgePointCount) {
				return nil, fmt.Errorf("OSBM body[%d] edge[%d] point slice [%d..%d) exceeds %d", bi, ei, ptOff, ptOff+ptCnt, edgePointCount)
			}
			var faceIDs [2]cad.TopoID
			if fg0 != osbmNoIndex {
				if int(fg0) >= len(faceGroups) {
					return nil, fmt.Errorf("OSBM body[%d] edge[%d] faceGroupIdx[0]=%d out of range", bi, ei, fg0)
				}
				faceIDs[0] = faceGroups[fg0].ID
			}
			if fg1 != osbmNoIndex {
				if int(fg1) >= len(faceGroups) {
					return nil, fmt.Errorf("OSBM body[%d] edge[%d] faceGroupIdx[1]=%d out of range", bi, ei, fg1)
				}
				faceIDs[1] = faceGroups[fg1].ID
			}
			rawEdges[ei] = rawEdge{
				eg: cad.EdgeGroup{
					ID:        cad.TopoID(topoStr),
					FeatureID: featStr,
					CurveKind: decodeCurveKind(flags4[0]),
					Convex:    flags4[1] != 0,
					Start:     start,
					End:       endPt,
					Center:    ecenter,
					Normal:    enorm,
					Radius:    eradius,
					Length:    length,
					FaceIDs:   faceIDs,
				},
				faceIdx:     [2]uint32{fg0, fg1},
				pointOffset: ptOff,
				pointCount:  ptCnt,
				closed:      flags4[2] != 0,
			}
		}

		edgePtsFlat, err := readCoordSlice(int(edgePointCount) * 3)
		if err != nil {
			return nil, fmt.Errorf("OSBM body[%d] edgePoints: %w", bi, err)
		}

		// Expand indexed positions/normals into cad.Tessellation flat triangle streams.
		positions := make([]float64, int(indexCount)*3)
		normals := make([]float64, int(indexCount)*3)
		for ii, vIdx := range indices {
			if vIdx >= vertexCount {
				return nil, fmt.Errorf("OSBM body[%d] index[%d]=%d out of range (%d)", bi, ii, vIdx, vertexCount)
			}
			srcOff := int(vIdx) * 3
			dstOff := ii * 3
			copy(positions[dstOff:dstOff+3], posIndexed[srcOff:srcOff+3])
			copy(normals[dstOff:dstOff+3], normIndexed[srcOff:srcOff+3])
		}

		edgeGroups := make([]cad.EdgeGroup, len(rawEdges))
		edgeClosed := make([]bool, len(rawEdges))
		var flatEdges []float64
		for ei, re := range rawEdges {
			eg := re.eg
			if re.pointCount > 0 {
				pts := make([]cad.Vec3, re.pointCount)
				for pi := 0; pi < int(re.pointCount); pi++ {
					off := (int(re.pointOffset) + pi) * 3
					pts[pi] = cad.V3(edgePtsFlat[off], edgePtsFlat[off+1], edgePtsFlat[off+2])
					if pi > 0 {
						p0, p1 := pts[pi-1], pts[pi]
						flatEdges = append(flatEdges, p0.X, p0.Y, p0.Z, p1.X, p1.Y, p1.Z)
					}
				}
				eg.Points = pts
			}
			edgeGroups[ei] = eg
			edgeClosed[ei] = re.closed
		}

		doc.Bodies[bi] = &OSBMBody{
			Tessellation: &cad.Tessellation{
				BodyID:     bodyID,
				Positions:  positions,
				Normals:    normals,
				Edges:      flatEdges,
				FaceGroups: faceGroups,
				EdgeGroups: edgeGroups,
				Volume:     vol,
				Area:       area,
				Triangles:  triCount,
				Center:     center,
			},
			FaceMeta:        faceMeta,
			TriFaceGroupIdx: triFaceGroupIdx,
			EdgeClosed:      edgeClosed,
		}
	}

	if r.Len() != 0 {
		return nil, fmt.Errorf("OSBM trailing bytes: %d", r.Len())
	}
	return doc, nil
}

// DecodeOSBMTessellations decodes an OSBM v1 payload directly into cad.Tessellation bodies.
func DecodeOSBMTessellations(data []byte) ([]*cad.Tessellation, uint64, error) {
	doc, err := DecodeOSBM(data)
	if err != nil {
		return nil, 0, err
	}
	return doc.Tessellations(), doc.DocRevision, nil
}

type osbmStringTable struct {
	items []string
	index map[string]uint32
}

func newOSBMStringTable() *osbmStringTable {
	return &osbmStringTable{index: make(map[string]uint32, 64)}
}

func (st *osbmStringTable) intern(s string) uint32 {
	if idx, ok := st.index[s]; ok {
		return idx
	}
	idx := uint32(len(st.items))
	st.items = append(st.items, s)
	st.index[s] = idx
	return idx
}

func encodeSurfaceKind(k cad.SurfaceKind) uint8 {
	switch k {
	case cad.SurfacePlane:
		return 1
	case cad.SurfaceCylinder:
		return 2
	case cad.SurfaceCone:
		return 3
	case cad.SurfaceSphere:
		return 4
	case cad.SurfaceTorus:
		return 5
	default:
		return 0
	}
}

func decodeSurfaceKind(v uint8) cad.SurfaceKind {
	switch v {
	case 1:
		return cad.SurfacePlane
	case 2:
		return cad.SurfaceCylinder
	case 3:
		return cad.SurfaceCone
	case 4:
		return cad.SurfaceSphere
	case 5:
		return cad.SurfaceTorus
	default:
		return cad.SurfaceGeneral
	}
}

func encodeCurveKind(k string) uint8 {
	switch k {
	case "line":
		return 1
	case "circle":
		return 2
	case "arc":
		return 3
	case "ellipse":
		return 4
	case "ellipseArc":
		return 5
	default:
		return 0
	}
}

func decodeCurveKind(v uint8) string {
	switch v {
	case 1:
		return "line"
	case 2:
		return "circle"
	case 3:
		return "arc"
	case 4:
		return "ellipse"
	case 5:
		return "ellipseArc"
	default:
		return "polyline"
	}
}

func boolU8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func writeU16(buf *bytes.Buffer, v uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	buf.Write(b[:])
}

func writeU32(buf *bytes.Buffer, v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	buf.Write(b[:])
}

func writeU64(buf *bytes.Buffer, v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	buf.Write(b[:])
}

func writeF64(buf *bytes.Buffer, v float64) {
	writeU64(buf, math.Float64bits(v))
}

func writeVec3F64(buf *bytes.Buffer, v cad.Vec3) {
	writeF64(buf, v.X)
	writeF64(buf, v.Y)
	writeF64(buf, v.Z)
}

func readU16(r *bytes.Reader) (uint16, error) {
	var b [2]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(b[:]), nil
}

func readU32(r *bytes.Reader) (uint32, error) {
	var b [4]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b[:]), nil
}

func readF64(r *bytes.Reader) (float64, error) {
	var b [8]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(b[:])), nil
}

func readVec3F64(r *bytes.Reader) (cad.Vec3, error) {
	x, err := readF64(r)
	if err != nil {
		return cad.Vec3{}, err
	}
	y, err := readF64(r)
	if err != nil {
		return cad.Vec3{}, err
	}
	z, err := readF64(r)
	if err != nil {
		return cad.Vec3{}, err
	}
	return cad.V3(x, y, z), nil
}
