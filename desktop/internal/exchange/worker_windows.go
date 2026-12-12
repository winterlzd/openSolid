package exchange

import (
	"os/exec"
	"syscall"
)

// The console-mode OCCT helper should not open a terminal above WebView2.
func configureWorker(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
