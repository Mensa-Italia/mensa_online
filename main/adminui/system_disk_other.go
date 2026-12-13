//go:build !linux && !darwin

package adminui

// sysDiskSpace non e` disponibile fuori da linux e darwin.
func sysDiskSpace(string) (free, total uint64, ok bool) {
	return 0, 0, false
}
