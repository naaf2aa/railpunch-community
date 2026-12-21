package main

import (
	"regexp"
	"strconv"
	"strings"
)

// 측정 명령 출력 읽기(플랫폼과 상관없이 시험할 수 있게 따로 둔다).

var swapRe = regexp.MustCompile(`total = ([\d.]+)([KMGT])\s+used = ([\d.]+)([KMGT])`)

// parseSwapUsage: "total = 13312.00M  used = 12563.94M  free = 748.06M  (encrypted)".
func parseSwapUsage(s string) (used, total int64, ok bool) {
	m := swapRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	unit := func(v, u string) int64 {
		f, _ := strconv.ParseFloat(v, 64)
		mul := map[string]float64{"K": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40}[u]
		return int64(f * mul)
	}
	return unit(m[3], m[4]), unit(m[1], m[2]), true
}

// parseLoadAvg: "{ 2.10 2.35 2.50 }"(macOS) 또는 "2.10 2.35 2.50 3/900 1234"(Linux).
func parseLoadAvg(s string) (float64, bool) {
	f := strings.Fields(strings.Trim(strings.TrimSpace(s), "{}"))
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	return v, err == nil
}

var battRe = regexp.MustCompile(`(\d+)%;\s*([^;]+);`)

// parsePmset: pmset -g batt. 배터리가 없으면(데스크톱) nil.
func parsePmset(s string) *battStat {
	m := battRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	pct, _ := strconv.Atoi(m[1])
	st := strings.TrimSpace(m[2])
	return &battStat{Pct: pct, Charging: st == "charging", OnAC: strings.Contains(s, "'AC Power'")}
}

// parsePSI: /proc/pressure/memory → macOS 단계와 같은 값(1 정상, 2 경고, 4 위험).
func parsePSI(s string) int {
	lv := 1
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.HasPrefix(f[1], "avg10=") {
			continue
		}
		v, _ := strconv.ParseFloat(strings.TrimPrefix(f[1], "avg10="), 64)
		if f[0] == "full" && v >= 10 {
			lv = 4
		} else if f[0] == "some" && v >= 10 && lv < 2 {
			lv = 2
		}
	}
	return lv
}

// parseMeminfoTotal: /proc/meminfo의 MemTotal(바이트). 없으면 0.
func parseMeminfoTotal(s string) int64 {
	for _, line := range strings.Split(s, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
			v, _ := strconv.ParseInt(f[1], 10, 64)
			return v * 1024
		}
	}
	return 0
}

func parseMeminfoSwap(s string) (used, total int64, ok bool) {
	var free int64
	var hasT, hasF bool
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(f[1], 10, 64)
		switch f[0] {
		case "SwapTotal:":
			total, hasT = v*1024, true
		case "SwapFree:":
			free, hasF = v*1024, true
		}
	}
	if !hasT || !hasF {
		return 0, 0, false
	}
	return total - free, total, true
}

// parsePS: "pid ppid rss(KB) %cpu 명령…" 줄들.
func parsePS(s string) []procStat {
	var out []procStat
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		rss, e3 := strconv.ParseInt(f[2], 10, 64)
		cpu, e4 := strconv.ParseFloat(f[3], 64)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			continue
		}
		out = append(out, procStat{PID: pid, PPID: ppid, RSSKB: rss, CPU: cpu, Cmd: strings.Join(f[4:], " ") + " "})
	}
	return out
}
