//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// run: 외부 명령을 2초 제한으로 부른다. 실패하면 빈 문자열(그 지표만 빠진다).
func run(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func probeSystem(paths []string) sysSample {
	x := sysSample{Cores: runtime.NumCPU()}
	if runtime.GOOS == "darwin" {
		if v, err := strconv.Atoi(strings.TrimSpace(run("sysctl", "-n", "kern.memorystatus_vm_pressure_level"))); err == nil {
			x.MemPressure = v
		}
		x.SwapUsed, x.SwapTotal, x.HasSwap = parseSwapUsage(run("sysctl", "-n", "vm.swapusage"))
		x.MemTotal, _ = strconv.ParseInt(strings.TrimSpace(run("sysctl", "-n", "hw.memsize")), 10, 64)
		x.Load1, x.HasLoad = parseLoadAvg(run("sysctl", "-n", "vm.loadavg"))
		x.Batt = parsePmset(run("pmset", "-g", "batt"))
	} else {
		if b, err := os.ReadFile("/proc/pressure/memory"); err == nil {
			x.MemPressure = parsePSI(string(b))
		}
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			x.SwapUsed, x.SwapTotal, x.HasSwap = parseMeminfoSwap(string(b))
			x.MemTotal = parseMeminfoTotal(string(b))
		}
		if b, err := os.ReadFile("/proc/loadavg"); err == nil {
			x.Load1, x.HasLoad = parseLoadAvg(string(b))
		}
		x.Batt = linuxBattery()
	}
	x.Disks = statDisks(paths)
	x.Procs = parsePS(run("ps", "-eo", "pid=,ppid=,rss=,pcpu=,args="))
	return x
}

func statDisks(paths []string) []diskStat {
	var out []diskStat
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		var st syscall.Statfs_t
		if syscall.Statfs(p, &st) != nil {
			continue
		}
		total := uint64(st.Blocks) * uint64(st.Bsize)
		free := uint64(st.Bavail) * uint64(st.Bsize)
		key := strconv.FormatUint(total, 10) // 같은 볼륨은 한 번만(전체 크기로 가름)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, diskStat{Path: p, Free: free, Total: total})
	}
	return out
}

func linuxBattery() *battStat {
	b, err := os.ReadFile("/sys/class/power_supply/BAT0/capacity")
	if err != nil {
		return nil
	}
	pct, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return nil
	}
	st, _ := os.ReadFile("/sys/class/power_supply/BAT0/status")
	s := strings.TrimSpace(string(st))
	return &battStat{Pct: pct, Charging: s == "Charging", OnAC: s != "Discharging"}
}
