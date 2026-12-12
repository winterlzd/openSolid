//go:build !windows

package exchange

import "os/exec"

func configureWorker(*exec.Cmd) {}
