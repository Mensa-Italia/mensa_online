//go:build !linux

package recapvideo

import "os/exec"

// setProcAttr: fuori da Linux non c'e` Pdeathsig; il server di produzione
// gira su Linux, qui basta che il pacchetto compili.
func setProcAttr(*exec.Cmd) {}
