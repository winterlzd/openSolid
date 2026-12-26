package exchange

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strconv"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

//go:embed swlayouts/part.zip
var partLayoutData string

var partLayout = loadSWLayout(partLayoutData)

const swBodyLimit = 256

func swImportedName(index int) string { return "Imported" + strconv.Itoa(index+1) }

// Consume the private STEP worker protocol one solid at a time. LocalBodies
// stores separate Parasolid transmit files, one per moBaseBody feature.
// Config-0-Partition remains the initial world for feature regeneration.
func swLocalBodies(ctx context.Context, r io.Reader) ([]byte, int, error) {
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil || count == 0 || count > swBodyLimit {
		return nil, 0, fmt.Errorf("SLDPRT 实体数量无效")
	}
	var out swBuffer
	out.u32(int(count))
	remaining := partLimit - 52
	for i := range int(count) {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		var size uint32
		if err := binary.Read(r, binary.LittleEndian, &size); err != nil || size < 4 || int64(size)+4 > int64(remaining) {
			return nil, 0, fmt.Errorf("SLDPRT 实体 %d 长度无效", i+1)
		}
		remaining -= int(size) + 4
		raw := make([]byte, size)
		if _, err := io.ReadFull(r, raw); err != nil {
			return nil, 0, fmt.Errorf("SLDPRT 实体 %d 不完整：%w", i+1, err)
		}
		data, err := swPartition(ctx, raw)
		if err != nil {
			return nil, 0, err
		}
		out.text(swImportedName(i))
		out.u32(0)
		out.u32(1)
		out.u32(0)
		out.WriteByte(0)
		out.u32(len(data) + 1)
		out.WriteByte(0)
		if out.Len()+len(data) > partLimit {
			return nil, 0, fmt.Errorf("SLDPRT 实体数据超过 128 MiB")
		}
		out.Write(data)
	}
	if _, err := io.ReadFull(r, make([]byte, 1)); err != io.EOF {
		return nil, 0, fmt.Errorf("SLDPRT 实体列表包含多余数据")
	}
	return out.Bytes(), int(count), nil
}

func (a *swArchive) importedFeatures(ctx context.Context, count int, local []byte, style cad.ProductStyle, box swBounds, report Report, hidden []uint32) error {
	l, err := partLayout()
	if err != nil {
		return err
	}
	if err := a.addDefaults(ctx, l.modelView(box)); err != nil {
		return err
	}
	header := l.partHeader(count)
	box.put(header[len(header)-160:])
	model := l.partModel(count, style.Density, hidden)
	box.put(model[2230:])
	manager := l.partManager(count, hidden)
	swMassCache(manager, report, style.Density)
	for _, entry := range []struct {
		name string
		raw  []byte
	}{
		{"Header2", header},
		{"Contents/Config-0-ModelHeader", header},
		{"Contents/CMgr", manager},
		{"Contents/Config-0", model},
		{"Contents/Config-0-ResolvedFeatures", l.partFeatures(count)},
		{"Config-0-FeatureBodies/LocalBodies", local},
	} {
		if err := a.addContext(ctx, entry.name, entry.raw); err != nil {
			return err
		}
	}
	return nil
}

// The first 29 log records describe document defaults (planes, origin,
// folders and lights). Each imported body contributes a log and two stamps.
func (l swLayout) partHeader(count int) []byte {
	var h swBuffer
	h.Write(l["@/header"])
	binary.LittleEndian.PutUint16(h.Bytes()[87:], uint16(29+count))
	for i := range count {
		h.Write(l["@/log"])
		h.u32(30 + i)
		h.text(swImportedName(i))
	}
	tail := bytes.Clone(l["@/headerEnd"])
	swPut32(tail, 4, 30+count)
	swShiftRefs(tail, 3*(count-11), 60)
	h.Write(tail)
	return h.Bytes()
}

// Link feature IDs (30...) to the same atom IDs (101...) in all lists.
// The saved order in the last list is newest first.
func (l swLayout) partManager(count int, hidden []uint32) []byte {
	var m swBuffer
	m.Write(l["@/manager"])
	swPut32(m.Bytes(), 1226, count)
	m.u32(count)
	for i := range count {
		m.u32(101 + i)
		m.u32(0)
	}
	m.Write(make([]byte, 40))
	m.u32(count)
	for i := range count {
		m.u32(101 + i)
		if i == 0 {
			m.Write(l["@/link"])
		} else {
			m.u16(0x8009)
		}
		m.u32(101 + i)
		m.u16(1)
		m.u32(30 + i)
		m.Write(make([]byte, 18))
	}
	endLinks := l["@/linkEnd"]
	m.Write(endLinks[:100])
	m.u32(len(hidden))
	relocate := count - 11
	if len(hidden) > 0 {
		m.Write(swHiddenBodies(count, hidden))
		// Two classes and a pair of objects per hidden solid.
		relocate += 2 + 2*len(hidden)
	}
	m.Write(endLinks[104:])
	m.u32(count)
	for i := count - 1; i >= 0; i-- {
		m.u32(101 + i)
		m.u32(0)
	}
	ext := bytes.Clone(l["@/ext"])
	swShiftRefs(ext, relocate, 84)
	m.Write(ext)
	m.u32(count)
	for i := range count {
		m.u32(30 + i)
		m.Write(l["@/stamp"])
	}
	end := bytes.Clone(l["@/managerEnd"])
	swShiftRefs(end, relocate, 20)
	m.Write(end)
	return m.Bytes()
}

// The active display state lives in the configuration manager. A hidden
// imported body needs a solid reference and a unit component, keyed by
// atom and creating feature. No face reference or selection is required.
func swHiddenBodies(count int, hidden []uint32) []byte {
	var b swBuffer
	class := func(name string) {
		b.u16(0xffff)
		b.u16(1)
		b.u16(len(name))
		b.WriteString(name)
	}
	for i, ordinal := range hidden {
		if i == 0 {
			class("moCompSolidBody_c")
			class("moUnitComponent_c")
		} else {
			b.u16(0x800a + count)
			b.u16(0x800c + count)
		}
		atom := 100 + int(ordinal)
		b.Write(make([]byte, 7))
		b.u32(atom)
		b.u32(atom)
		b.Write(make([]byte, 28))
		for range 4 {
			b.u32(-1)
		}
		b.Write(make([]byte, 20))
		b.u32(17000)
		b.u16(0)
		b.u32(0)
		b.u32(29 + int(ordinal))
		b.u32(0)
		b.u32(0)
		b.u32(1) // hidden
		b.u16(0)
	}
	return b.Bytes()
}

// Recognize only this writer's imported-feature layout. Generic display
// states can reference faces and nested features, not just body ordinals.
// Never apply their numeric IDs to an unrelated solid sequence.
func swImportedVisibility(manager []byte, count int) []uint32 {
	if count < 1 || count > swBodyLimit {
		return nil
	}
	l, err := partLayout()
	if err != nil || len(manager) < len(l["@/manager"]) || !bytes.Equal(manager[:964], l["@/manager"][:964]) {
		return nil
	}
	p := bytes.Index(manager, l["@/linkEnd"][:100])
	if p < 0 || p+104 > len(manager) {
		return nil
	}
	n := binary.LittleEndian.Uint32(manager[p+100:])
	if n == 0 || n > uint32(count) {
		return nil
	}
	var hidden []uint32
	// The first record declares two classes, later records use two
	// references instead. The two atom IDs follow the 7-byte unit header.
	p += 104
	for i := uint32(0); i < n; i++ {
		if i == 0 {
			p += 46
		} else {
			p += 4
		}
		if p+107 > len(manager) {
			return nil
		}
		id := binary.LittleEndian.Uint32(manager[p+7:]) - 100
		if id == 0 || id > uint32(count) || i > 0 && id <= hidden[i-1] {
			return nil
		}
		hidden = append(hidden, id)
		p += 107
	}
	// The per-document mass cache is the only variable preceding field.
	if !bytes.Equal(manager[1212:], l.partManager(count, hidden)[1212:]) {
		return nil
	}
	return hidden
}

func (l swLayout) partModel(count int, density float64, hidden []uint32) []byte {
	var b swBuffer
	b.Write(l["@/config"])
	b.u32(count)
	for i := range count {
		b.u32(30 + i)
		b.Write(l["@/visual"])
	}
	model := bytes.Clone(l["@/model"])
	// The density parameter precedes uoModelData and is always in SI units.
	if cad.ValidSourceDensity(density) {
		binary.LittleEndian.PutUint64(model[314:], math.Float64bits(density))
	}
	swPut32(b.Bytes(), 14, b.Len()+358)
	b.Write(model)
	b.u32(100 + count)
	b.u32(count)
	for i := count - 1; i >= 0; i-- {
		if i == count-1 {
			b.Write(l["@/atomClass"])
		} else {
			b.u16(0x8038 + count)
		}
		atom := bytes.Clone(l["@/atom"])
		swPut32(atom, 34, 101+i)
		swPut32(atom, 42, 30+i)
		swPut32(atom, 46, 30+i)
		if n := len(hidden); n > 0 && hidden[n-1] == uint32(i+1) {
			swPut32(atom, 58, 1)
			hidden = hidden[:n-1]
		}
		swPut32(atom, 70, 200+i)
		swPut32(atom, 78, 200+i)
		b.Write(atom)
	}
	// Each visual property and atom occupies one object ID. Relocate
	// references to lights, saved views, and the persistent mark table.
	end := bytes.Clone(l["@/configEnd"])
	swShiftRefs(end, 2*(count-11), 18061, 18382, 19004, 19144, 19354, 19564, 19776, 19984, 20198, 20418, 20638, 21094, 21104, 21223)
	b.Write(end)
	return b.Bytes()
}

func (l swLayout) partFeatures(count int) []byte {
	var f swBuffer
	f.Write(l["@/features"])
	delta := 2 * (count - 11)
	swShiftRefs(f.Bytes(), delta, 0, 1495, 1690, 1724, 2315, 3483, 3806, 4049, 4376, 5127, 5301)
	binary.LittleEndian.PutUint16(f.Bytes()[4:], uint16(17+count))
	for i := range count {
		if i == 0 {
			f.Write(l["@/bodyClass"])
		} else {
			f.u16(0x80bf + delta)
			f.u16(0x8004)
		}
		name := swImportedName(i)
		f.text(name)
		body := bytes.Clone(l["@/body"])
		swPut32(body, 8, 30+i)
		swPut32(body, 24, 48+i)
		swPut32(body, 40, 104+i)
		swPut32(body, 159, 0x38+2*count-i) // moAtom objects in reverse order
		swPut32(body, 171, 101+i)
		swShiftRefs(body, delta, 213)
		swPut32(body, 215, 5+2*i)
		f.Write(body)
		f.text(name)
		f.u32(0)
	}
	f.u32(0)
	return f.Bytes()
}

// SOLIDWORKS can take an embedded component's center and inertia from the
// configuration manager before it evaluates the body. Use OCCT's moments
// in this material, converted from mm and kg mm² to metres and kg m².
func swMassCache(manager []byte, report Report, density float64) {
	if report.Model.Solids == 0 {
		// A surface part has area but no volume, weight or inertia.
		clear(manager[964:1060])
		clear(manager[1116:1212])
		binary.LittleEndian.PutUint64(manager[996:], math.Float64bits(report.Model.SurfaceArea*1e-6))
		for i := range 3 {
			binary.LittleEndian.PutUint64(manager[1140+32*i:], math.Float64bits(1))
		}
		return
	}
	m := report.MassProperties
	mass := report.Model.Volume * density * 1e-9
	scale := 1e-6 * mass / m.Mass
	var data swBuffer
	center := m.CenterOfMass
	for _, f := range []float64{center.X * 1e-3, center.Y * 1e-3, center.Z * 1e-3, report.Model.Volume * 1e-9, report.Model.Area * 1e-6, mass} {
		data.number(f)
	}
	t := m.InertiaCOM
	for _, f := range []float64{t.Ixx, t.Iyy, t.Izz, -t.Ixy, -t.Ixz, -t.Iyz} {
		data.number(f * scale)
	}
	copy(manager[964:1060], data.Bytes())
	data.Reset()
	values, axes := t.PrincipalAxes()
	for i := 2; i >= 0; i-- {
		data.number(values[i] * scale)
	}
	for i := 2; i >= 0; i-- {
		data.number(axes[i].X)
		data.number(axes[i].Y)
		data.number(axes[i].Z)
	}
	copy(manager[1116:1212], data.Bytes())
}
