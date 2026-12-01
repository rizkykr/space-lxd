package lxd

import (
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Host statistics are sampled from /proc and syscalls instead of shelling out
// to nproc/free/df/uptime/uname: the agent calls GetHostStats every 2 seconds,
// so process spawning dominated its CPU usage. Each reader falls back to the
// matching shell command when /proc does not provide the data.

// hostInfo holds values that cannot change while the process runs.
type hostInfo struct {
	hostname string
	cores    int
	osName   string
	kernel   string
}

// parseMeminfoMB returns MemTotal and MemAvailable in MB from /proc/meminfo.
func parseMeminfoMB(data string) (totalMB, availMB int64, ok bool) {
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalMB, ok = kb/1024, true
		case "MemAvailable:":
			availMB = kb / 1024
		}
	}
	return totalMB, availMB, ok
}

// parseProcLoadAvg formats the first three fields of /proc/loadavg.
func parseProcLoadAvg(data string) string {
	fields := strings.Fields(data)
	if len(fields) < 3 {
		return ""
	}
	return fields[0] + " " + fields[1] + " " + fields[2]
}

// parseProcStatLine parses one aggregate "cpu" line of /proc/stat
// (user nice system idle iowait irq softirq steal ...) into idle and total jiffies.
func parseProcStatLine(line string) (idle, total uint64, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	for _, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += v
		if f == fields[4] { // idle is the 4th counter
			idle = v
		}
	}
	return idle, total, total > 0
}

// formatUptimeP renders seconds like `uptime -p`: at most two units, no "0" units.
func formatUptimeP(seconds int64) string {
	if seconds < 1 {
		return "up 0 seconds"
	}
	if seconds < 60 {
		return "up " + strconv.FormatInt(seconds, 10) + " " + plural("second", seconds)
	}
	minutes := (seconds + 30) / 60 // uptime -p rounds to whole minutes
	units := []struct {
		name string
		size int64
	}{
		{"day", 60 * 60 * 24},
		{"hour", 60 * 60},
		{"minute", 60},
	}
	var parts []string
	for _, u := range units {
		if amount := minutes * 60 / u.size; amount > 0 {
			parts = append(parts, strconv.FormatInt(amount, 10)+" "+plural(u.name, amount))
			minutes -= amount * u.size / 60
		}
	}
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return "up " + strings.Join(parts, ", ")
}

func plural(word string, n int64) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func readOSName() string {
	data, err := os.ReadFile("/etc/os-release")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if value, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
				if name := strings.Trim(strings.TrimSpace(value), `"`); name != "" {
					return name
				}
			}
		}
	}
	return "Linux"
}

// primaryIPv4 returns the first non-loopback IPv4 of an up interface,
// without spawning `hostname -I`.
func primaryIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			return ip.String()
		}
	}
	return ""
}

// cpuSample is one /proc/stat aggregate reading.
type cpuSample struct {
	idle, total uint64
}

// cpuUsagePercent returns usage between two samples. It falls back to the
// since-boot average on the first sample or whenever the counters moved
// backwards (process start, /proc reset), and to 0 when no jiffies elapsed.
func cpuUsagePercent(previous, current cpuSample) float64 {
	if current.total == 0 {
		return 0
	}
	if previous.total == 0 || current.total < previous.total || current.idle < previous.idle {
		return clampPercent(100 * float64(current.total-current.idle) / float64(current.total))
	}
	dTotal := current.total - previous.total
	dIdle := current.idle - previous.idle
	if dTotal == 0 {
		return 0
	}
	return clampPercent(100 * float64(dTotal-dIdle) / float64(dTotal))
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// staticHostInfo resolves values that stay constant for the process lifetime.
func (c *Client) staticHostInfo() hostInfo {
	return sync.OnceValue(func() hostInfo {
		cores := runtime.NumCPU()
		if cores < 1 {
			cores = 1
		}
		hostname, _ := os.Hostname()
		kernel := "unknown"
		if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			if k := strings.TrimSpace(string(data)); k != "" {
				kernel = k
			}
		} else if out, err := runCmdOut("uname", "-r"); err == nil {
			if k := strings.TrimSpace(out); k != "" {
				kernel = k
			}
		}
		return hostInfo{hostname: hostname, cores: cores, osName: readOSName(), kernel: kernel}
	})()
}

// cpuUsagePct samples /proc/stat and returns usage since the previous call.
func (c *Client) cpuUsagePct() float64 {
	idle, total, ok := readCPUStat()
	if !ok {
		return c.cpuUsageFromTop()
	}
	c.mu.Lock()
	previous := c.lastCPU
	c.lastCPU = cpuSample{idle: idle, total: total}
	c.mu.Unlock()
	return cpuUsagePercent(previous, cpuSample{idle: idle, total: total})
}

func readCPUStat() (idle, total uint64, ok bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "cpu ") {
			return parseProcStatLine(line)
		}
	}
	return 0, 0, false
}

func readMeminfo() (totalMB, usedMB int64, ok bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	totalMB, availMB, ok := parseMeminfoMB(string(data))
	return totalMB, totalMB - availMB, ok
}

func readProcUptime() (string, bool) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return "0m", false
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return "0m", false
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 {
		return "0m", false
	}
	return formatUptimeP(int64(seconds)), true
}

func (c *Client) hostPrimaryIP() string {
	if ip := primaryIPv4(); ip != "" {
		return ip
	}
	if out, err := runCmdOut("hostname", "-I"); err == nil {
		if fields := strings.Fields(out); len(fields) > 0 {
			return fields[0]
		}
	}
	return "127.0.0.1"
}
