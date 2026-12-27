package exchange

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Missing active references are fatal by default. Partial imports keep
// suppressed placeholders. A report never starts a geometry worker.
type SolidWorksAssemblyOptions struct {
	UseCachedMeshes bool     `json:"useCachedMeshes,omitempty"`
	SkipInference   bool     `json:"skipInference,omitempty"`
	Configuration   string   `json:"configuration,omitempty"`
	ConfigurationID string   `json:"configurationId,omitempty"`
	SearchRoots     []string `json:"searchRoots,omitempty"`
	ReportOnly      bool     `json:"reportOnly,omitempty"`
	AllowPartial    bool     `json:"allowPartial,omitempty"`
	RecoverMates    bool     `json:"recoverMates,omitempty"`
}

type SolidWorksOccurrence struct {
	displayOffset cad.Vec3
	displayPath   string
	displayModel  *swAssemblyModel
	ID            string                 `json:"id"`
	Parent        string                 `json:"parent,omitempty"`
	Name          string                 `json:"name"`
	Kind          string                 `json:"kind"`
	Source        cad.SolidWorksInstance `json:"source"`
	Status        string                 `json:"status"`
	Issue         string                 `json:"issue,omitempty"`
	Hidden        bool                   `json:"hidden,omitempty"`
	Excluded      bool                   `json:"excludeFromBom,omitempty"`
	Flexible      bool                   `json:"flexible,omitempty"`
	World         *cad.Pose              `json:"world,omitempty"`
}

type SolidWorksAssemblyReport struct {
	RenamedInstances       int                        `json:"renamedInstances,omitempty"`
	ExplodedActive         bool                       `json:"explodedActive,omitempty"`
	ExplodedView           string                     `json:"explodedView,omitempty"`
	ExplodedComponents     int                        `json:"explodedComponents,omitempty"`
	FlexiblePlacements     int                        `json:"flexiblePlacements,omitempty"`
	CachedDefinitions      int                        `json:"cachedDefinitions,omitempty"`
	CachedInstances        int                        `json:"cachedInstances,omitempty"`
	CacheSource            string                     `json:"cacheSource,omitempty"`
	MeshInstances          int                        `json:"meshInstances,omitempty"`
	FittedBearingInstances int                        `json:"fittedBearingInstances,omitempty"`
	PairedTurnInstances    int                        `json:"pairedTurnInstances,omitempty"`
	CylinderOverlays       int                        `json:"cylinderOverlays,omitempty"`
	InferredInstances      int                        `json:"inferredInstances,omitempty"`
	MachinedInstances      int                        `json:"machinedInstances,omitempty"`
	UnverifiedCuts         int                        `json:"unverifiedCuts,omitempty"`
	PartitionInstances     int                        `json:"partitionInstances,omitempty"`
	File                   string                     `json:"file"`
	Format                 string                     `json:"format"`
	Version                string                     `json:"sourceVersion"`
	Configuration          string                     `json:"configuration"`
	ConfigurationID        string                     `json:"configurationId"`
	Configurations         []SolidWorksAssemblyConfig `json:"configurations,omitempty"`
	Count                  int                        `json:"count"`
	Parts                  int                        `json:"partInstances"`
	Loaded                 int                        `json:"loadedInstances"`
	MixedInstances         int                        `json:"mixedInstances,omitempty"`
	Definitions            int                        `json:"loadedDefinitions"`
	Subassemblies          int                        `json:"subassemblies"`
	Suppressed             int                        `json:"suppressed"`
	Missing                int                        `json:"missing"`
	Unsupported            int                        `json:"unsupported"`
	Stale                  bool                       `json:"needsUpdate,omitempty"`
	HasAssemblyFeatures    bool                       `json:"assemblyFeatures,omitempty"`
	Flexible               bool                       `json:"flexible,omitempty"`
	Preview                bool                       `json:"preview"`
	MateRecords            int                        `json:"mateRecords,omitempty"`
	MateKinds              map[cad.MateKind]int       `json:"indexedMateKinds,omitempty"`
	RecoveredMates         []SolidWorksMate           `json:"recoveredMates,omitempty"`
	Instances              []*SolidWorksOccurrence    `json:"instances,omitempty"`
}

// RecoveredInstances counts replacements for unresolved source references.
// Missing and Unsupported retain the original file diagnostics.
func (r *SolidWorksAssemblyReport) RecoveredInstances() int {
	return r.MeshInstances + r.InferredInstances + r.PartitionInstances
}

type swScene struct {
	tree    *swAssemblyTree
	streams swContainer
	root    *swSourceFile
}

type swFileKey struct {
	location swLocation
	owner    *swScene
	virtual  string
}

type swPartKey struct {
	swFileKey
	renamed     swPartIdentity
	id, created string
}

// A shared virtual definition may be embedded in several subassemblies.
// Its leaf name, exact contents, selected configuration and creation stamp
// must all agree before reusing an already translated definition.
type swVirtualPart struct {
	name, id, created string
	sum               [sha256.Size]byte
}

type swPartResult struct {
	index int
	mixed bool
	err   error
}

// A verified part belongs to just one assembly export. It is indexed by
// the full virtual stream name and checked against every byte read back
// from its owner before reusing the archive from the SLDPRT round trip.
type swVerifiedPart struct {
	sum  [sha256.Size]byte
	body *cad.ImportedBody
}

func (v swVerifiedPart) readback(name, config string, sum [sha256.Size]byte) (*cad.ImportedBody, error) {
	if v.body == nil || v.sum != sum || v.body.Parasolid == nil || v.body.Parasolid.Configuration != config {
		return nil, fmt.Errorf("SLDASM 回读的内嵌零件 %s 与已验证的零件或配置不符", name)
	}
	b := *v.body
	b.Name = name
	return &b, nil
}

type swImport struct {
	originalDisplayName string
	cache               *ImportCache
	needPaths           bool
	verified            map[string]swVerifiedPart
	ctx                 context.Context
	options             SolidWorksAssemblyOptions
	report              *SolidWorksAssemblyReport
	search              *swSearch
	inputBytes          int64
	archiveBytes        int
	parts               []*cad.ImportedBody
	pending             *swPartRead
	partCache           map[swPartKey]swPartResult
	virtualParts        map[swVirtualPart]swPartResult
	loadedParts         map[int]bool
	scenes              map[swFileKey]*swScene
	ancestors           map[*swAssemblyModel]bool
	closers             []*os.File
}

// ImportSolidWorksAssembly uses the native instance graph for all placement
// and translates each referenced part configuration once. The returned
// assembly is self-contained and has no live references to source paths.
func ImportSolidWorksAssembly(ctx context.Context, file string, opts SolidWorksAssemblyOptions) (*cad.AssemblyDoc, *SolidWorksAssemblyReport, error) {
	return ImportSolidWorksAssemblyWithCache(ctx, file, opts, nil)
}

// ImportSolidWorksAssemblyWithCache re-resolves every source and configuration.
// Only previously validated, byte-identical part definitions are reusable.
func ImportSolidWorksAssemblyWithCache(ctx context.Context, file string, opts SolidWorksAssemblyOptions, cache *ImportCache) (*cad.AssemblyDoc, *SolidWorksAssemblyReport, error) {
	return LoadSolidWorksAssembly(ctx, file, opts, cache, nil)
}

// LoadSolidWorksAssembly transfers validated display meshes to the first rebuild.
// Use a fresh load for each import, including when the import cache is shared.
func LoadSolidWorksAssembly(ctx context.Context, file string, opts SolidWorksAssemblyOptions, cache *ImportCache, load *cad.AssemblyLoad) (*cad.AssemblyDoc, *SolidWorksAssemblyReport, error) {
	return importSWAssembly(ctx, file, opts, nil, cache, load)
}

func importSWAssembly(ctx context.Context, file string, opts SolidWorksAssemblyOptions, verified map[string]swVerifiedPart, cache *ImportCache, load *cad.AssemblyLoad) (*cad.AssemblyDoc, *SolidWorksAssemblyReport, error) {
	if opts.SkipInference && (!opts.UseCachedMeshes || opts.ReportOnly) {
		return nil, nil, fmt.Errorf("skipInference 仅用于启用缓存网格的装配导入")
	}
	if opts.RecoverMates && (opts.AllowPartial || opts.ReportOnly || opts.UseCachedMeshes) {
		return nil, nil, fmt.Errorf("配合重建需要完整导入装配，不能与缓存网格、部分导入或只读报告一起使用")
	}
	if !strings.EqualFold(filepath.Ext(file), ".sldasm") || opts.ReportOnly && opts.AllowPartial {
		return nil, nil, fmt.Errorf("需要 SLDASM 路径，报告模式不能同时要求部分导入")
	}
	f, streams, err := openSWFile(file)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	t, err := readSWTree(streams)
	if err != nil {
		return nil, nil, err
	}
	m, cfg, err := t.selectModel(opts.ConfigurationID, opts.Configuration)
	if err != nil {
		return nil, nil, err
	}
	search, err := newSWSearch(file, opts.SearchRoots)
	if err != nil {
		return nil, nil, err
	}
	defer search.close()
	report := &SolidWorksAssemblyReport{File: filepath.Base(file), Format: "sldasm", Version: t.Version, Configuration: cfg.Name, ConfigurationID: cfg.ID, Configurations: t.Configs, Stale: bool(cfg.Stale), Preview: streams["PreviewPNG"] != nil}
	s := &swImport{ctx: ctx, options: opts, cache: cache, verified: verified, report: report, search: search, partCache: map[swPartKey]swPartResult{}, scenes: map[swFileKey]*swScene{}, ancestors: map[*swAssemblyModel]bool{}}
	defer func() {
		for _, file := range s.closers {
			file.Close()
		}
	}()
	scene := &swScene{tree: t, streams: streams, root: t.files[m.FileID]}
	// The saved display frames only describe the last active configuration.
	saved := len(t.Configs) == 1 || bool(cfg.Recent)
	var exploded *swExplosion
	if saved && !report.Stale {
		exploded = swSavedExplosion(streams, cfg.ID, scene.root)
		if exploded != nil {
			s.needPaths = true
			s.originalDisplayName = exploded.original
			report.ExplodedView = exploded.name
			report.ExplodedActive = exploded.active
		}
		for _, model := range t.Models {
			for _, ref := range model.Refs {
				if ref.Flexible {
					s.needPaths = true
					break
				}
			}
			if s.needPaths {
				break
			}
		}
	}
	if saved && !report.Stale && len(m.Users) != 0 && strings.Trim(m.Affected, " ,") != "" {
		s.needPaths = true
	}
	nodes, err := s.expand(scene, m, "", "", cad.IdentityPose(), 0)
	if err != nil {
		return nil, report, err
	}
	report.Count = len(report.Instances)
	var offsets map[*cad.SolidWorksInstance]cad.Vec3
	if s.needPaths && (report.Flexible || exploded != nil) {
		display, _ := swDisplayRecords(scene, report)
		report.FlexiblePlacements = swFlexiblePositions(report, nodes, display)
		offsets = exploded.match(report, display)
		report.ExplodedComponents = len(offsets)
		if report.ExplodedActive && len(offsets) > 0 {
			for _, item := range report.Instances {
				item.displayOffset = offsets[&item.Source]
			}
		}
	}
	var records []swMateRecord
	if opts.ReportOnly || opts.RecoverMates {
		records = swMateRecords(streams.read("Contents/Config-"+cfg.ID+"-MatesList", 8<<20), t.Version)
		if len(records) > 0 && len(t.Configs) == 1 && cfg.ID == "0" && m.Config == cfg.Name && (t.Version == "14000" || t.Version == "16000") {
			verifySWMateCatalog(streams.read("SwDocContentMgr/SwDocContentMgrInfo", 2<<20), scene.root, m, records)
		}
		report.MateRecords = len(records)
		for _, record := range records {
			if record.kind != "" {
				if report.MateKinds == nil {
					report.MateKinds = make(map[cad.MateKind]int)
				}
				report.MateKinds[record.kind]++
			}
		}
	}
	if saved && report.HasAssemblyFeatures && !opts.ReportOnly && !report.Stale {
		if err := s.restoreAssemblyCuts(scene, m, nodes); err != nil {
			return nil, report, err
		}
	}
	incomplete := report.Missing > 0 || report.Unsupported > 0
	// DisplayLists belongs to the last saved configuration only.
	if (opts.ReportOnly || opts.UseCachedMeshes && incomplete) && saved {
		if err := s.restoreMeshes(scene, nodes); err != nil {
			return nil, report, err
		}
	}
	if opts.ReportOnly {
		return nil, report, nil
	}
	if !opts.AllowPartial && report.Missing+report.Unsupported > report.RecoveredInstances() {
		for _, item := range report.Instances {
			if item.Issue != "" && !item.Source.MeshOnly && !item.Source.BodyPartition {
				return nil, report, fmt.Errorf("装配缺少 %d 项引用，%d 项无法还原。%s，%s。请指定引用搜索目录，或将原始零件和子装配放在装配体旁再试", report.Missing, report.Unsupported, item.Name, item.Issue)
			}
		}
	}
	if report.Loaded+report.RecoveredInstances() == 0 {
		return nil, report, fmt.Errorf("装配中没有可用的活动零件，请检查配置和引用文件")
	}
	title := strings.TrimSuffix(report.File, filepath.Ext(file))
	doc, err := load.NewImportedAssembly(title, s.parts, nodes)
	if err == nil && report.MeshInstances > 0 && !opts.SkipInference && Available() {
		report.InferredInstances, err = inferEmbeddedFeatures(ctx, doc, false)
		if err != nil {
			return nil, report, err
		}
		report.MeshInstances -= report.InferredInstances
		for _, item := range report.Instances {
			if item.Source.Inferred {
				item.Status = "inferred"
				if item.Source.BearingBalls > 0 {
					report.FittedBearingInstances++
				}
				if item.Source.TurnedBodies == 2 {
					report.PairedTurnInstances++
				}
				if item.Source.CylinderOverlay {
					report.CylinderOverlays++
				}
			}
		}
	}
	// Inference only operates on independent components. Bind saved
	// steps to the same occurrence IDs after recovering their geometry.
	if err == nil && !exploded.attach(doc, offsets) {
		report.ExplodedComponents = 0
	}
	if err == nil && opts.RecoverMates {
		var alias string
		if t.Version == "14000" || t.Version == "16000" {
			alias = swMateRootAlias(streams.read("Contents/CMgr", 2<<20), scene.root, m.Name)
		}
		var split map[*SolidWorksOccurrence]*swSplitPart
		if scene.hasSplitDisplay() && saved {
			display, _ := swDisplayRecords(scene, report)
			split = swSplitDisplay(scene, report, display)
		}
		if err := recoverSWMates(doc, m, report, records, alias, split, load); err != nil {
			return nil, report, err
		}
	}
	return doc, report, err
}

func (s *swImport) expand(scene *swScene, parent *swAssemblyModel, parentID, displayPrefix string, world cad.Pose, depth int) ([]cad.ImportedNode, error) {
	if depth > 8 || s.ancestors[parent] {
		return nil, fmt.Errorf("装配引用成环或超出 8 层子装配")
	}
	s.ancestors[parent] = true
	defer delete(s.ancestors, parent)
	if strings.Trim(parent.Affected, " ,") != "" {
		s.report.HasAssemblyFeatures = true
	}
	// Stable addresses let a worker finish while the next source is
	// being resolved. Drain it on every exit, including cancellation.
	displayName := parent.Name
	if parentID == "" && s.originalDisplayName != "" {
		displayName = s.originalDisplayName
	}
	nodes := make([]cad.ImportedNode, len(parent.Refs))
	defer s.finishPart()
	seen := map[string]bool{}
	for i, r := range parent.Refs {
		if err := s.ctx.Err(); err != nil {
			return nil, err
		}
		if len(s.report.Instances) >= 4096 {
			return nil, fmt.Errorf("装配展开超过 4096 个实例")
		}
		if !validSWLabel(r.Name) || len(r.Config) > 192 || len(r.ID) > 32 || len(r.Number) > 16 {
			return nil, fmt.Errorf("装配实例名称或标识无效")
		}
		id := r.ID
		if id == "" {
			id = "#" + strconv.Itoa(i+1)
		} else if !swConfigID(id) {
			return nil, fmt.Errorf("装配实例标识无效")
		}
		if seen[id] {
			return nil, fmt.Errorf("装配 %s 中的实例标识重复", parent.Name)
		}
		seen[id] = true
		if parentID != "" {
			id = parentID + "/" + id
		}
		name := r.Name
		if swConfigID(r.Number) {
			name += "<" + r.Number + ">"
		}
		item := &SolidWorksOccurrence{ID: id, Parent: parentID, Name: name, Hidden: bool(r.Hidden), Excluded: bool(r.Exclude), Flexible: bool(r.Flexible)}
		s.report.Instances = append(s.report.Instances, item)
		s.report.Flexible = s.report.Flexible || item.Flexible
		src := &item.Source
		src.InstanceID, src.ConfigurationID, src.Configuration, src.Virtual = r.ID, r.ConfigID, r.Config, bool(r.Virtual)
		node := &nodes[i]
		*node = cad.ImportedNode{Name: name, PartName: r.Name, Part: cad.ImportedPlaceholder, Suppressed: true, Pose: cad.IdentityPose(), Hidden: item.Hidden, ExcludeFromBOM: item.Excluded, SolidWorks: src}
		m := scene.tree.models[r.Ref]
		if s.needPaths || s.options.ReportOnly || s.options.UseCachedMeshes || s.options.RecoverMates && scene.hasSplitDisplay() {
			item.displayPath = displayPrefix + r.Name + "-" + r.Number + "@" + displayName
			item.displayModel = m
		}
		var target *swSourceFile
		if m != nil {
			target = scene.tree.files[m.FileID]
			if src.ConfigurationID == "" {
				src.ConfigurationID = m.ConfigID
			}
			if src.Configuration == "" {
				src.Configuration = m.Config
			}
			if target != nil {
				src.File = swFileBase(target.Path)
				item.Kind = strings.ToLower(target.Kind)
			}
		}
		pose, poseErr := swPose(r.Transform)
		if poseErr == nil {
			node.Pose = pose
			absolute := world.Mul(pose)
			item.World = &absolute
		}
		if item.Kind == "part" && !bool(r.Suppressed) {
			s.report.Parts++
		}
		switch {
		case bool(r.Suppressed):
			item.Status = "suppressed"
			s.report.Suppressed++
		case poseErr != nil:
			s.fail(item, false, poseErr)
		case m == nil || target == nil:
			s.fail(item, true, fmt.Errorf("缺少源模型或文件记录"))
		case !swConfigID(src.ConfigurationID) || m.ConfigID != "" && src.ConfigurationID != m.ConfigID ||
			m.Config != "" && !strings.EqualFold(src.Configuration, m.Config):
			s.fail(item, false, fmt.Errorf("实例与模型的配置引用不一致"))
		case target.Kind == "PART":
			s.part(scene, target, m, item, node)
		case target.Kind == "ASSEMBLY":
			s.finishPart() // child load counts are scoped to its own branch
			s.report.Subassemblies++
			child := scene
			if len(m.Refs) == 0 {
				var err error
				child, m, err = s.externalScene(scene, target, item)
				if err != nil {
					s.fail(item, true, err)
					break
				}
			}
			start := s.report.Parts
			loaded := s.report.Loaded
			children, err := s.expand(child, m, id, item.displayPath+"/", *item.World, depth+1)
			if err != nil {
				return nil, err
			}
			item.Status = "subassembly"
			empty := s.report.Parts == start || !s.options.ReportOnly && s.report.Loaded == loaded
			if len(children) == 0 {
				// The selected configuration of the resolved child has no
				// references. Keep its frame, distinct from missing parts.
				item.Status, src.EmptyAssembly = "empty", true
				node.Part, node.Suppressed = -1, false
			} else if empty && !s.options.UseCachedMeshes {
				item.Status = "empty"
			} else {
				node.Part, node.Suppressed, node.Children = -1, false, children
			}
		default:
			s.fail(item, false, fmt.Errorf("不支持的引用文档类型"))
		}
	}
	return nodes, nil
}

func (s *swImport) fail(item *SolidWorksOccurrence, missing bool, err error) {
	item.Source.Unavailable = true
	message := []rune(err.Error())
	item.Issue = string(message[:min(240, len(message))])
	if missing {
		s.report.Missing++
		item.Status = "missing"
	} else {
		s.report.Unsupported++
		item.Status = "unsupported"
	}
}

func (s *swImport) locate(scene *swScene, target *swSourceFile, src *cad.SolidWorksInstance, ext string) (swFileKey, error) {
	if !src.Virtual {
		loc, err := s.search.resolve(scene.root.Path, target.Path, ext)
		return swFileKey{location: loc}, err
	}
	base := strings.TrimSuffix(src.File, filepath.Ext(src.File))
	name, _, _ := strings.Cut(base, "^")
	if name == "" {
		return swFileKey{}, fmt.Errorf("虚拟组件没有有效名称")
	}
	var match string
	for key, read := range scene.streams {
		if read == nil || !strings.HasPrefix(key, "VirtualComp/") {
			continue
		}
		stem := strings.TrimPrefix(key, "VirtualComp/")
		if strings.EqualFold(stem, name) || strings.EqualFold(stem, base) || strings.EqualFold(stem, src.File) {
			if match != "" {
				return swFileKey{}, fmt.Errorf("虚拟组件名称有歧义")
			}
			match = key
		}
	}
	if match == "" {
		return swFileKey{}, fmt.Errorf("缺少内嵌虚拟组件")
	}
	return swFileKey{owner: scene, virtual: match}, nil
}

// Bound both the compressed files presented to the translators and the
// resulting archive. Instance-weighted geometry limits are checked again in
// cad.NewImportedAssembly before the first assembly rebuild.
func (s *swImport) source(key swFileKey) (io.ReaderAt, int64, *os.File, error) {
	const total = 256 << 20
	if key.owner != nil {
		b := key.owner.streams.read(key.virtual, min(partLimit, int(total-s.inputBytes)))
		if len(b) < 512 {
			return nil, 0, nil, fmt.Errorf("虚拟组件校验失败或容量超限")
		}
		s.inputBytes += int64(len(b))
		return bytes.NewReader(b), int64(len(b)), nil, nil
	}
	f, n, err := key.location.open()
	if err != nil {
		return nil, 0, nil, err
	}
	if n > total-s.inputBytes {
		f.Close()
		return nil, 0, nil, fmt.Errorf("装配引用累计超过 256 MiB")
	}
	s.inputBytes += n
	return f, n, f, nil
}

func (s *swImport) externalScene(scene *swScene, target *swSourceFile, item *SolidWorksOccurrence) (*swScene, *swAssemblyModel, error) {
	key, err := s.locate(scene, target, &item.Source, ".sldasm")
	if err != nil {
		return nil, nil, err
	}
	child := s.scenes[key]
	if child == nil {
		if len(s.scenes) >= 64 {
			return nil, nil, fmt.Errorf("外部子装配文件超过 64 个")
		}
		f, size, handle, err := s.source(key)
		if err != nil {
			return nil, nil, err
		}
		if handle != nil {
			s.closers = append(s.closers, handle)
		}
		c := swStreams(f, size)
		t, err := readSWTree(c)
		if err != nil {
			return nil, nil, err
		}
		child = &swScene{tree: t, streams: c}
		s.scenes[key] = child
	}
	root, cfg, err := child.tree.selectModel(item.Source.ConfigurationID, item.Source.Configuration)
	if err != nil {
		return nil, nil, err
	}
	child.root = child.tree.files[root.FileID]
	if swWrongSource(target.Created, child.root.Created) {
		return nil, nil, fmt.Errorf("子装配创建标识不匹配")
	}
	s.report.Stale = s.report.Stale || bool(cfg.Stale)
	return child, root, nil
}

func swWrongSource(expected, actual string) bool {
	return expected != "" && actual != "" && expected != "0" && actual != "0" && expected != actual
}

func (s *swImport) part(scene *swScene, target *swSourceFile, model *swAssemblyModel, item *SolidWorksOccurrence, node *cad.ImportedNode) {
	src := &item.Source
	file, err := s.locate(scene, target, src, ".sldprt")
	var renamed swPartIdentity
	if err == errSWReferenceMissing && !src.Virtual && len(s.search.extra) > 0 {
		renamed = swRecordedPart(target, model)
		file.location, err = s.search.renamedPart(s.ctx, renamed)
		if err == nil {
			src.ResolvedFile = filepath.Base(file.location.rel)
			s.report.RenamedInstances++
		}
	}
	if err != nil {
		s.fail(item, true, err)
		return
	}
	item.Status = "available"
	if s.options.ReportOnly {
		return
	}
	key := swPartKey{swFileKey: file, id: src.ConfigurationID, created: target.Created, renamed: renamed}
	if result, ok := s.partCache[key]; ok {
		s.attachPart(item, node, result)
		return
	}
	ref := swPartTarget{item, node}
	if p := s.pending; p != nil && p.key == key {
		p.targets = append(p.targets, ref)
		return
	}
	if len(s.parts) >= 255 {
		s.finishPart() // resolve the final slot before reserving another
	}
	p := &swPartRead{key: key, targets: []swPartTarget{ref}}
	if err := s.startPart(p, src.File); err != nil {
		result := swPartResult{err: err}
		s.partCache[key] = result
		s.attachPart(item, node, result)
		return
	}
	// The next read may already be running, but results always commit
	// in traversal order. Only the caller mutates the graph and budgets.
	s.finishPart()
	s.pending = p
	if p.done == nil {
		s.finishPart()
	}
}

type swPartTarget struct {
	item *SolidWorksOccurrence
	node *cad.ImportedNode
}

type swPartRead struct {
	key     swPartKey
	targets []swPartTarget
	virtual swVirtualPart
	done    chan struct{}
	reused  bool
	result  swPartResult
	body    *cad.ImportedBody
	hit     bool
}

func (s *swImport) finishPart() {
	p := s.pending
	if p == nil {
		return
	}
	s.pending = nil
	if p.done != nil {
		<-p.done
	}
	result := p.result
	if result.err == nil && !p.reused {
		result.index, result.mixed, result.err = s.addPart(p)
		if result.err == nil && p.hit {
			s.report.CachedDefinitions++
		}
	}
	s.partCache[p.key] = result
	for _, ref := range p.targets {
		s.attachPart(ref.item, ref.node, result)
	}
}

func (s *swImport) attachPart(item *SolidWorksOccurrence, node *cad.ImportedNode, result swPartResult) {
	src := &item.Source
	if result.err != nil {
		s.fail(item, false, result.err)
		return
	}
	meta := s.parts[result.index].Parasolid
	if meta.ConfigurationName != "" && src.Configuration != "" && !strings.EqualFold(meta.ConfigurationName, src.Configuration) {
		s.fail(item, false, fmt.Errorf("引用配置名称与源文件不符"))
		return
	}
	// A translated definition is not loaded until at least one occurrence
	// agrees with its saved configuration name.
	if s.loadedParts == nil {
		s.loadedParts = map[int]bool{}
	}
	if !s.loadedParts[result.index] {
		s.loadedParts[result.index] = true
		s.report.Definitions++
	}
	node.Style.Material = meta.Material
	if meta.MaterialDensity > 0 {
		node.Style.Density = meta.MaterialDensity
	} else if material, ok := cad.ExactMaterial(meta.Material); ok {
		node.Style.Density = material.Density
	}
	node.Part, node.Suppressed = result.index, false
	item.Status = "loaded"
	s.report.Loaded++
	if result.mixed {
		s.report.MixedInstances++
	}
}

func (s *swImport) startPart(p *swPartRead, name string) error {
	key := p.key
	file, size, handle, err := s.source(key.swFileKey)
	if err != nil {
		return err
	}
	if handle != nil {
		// A successful asynchronous read takes ownership of the file.
		defer func() {
			if p.done == nil {
				handle.Close()
			}
		}()
	}
	virtual := &p.virtual
	if key.owner != nil {
		hasher := sha256.New()
		if _, err := io.Copy(hasher, io.NewSectionReader(file, 0, size)); err != nil {
			return err
		}
		copy(virtual.sum[:], hasher.Sum(nil))
		virtual.name, virtual.id, virtual.created = key.virtual, key.id, key.created
		if found, ok := s.virtualParts[*virtual]; ok {
			p.result, p.reused = found, true
			return nil
		}
	}
	if len(s.parts) >= 256 {
		return fmt.Errorf("独立零件配置超过 256 个")
	}
	streams := swStreams(file, size)
	if err := key.checkRenamed(streams); err != nil {
		return err
	}
	if streams["Contents/Config-"+key.id+"-Partition"] == nil {
		return fmt.Errorf("没有配置 %s 的已保存实体分区", key.id)
	}
	var header struct {
		Created string `xml:"id,attr"`
	}
	if keywords := streams.read("swXmlContents/KeyWords", 2<<20); len(keywords) > 0 &&
		xml.Unmarshal(bytes.TrimPrefix(keywords, []byte{0x86}), &header) == nil &&
		swWrongSource(key.created, header.Created) {
		return fmt.Errorf("同名零件创建标识与装配引用不符")
	}
	if s.verified != nil {
		p.body, err = s.verified[key.virtual].readback(name, key.id, virtual.sum)
		return err
	}
	read := func() {
		doc, hit, err := readSolidWorksPart(s.ctx, name, "skip", key.id, s.cache, func(w io.Writer) error {
			_, e := io.CopyN(w, io.NewSectionReader(file, 0, size), size)
			return e
		})
		if err != nil {
			p.result.err = err
			return
		}
		p.body, p.hit = doc.Imported, hit
	}
	// Overlap at most two small independent translations. A large input,
	// a single CPU or low available memory keeps the original serial path.
	if size > 4<<20 || runtime.GOMAXPROCS(0) < 2 || !swWorkerHeadroom() {
		s.finishPart()
		read()
		return nil
	}
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		if handle != nil {
			defer handle.Close()
		}
		read()
	}()
	return nil
}

func (s *swImport) addPart(p *swPartRead) (int, bool, error) {
	body := p.body
	if len(body.Archive) > partLimit-s.archiveBytes {
		return 0, false, fmt.Errorf("装配实体归档累计超限")
	}
	metrics, _, err := body.ExchangeData()
	if err != nil {
		return 0, false, err
	}
	if metrics.Solids == 0 {
		return 0, false, fmt.Errorf("零件仅含开放曲面，装配需要封闭实体")
	}
	s.archiveBytes += len(body.Archive)
	s.parts = append(s.parts, body)
	if p.key.owner != nil {
		if s.virtualParts == nil {
			s.virtualParts = make(map[swVirtualPart]swPartResult)
		}
		s.virtualParts[p.virtual] = swPartResult{index: len(s.parts) - 1, mixed: metrics.SurfaceFaces > 0}
	}
	return len(s.parts) - 1, metrics.SurfaceFaces > 0, nil
}
