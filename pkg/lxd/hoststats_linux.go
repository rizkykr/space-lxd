//go:build linux

package lxd

import "syscall"

// storageUsage reports the filesystem usage of path in GB using statfs(2):
// no `df` subprocess is spawned per heartbeat.
func storageUsage(path string) (totalGB, usedGB, usedPct float64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, 0, false
	}
	bsize := uint64(st.Bsize)
	if bsize == 0 {
		return 0, 0, 0, false
	}
	total := float64(st.Blocks) * float64(bsize)
	free := float64(st.Bfree) * float64(bsize)
	avail := float64(st.Bavail) * float64(bsize)
	used := total - free
	if used < 0 {
		used = 0
	}
	totalGB = total / (1 << 30)
	usedGB = used / (1 << 30)
	if usedPct = 100 * used / (used + avail); usedPct < 0 || usedPct > 100 {
		usedPct = 0
	}
	return totalGB, usedGB, usedPct, true
}
