package containerengine

import (
	"context"
	"errors"
	"fmt"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/capability"
)

func (engine *Engine) gpuFlags(ctx context.Context) (userNamespace string, args []string, err error) {
	cdi, cdiErr := engine.detectCDI(ctx)
	nvidiaFlags := []string{"--device=" + capability.NVIDIACDIDevice}
	if cdi == capability.CDIAvailable {
		return defaultUserNamespace, nvidiaFlags, nil
	}
	gpus, vulkanErr := engine.vulkanGPUs(ctx)
	if vulkanErr == nil && len(gpus) > 0 {
		node := gpus[0].RenderNode
		args = []string{"--device=" + node + ":" + node + ":rw", "--env=OLLAMA_VULKAN=1", "--env=OLLAMA_IGPU_ENABLE=1"}
		if engine.VulkanUseProviderUID {
			// Map the provider UID only when the operator explicitly opts in to
			// using a per-user ACL. The in-container job UID remains 65534.
			return "keep-id:uid=65534,gid=65534", args, nil
		}
		return defaultUserNamespace, append(args, "--group-add=keep-groups"), nil
	}
	// A manual NVIDIA spec can still work without the toolkit. Prefer a
	// discovered Vulkan GPU over a spec whose device name is unverified.
	if cdi == capability.CDIUnverified {
		return defaultUserNamespace, nvidiaFlags, nil
	}
	return "", nil, fmt.Errorf("refusing to launch: NVIDIA CDI device is unavailable and no usable AMD/Intel Vulkan render node was found: %w",
		errors.Join(cdiErr, vulkanErr, ctx.Err(), errNoGPU))
}

var errNoGPU = errors.New("GPU inference was required")

func detectCDI(ctx context.Context) (capability.CDIStatus, error) {
	runtimes, err := capability.DetectRuntimes(ctx)
	return capability.NVIDIACDIStatus(runtimes.CDI), err
}
