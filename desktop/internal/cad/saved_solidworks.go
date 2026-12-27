package cad

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
)

// This optional table is written only by standalone project saves. A key
// identifies the complete imported archive, not a path or a document name.
// The values contain reconstructed topology and analytic geometry only.
type savedSWGeometry map[string][]byte

const (
	maxSWPacketSize = 8<<20 + 56
	maxSWTableSize  = 32 << 20
	maxSWPackets    = 256
)

// A broken optional transfer must not prevent an otherwise valid native
// project from loading. Never run an external decoder while opening a file.
func (s *savedSWGeometry) UnmarshalJSON(data []byte) error {
	*s = nil
	if len(data) > maxSWTableSize*4/3+65536 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	items := make(savedSWGeometry)
	budget := maxSWTableSize
	for dec.More() {
		key, err := dec.Token()
		digest, ok := key.(string)
		if err != nil || !ok || len(digest) != 64 || items[digest] != nil || len(items) >= maxSWPackets {
			return nil
		}
		var encoded string
		if dec.Decode(&encoded) != nil || len(encoded) > base64.StdEncoding.EncodedLen(min(maxSWPacketSize, budget)) {
			return nil
		}
		v, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(v) > budget || !framedSWGeometry(v) {
			return nil
		}
		items[digest] = v
		budget -= len(v)
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil
	}
	*s = items
	return nil
}

// Bound individual records before the exchange writer allocates a partition.
// This checks framing only. All file-supplied bytes remain untrusted.
func framedSWGeometry(data []byte) bool {
	if len(data) <= 56 || len(data) > maxSWPacketSize {
		return false
	}
	n := binary.LittleEndian.Uint32(data[48:])
	if n < 1 || n > 256 {
		return false
	}
	rest := data[52:]
	for range n {
		if len(rest) < 4 {
			return false
		}
		size := binary.LittleEndian.Uint32(rest)
		if size < 4 || size > uint32(len(rest)-4) {
			return false
		}
		rest = rest[4+size:]
	}
	return len(rest) == 0
}

type storedPart struct {
	*Document
	Geometry savedSWGeometry `json:"solidWorksGeometry,omitempty"`
}

func partForDisk(d *Document) storedPart {
	file := storedPart{Document: d}
	b := d.Imported
	if b != nil && b.retained != nil && b.Format == "sldprt" && len(b.retained.packet) <= len(b.Archive) {
		data := []byte(b.retained.packet)
		if framedSWGeometry(data) {
			file.Geometry = savedSWGeometry{b.SHA256: data}
		}
	}
	return file
}

func (a *AssemblyDoc) geometryForDisk() savedSWGeometry {
	var table savedSWGeometry
	available := maxSWTableSize
	a.importedParts(func(d *Document) bool {
		b := d.Imported
		if b.retained == nil || b.Format != "sldprt" || table[b.SHA256] != nil || len(b.retained.packet) > min(available, len(b.Archive)) {
			return true
		}
		data := []byte(b.retained.packet)
		if framedSWGeometry(data) {
			if table == nil {
				table = savedSWGeometry{}
			}
			table[b.SHA256] = data
			available -= len(data)
		}
		return len(table) < maxSWPackets
	})
	return table
}

// Reuse is provisional until the exchange reader independently reconstructs
// this exact B-Rep AND emits the identical canonical packet. Neither a file's
// digest nor agreement of mass properties can certify a stored packet.
func (table savedSWGeometry) attach(b *ImportedBody) {
	if len(table) == 0 || b == nil || b.Format != "sldprt" || b.Parasolid == nil {
		return
	}
	data := table[b.SHA256]
	if len(data) == 0 || len(data) > len(b.Archive) {
		return
	}
	b.RetainSolidWorksGeometry(string(data))
	if b.retained != nil {
		b.retained.fromFile = true
	}
}

func (a *AssemblyDoc) restoreGeometry(table savedSWGeometry) {
	if len(table) == 0 {
		return
	}
	shared := map[string]*retainedSolid{}
	a.importedParts(func(d *Document) bool {
		b := d.Imported
		if b.Format != "sldprt" || b.Parasolid == nil || table[b.SHA256] == nil {
			return true
		}
		if prior, ok := shared[b.SHA256]; ok {
			b.retained = prior
		} else {
			table.attach(b)
			shared[b.SHA256] = b.retained
		}
		return true
	})
}

// Checkpoints are private. Keep the immutable reference and its provenance
// outside of the JSON used for undo comparisons.
func (a *AssemblyDoc) checkpointGeometry() map[string]*retainedSolid {
	var entries map[string]*retainedSolid
	a.importedParts(func(d *Document) bool {
		if b := d.Imported; b.retained != nil {
			if entries == nil {
				entries = map[string]*retainedSolid{}
			}
			entries[b.SHA256] = b.retained
		}
		return true
	})
	return entries
}

// PendingSolidWorksGeometry is only for a private round trip. No saved
// packet is eligible for SolidWorksGeometry on an export plan.
func (p *ExactPlan) PendingSolidWorksGeometry() string {
	if p != nil && p.retained != nil && p.retained.fromFile && p.unchangedSolidWorksBase() {
		return p.retained.packet
	}
	return ""
}

// ConfirmsSolidWorksGeometry requires a fresh result from the normal offline
// reader. The exact model remains authoritative across changes of worker.
func (p *ExactPlan) ConfirmsSolidWorksGeometry(fresh *ImportedBody) bool {
	if fresh == nil || fresh.retained == nil || fresh.retained.fromFile || fresh.retained.packet == "" || p.PendingSolidWorksGeometry() != fresh.retained.packet {
		return false
	}
	_, raw, err := fresh.ExchangeData()
	return err == nil && len(raw) > 0 && bytes.Equal(p.BRep, raw)
}
