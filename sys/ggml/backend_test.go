package ggml_test

import (
	"testing"

	// Packages
	"github.com/mutablelogic/go-whisper/sys/ggml"
)

func Test_backend_001(t *testing.T) {
	devices := ggml.Devices()
	if len(devices) == 0 {
		t.Fatal("no devices: are the ggml backends installed?")
	}
	cpu := false
	for _, dev := range devices {
		t.Logf("%s %s (%s): %q free=%d total=%d", dev.Backend, dev.Name, dev.Type, dev.Description, dev.MemoryFree, dev.MemoryTotal)
		if dev.Type == ggml.DeviceTypeCPU {
			cpu = true
		}
	}
	if !cpu {
		t.Error("no CPU device")
	}
}
