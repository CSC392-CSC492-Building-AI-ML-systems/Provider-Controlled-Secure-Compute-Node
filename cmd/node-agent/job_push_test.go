package main

import (
	"strings"
	"testing"
)

func TestJobPushGPUDeviceValidation(t *testing.T) {
	t.Setenv("NODE_JOB_TOKEN", "test-token-1234567890-abcdefghijkl")
	base := jobPushOptions{
		addr:         "127.0.0.1:8081",
		ollamaDigest: "sha256:" + strings.Repeat("a", 64),
		requireGPU:   true,
	}
	for _, test := range []struct {
		name   string
		device string
		valid  bool
	}{
		{name: "numeric index", device: "nvidia.com/gpu=0", valid: true},
		{name: "DRM render node", device: "/dev/dri/renderD128", valid: true},
		{name: "DRM display node", device: "/dev/dri/card0"},
		{name: "DRM path traversal", device: "/dev/dri/../renderD128"},
		{name: "uuid", device: "nvidia.com/gpu=GPU-1234_abcd", valid: true},
		{name: "mig path is not a GPU CDI selector", device: "nvidia.com/gpu=GPU-1234/gi/0/ci/0"},
		{name: "all devices", device: "nvidia.com/gpu=all"},
		{name: "missing device", device: ""},
		{name: "wrong vendor", device: "amd.com/gpu=0"},
		{name: "multiple devices", device: "nvidia.com/gpu=0,nvidia.com/gpu=1"},
		{name: "option injection", device: "nvidia.com/gpu=0 --env=SECRET=x"},
		{name: "path traversal", device: "nvidia.com/gpu=../0"},
		{name: "whitespace", device: " nvidia.com/gpu=0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			opts := base
			opts.gpuDevice = test.device
			err := opts.validate(true)
			if test.valid && err != nil {
				t.Fatalf("validate() = %v", err)
			}
			if !test.valid && err == nil {
				t.Fatal("validate() accepted an invalid provider GPU device")
			}
		})
	}
}

func TestJobPushGPUDeviceRequiresCuratedGPUJob(t *testing.T) {
	t.Setenv("NODE_JOB_TOKEN", "test-token-1234567890-abcdefghijkl")
	for _, test := range []struct {
		name string
		opts jobPushOptions
	}{
		{name: "device without image", opts: jobPushOptions{addr: "127.0.0.1:8081", gpuDevice: "nvidia.com/gpu=0"}},
		{name: "device without GPU requirement", opts: jobPushOptions{addr: "127.0.0.1:8081", ollamaDigest: "sha256:" + strings.Repeat("a", 64), gpuDevice: "/dev/dri/renderD129"}},
		{name: "GPU requirement without device", opts: jobPushOptions{addr: "127.0.0.1:8081", ollamaDigest: "sha256:" + strings.Repeat("a", 64), requireGPU: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.opts.validate(true); err == nil {
				t.Fatal("validate() accepted incomplete GPU policy")
			}
		})
	}
}
