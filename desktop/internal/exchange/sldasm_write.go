package exchange

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (f swFlag) MarshalXMLAttr(name xml.Name) (xml.Attr, error) {
	value := "NO"
	if f {
		value = "YES"
	}
	return xml.Attr{Name: name, Value: value}, nil
}

func swOccurrenceName(name string) (string, string) {
	if k := strings.LastIndexByte(name, '<'); k > 0 && strings.HasSuffix(name, ">") && swConfigID(name[k+1:len(name)-1]) {
		return name[:k], name[k+1 : len(name)-1]
	}
	return name, ""
}

func swTransform(p cad.Pose) string {
	var fields [16]string
	for i, v := range p.ToMat4().M {
		if i >= 12 && i < 15 {
			v /= 1000
		}
		fields[i] = strconv.FormatFloat(v, 'g', -1, 64)
	}
	return strings.Join(fields[:], " ")
}

// The physical plan has world poses for leaves and local poses for groups.
// Preserve the hierarchy and convert each leaf to its parent's frame once.
func swInstanceTree(p *cad.ExactAssemblyPlan) ([]byte, error) {
	const config = "Default"
	t := swAssemblyTree{Configs: []SolidWorksAssemblyConfig{{ID: "0", Name: config, Recent: true, Model: "0"}}}
	model := func(kind, name, path string) {
		id := strconv.Itoa(len(t.Models))
		t.Files = append(t.Files, swSourceFile{ID: id, Kind: kind, Path: path})
		t.Models = append(t.Models, swAssemblyModel{ID: id, FileID: id, Name: name, Config: config, ConfigID: "0"})
	}
	world := make([]cad.Pose, len(p.Groups))
	for i, g := range p.Groups {
		model("ASSEMBLY", g.Name, fmt.Sprintf("Assembly%d.SLDASM", i))
		world[i] = g.Pose
		if i > 0 {
			world[i] = world[g.Parent].Mul(g.Pose)
		}
	}
	for i, name := range p.PartNames {
		model("PART", name, fmt.Sprintf("Part%d^Assembly0.SLDPRT", i))
	}
	add := func(parent, target, id int, name string, pose cad.Pose, hidden, excluded bool) {
		m := &t.Models[parent]
		base, number := swOccurrenceName(name)
		m.Refs = append(m.Refs, swOccurrence{Name: base, Number: number, ID: strconv.Itoa(id), Ref: strconv.Itoa(target),
			Config: config, ConfigID: "0", Transform: swTransform(pose), Virtual: true, Hidden: swFlag(hidden), Exclude: swFlag(excluded)})
	}
	// Insert each group at its first occurrence, preserving mixed child order.
	seen := make([]bool, len(p.Groups))
	for i, instance := range p.Instances {
		for k := instance.Group; k != 0 && !seen[k]; k = p.Groups[k].Parent {
			g := p.Groups[k]
			add(g.Parent, k, len(p.Instances)+k, g.Name, g.Pose, g.Hidden, g.ExcludeFromBOM)
			seen[k] = true
		}
		add(instance.Group, len(p.Groups)+instance.Part, i+1, instance.Name, world[instance.Group].Inverse().Mul(instance.Pose), instance.Hidden, instance.ExcludeFromBOM)
	}
	data, err := xml.Marshal(struct {
		XMLName xml.Name `xml:"http://www.solidworks.com/sw2003/schema swSolidWorks"`
		*swAssemblyTree
	}{swAssemblyTree: &t})
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), data...), nil
}

func writeSWAssembly(ctx context.Context, path string, plan *cad.ExactAssemblyPlan) error {
	var a swArchive
	x, err := swInstanceTree(plan)
	if err != nil {
		return err
	}
	if err = a.add("swXmlContents/COMPINSTANCETREE", x); err != nil {
		return err
	}
	var directory, tess bytes.Buffer
	for _, inst := range plan.Instances {
		name, number := swOccurrenceName(inst.Name)
		directory.Write(swString(name + "-" + number + "@Assembly0"))
		directory.WriteString(fmt.Sprintf("part%04d", inst.Part))
	}
	if err := a.add("FaceTessellations/Directory", directory.Bytes()); err != nil {
		return err
	}
	for i, part := range plan.Parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		var buf bytes.Buffer
		capture := func(body *cad.ImportedBody) error {
			tess.WriteString(fmt.Sprintf("part%04d", i))
			doc := cad.NewDocument()
			doc.Imported = body
			for _, m := range doc.Rebuild().Bodies {
				if err := swMesh(&tess, m); err != nil {
					return err
				}
			}
			return nil
		}
		var style cad.ProductStyle
		if len(plan.Styles) > 0 {
			style = plan.Styles[i]
		}
		if _, err := exportForeignPart(ctx, part, "sldprt", &buf, style, capture); err != nil {
			return fmt.Errorf("组件 %s：%w", plan.PartNames[i], err)
		}
		if err := a.addContext(ctx, fmt.Sprintf("VirtualComp/Part%d", i), buf.Bytes()); err != nil {
			return err
		}
	}
	if err := a.addContext(ctx, "FaceTessellations/Config-0", tess.Bytes()); err != nil {
		return err
	}
	return a.save(path)
}

// Cache strips in the definition's local frame. The exact partition, never
// these float32 points, is used to import or validate solid geometry.
func swMesh(b *bytes.Buffer, m *cad.Mesh) error {
	word := func(n uint32) { b.Write(binary.LittleEndian.AppendUint32(nil, n)) }
	for i := 0; i < len(m.Tris); {
		end := i + 1
		for end < len(m.Tris) && end-i < 100000 && (len(m.FaceIDs) != len(m.Tris) || m.FaceIDs[end] == m.FaceIDs[i]) {
			end++
		}
		if b.Len()+32+40*(end-i) > partLimit {
			return fmt.Errorf("SLDASM 显示数据超过 128 MiB")
		}
		word(4)
		word(8)
		word(2)
		word(uint32(end - i))
		for range end - i {
			word(3)
		}
		word(12)
		word(100)
		word(2)
		word(uint32(3 * (end - i)))
		for _, tr := range m.Tris[i:end] {
			for _, idx := range tr {
				p := m.Verts[idx]
				for _, v := range [...]float64{p.X, p.Y, p.Z} {
					word(math.Float32bits(float32(v / 1000)))
				}
			}
		}
		i = end
	}
	return nil
}

func swSamePose(a, b cad.Pose) bool {
	m := b.ToMat4().M
	for i, v := range a.ToMat4().M {
		if !(math.Abs(v-m[i]) < 1e-7) {
			return false
		}
	}
	return true
}

func exportSWAssembly(ctx context.Context, plan *cad.ExactAssemblyPlan, w io.Writer) (Report, error) {
	if len(plan.Parts) > 256 || len(plan.Instances)+max(0, len(plan.Groups)-1) > 4096 {
		return Report{}, fmt.Errorf("SLDASM 最多 256 个零件定义、4096 个组件")
	}
	dir, err := os.MkdirTemp("", "opensolid-sldasm-*")
	if err != nil {
		return Report{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, filepath.Base(dir)+"-out.sldasm")
	var before Report
	host := useSolidWorksHost()
	if host {
		step := filepath.Join(dir, filepath.Base(dir)+"-in.step")
		err = createPartFile(step, func(w io.Writer) error {
			var e error
			before, e = EvaluateAssemblyContext(ctx, plan, "step", w)
			return e
		})
		if err == nil {
			hostCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			err = runSolidWorks(hostCtx, dir, solidWorksScript, step, path)
			cancel()
		}
	} else {
		before, err = EvaluateAssemblyContext(ctx, plan, "", nil)
		if err == nil {
			if len(plan.Groups) == 0 {
				cp := *plan
				cp.Groups = []cad.ExactGroup{{Name: "Assembly", Pose: cad.IdentityPose()}}
				for i := range cp.Parts {
					cp.PartNames = append(cp.PartNames, fmt.Sprintf("Part%d", i))
				}
				plan = &cp
			}
			err = writeSWAssembly(ctx, path, plan)
		}
	}
	if ctx.Err() != nil {
		return Report{}, ctx.Err()
	}
	if err != nil {
		return Report{}, err
	}
	doc, r, err := ImportSolidWorksAssembly(ctx, path, SolidWorksAssemblyOptions{})
	if err != nil {
		return Report{}, fmt.Errorf("SLDASM 回读失败：%w", err)
	}
	if r.Loaded != before.Instances || r.Definitions != before.Parts || r.Subassemblies != before.Subassemblies {
		return Report{}, fmt.Errorf("SLDASM 回读组件数量不符")
	}
	loaded, err := doc.ExactAssembly(doc.Rebuild(nil))
	if err != nil {
		return Report{}, err
	}
	if host {
		if err = checkHostOccurrences(ctx, plan, loaded); err != nil {
			return Report{}, err
		}
	} else if err = checkOfflineOccurrences(plan, r); err != nil {
		return Report{}, err
	}
	after, err := EvaluateAssemblyContext(ctx, loaded, "", nil)
	if err != nil {
		return Report{}, err
	}
	if !sameExchangeGeometry(before.Model, after.Model) {
		return Report{}, fmt.Errorf("SLDASM 回读实体数、体积或面积不符")
	}
	if !host && (before.MassProperties == nil || after.MassProperties == nil || math.Abs(before.MassProperties.Mass-after.MassProperties.Mass) > 1e-5*before.MassProperties.Mass) {
		return Report{}, fmt.Errorf("SLDASM 回读质量不符")
	}
	before.Readback = &after.Model
	return before, copyPartFile(contextWriter{ctx, w}, path)
}

func checkOfflineOccurrences(plan *cad.ExactAssemblyPlan, r *SolidWorksAssemblyReport) error {
	n := len(plan.Instances)
	seen := make([]bool, n+len(plan.Groups))
	if len(r.Instances) != len(seen)-1 {
		return fmt.Errorf("SLDASM 回读层级数量不符")
	}
	parents := make([]string, len(plan.Groups))
	world := make([]cad.Pose, len(plan.Groups))
	world[0] = cad.IdentityPose()
	for i := 1; i < len(plan.Groups); i++ {
		g := plan.Groups[i]
		world[i] = world[g.Parent].Mul(g.Pose)
		parents[i] = strconv.Itoa(n + i)
		if g.Parent != 0 {
			parents[i] = parents[g.Parent] + "/" + parents[i]
		}
	}
	for _, item := range r.Instances {
		idx, err := strconv.Atoi(item.Source.InstanceID)
		if err != nil || idx < 1 || idx >= len(seen) || seen[idx] || item.World == nil {
			return fmt.Errorf("SLDASM 回读实例标识不符")
		}
		seen[idx] = true
		if idx > n {
			g := plan.Groups[idx-n]
			if item.Kind != "assembly" || item.Name != g.Name || item.Parent != parents[g.Parent] || !swSamePose(*item.World, world[idx-n]) || item.Hidden != g.Hidden || item.Excluded != g.ExcludeFromBOM {
				return fmt.Errorf("SLDASM 回读子装配 %s 的层级、位姿或状态不符", g.Name)
			}
			continue
		}
		want := plan.Instances[idx-1]
		if item.Kind != "part" || item.Source.File != fmt.Sprintf("Part%d^Assembly0.SLDPRT", want.Part) || item.Name != want.Name || item.Parent != parents[want.Group] || !swSamePose(*item.World, want.Pose) || item.Hidden != want.Hidden || item.Excluded != want.ExcludeFromBOM {
			return fmt.Errorf("SLDASM 回读组件 %s 的定义、层级、位姿或状态不符", want.Name)
		}
	}
	return nil
}

// MakeVirtual2 renames components and SOLIDWORKS can reorder instances. Match
// every occurrence once by world placement and local geometric moments.
func checkHostOccurrences(ctx context.Context, want, got *cad.ExactAssemblyPlan) error {
	if len(want.Instances) != len(got.Instances) {
		return fmt.Errorf("SLDASM 回读实例数不符")
	}
	measures := make(map[*cad.ExactPlan]Report)
	for _, p := range []*cad.ExactAssemblyPlan{want, got} {
		for _, part := range p.Parts {
			r, err := evaluatePartContext(ctx, part, "", nil, 1000)
			if err != nil {
				return err
			}
			measures[part] = r
		}
	}
	used := make([]bool, len(got.Instances))
	for _, w := range want.Instances {
		found := false
		for i, g := range got.Instances {
			if !used[i] && swSamePose(w.Pose, g.Pose) && sameSolidWorksMoments(measures[want.Parts[w.Part]], measures[got.Parts[g.Part]]) {
				found, used[i] = true, true
				break
			}
		}
		if !found {
			return fmt.Errorf("SLDASM 回读组件 %s 的几何或位姿不符", w.Name)
		}
	}
	return nil
}
