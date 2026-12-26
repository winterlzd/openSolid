package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "solidworks":
		return cmdSolidWorks(rest, stdout, stderr)
	case "build":
		return cmdBuild(rest, stdout, stderr)
	case "inspect":
		return cmdInspect(rest, stdout, stderr)
	case "export":
		return cmdExport(rest, stdout, stderr)
	case "check":
		return cmdCheck(rest, stdout, stderr)
	case "drawing":
		return cmdDrawing(rest, stdout, stderr)
	case "commands":
		return cmdCommands(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown subcommand %q\n\n", sub)
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `opensolid-cli — headless CAD build, inspect, export, and check CLI

Usage:
  opensolid-cli solidworks <file> [--out path] [--config-id id] [--config name] [--search-root directory] [--partial|--recover-mates] [--sketch-mode mode]
  opensolid-cli build <file> [--set name=val ...] [--config name] [--out path] [--json]
  opensolid-cli inspect <file> [--json] [--exact] [--density kg/m3]
  opensolid-cli export <file> --format step|step-exact|iges|sldprt|sldasm|slddrw|stl|obj|3mf|dxf|svg|pdf|pdf-all --out <path> [--config all|name] [--sketch id] [--json]
  opensolid-cli check <file> [--strict-exact] [--json]
  opensolid-cli drawing <file.osdrw> --export pdf|pdf-all|svg|dxf|slddrw --out <path> [--sheet id|name] [--json]
  opensolid-cli commands [--category part|sketch|assembly|drawing|evaluate]`)
}
