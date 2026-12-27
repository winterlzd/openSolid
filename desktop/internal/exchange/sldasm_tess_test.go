package exchange

import (
	"fmt"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const splitTestLabel = "moTestSurfIdRep_c,1"

func splitTestFace(descriptor bool) swRecord {
	var p swBuffer
	p.u32(1)
	p.u32(1)
	if descriptor {
		p.u32(1)
		p.Write(make([]byte, 28))
		swPut32(p.Bytes(), 20, 0x200019)
	}
	p.Write(swStripHeader)
	p.u32(1)
	p.u32(3)
	for _, points := range [][]float32{
		{0, 0, 0, .01, 0, 0, 0, .02, 0},
		{0, 0, 1, 0, 0, 1, 0, 0, 1},
	} {
		p.Write(swVectorHeader)
		p.u32(3)
		for _, v := range points {
			p.u32(int(math.Float32bits(v)))
		}
	}
	p.Write(swStripHeader)
	p.u32(1)
	p.u32(12)
	p.u32(0)
	p.text(splitTestLabel)
	p.Write(make([]byte, 26))
	return p.Bytes()
}

func TestSplitDisplayFace(t *testing.T) {
	for _, descriptor := range []bool{false, true} {
		b := splitTestFace(descriptor)
		for i := 0; i <= len(b); i++ {
			m := cad.NewMesh()
			var span swFaceRange
			n := swSplitFace(m, 0, b[:i], 12, splitTestLabel, &span)
			if i < len(b) && n != 0 {
				t.Fatalf("accepted truncated face of %d bytes", i)
			}
			if i == len(b) && (n != len(b) || len(m.Tris) != 1 || len(m.Verts) != 3 || len(span.normals) != 36 || math.Abs(m.Verts[2].Y-20) > 1e-5) {
				t.Fatalf("incorrect face %d/%d", n, len(b))
			}
		}
	}
	for _, off := range []int{0, 4, 8, 12, 16, 22, 24, 28, 32, 36, 40, 52} {
		b := splitTestFace(true)
		b[off] ^= 1
		if swSplitFace(cad.NewMesh(), 0, b, 12, splitTestLabel, &swFaceRange{}) != 0 {
			t.Fatalf("accepted modified descriptor or count at %d", off)
		}
	}
}

// Two independent definitions, each in slot 0 of a different stream.
// The second carries appearance data, a repeated root title and a saved
// exploded translation. No source or appearance path should ever be read.
func splitTestScene(version string) (*swScene, *SolidWorksAssemblyReport, []swDisplayRecord) {
	tree := &swAssemblyTree{
		Version: version,
		Configs: []SolidWorksAssemblyConfig{{ID: "1", Model: "root"}},
		models:  map[string]*swAssemblyModel{"root": {FileID: "root", Name: "Main", Modified: "31"}},
		files:   map[string]*swSourceFile{"root": {Kind: "ASSEMBLY"}},
	}
	scene := &swScene{tree: tree, streams: swContainer{}}
	add := func(key string, b swRecord) {
		scene.streams[key] = func(limit int) swRecord {
			if len(b) > limit {
				return nil
			}
			return b
		}
	}
	add("_DL_VERSION_"+version+"/DLUpdateStamp", swRecord{31, 0, 0, 0, 0, 0})
	report := &SolidWorksAssemblyReport{ConfigurationID: "1", ExplodedActive: true}
	var records []swDisplayRecord
	var dir swBuffer
	dir.u32(2)
	dir.u32(2)
	dir.u32(2)
	for i, key := range []string{"Stud", "Ring"} {
		tree.files[key] = &swSourceFile{Path: "D:\\parts\\" + key + ".sldprt", Created: "37"}
		model := &swAssemblyModel{Name: key, Config: "Default", ConfigID: "7", FileID: key, Modified: "75"}
		pose := cad.IdentityPose()
		item := &SolidWorksOccurrence{Kind: "part", Name: key + "<1>", World: &pose, displayPath: "Main/" + key + "<1>", displayModel: model}
		item.Source.Configuration, item.Source.ConfigurationID = model.Config, model.ConfigID
		report.Instances = append(report.Instances, item)
		var component swBuffer
		component.WriteByte(0)
		if i == 1 {
			model.Name = "Main"
			item.displayOffset = cad.V3(50, 0, 0)
		}
		component.number(item.displayOffset.X / 1000)
		component.number(0)
		component.number(0)
		component.number(1)
		component.Write(make([]byte, 115-32))
		if i == 1 {
			component.u32(0xff)
			component.Write(make([]byte, 8))
			component.text("")
			component.text("")
			component.Write(make([]byte, 92))
			component.text("Brass")
			component.Write(make([]byte, 81))
			component.text("unused.p2m")
			component.Write(make([]byte, 240))
			component.u32(0xffffffff)
			component.u32(0)
			component.u32(0)
		}
		component.text("Default")
		component.u32(0)
		component.u32(75)
		component.u32(37)
		component.text(key)
		component.text(splitTestLabel)
		stream := fmt.Sprintf("000-000-%03d", i+1)
		dir.u32(i + 1)
		dir.text(item.displayPath)
		dir.u32(75)
		dir.Write(make([]byte, 16))
		dir.u32(i + 1)
		dir.u32(0)
		dir.text(stream)
		dir.u32(0)
		for _, n := range []int{1, 12, 0, 15 + i} {
			dir.u32(n)
			component.u32(n)
		}
		records = append(records, swDisplayRecord{item: item, data: component.Bytes()})
		var body swBuffer
		for _, n := range []int{0, i + 1, 0, 1} {
			body.u32(n)
		}
		body.Write(splitTestFace(i == 1))
		add("FaceTessellations/"+stream, body.Bytes())
	}
	add("FaceTessellations/Directory", dir.Bytes())
	return scene, report, records
}

func TestSplitDisplayDirectory(t *testing.T) {
	for _, version := range []string{"16000", "17000", "18000"} {
		scene, report, records := splitTestScene(version)
		if !scene.hasSplitDisplay() {
			t.Fatal(version)
		}
		parts := swSplitDisplay(scene, report, records)
		a, b := parts[records[0].item], parts[records[1].item]
		if a == nil || b == nil || a == b || len(a.mesh.Tris) != 1 || len(b.mesh.Tris) != 1 {
			t.Fatalf("invalid split result for %s", version)
		}
	}
	for _, reason := range []string{"version", "stamp", "stale", "config", "pose", "file", "label", "texture", "modified", "created", "slot", "unexpected", "missing", "trailing", "order", "directory"} {
		t.Run(reason, func(t *testing.T) {
			scene, report, records := splitTestScene("17000")
			tree := scene.tree
			const first = "FaceTessellations/000-000-001"
			const second = "FaceTessellations/000-000-002"
			switch reason {
			case "version":
				tree.Version = "19000"
				if scene.hasSplitDisplay() {
					t.Fatal("accepted unknown layout")
				}
			case "stamp":
				tree.models["root"].Modified = "30"
			case "stale":
				report.Stale = true
			case "config":
				records[1].item.Source.ConfigurationID = "8"
			case "pose":
				records[1].item.displayOffset = cad.Vec3{}
			case "file":
				tree.files["Ring"].Path = "Other.sldprt"
			case "label":
				records[1].item.Name = "Ring2<1>"
			case "texture":
				records[1].data[128] = 1
			case "modified":
				records[0].item.displayModel.Modified = "76"
			case "created":
				tree.files["Stud"].Created = "38"
			case "slot":
				scene.streams.read(second, 1<<20)[0] = 1
			case "unexpected":
				scene.streams.read(second, 1<<20)[4] = 7
			case "missing":
				delete(scene.streams, first)
			case "trailing":
				data := scene.streams.read(first, 1<<20)
				scene.streams[first] = func(int) swRecord { return append(data, 0) }
			case "order":
				records[0], records[1] = records[1], records[0]
			case "directory":
				scene.streams.read("FaceTessellations/Directory", 1<<20)[4] = 3
			}
			if swSplitDisplay(scene, report, records) != nil {
				t.Fatal("accepted inconsistent split display")
			}
		})
	}
}
