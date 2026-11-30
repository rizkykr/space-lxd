package lxd

import (
	"os"
	"strconv"
	"strings"
)

const unprivilegedIDRangeSize = 65536

func checkUnprivilegedContainerHost() string {
	for _, id := range []string{"uid", "gid"} {
		content, err := os.ReadFile("/proc/1/" + id + "_map")
		if err != nil {
			continue
		}
		if count, ok := mappedNonRootIDs(string(content)); ok && count < unprivilegedIDRangeSize {
			return "LXD doesn't have a uid/gid allocation: the host namespace exposes only " +
				strconv.FormatUint(count, 10) + " non-root " + strings.ToUpper(id) +
				"s; a standard unprivileged container needs at least 65536."
		}
	}
	return ""
}

func mappedNonRootIDs(mapping string) (uint64, bool) {
	lines := strings.Split(strings.TrimSpace(mapping), "\n")
	var total uint64
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return 0, false
		}
		start, startErr := strconv.ParseUint(fields[0], 10, 32)
		size, sizeErr := strconv.ParseUint(fields[2], 10, 32)
		if startErr != nil || sizeErr != nil || size == 0 {
			return 0, false
		}
		if start == 0 {
			size--
		}
		total += size
	}
	return total, true
}
