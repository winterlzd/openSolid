//go:build !windows

package exchange

func swWorkerHeadroom() bool { return true }
