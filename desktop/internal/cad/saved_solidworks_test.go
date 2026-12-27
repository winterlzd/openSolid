package cad

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"
)

func testSWPacket() string {
	p := make([]byte, 64)
	binary.LittleEndian.PutUint32(p[48:], 1)
	binary.LittleEndian.PutUint32(p[52:], 8)
	copy(p[56:], "geometry")
	return string(p)
}

func TestSWSavedGeometry(t *testing.T) {
	b := makeSolidOSM1ImportedBody(t, "box.SLDPRT", 4, 5, 6, []byte("base"))
	b.Format, b.Parasolid = "sldprt", &ParasolidInfo{Configuration: "0"}
	packet := testSWPacket()
	b.RetainSolidWorksGeometry(packet)
	d := NewDocument()
	d.Imported = b
	plan := func(d *Document) *ExactPlan {
		t.Helper()
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Saving is not allowed to change the current revision or confer trust.
	data, err := d.Marshal()
	if err != nil || plan(d).SolidWorksGeometry() != packet {
		t.Fatal(err)
	}
	reopened, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	p := plan(reopened)
	if p.SolidWorksGeometry() != "" || p.PendingSolidWorksGeometry() != packet || p.ConfirmsSolidWorksGeometry(reopened.Imported) || !p.ConfirmsSolidWorksGeometry(b) {
		t.Fatal("document trusted its own packet or lost the fresh result")
	}
	another := *b
	another.RetainSolidWorksGeometry(packet + "other")
	if p.ConfirmsSolidWorksGeometry(&another) {
		t.Fatal("accepted another packet")
	}
	changed := makeSolidOSM1ImportedBody(t, b.Name, 4, 5, 6, []byte("different"))
	changed.Format, changed.Parasolid = b.Format, b.Parasolid
	changed.RetainSolidWorksGeometry(packet)
	if p.ConfirmsSolidWorksGeometry(changed) {
		t.Fatal("accepted a different B-Rep with matching metrics")
	}
	edit := *p
	edit.Steps = []ExactStep{{Kind: exactMirrorAll}}
	if edit.PendingSolidWorksGeometry() != "" || edit.ConfirmsSolidWorksGeometry(b) {
		t.Fatal("candidate survived edit")
	}
	for _, doc := range []*Document{d, reopened} {
		cp, err := doc.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		restore, err := cp.Restore()
		if err != nil || restore.Imported.retained != doc.Imported.retained {
			t.Fatal("lost origin on undo", err)
		}
		var backup bytes.Buffer
		if err = cp.WriteBackup(&backup); err != nil {
			t.Fatal(err)
		}
		disk, err := UnmarshalDocument(backup.Bytes())
		if err != nil || plan(disk).PendingSolidWorksGeometry() != packet || plan(disk).SolidWorksGeometry() != "" {
			t.Fatal("backup", err)
		}
	}
	// Malformed optional data falls back to the current, validated B-Rep.
	for _, bad := range []string{"short", packet[:60], packet + "more", packet[:52] + "\xff\xff\xff\xff" + packet[56:]} {
		damaged := bytes.Replace(data, []byte(base64.StdEncoding.EncodeToString([]byte(packet))), []byte(base64.StdEncoding.EncodeToString([]byte(bad))), 1)
		opened, err := UnmarshalDocument(damaged)
		if bytes.Equal(data, damaged) || err != nil || opened.Imported.retained != nil || !bytes.Equal(p.BRep, plan(opened).BRep) {
			t.Fatal("did not drop invalid framing", err)
		}
	}
	plain, err := json.Marshal(d.forStorage())
	if err != nil {
		t.Fatal(err)
	}
	old, err := UnmarshalDocument(plain)
	if err != nil || old.Imported.retained != nil {
		t.Fatal("legacy document", err)
	}
}

func TestSWSavedGeometryInAssembly(t *testing.T) {
	b := makeSolidOSM1ImportedBody(t, "bolt.SLDPRT", 4, 5, 6, make([]byte, minAssemblyArchiveSavings))
	b.Format, b.Parasolid = "sldprt", &ParasolidInfo{Configuration: "0"}
	packet := testSWPacket()
	b.RetainSolidWorksGeometry(packet)
	a, err := NewImportedAssembly("bolts", []*ImportedBody{b}, []ImportedNode{{Pose: IdentityPose()}, {Pose: IdentityPose()}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := a.Marshal()
	if err != nil || bytes.Count(data, []byte(base64.StdEncoding.EncodeToString([]byte(packet)))) != 1 {
		t.Fatal("duplicate or missing packet", err)
	}
	read := func(data []byte) *AssemblyDoc {
		t.Helper()
		restored, err := UnmarshalAssembly(data)
		if err != nil {
			t.Fatal(err)
		}
		first := restored.Components[0].EmbeddedPart.Imported.retained
		if first == nil || !first.fromFile || first.packet != packet || first != restored.Components[1].EmbeddedPart.Imported.retained {
			t.Fatal("lost stored packet association")
		}
		return restored
	}
	for _, doc := range []*AssemblyDoc{a, read(data)} {
		cp, err := doc.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		restore, err := cp.Restore()
		if err != nil || restore.Components[0].EmbeddedPart.Imported.retained != doc.Components[0].EmbeddedPart.Imported.retained {
			t.Fatal("undo", err)
		}
		var backup bytes.Buffer
		if err = cp.WriteBackup(&backup); err != nil {
			t.Fatal(err)
		}
		read(backup.Bytes())
	}
}
