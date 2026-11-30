package telemetry

import (
	"context"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"

	"owncore.ping/internal/model"
)

// Collector gathers cross-platform static host metadata and live dynamic telemetry
// (CPU, load, memory/swap, disk, network RX/TX speed & cumulative totals, uptime, TCP connections).
type Collector struct {
	mu          sync.Mutex
	hasPrevNet  bool
	prevNetAt   time.Time
	prevRxBytes uint64
	prevTxBytes uint64
	cpuWarmedUp bool
}

// NewCollector creates a host telemetry collector and primes baseline CPU & NIC counters.
func NewCollector() *Collector {
	c := &Collector{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Prime non-blocking CPU delta counter.
	if _, err := cpu.PercentWithContext(ctx, 0, false); err == nil {
		c.cpuWarmedUp = true
	}
	// Prime baseline network counters for immediate delta calculation on the first Sample.
	if rx, tx, ok := readNetTotals(ctx); ok {
		c.hasPrevNet = true
		c.prevNetAt = time.Now()
		c.prevRxBytes = rx
		c.prevTxBytes = tx
	}
	return c
}

// CollectHostMeta gathers static OS, kernel, CPU, memory, and disk capacity metadata.
// Partial subsystem errors are tolerated so restricted containers still report available info.
func (c *Collector) CollectHostMeta(ctx context.Context) (model.HostMeta, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	meta := model.HostMeta{
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		CPUCores:   runtime.NumCPU(),
		CPUThreads: runtime.NumCPU(),
	}

	if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
		meta.Hostname = strings.TrimSpace(hn)
	}

	if hi, err := host.InfoWithContext(ctx); err == nil && hi != nil {
		if hi.Hostname != "" {
			meta.Hostname = hi.Hostname
		}
		if hi.OS != "" {
			meta.OS = hi.OS
		}
		meta.Platform = hi.Platform
		meta.PlatformVersion = hi.PlatformVersion
		meta.KernelVersion = hi.KernelVersion
		if hi.KernelArch != "" {
			meta.Arch = hi.KernelArch
		}
	}

	if infos, err := cpu.InfoWithContext(ctx); err == nil && len(infos) > 0 {
		meta.CPUModel = strings.TrimSpace(infos[0].ModelName)
	}
	if phys, err := cpu.CountsWithContext(ctx, false); err == nil && phys > 0 {
		meta.CPUCores = phys
	}
	if logical, err := cpu.CountsWithContext(ctx, true); err == nil && logical > 0 {
		meta.CPUThreads = logical
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		meta.MemTotal = vm.Total
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil && sw != nil {
		meta.SwapTotal = sw.Total
	}
	_, diskTotal := readDiskTotals(ctx)
	meta.DiskTotal = diskTotal

	return meta, nil
}

// Sample captures a single dynamic host telemetry snapshot for nodeID.
// NetRxBps and NetTxBps report real-time throughput in bytes per second.
func (c *Collector) Sample(ctx context.Context, nodeID string) (model.HostMetric, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now().UTC()
	metric := model.HostMetric{
		NodeID:    nodeID,
		TsUnix:    now.Unix(),
		Timestamp: now.Format(time.RFC3339),
	}

	// 1. CPU percent
	c.mu.Lock()
	warmed := c.cpuWarmedUp
	c.mu.Unlock()

	var cpuPct float64
	if warmed {
		if pcts, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(pcts) > 0 {
			cpuPct = pcts[0]
		}
	} else {
		if pcts, err := cpu.PercentWithContext(ctx, 150*time.Millisecond, false); err == nil && len(pcts) > 0 {
			cpuPct = pcts[0]
			c.mu.Lock()
			c.cpuWarmedUp = true
			c.mu.Unlock()
		}
	}
	metric.CPUPct = clampPercent(cpuPct)

	// 2. Load average (Unix; graceful zero on Windows)
	if avg, err := load.AvgWithContext(ctx); err == nil && avg != nil {
		metric.Load1 = round2(avg.Load1)
		metric.Load5 = round2(avg.Load5)
		metric.Load15 = round2(avg.Load15)
	}

	// 3. Memory & Swap
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		metric.MemUsed = vm.Used
		metric.MemTotal = vm.Total
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil && sw != nil {
		metric.SwapUsed = sw.Used
		metric.SwapTotal = sw.Total
	}

	// 4. Disk aggregate across physical mounts
	metric.DiskUsed, metric.DiskTotal = readDiskTotals(ctx)

	// 5. Network cumulative bytes & real-time bytes/sec rate
	if rxTotal, txTotal, ok := readNetTotals(ctx); ok {
		metric.NetRxTotal = rxTotal
		metric.NetTxTotal = txTotal

		c.mu.Lock()
		sampleTime := time.Now()
		if c.hasPrevNet {
			elapsed := sampleTime.Sub(c.prevNetAt).Seconds()
			if elapsed > 0.05 {
				if rxTotal >= c.prevRxBytes {
					metric.NetRxBps = uint64(float64(rxTotal-c.prevRxBytes) / elapsed)
				}
				if txTotal >= c.prevTxBytes {
					metric.NetTxBps = uint64(float64(txTotal-c.prevTxBytes) / elapsed)
				}
			}
		}
		c.hasPrevNet = true
		c.prevNetAt = sampleTime
		c.prevRxBytes = rxTotal
		c.prevTxBytes = txTotal
		c.mu.Unlock()
	}

	// 6. TCP connection count (non-fatal if restricted)
	if conns, err := gnet.ConnectionsWithContext(ctx, "tcp"); err == nil {
		metric.TCPConns = len(conns)
	}

	// 7. System uptime
	if up, err := host.UptimeWithContext(ctx); err == nil {
		metric.UptimeSec = up
	}

	return metric, nil
}

func readNetTotals(ctx context.Context) (rxTotal, txTotal uint64, ok bool) {
	counters, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil || len(counters) == 0 {
		return 0, 0, false
	}
	for _, nic := range counters {
		if isIgnoredInterface(nic.Name) {
			continue
		}
		rxTotal += nic.BytesRecv
		txTotal += nic.BytesSent
	}
	return rxTotal, txTotal, true
}

func isIgnoredInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "lo" || strings.HasPrefix(lower, "lo0") || strings.Contains(lower, "loopback") {
		return true
	}
	// Avoid double-counting virtual container/bridge interfaces on Linux hosts.
	for _, prefix := range []string{"veth", "docker", "br-", "virbr", "cni", "flannel", "cali", "kube-ipvs"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

var ignoredFSTypes = map[string]struct{}{
	"tmpfs":       {},
	"devtmpfs":    {},
	"devfs":       {},
	"proc":        {},
	"sysfs":       {},
	"cgroup":      {},
	"cgroup2":     {},
	"pstore":      {},
	"securityfs":  {},
	"debugfs":     {},
	"tracefs":     {},
	"configfs":    {},
	"fusectl":     {},
	"hugetlbfs":   {},
	"mqueue":      {},
	"overlay":     {},
	"squashfs":    {},
	"ramfs":       {},
	"autofs":      {},
	"nsfs":        {},
	"rpc_pipefs":  {},
	"efivarfs":    {},
	"binfmt_misc": {},
}

func readDiskTotals(ctx context.Context) (used, total uint64) {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err == nil && len(parts) > 0 {
		seenDevices := make(map[string]struct{}, len(parts))
		for _, p := range parts {
			fstype := strings.ToLower(strings.TrimSpace(p.Fstype))
			if _, skip := ignoredFSTypes[fstype]; skip {
				continue
			}
			if runtime.GOOS != "windows" && strings.HasPrefix(p.Mountpoint, "/snap/") {
				continue
			}
			devKey := strings.TrimSpace(p.Device)
			if devKey == "" {
				devKey = p.Mountpoint
			}
			if _, seen := seenDevices[devKey]; seen {
				continue
			}
			usage, uErr := disk.UsageWithContext(ctx, p.Mountpoint)
			if uErr != nil || usage == nil || usage.Total == 0 {
				continue
			}
			seenDevices[devKey] = struct{}{}
			used += usage.Used
			total += usage.Total
		}
	}

	if total == 0 {
		fallbackPath := "/"
		if runtime.GOOS == "windows" {
			fallbackPath = "C:\\"
		}
		if usage, uErr := disk.UsageWithContext(ctx, fallbackPath); uErr == nil && usage != nil {
			used = usage.Used
			total = usage.Total
		}
	}
	return used, total
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return round2(v)
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}
