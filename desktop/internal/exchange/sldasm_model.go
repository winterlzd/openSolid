package exchange

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"strconv"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

//go:embed swlayouts/assembly.zip
var assemblyLayoutData string

var assemblyLayout = loadSWLayout(assemblyLayoutData)

// Each parent owns its embedded documents. A second placement of a child
// references the same header entry and virtual stream, with its own pose.
type swVirtual struct {
	name     string
	group    bool
	empty    bool
	box      swBounds
	data     []byte
	revision swRevision
}

// References to a virtual file must agree with the file itself. A stale
// creation ID, model update or configuration revision makes OpenDoc6
// request a rebuild even when all components and transforms are valid.
type swRevision struct {
	created, updated, saved, config, modified []byte
}

func (l swLayout) revision(assembly bool) swRevision {
	h, cfg := l["@/headerEnd"], l["Contents/CMgrHdr2"]
	pos := len(h) - 180
	if assembly {
		pos = len(h) - 174
	}
	return swRevision{
		created:  l["ModelStamps"][:4],
		updated:  cfg[75:79],
		saved:    cfg[129:133],
		config:   cfg[121:125],
		modified: h[pos : pos+4],
	}
}

type swPlacement struct {
	child, number, id int
	label             string
	pose              cad.Pose
	hidden, excluded  bool
}

type swGroup struct {
	swVirtual
	label string
	docs  []*swVirtual
	refs  []swPlacement
}

func (g *swGroup) title(i int) string { return g.docs[i].name + "^" + g.name }

func (g *swGroup) instance(r swPlacement) string {
	return g.title(r.child) + "-" + strconv.Itoa(r.number)
}

func (g *swGroup) addModel(ctx context.Context, a *swArchive) error {
	l, err := assemblyLayout()
	if err != nil {
		return err
	}
	if (len(g.docs) == 0) != (len(g.refs) == 0) || !g.box.valid() {
		return fmt.Errorf("装配 %s 没有可用的实例", g.label)
	}
	if err := a.addDefaults(ctx, l.modelView(g.box)); err != nil {
		return err
	}
	// MFC class and object references persist across the configuration,
	// resolved folders and mates streams. Each distinct document takes one
	// slot in the external object table, each occurrence takes four.
	files := len(g.docs) - 14
	objects := files + 4*(len(g.refs)-6)
	if len(g.refs) == 0 {
		// The first instance would declare three classes and the
		// two shared strings for the owning assembly.
		objects -= 5
	}
	part, err := partLayout()
	if err != nil {
		return err
	}
	for _, doc := range g.docs {
		if doc.group {
			doc.revision = l.revision(true)
		} else {
			doc.revision = part.revision(false)
		}
	}
	h := g.header(l)
	r := bytes.Clone(l["@/resolved"])
	swShiftRefs(r, files, 30, 227, 433, 634, 847, 1045, 1264, 1470, 1554, 1723, 2126, 2316, 2509, 3032, 3598, 4196, 5113)
	swShiftRefs(r, objects, 0, 1721, 1916, 1950, 2099, 3030, 3353, 3596, 3923, 4674, 4848, 4935)
	mates := bytes.Clone(l["@/mates"])
	swShiftRefs(mates, objects, 0)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"Header2", h},
		{"Contents/Config-0-ModelHeader", h},
		{"Contents/CMgr", g.manager(l)},
		{"Contents/Config-0", g.placements(l, files, objects)},
		{"Contents/Config-0-ResolvedFeatures", r},
		{"Contents/Config-0-MatesList", mates},
	} {
		if err := a.addContext(ctx, entry.name, entry.data); err != nil {
			return err
		}
	}
	return nil
}

func (g *swGroup) header(l swLayout) []byte {
	var h swBuffer
	n := len(g.refs)
	h.Write(l["@/header"])
	swShiftRefs(h.Bytes(), n-6, 87)
	for i, r := range g.refs {
		h.Write(l["@/log"])
		h.u32(24 + i)
		h.text(g.instance(r))
	}
	ext := bytes.Clone(l["@/external"])
	swPut32(ext, 4, 24+n)
	h.Write(ext)
	h.u16(len(g.docs))
	// Every log above contributed an object and two stamps.
	objectClass := 0x8050 + 3*(n-6)
	stringClass := objectClass + 2
	for i, doc := range g.docs {
		if i == 0 {
			h.Write(l["@/extClass"])
		} else {
			h.u16(objectClass)
			h.u16(stringClass)
		}
		suffix := ".SLDPRT"
		attr := bytes.Clone(l["@/extFile"])
		if doc.group {
			suffix = ".SLDASM"
			attr[0] = 3
		}
		h.text(g.title(i) + suffix)
		h.u16(stringClass)
		h.text(g.title(i))
		copy(attr[3:], doc.revision.created)
		copy(attr[21:], doc.revision.saved)
		h.Write(attr)
		h.u32(i)
		h.Write(l["@/extEnd"])
	}
	h.u32(105)
	if len(g.docs) == 0 {
		// With no child documents the self-reference is the first
		// external record and must declare both handle classes.
		h.Write(l["@/extClass"])
	} else {
		h.u16(objectClass)
		h.u16(stringClass)
	}
	h.text(g.name + ".SLDASM")
	h.u16(stringClass)
	h.text(g.name)
	h.Write(l["@/headerEnd"])
	g.box.put(h.Bytes()[h.Len()-156:])
	return h.Bytes()
}

func (g *swGroup) placements(l swLayout, files, objects int) []byte {
	var b swBuffer
	b.Write(l["@/config"])
	b.text(g.name)
	if len(g.refs) == 0 {
		// No list header or element count precedes the null terminator.
		b.Write(l["@/node"][:20])
	} else {
		b.Write(l["@/node"])
		b.u16(len(g.refs))
	}
	for i, r := range g.refs {
		if i == 0 {
			b.Write(l["@/reference"])
		} else {
			b.u16(0x8014 + files)
		}
		b.u16(0x8012 + files)
		name := g.instance(r)
		b.text(name)
		attrs := bytes.Clone(l["@/placement"])
		swPut32(attrs, 8, 24+i)
		b.Write(attrs)
		// Rotation columns precede the translation and uniform scale.
		// Always write the matrix, including for a pure translation.
		b.WriteByte(1)
		matrix := r.pose.ToMat4().M
		for _, j := range [...]int{0, 1, 2, 4, 5, 6, 8, 9, 10} {
			b.number(matrix[j])
		}
		for _, v := range matrix[12:15] {
			b.number(v * .001)
		}
		b.Write(l["@/scale"])
		var bounds [80]byte
		g.docs[r.child].box.put(bounds[:])
		b.Write(bounds[:])
		attrs = bytes.Clone(l["@/attributes"])
		stamp := g.docs[r.child].revision
		swPut32(attrs, 0, 4+r.child)
		copy(attrs[6:], stamp.updated)
		copy(attrs[88:], stamp.modified)
		swShiftRefs(attrs, i, 58)
		b.Write(attrs)
		if i == 0 {
			b.Write(l["@/featureClass"])
			b.text(g.name + ".SLDASM")
			b.u16(0x8019 + files)
			b.text(g.name)
		} else {
			b.u16(0x8017 + files)
			b.u16(0x1a + files)
			b.u16(0x1b + files)
		}
		b.Write(l["@/feature"])
		b.u32(24 + i)
		b.u16(0x8019 + files)
		b.text(name)
		obj := 21 + files + 4*i
		if i > 0 {
			obj += 4
		} // first reference declared the shared classes
		b.u16(obj)
		refEnd := l["@/refEnd"]
		b.Write(refEnd[:32])
		b.Write(stamp.config)
		b.Write(refEnd[36:])
	}
	b.u32(0)
	swPut32(b.Bytes(), 18, b.Len()+1978)
	tail := bytes.Clone(l["@/configEnd"])
	g.box.put(tail[1835:])
	g.box.put(tail[1916:])
	swShiftRefs(tail, files, 19041, 19147, 19440, 19761, 20082)
	swShiftRefs(tail, objects, 3255, 4189, 4683, 5185, 5683, 6193, 6727, 7677, 19759, 20080, 20702, 20842, 21052, 21262, 21474, 21682, 21896, 22116, 22336, 22768, 22778, 22850)
	b.Write(tail)
	return b.Bytes()
}

func (g *swGroup) manager(l swLayout) []byte {
	var m swBuffer
	m.Write(l["@/manager"])
	m.u32(1 + len(g.refs))
	m.Write(l["@/objects"])
	for i := len(g.refs) - 1; i >= 0; i-- {
		r := g.refs[i]
		at := m.Len()
		first := i == len(g.refs)-1
		if first {
			m.Write(l["@/chain"])
			m.text(g.name + ".SLDASM")
			m.u16(0x8017)
			m.text(g.name)
			m.Write(l["@/feature"])
		} else {
			m.Write(l["@/next"])
		}
		// These are per-occurrence display and BOM settings. SOLIDWORKS
		// reads the manager record even when the XML index is present.
		if r.hidden {
			swPut32(m.Bytes(), at+4, 1)
			swPut32(m.Bytes(), at+12, 0)
		}
		if r.excluded {
			swPut32(m.Bytes(), at+16, 1)
		}
		m.u32(24 + i)
		m.u16(0x8017)
		m.text(g.instance(r))
		if first {
			m.Write(l["@/link"])
		} else {
			m.Write(l["@/nextLink"])
		}
	}
	end := bytes.Clone(l["@/managerEnd"])
	if len(g.refs) == 0 {
		// suObList follows the root configuration object and its name.
		swShiftRefs(end, 13-71, 80)
	} else {
		swShiftRefs(end, 8*(len(g.refs)-6), 80)
	}
	m.Write(end)
	return m.Bytes()
}
