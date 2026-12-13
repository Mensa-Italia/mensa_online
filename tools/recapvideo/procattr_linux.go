package recapvideo

import (
	"os/exec"
	"syscall"
)

// setProcAttr fa morire Chromium e ffmpeg insieme al server: se il processo
// Go cade (crash, kill -9) nessuno dei due resta orfano a consumare CPU.
func setProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
}
