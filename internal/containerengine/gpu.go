package containerengine

import (
	"context"
	"errors"
	"fmt"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/capability"
)

func (engine *Engine) gpuFlags(ctx context.Context, device string) (userNamespace string, args []string, err error) {
	if !capability.ValidGPUDevice(device) {
		return "", nil, fmt.Errorf("refusing to launch: provider-selected GPU device is invalid: %q", device)
	}
	cdi, ociRuntime, runtimeErr := engine.gpuRuntime(ctx, device)
	if capability.IsNVIDIACDIDevice(device) {
		if cdi == capability.CDIUnavailable {
			if runtimeErr != nil {
				return "", nil, fmt.Errorf("check NVIDIA CDI availability: %w", runtimeErr)
			}
			return "", nil, fmt.Errorf("refusing to launch: NVIDIA CDI device is unavailable: %s", device)
		}
		return defaultUserNamespace, []string{"--device=" + device}, nil
	}
	gpus, vulkanErr := engine.vulkanGPUs(ctx)
	gpu, keepGroups, accessErr := capability.SelectVulkanGPU(gpus, device, ociRuntime, engine.VulkanUseProviderUID)
	if vulkanErr != nil || gpu.RenderNode == "" {
		return "", nil, fmt.Errorf("refusing to launch: %s: %w", device, errors.Join(runtimeErr, vulkanErr, accessErr, ctx.Err()))
	}
	args = []string{"--device=" + device + ":" + device + ":rw", "--env=OLLAMA_VULKAN=1", "--env=OLLAMA_IGPU_ENABLE=1"}
	if engine.VulkanUseProviderUID && !keepGroups && gpu.Access&capability.VulkanPublicAccess == 0 {
		return "keep-id:uid=65534,gid=65534", args, nil
	}
	if keepGroups {
		args = append(args, "--group-add=keep-groups")
	}
	return defaultUserNamespace, args, nil
}

func detectGPURuntime(ctx context.Context, device string) (capability.CDIStatus, string, error) {
	runtimes, err := capability.DetectRuntimes(ctx)
	return capability.NVIDIACDIStatus(runtimes.CDI, device), runtimes.Podman.OCIRuntime, err
}
