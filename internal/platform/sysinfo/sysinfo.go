// Package sysinfo reads the health of the machine for the status page:
// temperature, power warnings, memory and free disk space. Values that a
// system does not provide (a laptop has no Pi firmware) are left empty.
package sysinfo

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Info is a snapshot of the machine.
type Info struct {
	TemperatureC *float64 // CPU temperature
	Throttled    *uint64  // Raspberry Pi get_throttled bits; 0 = all good
	MemTotalMB   int
	MemAvailMB   int
	DiskFreeMB   int // free space where the data directory lives
	DiskTotalMB  int
}

// Paths are where the values come from. The defaults are those of a
// Raspberry Pi running Linux; tests point them elsewhere.
type Paths struct {
	Thermal   string
	Throttled string
	Meminfo   string
}

// DefaultPaths are the Linux and Raspberry Pi locations.
var DefaultPaths = Paths{
	Thermal:   "/sys/class/thermal/thermal_zone0/temp",
	Throttled: "/sys/devices/platform/soc/soc:firmware/get_throttled",
	Meminfo:   "/proc/meminfo",
}

// Read collects what is available. dataDir is used for the disk numbers.
func Read(p Paths, dataDir string) Info {
	var in Info
	if v, ok := readInt(p.Thermal, 10); ok {
		c := float64(v) / 1000
		in.TemperatureC = &c
	}
	if b, err := os.ReadFile(p.Throttled); err == nil && p.Throttled != "" {
		if u, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(string(b)), "0x"), 16, 64); err == nil {
			in.Throttled = &u
		}
	}
	in.MemTotalMB, in.MemAvailMB = meminfo(p.Meminfo)
	in.DiskFreeMB, in.DiskTotalMB = disk(dataDir)
	return in
}

// ThrottleProblems explains the bits of get_throttled that matter, in
// English for the logs and as keys for translation.
func ThrottleProblems(bits uint64) []string {
	var out []string
	if bits&0x1 != 0 {
		out = append(out, "under_voltage_now")
	}
	if bits&0x4 != 0 {
		out = append(out, "throttled_now")
	}
	if bits&0x8 != 0 {
		out = append(out, "soft_temp_limit_now")
	}
	if bits&0x10000 != 0 {
		out = append(out, "under_voltage_since_boot")
	}
	if bits&0x40000 != 0 {
		out = append(out, "throttled_since_boot")
	}
	return out
}

func readInt(path string, base int) (int64, bool) {
	if path == "" {
		return 0, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(b)), base, 64)
	return v, err == nil
}

func meminfo(path string) (totalMB, availMB int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalMB = kb / 1024
		case "MemAvailable:":
			availMB = kb / 1024
		}
	}
	return totalMB, availMB
}
