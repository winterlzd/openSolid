package exchange

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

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

// Virtual paths are portable identifiers. The occurrence names in the
// instance graph are independent of the host file system and keep Unicode.
func swVirtualName(name string, id int, group bool) string {
	base, _ := swOccurrenceName(name)
	switch ext := filepath.Ext(base); strings.ToLower(ext) {
	case ".sldasm", ".sldprt", ".step", ".stp", ".osd", ".osa":
		base = strings.TrimSuffix(base, ext)
	}
	// In VirtualComp the storage key (including the disambiguating
	// suffix) must fit in 31 UTF-16 code units. OpenDoc6 can return
	// success while silently suppressing every occurrence of a longer key.
	suffix := "_P"
	if group {
		suffix = "_A"
	}
	suffix += strconv.Itoa(id)
	remaining := 31 - len(suffix)
	var b strings.Builder
	for _, r := range base {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			remaining -= utf16.RuneLen(r)
			if remaining < 0 {
				break
			}
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		b.WriteString("Model")
	}
	return b.String() + suffix
}

func (g *swGroup) tree() ([]byte, error) {
	const config = "Default"
	t := swAssemblyTree{Version: "16000", Configs: []SolidWorksAssemblyConfig{{ID: "0", Name: config, Recent: true, Model: "0"}}}
	model := func(kind, name, path string) {
		id := strconv.Itoa(len(t.Models))
		t.Files = append(t.Files, swSourceFile{ID: id, Kind: kind, Path: path})
		t.Models = append(t.Models, swAssemblyModel{ID: id, FileID: id, Name: name, Config: config, ConfigID: "0"})
	}
	model("ASSEMBLY", g.label, g.name+".SLDASM")
	for i, doc := range g.docs {
		if doc.group {
			model("ASSEMBLY", doc.name, g.title(i)+".SLDASM")
		} else {
			model("PART", doc.name, g.title(i)+".SLDPRT")
		}
	}
	for _, r := range g.refs {
		base, number := swOccurrenceName(r.label)
		t.Models[0].Refs = append(t.Models[0].Refs, swOccurrence{Name: base, Number: number, ID: strconv.Itoa(r.id), Ref: strconv.Itoa(1 + r.child),
			Config: config, ConfigID: "0", Transform: swTransform(r.pose), Virtual: true, Hidden: swFlag(r.hidden), Exclude: swFlag(r.excluded)})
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

func (g *swGroup) archive(ctx context.Context) (swArchive, error) {
	var a swArchive
	if len(g.refs) > 4093 {
		return a, fmt.Errorf("SLDASM 同一层的组件超出引用表容量")
	}
	g.box = swBounds{Min: [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, Max: [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
	for _, r := range g.refs {
		if child := g.docs[r.child]; !child.empty {
			g.box.include(child.box, r.pose)
		}
	}
	if len(g.refs) == 0 {
		// No physical bounds. Use a finite camera frame about the origin
		// for the empty subassembly without creating any geometry.
		g.empty = true
		g.box = swBounds{Min: [3]float64{-.05, -.05, -.05}, Max: [3]float64{.05, .05, .05}}
	}
	if err := g.addModel(ctx, &a); err != nil {
		return a, err
	}
	tree, err := g.tree()
	if err != nil {
		return a, err
	}
	if err = a.addContext(ctx, "swXmlContents/COMPINSTANCETREE", tree); err != nil {
		return a, err
	}
	for _, doc := range g.docs {
		if err = a.addContext(ctx, "VirtualComp/"+doc.name, doc.data); err != nil {
			return a, err
		}
	}
	return a, nil
}

// Only overlap independently verified, small B-Reps. A short procedural
// history can still expand into a large pattern, so run those alone.
func swSmallDefinition(p *cad.ExactPlan) bool {
	return p != nil && len(p.Steps) == 0 && len(p.BRep) > 0 && len(p.BRep) <= 1<<20 &&
		len(p.SolidWorksGeometry()) <= 1<<20 && len(p.PendingSolidWorksGeometry()) <= 1<<20
}

// At most one speculative translation. The first definition's error
// takes precedence, and no worker or temporary file outlives the pair.
func swWritePair(ctx context.Context, first int, write func(context.Context, int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	task, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- write(task, first+1) }()
	err := write(ctx, first)
	if err != nil {
		cancel()
		<-done
		return err
	}
	return <-done
}

// Build each definition once, then serialize child assemblies before their
// owners. The same local placements feed the binary model and XML graph.
func writeSWAssembly(ctx context.Context, path string, plan *cad.ExactAssemblyPlan, verified map[string]swVerifiedPart, report *Report) error {
	groups := make([]swGroup, len(plan.Groups))
	world := make([]cad.Pose, len(groups))
	for i, g := range plan.Groups {
		groups[i].name = swVirtualName(g.Name, i, true)
		groups[i].label = g.Name
		groups[i].group = true
		world[i] = g.Pose
		if i > 0 {
			world[i] = world[g.Parent].Mul(g.Pose)
		}
	}
	total, archiveBytes := 0, 0
	parts := make([]swVirtual, len(plan.Parts))
	type result struct {
		body        *cad.ImportedBody
		revalidated int
	}
	// Workers own disjoint slots. Only the caller mutates the report,
	// cumulative budgets and lookup map, in original definition order.
	var pair [2]result
	first := 0
	write := func(ctx context.Context, i int) error {
		part := plan.Parts[i]
		if err := ctx.Err(); err != nil {
			return err
		}
		child := &parts[i]
		child.name = swVirtualName(plan.PartNames[i], i, false)
		var style cad.ProductStyle
		if len(plan.Styles) > 0 {
			style = plan.Styles[i]
		}
		var dst bytes.Buffer
		var checked *cad.ImportedBody
		capture := func(body *cad.ImportedBody) error {
			if len(body.Archive) > partLimit-archiveBytes {
				return fmt.Errorf("装配实体归档累计超限")
			}
			checked = body
			doc := cad.NewDocument()
			doc.Imported = body
			lo, hi := cad.BodyBounds(doc.Rebuild().ActiveFaceMeshes())
			child.box = swBounds{Min: [3]float64{lo.X * .001, lo.Y * .001, lo.Z * .001}, Max: [3]float64{hi.X * .001, hi.Y * .001, hi.Z * .001}}
			if !child.box.valid() {
				return fmt.Errorf("组件视图范围无效")
			}
			return nil
		}
		childReport, err := exportForeignPart(ctx, part, "sldprt", &dst, style, capture)
		if err != nil {
			return fmt.Errorf("组件 %s：%w", plan.PartNames[i], err)
		}
		child.data = dst.Bytes()
		pair[i-first] = result{checked, childReport.RevalidatedDefinitions}
		return nil
	}
	for first < len(plan.Parts) {
		end := first + 1
		if end < len(plan.Parts) && runtime.GOMAXPROCS(0) >= 2 &&
			swSmallDefinition(plan.Parts[first]) && swSmallDefinition(plan.Parts[end]) && swWorkerHeadroom() {
			if err := swWritePair(ctx, first, write); err != nil {
				return err
			}
			end++
		} else if err := write(ctx, first); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		for i := first; i < end; i++ {
			child, r := &parts[i], pair[i-first]
			report.RevalidatedDefinitions += r.revalidated
			archiveBytes += len(r.body.Archive)
			if archiveBytes > partLimit {
				return fmt.Errorf("装配实体归档累计超限")
			}
			total += len(child.data)
			if total > partLimit {
				return fmt.Errorf("SLDASM 组件数据超过 128 MiB")
			}
			verified["VirtualComp/"+child.name] = swVerifiedPart{sha256.Sum256(child.data), r.body}
		}
		first = end
	}

	type link struct {
		parent int
		doc    *swVirtual
	}
	type refIndex struct{ idx, number int }
	known := make(map[link]refIndex)
	add := func(parent int, doc *swVirtual, r swPlacement) {
		g := &groups[parent]
		key := link{parent, doc}
		c, ok := known[key]
		if !ok {
			c.idx = len(g.docs)
			g.docs = append(g.docs, doc)
		}
		c.number++
		known[key] = c
		r.child, r.number = c.idx, c.number
		g.refs = append(g.refs, r)
	}
	// Insert a subassembly on its first occurrence in the source order.
	seen := make([]bool, len(groups))
	addGroup := func(k int) {
		for ; k != 0 && !seen[k]; k = plan.Groups[k].Parent {
			g := plan.Groups[k]
			add(g.Parent, &groups[k].swVirtual, swPlacement{id: len(plan.Instances) + k, label: g.Name, pose: g.Pose, hidden: g.Hidden, excluded: g.ExcludeFromBOM})
			seen[k] = true
		}
	}
	// A frame can precede all physical instances of its parent or
	// be the last child in a branch. Do not move it to a different level.
	frame := 0
	for i := 0; i <= len(plan.Instances); i++ {
		for frame < len(plan.EmptyGroups) && plan.EmptyGroups[frame].BeforeInstance == i {
			addGroup(len(groups) - len(plan.EmptyGroups) + frame)
			frame++
		}
		if i == len(plan.Instances) {
			break
		}
		inst := plan.Instances[i]
		addGroup(inst.Group)
		add(inst.Group, &parts[inst.Part], swPlacement{id: i + 1, label: inst.Name, pose: world[inst.Group].Inverse().Mul(inst.Pose), hidden: inst.Hidden, excluded: inst.ExcludeFromBOM})
	}
	for i := len(groups) - 1; i >= 0; i-- {
		g := &groups[i]
		a, err := g.archive(ctx)
		if err != nil {
			return err
		}
		for _, child := range g.docs {
			if child.group {
				total -= len(child.data)
				child.data = nil
			}
		}
		if i == 0 {
			return a.save(path)
		}
		var dst bytes.Buffer
		if err := a.write(&dst); err != nil {
			return err
		}
		total += dst.Len()
		if total > 2*partLimit {
			return fmt.Errorf("SLDASM 嵌套组件数据超限")
		}
		g.data = dst.Bytes()
	}
	return fmt.Errorf("缺少根装配")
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
	if len(plan.Parts) > 256 || len(plan.Instances)+max(0, len(plan.Groups)-1)+len(plan.EmptyGroups) > 4096 {
		return Report{}, fmt.Errorf("SLDASM 最多 256 个零件定义、4096 个组件")
	}
	dir, err := os.MkdirTemp("", "opensolid-sldasm-*")
	if err != nil {
		return Report{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, filepath.Base(dir)+"-out.sldasm")
	// Each part already pays for translation, import and differential
	// validation. Recheck its embedded bytes on the assembly pass instead
	// of spawning the translators twice. Never reuse across exports.
	verified := make(map[string]swVerifiedPart, len(plan.Parts))
	before, err := EvaluateAssemblyContext(ctx, plan, "", nil)
	if err == nil {
		if len(plan.Groups) == 0 {
			cp := *plan
			cp.Groups = []cad.ExactGroup{{Name: "Assembly", Pose: cad.IdentityPose()}}
			for i := range cp.Parts {
				cp.PartNames = append(cp.PartNames, fmt.Sprintf("Part%d", i))
			}
			plan = &cp
		}
		if len(plan.EmptyGroups) != 0 {
			// EvaluateAssemblyContext has validated the physical hierarchy.
			// Append only resolved frames, without changing the caller's plan.
			cp := *plan
			cp.Groups = slices.Clone(plan.Groups)
			prev := 0
			for _, frame := range plan.EmptyGroups {
				if frame.Parent < 0 || frame.Parent >= len(plan.Groups) || frame.BeforeInstance < prev || frame.BeforeInstance > len(plan.Instances) {
					return Report{}, fmt.Errorf("空子装配的层级或顺序无效")
				}
				depth := 1
				for k := frame.Parent; k > 0; k = plan.Groups[k].Parent {
					depth++
				}
				if depth > 8 {
					return Report{}, fmt.Errorf("空子装配嵌套过深")
				}
				if err := validateAssemblyString("名称", frame.Name); err != nil {
					return Report{}, err
				}
				if err := validateRigidPose(frame.Pose); err != nil {
					return Report{}, err
				}
				cp.Groups = append(cp.Groups, frame.ExactGroup)
				prev = frame.BeforeInstance
			}
			plan = &cp
			before.Subassemblies += len(plan.EmptyGroups)
		}
		err = writeSWAssembly(ctx, path, plan, verified, &before)
	}
	if ctx.Err() != nil {
		return Report{}, ctx.Err()
	}
	if err != nil {
		return Report{}, err
	}
	var load cad.AssemblyLoad
	doc, r, err := importSWAssembly(ctx, path, SolidWorksAssemblyOptions{}, verified, nil, &load)
	if err != nil {
		return Report{}, fmt.Errorf("SLDASM 回读失败：%w", err)
	}
	if r.Loaded != before.Instances || r.Definitions != before.Parts || r.Subassemblies != before.Subassemblies {
		return Report{}, fmt.Errorf("SLDASM 回读组件数量不符")
	}
	loaded, err := doc.ExactAssemblyWithSheets(load.Rebuild(doc, nil))
	if err != nil {
		return Report{}, err
	}
	if err = checkOfflineOccurrences(plan, r); err != nil {
		return Report{}, err
	}
	after, err := EvaluateAssemblyContext(ctx, loaded, "", nil)
	if err != nil {
		return Report{}, err
	}
	if before.Model.SurfaceFaces != after.Model.SurfaceFaces || !sameExchangeGeometry(before.Model, after.Model) {
		return Report{}, fmt.Errorf("SLDASM 回读实体数、体积或面积不符")
	}
	if before.MassProperties == nil || after.MassProperties == nil || math.Abs(before.MassProperties.Mass-after.MassProperties.Mass) > 1e-5*before.MassProperties.Mass {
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
			if item.Kind != "assembly" || item.Source.EmptyAssembly != (idx-n >= len(plan.Groups)-len(plan.EmptyGroups)) || item.Name != g.Name || item.Parent != parents[g.Parent] || !swSamePose(*item.World, world[idx-n]) || item.Hidden != g.Hidden || item.Excluded != g.ExcludeFromBOM {
				return fmt.Errorf("SLDASM 回读子装配 %s 的层级、位姿或状态不符", g.Name)
			}
			continue
		}
		want := plan.Instances[idx-1]
		if item.Kind != "part" || item.Source.File != swVirtualName(plan.PartNames[want.Part], want.Part, false)+"^"+swVirtualName(plan.Groups[want.Group].Name, want.Group, true)+".SLDPRT" || item.Name != want.Name || item.Parent != parents[want.Group] || !swSamePose(*item.World, want.Pose) || item.Hidden != want.Hidden || item.Excluded != want.ExcludeFromBOM {
			return fmt.Errorf("SLDASM 回读组件 %s 的定义、层级、位姿或状态不符", want.Name)
		}
	}
	return nil
}
