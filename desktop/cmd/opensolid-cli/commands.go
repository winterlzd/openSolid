package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/command"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type docKind string

const (
	kindPart     docKind = "part"
	kindAssembly docKind = "assembly"
	kindDrawing  docKind = "drawing"
)

type loadedDoc struct {
	assemblyLoad cad.AssemblyLoad
	kind         docKind
	path         string
	part         *cad.Document
	assembly     *cad.AssemblyDoc
	drawing      *cad.DrawingDoc
}

// diskPartResolver implements cad.PartResolver for headless CLI builds/exports.
type diskPartResolver struct {
	baseDir string
	parts   map[string]cachedPart
	asms    map[string]cachedAsm
}

type cachedPart struct {
	doc   *cad.Document
	build *cad.BuildResult
}

type cachedAsm struct {
	doc   *cad.AssemblyDoc
	build *cad.AssemblyBuildResult
}

func newDiskPartResolver(docPath string) *diskPartResolver {
	return &diskPartResolver{
		baseDir: filepath.Dir(docPath),
		parts:   make(map[string]cachedPart),
		asms:    make(map[string]cachedAsm),
	}
}

func (r *diskPartResolver) resolveFilePath(p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	candidate := filepath.Clean(filepath.Join(r.baseDir, p))
	// Explicit sibling links belong to the referring file. A missing part
	// must never resolve to an unrelated file in the process directory.
	if strings.HasPrefix(p, "./") {
		return candidate
	}
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return filepath.Clean(p)
}

func (r *diskPartResolver) ResolvePart(_ string, path string) (*cad.Document, *cad.BuildResult, error) {
	resolved := r.resolveFilePath(path)
	if resolved == "" {
		return nil, nil, fmt.Errorf("未找到引用的零件")
	}
	if c, ok := r.parts[resolved]; ok {
		return c.doc, c.build, nil
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, nil, err
	}
	doc, err := cad.UnmarshalDocument(data)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(doc.Title) == "" {
		doc.Title = strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved))
	}
	build := doc.Rebuild()
	if err := r.ResolveScaleCenters(doc, build); err != nil {
		return nil, nil, err
	}
	r.parts[resolved] = cachedPart{doc: doc, build: build}
	return doc, build, nil
}

func (r *diskPartResolver) ResolveScaleCenters(d *cad.Document, b *cad.BuildResult) error {
	return exchange.ResolveScaleCenters(context.Background(), d, b)
}

func (r *diskPartResolver) ResolveAssembly(_ string, path string) (*cad.AssemblyDoc, *cad.AssemblyBuildResult, error) {
	resolved := r.resolveFilePath(path)
	if resolved == "" {
		return nil, nil, fmt.Errorf("未找到引用的装配体")
	}
	if c, ok := r.asms[resolved]; ok {
		return c.doc, c.build, nil
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, nil, err
	}
	var load cad.AssemblyLoad
	asm, err := load.Unmarshal(data)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(asm.Title) == "" {
		asm.Title = strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved))
	}
	child := *r
	child.baseDir = filepath.Dir(resolved)
	build := load.Rebuild(asm, &child)
	r.asms[resolved] = cachedAsm{doc: asm, build: build}
	return asm, build, nil
}

func detectDocKind(path string, data []byte) docKind {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".osa":
		return kindAssembly
	case ".osdrw":
		return kindDrawing
	case ".osd":
		return kindPart
	}
	var probe struct {
		DocKind    string          `json:"docKind"`
		Components json.RawMessage `json:"components"`
		Sheets     json.RawMessage `json:"sheets"`
	}
	if err := json.Unmarshal(data, &probe); err == nil {
		switch strings.ToLower(strings.TrimSpace(probe.DocKind)) {
		case "assembly":
			return kindAssembly
		case "drawing":
			return kindDrawing
		case "part":
			return kindPart
		}
		if len(probe.Sheets) > 0 && string(probe.Sheets) != "null" {
			return kindDrawing
		}
		if len(probe.Components) > 0 && string(probe.Components) != "null" {
			return kindAssembly
		}
	}
	return kindPart
}

func loadDocument(path string) (*loadedDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	k := detectDocKind(path, data)
	out := &loadedDoc{kind: k, path: path}
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	switch k {
	case kindAssembly:
		asm, err := out.assemblyLoad.Unmarshal(data)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(asm.Title) == "" {
			asm.Title = title
		}
		out.assembly = asm
	case kindDrawing:
		drw, err := cad.UnmarshalDrawing(data)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(drw.Title) == "" {
			drw.Title = title
		}
		out.drawing = drw
	default:
		doc, err := cad.UnmarshalDocument(data)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(doc.Title) == "" {
			doc.Title = title
		}
		out.part = doc
	}
	return out, nil
}

// writeFileAtomic writes via a temporary file in the destination directory and renames atomically.
func writeFileAtomic(dst string, write func(f *os.File) error) error {
	dir := filepath.Dir(dst)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".opensolid-cli-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	err = write(tmp)
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// stringSliceFlag allows repeatable --set flags.
type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ", ") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// parseInterspersedFlags supports flags placed either before or after positional arguments.
func parseInterspersedFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flagsOnly []string
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flagsOnly = append(flagsOnly, arg)
			if strings.Contains(arg, "=") {
				continue
			}
			name := strings.TrimLeft(arg, "-")
			f := fs.Lookup(name)
			if f != nil {
				if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					i++
					flagsOnly = append(flagsOnly, args[i])
				}
			}
			continue
		}
		positional = append(positional, arg)
	}
	if err := fs.Parse(flagsOnly); err != nil {
		return nil, err
	}
	positional = append(positional, fs.Args()...)
	return positional, nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func resolveConfigRow(doc *cad.Document, configName string) (*cad.DesignRow, error) {
	if doc == nil || doc.Design == nil || len(doc.Design.Rows) == 0 {
		return nil, fmt.Errorf("document has no design configurations")
	}
	target := strings.TrimSpace(configName)
	for _, r := range doc.Design.Rows {
		if r != nil && r.ID == target {
			return r, nil
		}
	}
	for _, r := range doc.Design.Rows {
		if r != nil && r.Name == target {
			return r, nil
		}
	}
	var ciMatch *cad.DesignRow
	for _, r := range doc.Design.Rows {
		if r != nil && strings.EqualFold(r.Name, target) {
			if ciMatch != nil {
				return nil, fmt.Errorf("configuration name %q is ambiguous", configName)
			}
			ciMatch = r
		}
	}
	if ciMatch != nil {
		return ciMatch, nil
	}
	return nil, fmt.Errorf("configuration %q not found", configName)
}

func applyPartConfigAndSets(doc *cad.Document, configName string, sets []string) (*cad.Document, *cad.BuildResult, error) {
	cur := doc
	var build *cad.BuildResult
	if strings.TrimSpace(configName) != "" {
		row, err := resolveConfigRow(cur, configName)
		if err != nil {
			return nil, nil, err
		}
		var aErr error
		cur, build, aErr = cur.ApplyDesign(cad.DesignChange{Action: "activate", ID: row.ID})
		if aErr != nil {
			return nil, nil, aErr
		}
	}
	if len(sets) > 0 {
		ds := cur.DesignState()
		paramKeys := make(map[string]bool, len(ds.Parameters))
		labelToKey := make(map[string]string, len(ds.Parameters))
		ambiguousLabel := make(map[string]bool)
		for _, p := range ds.Parameters {
			paramKeys[p.Key] = true
			normLbl := strings.ToLower(strings.TrimSpace(p.Label))
			if normLbl != "" {
				if _, exists := labelToKey[normLbl]; exists {
					ambiguousLabel[normLbl] = true
				} else {
					labelToKey[normLbl] = p.Key
				}
			}
		}
		varNames := make(map[string]bool, len(ds.Variables))
		for _, v := range ds.Variables {
			varNames[v.Name] = true
		}

		params := map[string]string{}
		vars := map[string]string{}
		for _, item := range sets {
			eq := strings.IndexByte(item, '=')
			if eq <= 0 {
				return nil, nil, fmt.Errorf("invalid --set %q (expected name=value)", item)
			}
			k := strings.TrimSpace(item[:eq])
			v := strings.TrimSpace(item[eq+1:])
			if k == "" || v == "" {
				return nil, nil, fmt.Errorf("invalid --set %q (empty name or value)", item)
			}
			switch {
			case paramKeys[k]:
				params[k] = v
			case varNames[k]:
				vars[k] = v
			default:
				normK := strings.ToLower(k)
				if mapped, ok := labelToKey[normK]; ok && !ambiguousLabel[normK] {
					params[mapped] = v
				} else {
					return nil, nil, fmt.Errorf("unknown parameter or variable %q", k)
				}
			}
		}
		var aErr error
		cur, build, aErr = cur.ApplyDesign(cad.DesignChange{
			Action:     "set",
			Parameters: params,
			Variables:  vars,
		})
		if aErr != nil {
			return nil, nil, aErr
		}
	}
	if build == nil {
		build = cur.Rebuild()
	}
	return cur, build, nil
}

// --- Subcommand: build ---

func cmdBuild(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var sets stringSliceFlag
	fs.Var(&sets, "set", "Set parameter or variable (name=value), repeatable")
	configName := fs.String("config", "", "Configuration ID or name to activate")
	outPath := fs.String("out", "", "Output path (defaults to overwriting input file)")
	asJSON := fs.Bool("json", false, "Emit JSON output")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: opensolid-cli build <file> [--set name=val ...] [--config name] [--out path] [--json]")
		return 2
	}
	inPath := pos[0]
	targetPath := strings.TrimSpace(*outPath)
	if targetPath == "" {
		targetPath = inPath
	}

	loaded, err := loadDocument(inPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading %s: %v\n", inPath, err)
		return 1
	}

	resolver := newDiskPartResolver(inPath)
	switch loaded.kind {
	case kindPart:
		doc, build, err := applyPartConfigAndSets(loaded.part, *configName, sets)
		if err != nil {
			fmt.Fprintf(stderr, "build failed: %v\n", err)
			return 1
		}
		if err := doc.CheckGeometryHistory(build); err != nil {
			fmt.Fprintf(stderr, "build error: %v\n", err)
			return 1
		}
		raw, err := doc.Marshal()
		if err != nil {
			fmt.Fprintf(stderr, "marshal failed: %v\n", err)
			return 1
		}
		if err := writeFileAtomic(targetPath, func(f *os.File) error { _, err := f.Write(raw); return err }); err != nil {
			fmt.Fprintf(stderr, "save failed: %v\n", err)
			return 1
		}
		if *asJSON {
			ds := doc.DesignState()
			_ = writeJSON(stdout, map[string]any{
				"file":       targetPath,
				"docKind":    "part",
				"title":      doc.Title,
				"activeId":   ds.ActiveID,
				"bodyCount":  len(build.Bodies),
				"volume":     build.Volume,
				"warnings":   build.Warnings,
				"parameters": ds.Parameters,
			})
		} else {
			fmt.Fprintf(stdout, "built %s -> %s (%d bodies, volume %.2f mm³)\n", inPath, targetPath, len(build.Bodies), build.Volume)
		}
		return 0

	case kindAssembly:
		if len(sets) > 0 || *configName != "" {
			fmt.Fprintln(stderr, "--set and --config are only supported on part (.osd) files")
			return 2
		}
		build := loaded.assemblyLoad.Rebuild(loaded.assembly, resolver)
		if err := loaded.assembly.CheckModel(build); err != nil {
			fmt.Fprintf(stderr, "assembly build error: %v\n", err)
			return 1
		}
		raw, err := cad.MarshalAssembly(loaded.assembly)
		if err != nil {
			fmt.Fprintf(stderr, "marshal failed: %v\n", err)
			return 1
		}
		if err := writeFileAtomic(targetPath, func(f *os.File) error { _, err := f.Write(raw); return err }); err != nil {
			fmt.Fprintf(stderr, "save failed: %v\n", err)
			return 1
		}
		if *asJSON {
			_ = writeJSON(stdout, map[string]any{
				"file":           targetPath,
				"docKind":        "assembly",
				"title":          loaded.assembly.Title,
				"componentCount": len(build.Components),
				"solverStatus":   build.Solve.Status,
			})
		} else {
			fmt.Fprintf(stdout, "built assembly %s -> %s (%d components, solver=%s)\n", inPath, targetPath, len(build.Components), build.Solve.Status)
		}
		return 0

	case kindDrawing:
		if len(sets) > 0 || *configName != "" {
			fmt.Fprintln(stderr, "--set and --config are only supported on part (.osd) files")
			return 2
		}
		sh := loaded.drawing.ActiveSheet()
		if sh == nil {
			fmt.Fprintln(stderr, "drawing has no sheets")
			return 1
		}
		build := loaded.drawing.Rebuild(sh.ID, resolver)
		if err := sh.CheckExport(build); err != nil {
			fmt.Fprintf(stderr, "drawing build error: %v\n", err)
			return 1
		}
		raw, err := loaded.drawing.Marshal()
		if err != nil {
			fmt.Fprintf(stderr, "marshal failed: %v\n", err)
			return 1
		}
		if err := writeFileAtomic(targetPath, func(f *os.File) error { _, err := f.Write(raw); return err }); err != nil {
			fmt.Fprintf(stderr, "save failed: %v\n", err)
			return 1
		}
		if *asJSON {
			_ = writeJSON(stdout, map[string]any{
				"file":    targetPath,
				"docKind": "drawing",
				"title":   loaded.drawing.Title,
				"sheets":  len(loaded.drawing.Sheets),
			})
		} else {
			fmt.Fprintf(stdout, "built drawing %s -> %s (%d sheets)\n", inPath, targetPath, len(loaded.drawing.Sheets))
		}
		return 0
	}
	return 1
}

// --- Subcommand: inspect ---

// --exact must report the same integrated measurements in the short text,
// top-level JSON and exactReport. Display bounds still come from the preview.
func useExactMeasurements(mp *cad.MassPropertiesResult, report exchange.Report) {
	mp.Volume, mp.Area = report.Model.Volume, report.Model.Area
	if mass := report.MassProperties; mass != nil {
		mp.Mass, mp.Density, mp.CenterOfMass = mass.Mass, mass.Density, mass.CenterOfMass
		mp.InertiaCOM, mp.InertiaOrig = mass.InertiaCOM, mass.InertiaOrig
	}
}

func cmdInspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Emit JSON output")
	exactFlag := fs.Bool("exact", false, "Run OCCT exact B-Rep inspection")
	density := fs.Float64("density", 0, "Optional density override in kg/m³")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: opensolid-cli inspect <file> [--json] [--exact] [--density kg/m3]")
		return 2
	}
	inPath := pos[0]
	loaded, err := loadDocument(inPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading %s: %v\n", inPath, err)
		return 1
	}
	resolver := newDiskPartResolver(inPath)

	switch loaded.kind {
	case kindPart:
		build := loaded.part.Rebuild()
		if err := activateOutput(loaded.part, build); err != nil {
			build.Warnings = append(build.Warnings, err.Error())
		}
		summary, caps := loaded.part.ExactReadiness(build)
		mp := cad.ComputeDocumentMassProperties(loaded.part, build.OutputBodies(), *density)
		feats := loaded.part.Summary(build)
		ds := loaded.part.DesignState()
		health := build.SolidCheck()

		var exactReport *exchange.Report
		if *exactFlag {
			if !summary.Ready {
				msg := summary.WarningEN
				if msg == "" {
					msg = summary.SummaryEN
				}
				fmt.Fprintf(stderr, "exact inspection blocked: %s\n", msg)
				return 1
			}
			plan, err := loaded.part.ExactHistory(build)
			if err != nil {
				fmt.Fprintf(stderr, "exact history error: %v\n", err)
				return 1
			}
			rep, err := exchange.InspectPart(build.ExportPlan(plan), *density)
			if err != nil {
				fmt.Fprintf(stderr, "exact inspection failed: %v\n", err)
				return 1
			}
			useExactMeasurements(&mp, rep)
			exactReport = &rep
		}

		payload := map[string]any{
			"file":             inPath,
			"docKind":          "part",
			"title":            loaded.part.Title,
			"units":            loaded.part.Units,
			"sketchCount":      len(loaded.part.Sketches),
			"featureCount":     len(feats),
			"features":         feats,
			"bodyCount":        len(build.Bodies),
			"surfaceCount":     len(build.Surfaces),
			"watertight":       health.Valid,
			"openEdges":        health.OpenEdges,
			"nonManifoldEdges": health.NonManifoldEdges,
			"invertedBodies":   health.InvertedBodies,
			"volume":           mp.Volume,
			"area":             mp.Area,
			"mass":             mp.Mass,
			"density":          mp.Density,
			"centerOfMass":     mp.CenterOfMass,
			"boundsMin":        mp.BoundsMin,
			"boundsMax":        mp.BoundsMax,
			"configurations":   ds.Configurations,
			"parameters":       ds.Parameters,
			"variables":        ds.Variables,
			"exactReadiness":   summary,
			"capabilities":     caps,
			"warnings":         build.Warnings,
			"error":            build.Error,
		}
		if exactReport != nil {
			payload["exactReport"] = exactReport
			if exactReport.MassSource != "" {
				payload["massSource"] = exactReport.MassSource
			}
		}
		if *asJSON {
			_ = writeJSON(stdout, payload)
		} else {
			fmt.Fprintf(stdout, "Part: %s (%s)\n", loaded.part.Title, inPath)
			fmt.Fprintf(stdout, "Units: %s | Sketches: %d | Features: %d | Bodies: %d | Surfaces: %d\n",
				loaded.part.Units, len(loaded.part.Sketches), len(feats), len(build.Bodies), len(build.Surfaces))
			fmt.Fprintf(stdout, "Volume: %.3f mm³ | Area: %.3f mm² | Mass: %.5f kg (density %.1f kg/m³)\n",
				mp.Volume, mp.Area, mp.Mass, mp.Density)
			fmt.Fprintf(stdout, "Watertight: %v (openEdges=%d, nonManifoldEdges=%d, inverted=%d)\n", health.Valid, health.OpenEdges, health.NonManifoldEdges, health.InvertedBodies)
			fmt.Fprintf(stdout, "Exact Readiness: ready=%v (%s)\n", summary.Ready, summary.SummaryEN)
			if len(feats) > 0 {
				fmt.Fprintln(stdout, "Features:")
				for _, f := range feats {
					status := "ok"
					if f.Suppressed {
						status = "suppressed"
					} else if f.Error != "" {
						status = "error: " + f.Error
					}
					fmt.Fprintf(stdout, "  - %s (%s, kind=%s, op=%s) [%s]\n", f.ID, f.Name, f.Kind, f.Op, status)
				}
			}
			if exactReport != nil {
				fmt.Fprintf(stdout, "Exact OCCT (%s): solids=%d shells=%d faces=%d edges=%d volume=%.3f area=%.3f\n",
					exactReport.Kernel, exactReport.Model.Solids, exactReport.Model.Shells, exactReport.Model.Faces, exactReport.Model.Edges,
					exactReport.Model.Volume, exactReport.Model.Area)
			}
		}
		return 0

	case kindAssembly:
		build := loaded.assemblyLoad.Rebuild(loaded.assembly, resolver)
		summary, caps := loaded.assembly.ExactReadiness(build)
		mp := cad.ComputeAssemblyMassProperties(loaded.assembly, build)

		var exactReport *exchange.Report
		if *exactFlag {
			if !summary.Ready && (!summary.HasOpenSurface || summary.MeshOnlyCount > 0) {
				msg := summary.WarningEN
				if msg == "" {
					msg = summary.SummaryEN
				}
				fmt.Fprintf(stderr, "exact assembly inspection blocked: %s\n", msg)
				return 1
			}
			plan, err := loaded.assembly.ExactAssemblyWithSheets(build)
			if err != nil {
				fmt.Fprintf(stderr, "exact assembly plan error: %v\n", err)
				return 1
			}
			rep, err := exchange.EvaluateAssembly(plan, "", nil)
			if err != nil {
				fmt.Fprintf(stderr, "exact assembly inspection failed: %v\n", err)
				return 1
			}
			useExactMeasurements(&mp.MassPropertiesResult, rep)
			exactReport = &rep
		}

		payload := map[string]any{
			"file":           inPath,
			"docKind":        "assembly",
			"title":          loaded.assembly.Title,
			"units":          loaded.assembly.Units,
			"componentCount": mp.ComponentCount,
			"mateCount":      len(loaded.assembly.Mates),
			"solverStatus":   build.Solve.Status,
			"totalDof":       build.Solve.TotalDOF,
			"volume":         mp.Volume,
			"area":           mp.Area,
			"mass":           mp.Mass,
			"density":        mp.Density,
			"centerOfMass":   mp.CenterOfMass,
			"components":     mp.Components,
			"exactReadiness": summary,
			"capabilities":   caps,
			"warnings":       build.Warnings,
			"treeError":      build.TreeError,
		}
		if exactReport != nil {
			payload["exactReport"] = exactReport
		}
		if *asJSON {
			_ = writeJSON(stdout, payload)
		} else {
			fmt.Fprintf(stdout, "Assembly: %s (%s)\n", loaded.assembly.Title, inPath)
			fmt.Fprintf(stdout, "Components: %d | Mates: %d | Solver: %s (DOF=%d)\n",
				mp.ComponentCount, len(loaded.assembly.Mates), build.Solve.Status, build.Solve.TotalDOF)
			fmt.Fprintf(stdout, "Volume: %.3f mm³ | Area: %.3f mm² | Mass: %.5f kg\n", mp.Volume, mp.Area, mp.Mass)
			fmt.Fprintf(stdout, "Exact Readiness: ready=%v (%s)\n", summary.Ready, summary.SummaryEN)
			if exactReport != nil {
				fmt.Fprintf(stdout, "Exact OCCT (%s): instances=%d solids=%d faces=%d volume=%.3f\n",
					exactReport.Kernel, exactReport.Instances, exactReport.Model.Solids, exactReport.Model.Faces, exactReport.Model.Volume)
			}
		}
		return 0

	case kindDrawing:
		if *exactFlag {
			fmt.Fprintln(stderr, "--exact is only supported for part and assembly documents")
			return 2
		}
		sh := loaded.drawing.ActiveSheet()
		var build *cad.DrawingBuildResult
		var exportErr error
		if sh != nil {
			build = loaded.drawing.Rebuild(sh.ID, resolver)
			exportErr = sh.CheckExport(build)
		}
		sheets := make([]map[string]any, 0, len(loaded.drawing.Sheets))
		for _, s := range loaded.drawing.Sheets {
			sheets = append(sheets, map[string]any{
				"id":          s.ID,
				"name":        s.Name,
				"paperSize":   s.PaperSize,
				"orientation": s.Orientation,
				"scale":       s.Scale,
				"viewCount":   len(s.Views),
				"active":      sh != nil && s.ID == sh.ID,
			})
		}
		payload := map[string]any{
			"file":          inPath,
			"docKind":       "drawing",
			"title":         loaded.drawing.Title,
			"activeSheetId": loaded.drawing.ActiveSheetID,
			"sheets":        sheets,
			"exportReady":   exportErr == nil,
			"exportError":   errStr(exportErr),
		}
		if sh != nil {
			payload["viewCount"] = len(sh.Views)
			payload["dimensionCount"] = len(sh.Dimensions)
			payload["noteCount"] = len(sh.Notes)
			payload["bomCount"] = len(sh.BOMTables)
		}
		if *asJSON {
			_ = writeJSON(stdout, payload)
		} else {
			fmt.Fprintf(stdout, "Drawing: %s (%s)\n", loaded.drawing.Title, inPath)
			fmt.Fprintf(stdout, "Sheets: %d | Active: %s | ExportReady: %v\n", len(loaded.drawing.Sheets), loaded.drawing.ActiveSheetID, exportErr == nil)
			if sh != nil {
				fmt.Fprintf(stdout, "Active Sheet: %s (%s %s) | Views: %d | Dims: %d | Notes: %d\n",
					sh.Name, sh.PaperSize, sh.Orientation, len(sh.Views), len(sh.Dimensions), len(sh.Notes))
			}
		}
		return 0
	}
	return 1
}

// --- Subcommand: export ---

func cmdExport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	formatFlag := fs.String("format", "", "Export format: step|step-exact|brep|iges|sldprt|sldasm|slddrw|stl|obj|3mf|glb|urdf|mjcf|sdf|usda|dxf|svg|pdf|pdf-all")
	outFlag := fs.String("out", "", "Output file path (or directory/prefix for --config all / urdf)")
	configFlag := fs.String("config", "", "Configuration name/ID or 'all' for batch export")
	sketchIDFlag := fs.String("sketch", "", "Sketch ID for part DXF export")
	asJSON := fs.Bool("json", false, "Emit JSON output")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 || strings.TrimSpace(*formatFlag) == "" || strings.TrimSpace(*outFlag) == "" {
		fmt.Fprintln(stderr, "usage: opensolid-cli export <file> --format step|step-exact|brep|iges|sldprt|sldasm|slddrw|stl|obj|3mf|glb|urdf|mjcf|sdf|usda|dxf|svg|pdf|pdf-all --out <path> [--config all|name]")
		return 2
	}
	inPath := pos[0]
	format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(*formatFlag), "."))
	outPath := strings.TrimSpace(*outFlag)
	configArg := strings.TrimSpace(*configFlag)
	if !strings.EqualFold(configArg, "all") {
		if err := exchange.ValidateSolidWorksExtension(format, outPath); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}

	loaded, err := loadDocument(inPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading %s: %v\n", inPath, err)
		return 1
	}
	resolver := newDiskPartResolver(inPath)

	if strings.EqualFold(configArg, "all") {
		if loaded.kind != kindPart {
			fmt.Fprintln(stderr, "--config all is only supported on part (.osd) files")
			return 2
		}
		results, err := exportPartBatchConfigs(loaded.part, inPath, format, outPath, *sketchIDFlag)
		if err != nil {
			fmt.Fprintf(stderr, "batch export failed: %v\n", err)
			return 1
		}
		if *asJSON {
			_ = writeJSON(stdout, map[string]any{"format": format, "exports": results})
		} else {
			for _, item := range results {
				fmt.Fprintf(stdout, "exported [%s] -> %s (%d bytes, mode=%s)\n", item.ConfigName, item.Path, item.Bytes, item.Mode)
			}
		}
		return 0
	}

	switch loaded.kind {
	case kindPart:
		doc, build, err := applyPartConfigAndSets(loaded.part, configArg, nil)
		if err != nil {
			fmt.Fprintf(stderr, "configuration error: %v\n", err)
			return 1
		}
		mode, bytesWritten, err := exportPartSingle(doc, build, format, outPath, *sketchIDFlag)
		if err != nil {
			fmt.Fprintf(stderr, "export failed: %v\n", err)
			return 1
		}
		if *asJSON {
			_ = writeJSON(stdout, map[string]any{"path": outPath, "format": format, "mode": mode, "bytes": bytesWritten})
		} else {
			fmt.Fprintf(stdout, "exported %s -> %s (%d bytes, mode=%s)\n", inPath, outPath, bytesWritten, mode)
		}
		return 0

	case kindAssembly:
		if configArg != "" {
			fmt.Fprintln(stderr, "--config is only supported on part (.osd) files")
			return 2
		}
		build := loaded.assemblyLoad.Rebuild(loaded.assembly, resolver)
		mode, bytesWritten, err := exportAssemblySingle(loaded.assembly, build, format, outPath)
		if err != nil {
			fmt.Fprintf(stderr, "assembly export failed: %v\n", err)
			return 1
		}
		if *asJSON {
			_ = writeJSON(stdout, map[string]any{"path": outPath, "format": format, "mode": mode, "bytes": bytesWritten})
		} else {
			fmt.Fprintf(stdout, "exported %s -> %s (%d bytes, mode=%s)\n", inPath, outPath, bytesWritten, mode)
		}
		return 0

	case kindDrawing:
		if configArg != "" {
			fmt.Fprintln(stderr, "--config is only supported on part (.osd) files")
			return 2
		}
		bytesWritten, err := exportDrawingSingle(loaded.drawing, "", format, outPath, resolver)
		if err != nil {
			fmt.Fprintf(stderr, "drawing export failed: %v\n", err)
			return 1
		}
		if *asJSON {
			_ = writeJSON(stdout, map[string]any{"path": outPath, "format": format, "bytes": bytesWritten})
		} else {
			fmt.Fprintf(stdout, "exported %s -> %s (%d bytes)\n", inPath, outPath, bytesWritten)
		}
		return 0
	}
	return 1
}

type batchExportItem struct {
	ConfigID   string `json:"configId"`
	ConfigName string `json:"configName"`
	Path       string `json:"path"`
	Format     string `json:"format"`
	Mode       string `json:"mode"`
	Bytes      int64  `json:"bytes"`
}

func exportPartBatchConfigs(doc *cad.Document, inPath, format, outSpec, sketchID string) ([]batchExportItem, error) {
	type cfgRow struct {
		id   string
		name string
	}
	var rows []cfgRow
	if doc.Design != nil && len(doc.Design.Rows) > 0 {
		for _, r := range doc.Design.Rows {
			if r != nil {
				rows = append(rows, cfgRow{id: r.ID, name: r.Name})
			}
		}
	} else {
		rows = append(rows, cfgRow{id: "default", name: "default"})
	}

	ext := formatFileExt(format)
	isDir := strings.HasSuffix(outSpec, string(filepath.Separator)) || strings.HasSuffix(outSpec, "/")
	if !isDir {
		if st, err := os.Stat(outSpec); err == nil && st.IsDir() {
			isDir = true
		} else if filepath.Ext(outSpec) == "" {
			isDir = true
		}
	}

	var outDir, stem string
	if isDir {
		outDir = outSpec
		stem = strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
	} else {
		outDir = filepath.Dir(outSpec)
		base := filepath.Base(outSpec)
		stem = strings.TrimSuffix(base, filepath.Ext(base))
	}

	usedPaths := map[string]bool{}
	results := make([]batchExportItem, 0, len(rows))
	for _, r := range rows {
		var curDoc *cad.Document
		var build *cad.BuildResult
		var err error
		if doc.Design != nil {
			curDoc, build, err = applyPartConfigAndSets(doc, r.id, nil)
		} else {
			curDoc = doc
			build = doc.Rebuild()
		}
		if err != nil {
			return nil, fmt.Errorf("config %s: %w", r.name, err)
		}

		safe := sanitizeFilename(r.name)
		if safe == "" {
			safe = sanitizeFilename(r.id)
		}
		dst := filepath.Join(outDir, fmt.Sprintf("%s-%s.%s", stem, safe, ext))
		if usedPaths[dst] {
			dst = filepath.Join(outDir, fmt.Sprintf("%s-%s_%s.%s", stem, safe, sanitizeFilename(r.id), ext))
		}
		usedPaths[dst] = true

		mode, nBytes, err := exportPartSingle(curDoc, build, format, dst, sketchID)
		if err != nil {
			return nil, fmt.Errorf("config %s: %w", r.name, err)
		}
		results = append(results, batchExportItem{
			ConfigID:   r.id,
			ConfigName: r.name,
			Path:       dst,
			Format:     format,
			Mode:       mode,
			Bytes:      nBytes,
		})
	}
	return results, nil
}

// A missing or unsupported worker keeps the portable mesh path available.
// A strict document with an installed worker must surface its failure.
func activateOutput(doc *cad.Document, build *cad.BuildResult) error {
	if !build.HasNativeSolid() && len(build.Bodies) > 0 && exchange.Available() {
		return exchange.ActivatePart(doc, build, nil)
	}
	return nil
}

func exportPartSingle(doc *cad.Document, build *cad.BuildResult, format, outPath, sketchID string) (string, int64, error) {
	if build == nil {
		build = doc.Rebuild()
	}
	switch format {
	case "iges", "step-exact", "brep", "sldprt", "step", "stp":
		if err := exchange.ResolveScaleCenters(context.Background(), doc, build); err != nil {
			return "", 0, err
		}
	case "stl", "obj", "3mf", "glb":
		if err := activateOutput(doc, build); err != nil {
			return "", 0, err
		}
		output := *build
		output.Bodies = build.OutputBodies()
		build = &output
	}
	mode := "mesh"
	switch format {
	case "dxf":
		var sk *cad.Sketch
		if sketchID != "" {
			sk = doc.Sketch(sketchID)
		} else if len(doc.Sketches) > 0 {
			sk = doc.Sketches[len(doc.Sketches)-1]
		}
		if sk == nil {
			return "", 0, fmt.Errorf("no sketch found in part for DXF export")
		}
		mode = "sketch-2d"
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteDXF(f, sk) }); err != nil {
			return "", 0, err
		}
	case "iges", "step-exact", "brep", "sldprt":
		exactFmt := format
		if exactFmt == "step-exact" {
			exactFmt = "step"
		}
		summary, _ := doc.ExactReadiness(build)
		if summary.MeshOnlyCount > 0 {
			return "", 0, fmt.Errorf("%s", summary.WarningEN)
		}
		plan, err := doc.ExactHistory(build)
		if err != nil {
			return "", 0, err
		}
		mode = "exact"
		if format == "sldprt" {
			mode = "experimental-solidworks"
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error {
			_, err := exchange.Evaluate(plan, exactFmt, f)
			return err
		}); err != nil {
			return "", 0, err
		}
	case "step", "stp":
		// A failed OCCT operation must never silently become a faceted STEP.
		if exchange.Available() || doc.RequireExact {
			plan, err := doc.ExactHistory(build)
			if err != nil {
				return "", 0, err
			}
			mode = "exact"
			if err := writeFileAtomic(outPath, func(f *os.File) error {
				_, err := exchange.Evaluate(plan, "step", f)
				return err
			}); err != nil {
				return "", 0, err
			}
			break
		}
		if err := doc.CheckModel(build); err != nil {
			return "", 0, err
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteSTEP(f, build.Bodies) }); err != nil {
			return "", 0, err
		}
	case "stl":
		if err := doc.CheckModel(build); err != nil {
			return "", 0, err
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error {
			merged := &cad.Mesh{}
			for _, b := range build.Bodies {
				merged.Append(b)
			}
			return merged.WriteSTL(f)
		}); err != nil {
			return "", 0, err
		}
	case "obj":
		if err := doc.CheckModel(build); err != nil {
			return "", 0, err
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteOBJ(f, build.Bodies) }); err != nil {
			return "", 0, err
		}
	case "3mf":
		if err := doc.CheckModel(build); err != nil {
			return "", 0, err
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.Write3MF(f, build.Bodies) }); err != nil {
			return "", 0, err
		}
	case "glb":
		if err := doc.CheckModel(build); err != nil {
			return "", 0, err
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error { return exchange.WriteDocumentGLB(f, doc, build) }); err != nil {
			return "", 0, err
		}
	case "urdf":
		return "", 0, fmt.Errorf("URDF export is only supported for assembly (.osa) documents")
	default:
		return "", 0, fmt.Errorf("unsupported export format %q for part", format)
	}
	st, err := os.Stat(outPath)
	if err != nil {
		return mode, 0, err
	}
	return mode, st.Size(), nil
}

func exportAssemblySingle(asm *cad.AssemblyDoc, build *cad.AssemblyBuildResult, format, outPath string) (string, int64, error) {
	if err := asm.CheckModel(build); err != nil {
		return "", 0, err
	}
	mode := "mesh"
	switch format {
	case "step-exact", "sldasm":
		summary, _ := asm.ExactReadiness(build)
		if summary.MeshOnlyCount > 0 || format == "step-exact" && summary.HasOpenSurface {
			return "", 0, fmt.Errorf("%s", summary.WarningEN)
		}
		var plan *cad.ExactAssemblyPlan
		var err error
		if format == "sldasm" {
			plan, err = asm.SolidWorksAssembly(build, asm.SavedExplodeFactor)
		} else {
			plan, err = asm.ExactAssembly(build)
		}
		if err != nil {
			return "", 0, err
		}
		mode = "exact"
		exactFmt := "step"
		if format == "sldasm" {
			exactFmt, mode = format, "experimental-solidworks"
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error {
			_, e := exchange.EvaluateAssembly(plan, exactFmt, f)
			return e
		}); err != nil {
			return "", 0, err
		}
	case "step", "stp":
		// A failed OCCT operation must never silently become a faceted STEP.
		if exchange.Available() {
			plan, err := asm.ExactAssembly(build)
			if err != nil {
				return "", 0, err
			}
			mode = "exact"
			if err := writeFileAtomic(outPath, func(f *os.File) error {
				_, err := exchange.EvaluateAssembly(plan, "step", f)
				return err
			}); err != nil {
				return "", 0, err
			}
			break
		}
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteAssemblySTEP(f, asm, build, false) }); err != nil {
			return "", 0, err
		}
	case "stl":
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteAssemblySTL(f, asm, build, false) }); err != nil {
			return "", 0, err
		}
	case "obj":
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteAssemblyOBJ(f, asm, build, false) }); err != nil {
			return "", 0, err
		}
	case "3mf":
		if err := writeFileAtomic(outPath, func(f *os.File) error { return cad.WriteAssembly3MF(f, asm, build, false) }); err != nil {
			return "", 0, err
		}
	case "glb":
		if err := writeFileAtomic(outPath, func(f *os.File) error { return exchange.WriteAssemblyGLB(f, asm, build) }); err != nil {
			return "", 0, err
		}
	case "mjcf", "sdf", "usda":
		bundle, e := exchange.ExportSimulation(asm, build, format, nil)
		if e != nil {
			return "", 0, e
		}
		size, e := bundle.WriteSimulation(outPath, format, writeFileAtomic)
		return format, size, e
	case "urdf", "urdf-glb":
		mode = "urdf"
		var opts []exchange.URDFExportOptions
		if format == "urdf-glb" {
			opts = append(opts, exchange.URDFExportOptions{MeshFormat: exchange.URDFMeshGLB})
		}
		clean := filepath.Clean(outPath)
		if strings.EqualFold(filepath.Ext(clean), ".urdf") {
			bundle, err := exchange.ExportAssemblyURDF(asm, build, opts...)
			if err != nil {
				return "", 0, err
			}
			if err := writeFileAtomic(clean, func(f *os.File) error {
				_, e := f.Write(bundle.URDFXML)
				return e
			}); err != nil {
				return "", 0, err
			}
			totalBytes := int64(len(bundle.URDFXML))
			baseDir := filepath.Dir(clean)
			relPaths := make([]string, 0, len(bundle.Meshes))
			for rel := range bundle.Meshes {
				relPaths = append(relPaths, rel)
			}
			sort.Strings(relPaths)
			for _, rel := range relPaths {
				payload := bundle.Meshes[rel]
				dst := filepath.Join(baseDir, filepath.FromSlash(rel))
				if err := writeFileAtomic(dst, func(f *os.File) error {
					_, e := f.Write(payload)
					return e
				}); err != nil {
					return "", 0, err
				}
				totalBytes += int64(len(payload))
			}
			return mode, totalBytes, nil
		}
		bundle, err := exchange.WriteAssemblyURDF(clean, asm, build, opts...)
		if err != nil {
			return "", 0, err
		}
		totalBytes := int64(len(bundle.URDFXML))
		for _, payload := range bundle.Meshes {
			totalBytes += int64(len(payload))
		}
		return mode, totalBytes, nil
	default:
		return "", 0, fmt.Errorf("unsupported export format %q for assembly", format)
	}
	st, err := os.Stat(outPath)
	if err != nil {
		return mode, 0, err
	}
	return mode, st.Size(), nil
}

func exportDrawingSingle(drw *cad.DrawingDoc, sheetSel, format, outPath string, resolver cad.PartResolver) (int64, error) {
	if err := exchange.ValidateSolidWorksExtension(format, outPath); err != nil {
		return 0, err
	}
	if format == "slddrw" && strings.TrimSpace(sheetSel) != "" {
		return 0, fmt.Errorf("SLDDRW exports all sheets, omit --sheet")
	}
	sh := drw.ActiveSheet()
	if strings.TrimSpace(sheetSel) != "" {
		sh = nil
		for _, candidate := range drw.Sheets {
			if candidate != nil && (candidate.ID == sheetSel || strings.EqualFold(candidate.Name, sheetSel)) {
				sh = candidate
				break
			}
		}
		if sh == nil {
			return 0, fmt.Errorf("drawing sheet %q not found", sheetSel)
		}
	}
	if sh == nil {
		return 0, fmt.Errorf("drawing has no sheets")
	}
	build := drw.Rebuild(sh.ID, resolver)
	if err := sh.CheckExport(build); err != nil {
		return 0, err
	}
	if err := writeFileAtomic(outPath, func(f *os.File) error {
		switch format {
		case "pdf":
			return cad.WriteDrawingPDF(f, drw, sh.ID, build)
		case "pdf-all":
			return cad.WriteDrawingBookPDF(f, drw, resolver)
		case "slddrw":
			return exchange.WriteSolidWorksDrawing(f, drw, func(id string) (*cad.DrawingBuildResult, error) {
				if id == sh.ID {
					return build, nil
				}
				return drw.Rebuild(id, resolver), nil
			})
		case "svg":
			return cad.WriteDrawingSVG(f, drw, sh.ID, build)
		case "dxf":
			return cad.WriteDrawingDXF(f, drw, sh.ID, build)
		default:
			return fmt.Errorf("unsupported drawing export format %q (supported: pdf, pdf-all, svg, dxf, slddrw)", format)
		}
	}); err != nil {
		return 0, err
	}
	st, err := os.Stat(outPath)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// --- Subcommand: check ---

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	strictExact := fs.Bool("strict-exact", false, "Fail if any active feature is mesh-only or exact B-Rep check fails")
	asJSON := fs.Bool("json", false, "Emit JSON output")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: opensolid-cli check <file> [--strict-exact] [--json]")
		return 2
	}
	inPath := pos[0]
	loaded, err := loadDocument(inPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading %s: %v\n", inPath, err)
		return 1
	}
	resolver := newDiskPartResolver(inPath)

	var failures []string
	var payload map[string]any

	switch loaded.kind {
	case kindPart:
		build := loaded.part.Rebuild()
		if err := activateOutput(loaded.part, build); err != nil {
			failures = append(failures, err.Error())
		}

		if build.Error != "" {
			failures = append(failures, "build error: "+build.Error)
		}
		for _, f := range loaded.part.Features {
			if f != nil && !f.Suppressed && !build.RolledBack[f.ID] && f.Error != "" {
				failures = append(failures, fmt.Sprintf("feature %s (%s): %s", f.ID, f.Name, f.Error))
			}
		}
		for id, msg := range build.SupportErrors {
			failures = append(failures, fmt.Sprintf("sketch %s support: %s", id, msg))
		}
		for id, msg := range build.PlaneErrors {
			failures = append(failures, fmt.Sprintf("plane %s: %s", id, msg))
		}
		for id, msg := range build.AxisErrors {
			failures = append(failures, fmt.Sprintf("axis %s: %s", id, msg))
		}
		for id, msg := range build.PointErrors {
			failures = append(failures, fmt.Sprintf("point %s: %s", id, msg))
		}
		for id, msg := range build.FrameErrors {
			failures = append(failures, fmt.Sprintf("frame %s: %s", id, msg))
		}
		for id, msg := range build.CurveErrors {
			failures = append(failures, fmt.Sprintf("curve %s: %s", id, msg))
		}

		surfaceCount, loops := 0, 0
		for _, sheet := range build.Surfaces {
			if sheet.ConsumedBy != "" {
				continue
			}
			surfaceCount++
			loops += sheet.BoundaryLoops
			if sheet.BoundaryLoops == 0 {
				failures = append(failures, fmt.Sprintf("surface %s has no open boundary", sheet.ID))
			}
		}
		health := build.SolidCheck()
		onlySurfaces := len(build.Bodies) == 0 && surfaceCount > 0
		if len(build.Bodies) == 0 && !onlySurfaces {
			failures = append(failures, "no solid bodies or open surfaces produced")
		} else if len(build.Bodies) > 0 && !health.Valid {
			failures = append(failures, fmt.Sprintf("mesh not watertight (openEdges=%d, nonManifoldEdges=%d, inverted=%d)", health.OpenEdges, health.NonManifoldEdges, health.InvertedBodies))
		}
		if err := loaded.part.CheckGeometryHistory(build); err != nil {
			failures = append(failures, err.Error())
		}

		exactSummary, _ := loaded.part.ExactReadiness(build)
		var exactVerified *bool
		if *strictExact {
			if !exactSummary.Ready {
				msg := exactSummary.WarningEN
				if msg == "" {
					msg = exactSummary.SummaryEN
				}
				failures = append(failures, "strict-exact: "+msg)
			} else if exchange.Available() {
				plan, err := loaded.part.ExactHistory(build)
				if err != nil {
					failures = append(failures, "strict-exact history: "+err.Error())
				} else if rep, err := exchange.InspectPart(build.ExportPlan(plan), 0); err != nil {
					failures = append(failures, "strict-exact OCCT: "+err.Error())
				} else if rep.Model.Solids == 0 && rep.Model.SurfaceFaces == 0 {
					failures = append(failures, "strict-exact OCCT: empty B-Rep result")
				} else if (rep.Model.Solids > 0) != (len(build.Bodies) > 0) ||
					(rep.Model.SurfaceFaces > 0) != (surfaceCount > 0) {
					failures = append(failures, "strict-exact OCCT: solid/sheet types changed during reconstruction")
				} else {
					ok := true
					exactVerified = &ok
				}
			}
		}

		passed := len(failures) == 0
		payload = map[string]any{
			"file":             inPath,
			"docKind":          "part",
			"passed":           passed,
			"watertight":       len(build.Bodies) > 0 && health.Valid,
			"bodyCount":        len(build.Bodies),
			"openEdges":        health.OpenEdges,
			"nonManifoldEdges": health.NonManifoldEdges,
			"invertedBodies":   health.InvertedBodies,
			"exactReadiness":   exactSummary,
			"failures":         failures,
		}
		if surfaceCount > 0 {
			payload["surfaceCount"] = surfaceCount
			payload["surfaceBoundaryLoops"] = loops
			if onlySurfaces {
				payload["scope"] = "surfaceBoundaries"
				// These metrics describe solid manifoldness only. An open
				// sheet should not report zero open edges as a solid would.
				delete(payload, "openEdges")
				delete(payload, "nonManifoldEdges")
				delete(payload, "invertedBodies")
			}
		}
		if exactVerified != nil {
			payload["exactVerified"] = *exactVerified
		}

	case kindAssembly:
		build := loaded.assemblyLoad.Rebuild(loaded.assembly, resolver)
		if err := loaded.assembly.CheckModel(build); err != nil {
			failures = append(failures, err.Error())
		}
		var compMeshes []*cad.Mesh
		for _, rc := range build.Components {
			if rc != nil && rc.Comp != nil && !rc.Comp.Suppressed {
				compMeshes = append(compMeshes, rc.WorldMeshes...)
			}
		}
		health := cad.CheckGeometry(compMeshes)
		if len(compMeshes) == 0 {
			failures = append(failures, "no active component meshes")
		} else if !health.Valid {
			failures = append(failures, fmt.Sprintf("assembly meshes not watertight (openEdges=%d, nonManifoldEdges=%d, inverted=%d)", health.OpenEdges, health.NonManifoldEdges, health.InvertedBodies))
		}
		exactSummary, _ := loaded.assembly.ExactReadiness(build)
		if *strictExact {
			if !exactSummary.Ready {
				msg := exactSummary.WarningEN
				if msg == "" {
					msg = exactSummary.SummaryEN
				}
				failures = append(failures, "strict-exact: "+msg)
			} else if exchange.Available() {
				plan, err := loaded.assembly.ExactAssembly(build)
				if err != nil {
					failures = append(failures, "strict-exact assembly plan: "+err.Error())
				} else if rep, err := exchange.EvaluateAssembly(plan, "", nil); err != nil {
					failures = append(failures, "strict-exact OCCT: "+err.Error())
				} else if rep.Model.Solids == 0 {
					failures = append(failures, "strict-exact OCCT: empty B-Rep assembly")
				}
			}
		}

		passed := len(failures) == 0
		payload = map[string]any{
			"file":             inPath,
			"docKind":          "assembly",
			"passed":           passed,
			"watertight":       health.Valid,
			"openEdges":        health.OpenEdges,
			"nonManifoldEdges": health.NonManifoldEdges,
			"invertedBodies":   health.InvertedBodies,
			"solverStatus":     build.Solve.Status,
			"exactReadiness":   exactSummary,
			"failures":         failures,
		}

	case kindDrawing:
		if len(loaded.drawing.Sheets) == 0 {
			failures = append(failures, "drawing has no sheets")
		}
		for _, sh := range loaded.drawing.Sheets {
			if sh == nil {
				continue
			}
			build := loaded.drawing.Rebuild(sh.ID, resolver)
			if err := sh.CheckExport(build); err != nil {
				failures = append(failures, fmt.Sprintf("sheet %s: %v", sh.Name, err))
			}
			if *strictExact {
				for _, v := range sh.Views {
					if v == nil {
						continue
					}
					if v.EmbeddedPart != nil {
						sum, _ := v.EmbeddedPart.ExactReadiness(v.EmbeddedPart.Rebuild())
						if !sum.Ready {
							failures = append(failures, fmt.Sprintf("view %s exact readiness: %s", v.Name, sum.SummaryEN))
						}
					}
					if v.EmbeddedAssembly != nil {
						ab := v.EmbeddedAssembly.Rebuild(resolver)
						sum, _ := v.EmbeddedAssembly.ExactReadiness(ab)
						if !sum.Ready {
							failures = append(failures, fmt.Sprintf("view %s exact readiness: %s", v.Name, sum.SummaryEN))
						}
					}
				}
			}
		}
		passed := len(failures) == 0
		payload = map[string]any{
			"file":     inPath,
			"docKind":  "drawing",
			"passed":   passed,
			"sheets":   len(loaded.drawing.Sheets),
			"failures": failures,
		}
	}

	if *asJSON {
		_ = writeJSON(stdout, payload)
	} else if len(failures) == 0 {
		if payload["scope"] == "surfaceBoundaries" {
			fmt.Fprintf(stdout, "PASS: %s (%d open surface(s), no solid)\n", inPath, payload["surfaceCount"])
		} else {
			fmt.Fprintf(stdout, "PASS: %s (%s)\n", inPath, loaded.kind)
		}
	} else {
		fmt.Fprintf(stderr, "FAIL: %s (%s)\n", inPath, loaded.kind)
		for _, f := range failures {
			fmt.Fprintf(stderr, "  - %s\n", f)
		}
	}

	if len(failures) > 0 {
		return 1
	}
	return 0
}

// --- Subcommand: drawing ---

func cmdDrawing(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("drawing", flag.ContinueOnError)
	fs.SetOutput(stderr)
	exportFmt := fs.String("export", "", "Export format: pdf|pdf-all|svg|dxf|slddrw")
	outPath := fs.String("out", "", "Output path")
	sheetSel := fs.String("sheet", "", "Target sheet ID or name (defaults to active sheet)")
	asJSON := fs.Bool("json", false, "Emit JSON output")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 || strings.TrimSpace(*exportFmt) == "" || strings.TrimSpace(*outPath) == "" {
		fmt.Fprintln(stderr, "usage: opensolid-cli drawing <file.osdrw> --export pdf|pdf-all|svg|dxf|slddrw --out <path> [--sheet id|name]")
		return 2
	}
	inPath := pos[0]
	loaded, err := loadDocument(inPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading %s: %v\n", inPath, err)
		return 1
	}
	if loaded.kind != kindDrawing {
		fmt.Fprintf(stderr, "%s is not a drawing (.osdrw) file\n", inPath)
		return 2
	}
	format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(*exportFmt), "."))
	resolver := newDiskPartResolver(inPath)
	nBytes, err := exportDrawingSingle(loaded.drawing, *sheetSel, format, strings.TrimSpace(*outPath), resolver)
	if err != nil {
		fmt.Fprintf(stderr, "drawing export failed: %v\n", err)
		return 1
	}
	if *asJSON {
		_ = writeJSON(stdout, map[string]any{
			"file":   inPath,
			"format": format,
			"out":    *outPath,
			"bytes":  nBytes,
		})
	} else {
		fmt.Fprintf(stdout, "exported drawing %s -> %s (%s, %d bytes)\n", inPath, *outPath, format, nBytes)
	}
	return 0
}

// --- Subcommand: commands ---

func cmdCommands(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("commands", flag.ContinueOnError)
	fs.SetOutput(stderr)
	catFilter := fs.String("category", "", "Optional category filter (part|sketch|assembly|drawing|evaluate)")

	if _, err := parseInterspersedFlags(fs, args); err != nil {
		return 2
	}
	reg := command.NewBuiltinRegistry()
	var specs []command.CommandSpec
	if cat := strings.TrimSpace(*catFilter); cat != "" {
		specs = reg.ByCategory(command.Category(cat))
	} else {
		specs = reg.List()
	}
	if err := writeJSON(stdout, map[string]any{
		"count":    len(specs),
		"commands": specs,
	}); err != nil {
		fmt.Fprintf(stderr, "encode commands failed: %v\n", err)
		return 1
	}
	return 0
}

// --- helpers ---

func formatFileExt(format string) string {
	switch format {
	case "step-exact", "stp":
		return "step"
	case "pdf-all":
		return "pdf"
	default:
		return format
	}
}

func sanitizeFilename(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', ' ', '\t', '\n', '\r':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "._")
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
