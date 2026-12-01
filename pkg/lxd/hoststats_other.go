//go:build !linux

package lxd

// storageUsage has no syscall equivalent on non-Linux platforms; callers fall
// back to parsing `df` output.
func storageUsage(path string) (totalGB, usedGB, usedPct float64, ok bool) {
	return 0, 0, 0, false
}
