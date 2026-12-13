//go:build linux || darwin

package adminui

import "syscall"

// sysDiskSpace ritorna i byte liberi (per l'utente del processo) e totali del
// filesystem che contiene dir.
func sysDiskSpace(dir string) (free, total uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, 0, false
	}
	bsize := uint64(st.Bsize) //nolint:unconvert // int64 su linux, uint32 su darwin
	return uint64(st.Bavail) * bsize, uint64(st.Blocks) * bsize, true
}
