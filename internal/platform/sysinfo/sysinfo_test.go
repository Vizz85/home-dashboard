package sysinfo

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRead(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := Paths{
		Thermal:   write("temp", "48312\n"),
		Throttled: write("throttled", "0x50000\n"),
		Meminfo:   write("meminfo", "MemTotal:        925000 kB\nMemFree:  1 kB\nMemAvailable:    512000 kB\n"),
	}
	in := Read(p, dir)
	if in.TemperatureC == nil || *in.TemperatureC < 48.3 || *in.TemperatureC > 48.4 {
		t.Errorf("temperature = %v", in.TemperatureC)
	}
	if in.Throttled == nil || *in.Throttled != 0x50000 {
		t.Errorf("throttled = %v", in.Throttled)
	}
	if in.MemTotalMB != 903 || in.MemAvailMB != 500 {
		t.Errorf("memory = %d/%d", in.MemAvailMB, in.MemTotalMB)
	}
	if want := []string{"under_voltage_since_boot", "throttled_since_boot"}; !reflect.DeepEqual(ThrottleProblems(*in.Throttled), want) {
		t.Errorf("problems = %v", ThrottleProblems(*in.Throttled))
	}
}

func TestMissingFiles(t *testing.T) {
	in := Read(Paths{Thermal: "/nonexistent", Throttled: ""}, "")
	if in.TemperatureC != nil || in.Throttled != nil || in.DiskTotalMB != 0 {
		t.Errorf("info = %+v", in)
	}
}
