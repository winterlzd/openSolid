package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// runHeadlessMCP always owns a fresh workspace. It never starts recovery,
// attaches to a GUI session, or launches the WebView. No model is retained
// across process exits unless the client explicitly saves it.
func runHeadlessMCP(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || (args[0] != "--mcp-stdio" && args[0] != "--mcp-http") {
		return fmt.Errorf("expected --mcp-stdio or --mcp-http")
	}
	flags := flag.NewFlagSet("openSolid "+args[0], flag.ContinueOnError)
	gb := flags.Bool("gb-views", false, "use left side and first-angle projection for new views")
	var profile string
	if args[0] == "--mcp-stdio" {
		flags.StringVar(&profile, "profile", "full", "tool catalog (full, text, part, part_lite, assembly or drawing)")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument. Open documents with the workspace tool")
	}
	if mcpDisabled() {
		return fmt.Errorf("MCP disabled via OPEN_SOLID_MCP_DISABLED")
	}
	svc := newSolid()
	svc.SetGBViews(*gb)
	if args[0] == "--mcp-stdio" {
		switch strings.ToLower(strings.TrimSpace(profile)) {
		case "full", "all", "part", "part_lite", "basic", "compact", "text", "no_vision", "assembly", "drawing":
		default:
			return fmt.Errorf("unknown profile %q, see --mcp-stdio --help", profile)
		}
		return newMCPServer(svc).ServeStdio(mcp.WithToolProfile(ctx, profile), in, out)
	}
	srv, stop := startMCPServer(svc)
	if srv == nil {
		return fmt.Errorf("could not start the loopback MCP listener")
	}
	defer stop()
	<-ctx.Done()
	return nil
}
