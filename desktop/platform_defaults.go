package main

import "github.com/egoist/mygo"

const windowsSoftwareWebGLArguments = "--use-gl=angle --use-angle=swiftshader --enable-unsafe-swiftshader --ignore-gpu-blocklist"

// windowsBrowserArguments returns extra WebView2 browser arguments only when
// the user explicitly asked for a software WebGL backend. The default is to
// leave WebView2's GPU/ANGLE selection alone; forcing SwiftShader breaks 3D
// viewport startup on newer WebView2 runtimes.
func windowsBrowserArguments(getenv func(string) string) string {
	if getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") != "" {
		return ""
	}
	if getenv("OPEN_SOLID_SOFTWARE") == "1" {
		return windowsSoftwareWebGLArguments
	}
	return ""
}

// fitWindowOptionsToWorkArea keeps the initial window inside the monitor's
// work area in DIPs. A centered window larger than the work area otherwise
// gets a negative top coordinate on high-DPI displays, putting its title bar
// and window controls above the reachable screen edge. Minimum constraints
// are relaxed along with the initial size so Windows does not restore the
// oversized window on its own.
func fitWindowOptionsToWorkArea(opts mygo.WindowOptions, workWidth, workHeight int) mygo.WindowOptions {
	if workWidth <= 0 || workHeight <= 0 {
		return opts
	}
	if opts.Width <= 0 {
		opts.Width = 800
	}
	if opts.Height <= 0 {
		opts.Height = 600
	}
	opts.Width = min(opts.Width, workWidth)
	opts.Height = min(opts.Height, workHeight)
	if opts.MinWidth > opts.Width {
		opts.MinWidth = opts.Width
	}
	if opts.MinHeight > opts.Height {
		opts.MinHeight = opts.Height
	}
	return opts
}

// fitWindowBoundsToWorkArea clamps a window rectangle into a display's work
// area, shrinking it first when it is larger than the available space.
func fitWindowBoundsToWorkArea(bounds, work mygo.Rectangle) mygo.Rectangle {
	if work.Width <= 0 || work.Height <= 0 || bounds.Width <= 0 || bounds.Height <= 0 {
		return bounds
	}
	if bounds.Width > work.Width {
		bounds.X, bounds.Width = work.X, work.Width
	}
	if bounds.Height > work.Height {
		bounds.Y, bounds.Height = work.Y, work.Height
	}
	if bounds.X < work.X {
		bounds.X = work.X
	}
	if bounds.Y < work.Y {
		bounds.Y = work.Y
	}
	if bounds.X+bounds.Width > work.X+work.Width {
		bounds.X = work.X + work.Width - bounds.Width
	}
	if bounds.Y+bounds.Height > work.Y+work.Height {
		bounds.Y = work.Y + work.Height - bounds.Height
	}
	return bounds
}

// workAreaForBounds picks the work area of the display that the window
// overlaps most, falling back to the first display when none overlaps.
func workAreaForBounds(bounds mygo.Rectangle, displays []mygo.Display) mygo.Rectangle {
	if len(displays) == 0 {
		return mygo.Rectangle{}
	}
	best := displays[0].WorkArea
	var bestArea int64 = -1
	for _, d := range displays {
		w := min(bounds.X+bounds.Width, d.Bounds.X+d.Bounds.Width) - max(bounds.X, d.Bounds.X)
		h := min(bounds.Y+bounds.Height, d.Bounds.Y+d.Bounds.Height) - max(bounds.Y, d.Bounds.Y)
		if w < 0 {
			w = 0
		}
		if h < 0 {
			h = 0
		}
		if area := int64(w) * int64(h); area > bestArea {
			best, bestArea = d.WorkArea, area
		}
	}
	return best
}

// pixelsToDIPs converts a pixel length on a display with dpi into DIPs,
// rounding down so the resulting DIP size never exceeds the pixel work area
// when Windows maps it back for placement.
func pixelsToDIPs(px, dpi int) int {
	if px <= 0 || dpi <= 0 {
		return 0
	}
	return px * 96 / dpi
}
