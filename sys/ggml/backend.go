// Package ggml loads ggml's backends and lists their devices, for the
// whisper and parakeet bindings, which don't load backends themselves.
package ggml

import (
	"sync"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#cgo pkg-config: ggml
#cgo LDFLAGS: -lggml-base
#include <ggml-backend.h>
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

// DeviceType is the kind of a ggml backend device
type DeviceType int

// Device is a ggml backend device: a GPU, the CPU or an accelerator
type Device struct {
	Backend     string     `json:"backend"`               // Backend name, such as CUDA, Vulkan, Metal or CPU
	Name        string     `json:"name"`                  // Device name, such as CUDA0
	Description string     `json:"description,omitempty"` // Device description, such as the GPU model
	Type        DeviceType `json:"type"`                  // Device type
	MemoryFree  uint64     `json:"memory_free,omitempty"` // Free memory in bytes, if known
	MemoryTotal uint64     `json:"memory_total,omitempty"`
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	DeviceTypeCPU   DeviceType = C.GGML_BACKEND_DEVICE_TYPE_CPU
	DeviceTypeGPU   DeviceType = C.GGML_BACKEND_DEVICE_TYPE_GPU
	DeviceTypeIGPU  DeviceType = C.GGML_BACKEND_DEVICE_TYPE_IGPU
	DeviceTypeAccel DeviceType = C.GGML_BACKEND_DEVICE_TYPE_ACCEL
)

var loadBackends sync.Once

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// LoadBackends loads the ggml backends (CUDA, Vulkan, CPU variants...) from
// the directory ggml was built with. Backends which fail to load, such as CUDA
// on a host without a driver, are skipped. Safe to call more than once.
func LoadBackends() {
	loadBackends.Do(func() {
		C.ggml_backend_load_all()
	})
}

// Devices returns the devices of the loaded backends, in the order whisper
// and parakeet count them for gpu_device: GPU before CPU, CUDA before Vulkan.
func Devices() []Device {
	LoadBackends()
	n := int(C.ggml_backend_dev_count())
	result := make([]Device, 0, n)
	for i := 0; i < n; i++ {
		dev := C.ggml_backend_dev_get(C.size_t(i))
		var free, total C.size_t
		C.ggml_backend_dev_memory(dev, &free, &total)
		result = append(result, Device{
			Backend:     backendName(C.GoString(C.ggml_backend_reg_name(C.ggml_backend_dev_backend_reg(dev)))),
			Name:        C.GoString(C.ggml_backend_dev_name(dev)),
			Description: C.GoString(C.ggml_backend_dev_description(dev)),
			Type:        DeviceType(C.ggml_backend_dev_type(dev)),
			MemoryFree:  uint64(free),
			MemoryTotal: uint64(total),
		})
	}
	return result
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (t DeviceType) String() string {
	switch t {
	case DeviceTypeCPU:
		return "cpu"
	case DeviceTypeGPU:
		return "gpu"
	case DeviceTypeIGPU:
		return "igpu"
	case DeviceTypeAccel:
		return "accel"
	default:
		return "unknown"
	}
}

func (t DeviceType) MarshalText() ([]byte, error) {
	return []byte(t.String()), nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func backendName(name string) string {
	if name == "MTL" {
		return "Metal"
	}
	return name
}
