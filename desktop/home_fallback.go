//go:build !darwin || !cgo

package main

func newSystemHome(*nativeWorkspace) systemHome { return nil }
