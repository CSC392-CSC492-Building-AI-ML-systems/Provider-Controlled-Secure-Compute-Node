package containerengine

import (
	"context"
	"errors"
	"fmt"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/capability"
)

func (engine *Engine) gpuFlags(ctx context.Context) (userNamespace string, args []string, err error) {
	cdi, ociRuntime, cdiErr := engine.gpuRuntime(ctx)
	nvidiaFlags := []string{"--device=" + capability.NVIDIACDIDevice}
	if cdi == capability.CDIAvailable {
		return defaultUserNamespace, nvidiaFlags, nil
	}
	gpus, vulkanErr := engine.vulkanGPUs(ctx)
	gpu, keepGroups, accessErr := capability.SelectVulkanGPU(gpus, ociRuntime, engine.VulkanUseProviderUID)
	if vulkanErr == nil && gpu.RenderNode != "" {
		node := gpu.RenderNode
		args = []string{"--device=" + node + ":" + node + ":rw", "--env=OLLAMA_VULKAN=1", "--env=OLLAMA_IGPU_ENABLE=1"}
		if engine.VulkanUseProviderUID && !keepGroups && gpu.Access&capability.VulkanPublicAccess == 0 {
			// Map the provider UID only when the operator explicitly opts in to
			// using a per-user ACL. The in-container job UID remains 65534.
			return "keep-id:uid=65534,gid=65534", args, nil
		}
		if keepGroups {
			args = append(args, "--group-add=keep-groups")
		}
		return defaultUserNamespace, args, nil
	}
	// A manual NVIDIA spec can still work without the toolkit. Prefer a
	// discovered Vulkan GPU over a spec whose device name is unverified.
	if cdi == capability.CDIUnverified {
		return defaultUserNamespace, nvidiaFlags, nil
	}
	return "", nil, fmt.Errorf("refusing to launch: NVIDIA CDI device is unavailable and no usable AMD/Intel Vulkan render node was found: %w",
		errors.Join(cdiErr, vulkanErr, accessErr, ctx.Err(), errNoGPU))
}

var errNoGPU = errors.New("GPU inference was required")

func detectGPURuntime(ctx context.Context) (capability.CDIStatus, string, error) {
	runtimes, err := capability.DetectRuntimes(ctx)
	return capability.NVIDIACDIStatus(runtimes.CDI), runtimes.Podman.OCIRuntime, err
}
