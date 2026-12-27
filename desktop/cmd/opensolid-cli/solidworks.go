package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// With no --out, read the inventory only. Unlike build, this command must
// never replace the input or overwrite a native source with openSolid JSON.
func cmdSolidWorks(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("solidworks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts exchange.SolidWorksAssemblyOptions
	var roots stringSliceFlag
	fs.Var(&roots, "search-root", "Additional absolute part directory. Check unique saved identities for renamed parts (repeatable, up to 8)")
	fs.StringVar(&opts.ConfigurationID, "config-id", "", "Saved numeric configuration ID")
	fs.StringVar(&opts.Configuration, "config", "", "Saved assembly configuration name")
	fs.BoolVar(&opts.AllowPartial, "partial", false, "Suppress missing or unsupported assembly references")
	fs.BoolVar(&opts.RecoverMates, "recover-mates", false, "Recover verified assembly mates at the saved fixed poses")
	sketch := fs.String("sketch-mode", "", "SLDPRT auto, skip, require or rebuild")
	output := fs.String("out", "", "New openSolid file. Omit to report only")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil || len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: opensolid-cli solidworks <input> [--out path] [--config-id id] [--sketch-mode mode] [--search-root directory] [--partial|--recover-mates]")
		return 2
	}
	name, dest := pos[0], strings.TrimSpace(*output)
	opts.SearchRoots = roots
	opts.ReportOnly = dest == ""
	ext := strings.ToLower(filepath.Ext(name))
	suffix, ok := map[string]string{".sldprt": ".osd", ".sldasm": ".osa", ".slddrw": ".osdrw"}[ext]
	if !ok || !opts.ReportOnly && !strings.EqualFold(filepath.Ext(dest), suffix) ||
		opts.RecoverMates && (ext != ".sldasm" || opts.ReportOnly || opts.AllowPartial) ||
		ext != ".sldasm" && (len(roots) > 0 || opts.AllowPartial || opts.Configuration != "") ||
		ext != ".sldprt" && *sketch != "" || opts.ReportOnly && (*sketch != "" || opts.AllowPartial) ||
		opts.ConfigurationID != "" && (ext == ".slddrw" || ext == ".sldprt" && opts.ReportOnly) {
		fmt.Fprintln(stderr, "unsupported input, output extension or options for this SOLIDWORKS document")
		return 2
	}
	write := func(v any) int {
		if err := writeJSON(stdout, v); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	var doc interface{ Marshal() ([]byte, error) }
	var report any
	switch ext {
	case ".sldprt":
		if opts.ReportOnly {
			report, err = exchange.InspectSolidWorksPart(name)
		} else {
			d, e := exchange.ImportSolidWorksConfiguration(name, *sketch, opts.ConfigurationID)
			if e == nil {
				d.Title = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
				e = d.CheckModel(d.Rebuild())
				doc = d
				if d.Imported != nil {
					report = d.Imported.Parasolid
				} else {
					report = d.Reconstruction
				}
			}
			err = e
		}
	case ".sldasm":
		a, r, e := exchange.ImportSolidWorksAssembly(context.Background(), name, opts)
		report, err = r, e
		if err == nil && !opts.ReportOnly {
			err = a.CheckModel(a.Rebuild(nil))
			doc = a
		}
	case ".slddrw":
		doc, report, err = exchange.ImportSolidWorksDrawing(name, opts.ReportOnly)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if opts.ReportOnly {
		return write(report)
	}
	data, err := doc.Marshal()
	if err == nil {
		err = writeFileAtomic(dest, func(f *os.File) error { _, e := f.Write(data); return e })
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return write(map[string]any{"path": dest, "bytes": len(data), "report": report})
}
