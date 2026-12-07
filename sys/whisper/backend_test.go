package whisper_test

import (
	"testing"

	// Packages
	whisper "github.com/mutablelogic/go-whisper/sys/whisper"
)

func Test_backend_001(t *testing.T) {
	devices := whisper.Devices()
	if len(devices) == 0 {
		t.Fatal("no devices: are the ggml backends installed?")
	}
	cpu := false
	for _, dev := range devices {
		t.Logf("%s %s (%s): %q free=%d total=%d", dev.Backend, dev.Name, dev.Type, dev.Description, dev.MemoryFree, dev.MemoryTotal)
		if dev.Type == whisper.DeviceTypeCPU {
			cpu = true
		}
	}
	if !cpu {
		t.Error("no CPU device")
	}
}
