package exchange

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The instance tree records assembled coordinates even if the file was
// saved exploded. Never infer an explosion from a stale graphics cache.
// Require the same active view ID in both configuration streams, verify
// the compact translations and then bind them by complete display path.
type swExplosion struct {
	name      string
	original  string
	active    bool
	offsets   []swExplodeMove
	collapsed map[uint32]swExplodedRef
}

type swExplodeMove struct {
	ref   int
	delta cad.Vec3
}

func swExplodeClass(name string) []byte {
	var b swBuffer
	b.u32(0x1ffff)
	b.u16(len(name))
	b.WriteString(name)
	return b.Bytes()
}

func swSavedExplosion(streams swContainer, config string, root *swSourceFile) *swExplosion {
	mgr := streams.read("Contents/CMgr", 4<<20)
	tag := swExplodeClass("moExplId_c")
	at := bytes.Index(mgr, tag)
	if at < 0 {
		return nil
	}
	key := mgr[at+len(tag):]
	name, n := swUnicode(key)
	if n == 0 || n+4 > len(key) || !validSWLabel(name) || key.long(n) == 0 {
		return nil
	}
	cfg := streams.read("Contents/Config-"+config, 16<<20)
	end := bytes.LastIndex(cfg, tag)
	active := end >= 0
	if active {
		if !bytes.HasPrefix(cfg[end+len(tag):], key[:n+4]) {
			return nil
		}
	} else {
		// The null pointer before the timings block records the collapsed
		// state. CManager still identifies the last selected explode feature.
		end = bytes.LastIndex(cfg, swExplodeClass("moAssemblyTimings_c"))
		if end < 20 || cfg.word(end-20) != 0 {
			return nil
		}
	}
	start := bytes.Index(cfg[:end], swExplodeClass("moExplViewManager_c"))
	if start < 0 {
		return nil
	}
	list := cfg[start:end]
	// The active exploder is a named feature. Other exploded views may
	// precede it, or reuse the MFC classes declared by the first one.
	if !bytes.Contains(list, swExplodeClass("moAsmExploder_c")) || !bytes.Contains(list, swExplodeClass("moCompXform_c")) {
		return nil
	}
	var feature swBuffer
	feature.Write(key[:n])
	feature.number(2)
	feature.Write(key[n : n+4])
	i := bytes.Index(list, feature.Bytes())
	if i < 0 || bytes.Count(list, feature.Bytes()) != 1 {
		return nil
	}
	// For this feature layout the component transform table follows the
	// standard feature metadata. Reject other layouts as a unit.
	const table = 157
	if i+n+table+4 > len(list) {
		return nil
	}
	offsets := swExplodeOffsets(list[i+n+table:])
	view := &swExplosion{name: name, active: active, offsets: offsets}
	view.original = swInitialAssemblyName(cfg, streams.read("SwDocContentMgr/SwDocContentMgrInfo", 2<<20), root)
	if !active && len(offsets) != 0 {
		view.collapsed = swCollapsedOffsets(cfg[:start], offsets)
	}
	return view
}

// Compact MFC records use a class declaration on first use and a tagged
// type index on subsequent uses. An untagged pointer in the chain refers
// to an earlier reference chain. No raw pointer is ever dereferenced.
func swExplodeOffsets(b swRecord) []swExplodeMove {
	if len(b) < 4 || b.word(0) < 0x8001 || b.word(0) == 0xffff {
		return nil
	}
	count := b.word(2)
	if count < 1 || count > 4096 || count > len(b)/46 {
		return nil
	}
	b = b[4:]
	var tags [4]int
	class := func(i int, name string) bool {
		if len(b) < 2 {
			return false
		}
		v := b.word(0)
		if v == 0xffff {
			if tags[i] != 0 || !b.definesClass(name) {
				return false
			}
			tags[i] = -1
			b = b[6+len(name):]
		} else {
			if v <= 0x8000 || tags[i] > 0 && v != tags[i] {
				return false
			}
			tags[i] = v
			b = b[2:]
		}
		return true
	}
	deltas := make([]swExplodeMove, 0, count)
	for i := 0; i < count; i++ {
		if !class(0, "moCompXform_c") || len(b) < 34 || b[0] != 0 || b.real(25) != 1 || b[33] != 0 {
			return nil
		}
		v := cad.V3(b.real(1), b.real(9), b.real(17)).Scale(1000)
		if !swCoordinate(v.X) || !swCoordinate(v.Y) || !swCoordinate(v.Z) {
			return nil
		}
		ref := 0
		b = b[34:]
		if !class(1, "moChainComponent_c") || len(b) < 4 || b.word(0) != 2 {
			return nil
		}
		b = b[2:]
		if b.word(0) < 0x8000 {
			if b.word(0) == 0 {
				return nil
			}
			b = b[2:]
		} else {
			if !class(2, "moReferenceChain_c") || len(b) < 2 || b.word(0) != 0 {
				return nil
			}
			b = b[2:]
			if !class(3, "moExtFeatureList_c") || len(b) < 18 || b.long(0) != 1 || b.word(4) == 0 ||
				b.word(4) >= 0x8000 || b.long(10) != 0xfffeff || b.long(14) != 0xffffffff {
				return nil
			}
			ref = b.word(4)
			b = b[18:]
		}
		if len(b) < 4 {
			return nil
		}
		deltas = append(deltas, swExplodeMove{ref, v})
		b = b[4:]
	}
	return deltas
}

// A collapsed assembly has no displaced graphics to corroborate the
// table. Bind it only through checked external feature references. In
// this layout a reference creates a name and an external feature. The
// first one also declares the external feature class.
type swExplodedRef struct {
	name   string
	offset cad.Vec3
}

func swCollapsedOffsets(cfg swRecord, moves []swExplodeMove) map[uint32]swExplodedRef {
	end := bytes.Index(cfg, swExplodeClass("moVisualProperties_c"))
	if end < 0 {
		return nil
	}
	b := cfg[:end]
	byObject := make(map[int]cad.Vec3, len(moves))
	for _, m := range moves {
		if _, ok := byObject[m.ref]; m.ref == 0 || ok {
			return nil
		}
		byObject[m.ref] = m.delta
	}
	refs := map[uint32]swExplodedRef{}
	var handle int
	marker := []byte{0xff, 0xfe, 0xff}
	for off := 6; off < len(b); {
		i := bytes.Index(b[off:], marker)
		if i < 0 {
			break
		}
		j := off + i
		off = j + 3
		if b.word(j-2) <= 0x8000 || b.word(j-2) == 0xffff {
			continue
		}
		name, n := swUnicode(b[j:])
		after := j + n
		if n == 0 || after+10 > len(b) || b.long(after+2) != 0xffffffff || b.long(after+6) != 0 {
			continue
		}
		tag := b.word(j-2) - 0x8000
		obj := b.word(after)
		if obj == 0 || obj >= 0x8000 {
			continue
		}
		if handle == 0 {
			handle = tag
		}
		if tag != handle {
			return nil
		}
		if obj+4 == tag {
			obj++
		}
		obj += 2
		delta, ok := byObject[obj]
		if !ok {
			continue
		}
		id := b.long(j - 6)
		if _, duplicate := refs[id]; duplicate || id == 0 || !validSWLabel(name) {
			return nil
		}
		refs[id] = swExplodedRef{name, delta}
		delete(byObject, obj)
	}
	if len(byObject) != 0 {
		return nil
	}
	return refs
}

// Only pure translations of complete top-level components can be
// represented by an openSolid explode step. The native table is unordered.
// Match repeated offsets once each and verify every nested rigid child.
func (x *swExplosion) match(report *SolidWorksAssemblyReport, records []swDisplayRecord) map[*cad.SolidWorksInstance]cad.Vec3 {
	if x == nil || len(x.offsets) == 0 || report.Stale || report.Flexible || (!x.active && len(x.collapsed) != len(x.offsets)) {
		return nil
	}
	frames := swDisplayFrames(records)
	unmatched := append([]swExplodeMove(nil), x.offsets...)
	bound := 0
	steps := make(map[*cad.SolidWorksInstance]cad.Vec3)
	byID := make(map[string]cad.Vec3)
	for _, item := range report.Instances {
		if item.Status == "suppressed" {
			continue
		}
		frame := frames[item]
		if frame == nil || item.World == nil {
			return nil
		}
		if !x.active {
			if !sameSWFrame(*item.World, *frame) {
				return nil
			}
			if item.Parent != "" {
				continue
			}
			id, err := strconv.ParseUint(item.Source.InstanceID, 10, 32)
			if err != nil {
				return nil
			}
			if move, ok := x.collapsed[uint32(id)]; ok {
				label, _, _ := strings.Cut(item.displayPath, "@")
				if move.name != label {
					return nil
				}
				bound++
				if move.offset.Len() > 1e-7 {
					steps[&item.Source] = move.offset
				}
			}
			continue
		}
		delta := frame.Pos.Sub(item.World.Pos)
		if item.Parent != "" {
			inherited, ok := byID[item.Parent]
			if !ok || delta.Dist(inherited) > 1e-7 {
				return nil
			}
			delta = inherited
		} else if delta.Len() > 1e-7 {
			idx := -1
			for i, v := range unmatched {
				if v.delta.Dist(delta) <= 1e-7 {
					idx = i
					break
				}
			}
			if idx < 0 {
				return nil
			}
			delta = unmatched[idx].delta
			unmatched[idx] = unmatched[len(unmatched)-1]
			unmatched = unmatched[:len(unmatched)-1]
			steps[&item.Source] = delta
		} else {
			delta = cad.Vec3{}
		}
		placed := *item.World
		placed.Pos = placed.Pos.Add(delta)
		if !sameSWFrame(placed, *frame) {
			return nil
		}
		byID[item.ID] = delta
	}
	if x.active && len(unmatched) != 0 || !x.active && bound != len(x.collapsed) || len(steps) == 0 {
		return nil
	}
	return steps
}

func (x *swExplosion) attach(doc *cad.AssemblyDoc, steps map[*cad.SolidWorksInstance]cad.Vec3) bool {
	if x == nil || len(steps) == 0 {
		return false
	}
	var view cad.ExplodedView
	for _, c := range doc.Components {
		if delta, ok := steps[c.SolidWorks]; ok && !c.Suppressed {
			view.Steps = append(view.Steps, cad.ExplodeStep{Name: c.Name, ComponentIDs: []string{c.ID}, Direction: delta.Unit(), Distance: delta.Len()})
		}
	}
	if len(view.Steps) != len(steps) {
		return false
	}
	view.ID, view.Name = doc.NewID("exp"), x.name
	for i := range view.Steps {
		view.Steps[i].ID = doc.NewID("es")
	}
	doc.ExplodedViews = append(doc.ExplodedViews, &view)
	doc.ActiveExplodeID = view.ID
	if x.active {
		doc.SavedExplodeFactor = 1
	}
	return true
}

// A display cache saved before the first Save As can use
// "Assem1" while the XML instance graph already names the new file.
// Accept an alias only for the same document creation stamp and the
// same stored node name. The recorded path is never opened.
func swInitialAssemblyName(cfg, catalog swRecord, root *swSourceFile) string {
	if root == nil || root.Created == "" || root.Created == "0" ||
		len(cfg) < 48 || !cfg.definesClass("moAssembly_c") || !cfg[30:].definesClass("moNodeName_c") ||
		len(catalog) < 28 || !catalog.definesClass("moBCModeInfo_c") || catalog.long(20) != 0xfffeff ||
		strconv.FormatUint(uint64(catalog.long(24)), 10) != root.Created {
		return ""
	}
	name, n := swUnicode(cfg[48:])
	original, _ := swUnicode(catalog[28:])
	if n == 0 || !validSWLabel(name) || name != original || strings.ContainsAny(name, "@/\\\uFFFD") {
		return ""
	}
	return name
}
