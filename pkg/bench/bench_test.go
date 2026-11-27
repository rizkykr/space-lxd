package bench

import "testing"

func TestParseMemAndCPU(t *testing.T) {
	if hw := GetHardwareInfo(); hw.CPU.Threads < 1 && hw.CPU.Cores < 1 {
		t.Fatal("no cpu info")
	}
	if GetHardwareInfo().RAMTotalMB == 0 {
		t.Log("ram total 0 (cannot read /proc/meminfo in sandbox)")
	}
}

func TestComputeIndexBounds(t *testing.T) {
	r := BenchmarkResult{CPUScore: 1e18, MemoryWriteMBs: 1e18, MemoryReadMBs: 1e18, DiskWriteMBs: 1e18, DiskReadMBs: 1e18, NetworkMbps: 1e18, NetworkOK: true}
	if got := computeIndex(r); got < 0 || got > 100 {
		t.Fatalf("index out of bounds %d", got)
	}
	z := BenchmarkResult{}
	if got := computeIndex(z); got != 0 {
		t.Fatalf("zero result index %d", got)
	}
}

func TestClamp(t *testing.T) {
	if clamp(-1) != 0 || clamp(50) != 50 || clamp(200) != 100 {
		t.Fatal("clamp")
	}
}
