package lxd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var procClockTicks = sync.OnceValue(func() int64 {
	output, err := runCmdOut("getconf", "CLK_TCK")
	if err != nil {
		return 0
	}
	ticks, _ := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64)
	return ticks
})

func procBootTime() time.Time {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "btime "); ok {
			seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err == nil && seconds > 0 {
				return time.Unix(seconds, 0)
			}
			break
		}
	}
	return time.Time{}
}

func procInstanceStart(procDir string, pid, ticksPerSecond int64, boot time.Time) time.Time {
	if pid <= 0 || ticksPerSecond <= 0 || boot.IsZero() {
		return time.Time{}
	}
	data, err := os.ReadFile(filepath.Join(procDir, strconv.FormatInt(pid, 10), "stat"))
	if err != nil {
		return time.Time{}
	}
	stat := string(data)
	end := strings.LastIndexByte(stat, ')')
	if end < 0 {
		return time.Time{}
	}
	// Field 22 follows the parenthesized process name, which can contain spaces and parentheses.
	fields := strings.Fields(stat[end+1:])
	if len(fields) <= 19 {
		return time.Time{}
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil || ticks <= 0 {
		return time.Time{}
	}
	return time.Unix(boot.Unix()+ticks/ticksPerSecond, (ticks%ticksPerSecond)*int64(time.Second)/ticksPerSecond)
}

func instanceLastStartedAt(reported string, pid, sampledAt int64, readRuntimeStart func(int64) time.Time) string {
	start, err := time.Parse(time.RFC3339Nano, reported)
	if err == nil && !start.IsZero() && start.UnixMilli() <= sampledAt {
		return start.UTC().Format(time.RFC3339Nano)
	}
	if pid > 0 {
		if start := readRuntimeStart(pid); !start.IsZero() && start.UnixMilli() <= sampledAt {
			return start.UTC().Format(time.RFC3339Nano)
		}
	}
	return ""
}
