package lxd

import (
	"runtime"
	"strings"
	"testing"
)

// BenchmarkGetHostStats guards the subprocess-free sampling path: the agent
// runs this every 2 seconds, so it must stay orders of magnitude cheaper than
// the old nproc/free/df/uptime/top pipeline.
func BenchmarkGetHostStats(b *testing.B) {
	c := NewClient("")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats := c.GetHostStats()
		if stats.CPUCores < 1 || stats.RAMTotalMB <= 0 {
			b.Fatalf("incomplete host stats: %+v", stats)
		}
	}
}

func TestFormatUptimeP(t *testing.T) {
	cases := map[int64]string{
		0:                       "up 0 seconds",
		1:                       "up 1 second",
		45:                      "up 45 seconds",
		61:                      "up 1 minute",
		60*60 + 30*60:           "up 1 hour, 30 minutes",
		24*60*60 + 60*60 + 5*60: "up 1 day, 1 hour",
		3*24*60*60 + 2*60*60:    "up 3 days, 2 hours",
		45 * 24 * 60 * 60:       "up 45 days",
	}
	for seconds, want := range cases {
		if got := formatUptimeP(seconds); got != want {
			t.Errorf("formatUptimeP(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestParseMeminfoMB(t *testing.T) {
	data := "MemTotal:       16316284 kB\nMemFree:          102400 kB\nMemAvailable:    8192000 kB\nBuffers:          512000 kB\n"
	total, avail, ok := parseMeminfoMB(data)
	if !ok || total != 15933 || avail != 8000 {
		t.Fatalf("parseMeminfoMB = %d/%d/%v, want 15933/8000/true", total, avail, ok)
	}
	if _, _, ok := parseMeminfoMB("garbage"); ok {
		t.Fatal("garbage data accepted")
	}
}

func TestParseProcLoadAvg(t *testing.T) {
	if got := parseProcLoadAvg("0.52 0.48 0.41 1/823 4521\n"); got != "0.52 0.48 0.41" {
		t.Fatalf("loadavg = %q", got)
	}
	if parseProcLoadAvg("nope") != "" {
		t.Fatal("short line accepted")
	}
}

func TestParseProcStatLine(t *testing.T) {
	// 100 jiffies total, 20 idle
	idle, total, ok := parseProcStatLine("cpu  10 5 15 20 30 10 5 5 0 0")
	if !ok || total != 100 || idle != 20 {
		t.Fatalf("parse = %d/%d/%v, want 20/100/true", idle, total, ok)
	}
	if _, _, ok := parseProcStatLine("cpu0 1 2 3 4"); ok {
		t.Fatal("per-core line accepted as aggregate")
	}
}

func TestCPUUsagePercent(t *testing.T) {
	first := cpuSample{idle: 20, total: 100}
	boot := cpuUsagePercent(cpuSample{}, first) // since-boot average: 80%
	if boot < 79.9 || boot > 80.1 {
		t.Fatalf("boot average = %v, want 80", boot)
	}
	next := cpuSample{idle: 45, total: 150} // 25 of 50 jiffies busy
	if got := cpuUsagePercent(first, next); got < 49.9 || got > 50.1 {
		t.Fatalf("delta usage = %v, want 50", got)
	}
	// counters going backwards (VM reset) must not produce nonsense
	if got := cpuUsagePercent(next, first); got < 79.9 || got > 80.1 {
		t.Fatalf("reset sample = %v, want since-boot average", got)
	}
}

func TestStaticHostInfoReadsProcOnce(t *testing.T) {
	c := NewClient("")
	first := c.staticHostInfo()
	if first.cores < 1 {
		t.Fatalf("cores = %d, want >= 1", first.cores)
	}
	if first.hostname == "" || first.osName == "" || first.kernel == "" {
		t.Fatalf("incomplete static info: %+v", first)
	}
	if first.cores != runtime.NumCPU() {
		t.Fatalf("cores = %d, want %d", first.cores, runtime.NumCPU())
	}
}

func TestPrimaryIPv4IsReachable(t *testing.T) {
	ip := primaryIPv4()
	if ip == "" {
		t.Skip("no non-loopback IPv4 interface in this environment")
	}
	if strings.HasPrefix(ip, "127.") || strings.HasPrefix(ip, "169.254.") {
		t.Fatalf("primaryIPv4 returned non-routable address %q", ip)
	}
}

func TestStorageUsageRoot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("statfs helper is only wired up on linux")
	}
	total, used, pct, ok := storageUsage("/")
	if !ok || total <= 0 || used < 0 || pct < 0 || pct > 100 {
		t.Fatalf("storageUsage(/) = %v/%v/%v/%v", total, used, pct, ok)
	}
}

func TestReadProcUptimeAndOS(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/proc readers are exercised on linux")
	}
	if uptime, ok := readProcUptime(); !ok || !strings.HasPrefix(uptime, "up ") {
		t.Fatalf("readProcUptime = %q/%v", uptime, ok)
	}
	if name := readOSName(); name == "" {
		t.Fatal("empty OS name")
	}
}
