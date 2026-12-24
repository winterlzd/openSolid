//go:build (darwin && !cgo) || (!windows && !linux && !darwin)

package main

func systemProgress(uintptr) progressPanel { return nil }
