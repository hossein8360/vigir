//go:build linux

package probe

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

// VitalsCollector samples Linux /proc and statfs metrics without CGO dependencies.
type VitalsCollector struct {
	mu        sync.Mutex
	hasPrev   bool
	prevTotal uint64
	prevIdle  uint64
}

// Sample reads current CPU, memory, and root disk utilization percentages.
func (v *VitalsCollector) Sample() model.ProbeVitals {
	return model.ProbeVitals{
		CPUPercent:    v.sampleCPU(),
		MemoryPercent: sampleMemory(),
		DiskPercent:   sampleDisk("/"),
	}
}

func (v *VitalsCollector) sampleCPU() float64 {
	total1, idle1, ok := readProcStat()
	if !ok {
		return 0
	}

	v.mu.Lock()
	if !v.hasPrev {
		v.mu.Unlock()
		time.Sleep(150 * time.Millisecond)
		total2, idle2, ok2 := readProcStat()
		v.mu.Lock()
		defer v.mu.Unlock()
		if !ok2 {
			return 0
		}
		v.hasPrev = true
		v.prevTotal = total2
		v.prevIdle = idle2
		return calcCPUPct(total1, idle1, total2, idle2)
	}
	prevT, prevI := v.prevTotal, v.prevIdle
	v.prevTotal = total1
	v.prevIdle = idle1
	v.mu.Unlock()

	return calcCPUPct(prevT, prevI, total1, idle1)
}

func calcCPUPct(t1, i1, t2, i2 uint64) float64 {
	if t2 <= t1 {
		return 0
	}
	dt := float64(t2 - t1)
	di := float64(0)
	if i2 >= i1 {
		di = float64(i2 - i1)
	}
	pct := ((dt - di) / dt) * 100.0
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return math.Round(pct*100) / 100
}

func readProcStat() (uint64, uint64, bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}

	var total, idle uint64
	for i, s := range fields[1:] {
		val, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}
		total += val
		// fields[4] (i==3) is idle, fields[5] (i==4) is iowait
		if i == 3 || i == 4 {
			idle += val
		}
	}
	return total, idle, total > 0
}

func sampleMemory() float64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()

	var totalKB, availKB, freeKB, buffersKB, cachedKB uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			totalKB = val
		case "MemAvailable":
			availKB = val
		case "MemFree":
			freeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}
	if totalKB == 0 {
		return 0
	}
	if availKB == 0 {
		availKB = freeKB + buffersKB + cachedKB
	}
	if availKB > totalKB {
		availKB = totalKB
	}
	usedPct := (float64(totalKB-availKB) / float64(totalKB)) * 100.0
	return math.Round(usedPct*100) / 100
}

func sampleDisk(path string) float64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0
	}
	if st.Blocks == 0 {
		return 0
	}
	used := st.Blocks - st.Bfree
	usable := used + st.Bavail
	if usable == 0 {
		return 0
	}
	pct := (float64(used) / float64(usable)) * 100.0
	return math.Round(pct*100) / 100
}
