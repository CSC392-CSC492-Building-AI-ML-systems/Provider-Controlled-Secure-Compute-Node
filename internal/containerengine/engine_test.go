package containerengine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/allowlist"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/capability"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

var testDigest = "sha256:" + strings.Repeat("a", 64)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	checker, err := allowlist.NewChecker([]allowlist.Entry{{Digest: testDigest, Image: "registry.example/team/job"}})
	if err != nil {
		t.Fatal(err)
	}
	return New(checker)
}

func TestLaunchIsolationAndWait(t *testing.T) {
	engine := testEngine(t)
	var calls [][]string
	engine.run = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, args)
		switch args[0] {
		case "info":
			return "true\n", nil
		case "wait":
			return "42\n", nil
		}
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	workload, err := engine.Launch(ctx, testDigest)
	if err != nil {
		t.Fatal(err)
	}
	if code, err := workload.Wait(ctx); err != nil || code != 42 {
		t.Fatalf("Wait = %d, %v", code, err)
	}
	var stages []string
	for _, call := range calls {
		stages = append(stages, call[0])
	}
	if !reflect.DeepEqual(stages, []string{"info", "pull", "create", "start", "wait", "rm"}) {
		t.Fatalf("stages = %v", stages)
	}
	reference := "registry.example/team/job@" + testDigest
	if !reflect.DeepEqual(calls[1], []string{"pull", "--tls-verify=true", "--", reference}) {
		t.Fatalf("pull = %v", calls[1])
	}
	create := calls[2]
	for _, flag := range []string{
		"--pull=never", "--restart=no", "--user=65534:65534",
		"--cap-drop=ALL", "--security-opt=no-new-privileges", "--network=none",
		"--pid=private", "--ipc=private", "--uts=private", "--read-only",
		"--read-only-tmpfs=false", "--image-volume=ignore",
		"--tmpfs=/tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777", "--pids-limit=128",
		"--cpus=1", "--memory=512m", "--memory-swap=512m", "--ulimit=nofile=1024:1024",
		"--log-driver=none", "--http-proxy=false", "--health-cmd=none",
	} {
		found := false
		for _, arg := range create {
			if arg == flag {
				found = true
			}
		}
		if !found {
			t.Errorf("missing isolation flag %s", flag)
		}
	}
	if create[len(create)-1] != reference || create[len(create)-2] != "--" {
		t.Fatalf("create reference = %v", create)
	}
	name := strings.TrimPrefix(create[1], "--name=")
	if !reflect.DeepEqual(calls[5], []string{"rm", "--force", "--ignore", "--time=0", "--", name}) {
		t.Fatalf("cleanup = %v", calls[5])
	}
}

func TestLaunchRequestUsesInferenceWorkspaceAndOllamaPolicy(t *testing.T) {
	engine := testEngine(t)
	engine.gpuRuntime = func(context.Context, string) (capability.CDIStatus, string, error) {
		return capability.CDIAvailable, "crun", nil
	}
	var calls [][]string
	engine.run = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, args)
		switch args[0] {
		case "info":
			return "true\n", nil
		case "wait":
			return "0\n", nil
		default:
			return "", nil
		}
	}

	request := &lease.InferenceRequest{Prompt: "hello", RequireGPU: true, GPUDevice: "nvidia.com/gpu=0"}
	workload, err := engine.LaunchRequest(context.Background(), testDigest, request)
	if err != nil {
		t.Fatal(err)
	}
	owned, ok := workload.(*Workload)
	if !ok || owned.workspace == nil {
		t.Fatalf("workload workspace = %#v", owned)
	}
	workspaceRoot := owned.workspace.Root()
	contents, err := os.ReadFile(owned.workspace.RequestPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), `"prompt":"hello"`) {
		t.Fatalf("request = %s", contents)
	}
	if strings.Contains(string(contents), "GPUDevice") || strings.Contains(string(contents), "RequireGPU") || strings.Contains(string(contents), "nvidia.com/gpu") {
		t.Fatalf("provider GPU policy leaked into request file: %s", contents)
	}
	if err := os.WriteFile(owned.workspace.ResponsePath(), []byte(`{"status":"ok","model":"tinyllama:1.1b","response":"world","done_reason":"stop","processor":"cpu"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := workload.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	response, found := owned.Response()
	if !found || response.Response != "world" {
		t.Fatalf("response = %#v, found = %v", response, found)
	}
	if _, err := os.Stat(workspaceRoot); !os.IsNotExist(err) {
		t.Fatalf("workspace was not removed: %v", err)
	}

	create := calls[2]
	for _, flag := range []string{
		"--memory=2g", "--memory-swap=2g",
		"--volume=ollama-models:/models:ro",
		"--volume=" + filepath.Join(workspaceRoot, "input") + ":/job/input:ro",
		"--volume=" + filepath.Join(workspaceRoot, "output") + ":/job/output:rw",
	} {
		found := false
		for _, arg := range create {
			if arg == flag {
				found = true
			}
		}
		if !found {
			t.Errorf("missing curated workload flag %s", flag)
		}
	}
}

func TestLaunchRequestAddsNVIDIACDIWhenGPUIsRequired(t *testing.T) {
	engine := testEngine(t)
	engine.gpuRuntime = func(context.Context, string) (capability.CDIStatus, string, error) {
		return capability.CDIAvailable, "crun", nil
	}
	var create []string
	engine.run = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "create" {
			create = append([]string(nil), args...)
		}
		if args[0] == "info" {
			return "true", nil
		}
		if args[0] == "wait" {
			return "0", nil
		}
		return "", nil
	}

	request := &lease.InferenceRequest{Prompt: "hello", RequireGPU: true, GPUDevice: "nvidia.com/gpu=0"}
	workload, err := engine.LaunchRequest(context.Background(), testDigest, request)
	if err != nil {
		t.Fatal(err)
	}
	owned := workload.(*Workload)
	if err := os.WriteFile(owned.workspace.ResponsePath(), []byte(`{"status":"ok","model":"tinyllama:1.1b","response":"world","done_reason":"stop","processor":"gpu"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := workload.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--device=nvidia.com/gpu=0", "--env=OLLAMA_JOB_REQUIRE_GPU=1"} {
		found := false
		for _, arg := range create {
			if arg == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing GPU flag %s in %v", want, create)
		}
	}
	for _, arg := range create {
		if strings.HasPrefix(arg, "--device=") && arg != "--device=nvidia.com/gpu=0" {
			t.Fatalf("unexpected GPU device exposed: %s", arg)
		}
	}
}

func TestLaunchRequestDoesNotExposeGPUWhenNotRequired(t *testing.T) {
	engine := testEngine(t)
	var create []string
	engine.run = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "create" {
			create = append([]string(nil), args...)
		}
		if args[0] == "info" {
			return "true", nil
		}
		if args[0] == "wait" {
			return "0", nil
		}
		return "", nil
	}
	workload, err := engine.LaunchRequest(context.Background(), testDigest, &lease.InferenceRequest{
		Prompt: "hello", GPUDevice: "nvidia.com/gpu=0",
	})
	if err != nil {
		t.Fatal(err)
	}
	owned := workload.(*Workload)
	if err := os.WriteFile(owned.workspace.ResponsePath(), []byte(`{"status":"ok","model":"tinyllama:1.1b","response":"world","processor":"cpu"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := workload.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, arg := range create {
		if strings.HasPrefix(arg, "--device=") || arg == "--env=OLLAMA_JOB_REQUIRE_GPU=1" {
			t.Fatalf("GPU policy leaked into a CPU job: %s", arg)
		}
	}
}

func TestLaunchRequestRejectsInvalidGPUDevicesBeforeCDI(t *testing.T) {
	for _, device := range []string{"", "nvidia.com/gpu=all", "nvidia.com/gpu=0,nvidia.com/gpu=1", "nvidia.com/gpu=0 --env=X=Y", "amd.com/gpu=0"} {
		t.Run(device, func(t *testing.T) {
			engine := testEngine(t)
			engine.gpuRuntime = func(context.Context, string) (capability.CDIStatus, string, error) {
				t.Fatal("CDI was checked before validating the selected device")
				return capability.CDIUnavailable, "", nil
			}
			engine.run = func(context.Context, ...string) (string, error) {
				t.Fatal("Podman was called before validating the selected device")
				return "", nil
			}
			_, err := engine.LaunchRequest(context.Background(), testDigest, &lease.InferenceRequest{
				Prompt: "hello", RequireGPU: true, GPUDevice: device,
			})
			if err == nil || !strings.Contains(err.Error(), "provider-selected GPU device is invalid") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestLaunchRequestRejectsAllGPUs(t *testing.T) {
	engine := testEngine(t)
	engine.run = func(context.Context, ...string) (string, error) {
		t.Fatal("called Podman before GPU selection validation")
		return "", nil
	}
	_, err := engine.LaunchRequest(context.Background(), testDigest, &lease.InferenceRequest{
		Prompt: "hello", RequireGPU: true, GPUDevice: "nvidia.com/gpu=all",
	})
	if err == nil || !strings.Contains(err.Error(), "provider-selected GPU device is invalid") {
		t.Fatalf("error = %v", err)
	}
}

func TestLaunchRequestRefusesGPUWithoutDevices(t *testing.T) {
	engine := testEngine(t)
	engine.gpuRuntime = func(context.Context, string) (capability.CDIStatus, string, error) {
		return capability.CDIUnavailable, "crun", nil
	}
	engine.vulkanGPUs = func(context.Context) ([]capability.VulkanGPU, error) { return nil, nil }
	engine.run = func(context.Context, ...string) (string, error) {
		t.Fatal("called Podman without GPU devices")
		return "", nil
	}
	_, err := engine.LaunchRequest(context.Background(), testDigest, &lease.InferenceRequest{
		Prompt:     "hello",
		RequireGPU: true,
		GPUDevice:  "nvidia.com/gpu=0",
	})
	if err == nil || !strings.Contains(err.Error(), "NVIDIA CDI device is unavailable") {
		t.Fatalf("error = %v", err)
	}
}

func TestLaunchRequestUsesOneVulkanRenderNode(t *testing.T) {
	for _, tc := range []struct {
		name           string
		useProviderUID bool
		namespace      string
	}{
		{"group", false, ""},
		{"user ACL", true, "--userns=keep-id:uid=65534,gid=65534"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := testEngine(t)
			engine.VulkanUseProviderUID = tc.useProviderUID
			engine.gpuRuntime = func(context.Context, string) (capability.CDIStatus, string, error) {
				return capability.CDIUnavailable, "crun", errors.New("NVIDIA CDI unavailable")
			}
			access := capability.VulkanGroupAccess
			if tc.useProviderUID {
				access = capability.VulkanProviderAccess
			}
			engine.vulkanGPUs = func(context.Context) ([]capability.VulkanGPU, error) {
				return []capability.VulkanGPU{
					{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD130"}, Access: access},
					{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD129"}, Access: access},
				}, nil
			}
			var create []string
			engine.run = func(_ context.Context, args ...string) (string, error) {
				if args[0] == "info" {
					return "true", nil
				}
				if args[0] == "create" {
					create = args
				}
				return "", nil
			}
			workload, err := engine.LaunchRequest(context.Background(), testDigest, &lease.InferenceRequest{Prompt: "hello", RequireGPU: true, GPUDevice: "/dev/dri/renderD129"})
			if err != nil {
				t.Fatal(err)
			}
			defer workload.Kill(context.Background())
			for _, flag := range []string{
				"--user=65534:65534", "--cap-drop=ALL", "--network=none",
				"--device=/dev/dri/renderD129:/dev/dri/renderD129:rw", "--env=OLLAMA_VULKAN=1",
				"--env=OLLAMA_IGPU_ENABLE=1", "--env=OLLAMA_JOB_REQUIRE_GPU=1",
			} {
				if !slices.Contains(create, flag) {
					t.Errorf("missing flag %s", flag)
				}
			}
			var devices, namespaces int
			for _, arg := range create {
				if strings.HasPrefix(arg, "--device=") {
					devices++
				}
				if strings.HasPrefix(arg, "--userns=") {
					namespaces++
				}
			}
			wantNamespaces := 0
			if tc.namespace != "" {
				wantNamespaces = 1
				if !slices.Contains(create, tc.namespace) {
					t.Errorf("missing flag %s", tc.namespace)
				}
			}
			if devices != 1 || namespaces != wantNamespaces || slices.Contains(create, "--group-add=keep-groups") == tc.useProviderUID {
				t.Errorf("Vulkan isolation flags = %v", create)
			}
		})
	}
}

func TestGPUFlagsRespectExplicitSelection(t *testing.T) {
	engine := testEngine(t)
	engine.gpuRuntime = func(context.Context, string) (capability.CDIStatus, string, error) {
		return capability.CDIUnverified, "crun", nil
	}
	engine.vulkanGPUs = func(context.Context) ([]capability.VulkanGPU, error) {
		return []capability.VulkanGPU{{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}, Access: capability.VulkanGroupAccess}}, nil
	}
	if _, flags, err := engine.gpuFlags(context.Background(), "nvidia.com/gpu=0"); err != nil || !slices.Contains(flags, "--device=nvidia.com/gpu=0") {
		t.Fatalf("selected NVIDIA GPU: flags %v, err %v", flags, err)
	}
	if _, flags, err := engine.gpuFlags(context.Background(), "/dev/dri/renderD129"); err == nil || len(flags) != 0 {
		t.Fatalf("unavailable selected Vulkan GPU: flags %v, err %v", flags, err)
	}
}

func TestLaunchFailures(t *testing.T) {
	failure := errors.New("runtime failed")
	for _, stage := range []string{"info", "rootful", "pull", "create", "start", "cleanup"} {
		t.Run(stage, func(t *testing.T) {
			engine := testEngine(t)
			var calls []string
			engine.run = func(_ context.Context, args ...string) (string, error) {
				calls = append(calls, args[0])
				if args[0] == stage || stage == "cleanup" && (args[0] == "start" || args[0] == "rm") {
					return "", failure
				}
				if args[0] == "info" {
					if stage == "rootful" {
						return "false", nil
					}
					return "true", nil
				}
				return "", nil
			}
			workload, err := engine.Launch(context.Background(), testDigest)
			if err == nil {
				t.Fatal("expected launch failure")
			}
			if stage == "cleanup" && workload == nil {
				t.Fatal("lost container handle after cleanup failure")
			}
			if stage != "cleanup" && workload != nil {
				t.Fatal("unexpected workload after failure")
			}
			if stage == "create" || stage == "start" || stage == "cleanup" {
				if calls[len(calls)-1] != "rm" {
					t.Fatalf("no cleanup: %v", calls)
				}
			} else {
				for _, call := range calls {
					if call == "create" {
						t.Fatal("created container after failed preflight/pull")
					}
				}
			}
		})
	}
}

func TestRejectUnsafeReferencesBeforePodman(t *testing.T) {
	for _, image := range []string{"ubuntu", "docker.io/library/ubuntu:latest", "dir:/tmp/image", "--privileged", "docker://registry.example/job"} {
		t.Run(image, func(t *testing.T) {
			checker, err := allowlist.NewChecker([]allowlist.Entry{{Digest: testDigest, Image: image}})
			if err != nil {
				t.Fatal(err)
			}
			engine := New(checker)
			engine.run = func(context.Context, ...string) (string, error) {
				t.Fatal("called Podman for invalid reference")
				return "", nil
			}
			if _, err := engine.Launch(context.Background(), testDigest); err == nil {
				t.Fatal("accepted unsafe reference")
			}
		})
	}
	engine := testEngine(t)
	engine.run = func(context.Context, ...string) (string, error) {
		t.Fatal("called Podman for unapproved digest")
		return "", nil
	}
	if _, err := engine.Launch(context.Background(), "sha256:"+strings.Repeat("b", 64)); !errors.Is(err, allowlist.ErrNotAllowed) {
		t.Fatalf("error = %v", err)
	}
}

func TestWaitCancellationAndMalformedExitCleanUp(t *testing.T) {
	for _, output := range []string{"cancelled", "not-a-code", "256"} {
		t.Run(output, func(t *testing.T) {
			engine := testEngine(t)
			removed := false
			engine.run = func(ctx context.Context, args ...string) (string, error) {
				if args[0] == "wait" {
					if output == "cancelled" {
						return "", context.Canceled
					}
					return output, nil
				}
				if args[0] != "rm" || ctx.Err() != nil {
					t.Fatalf("invalid cleanup: %v, %v", args, ctx.Err())
				}
				removed = true
				return "", nil
			}
			workload := &Workload{engine: engine, name: "owned-container"}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := workload.Wait(ctx); err == nil || !removed {
				t.Fatalf("Wait error=%v, removed=%v", err, removed)
			}
		})
	}
}

func TestPodmanCommandUsesLocalModeAndPreservesCancellation(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = '--remote=false' ] || exit 99\ncase \"$2\" in\ninfo) echo true;;\nfail) echo failure-detail >&2; exit 125;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if output, err := runPodman(context.Background(), "info"); err != nil || strings.TrimSpace(output) != "true" {
		t.Fatalf("info=%q, %v", output, err)
	}
	if _, err := runPodman(context.Background(), "fail"); err == nil || !strings.Contains(err.Error(), "failure-detail") {
		t.Fatalf("error=%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runPodman(ctx, "info"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	var buffer limitedBuffer
	_, _ = io.Copy(&buffer, io.LimitReader(strings.NewReader(strings.Repeat("x", 32000)), 32000))
	if buffer.Len() != 16384 {
		t.Fatalf("diagnostic length=%d", buffer.Len())
	}
}

func TestOptionalContainerOutput(t *testing.T) {
	engine := testEngine(t)
	var output strings.Builder
	engine.Output = &output
	var calls [][]string
	engine.run = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, args)
		switch args[0] {
		case "info":
			return "true", nil
		case "wait":
			return "0", nil
		case "logs":
			return "I'm in a podman container!\n", nil
		}
		return "", nil
	}
	workload, err := engine.Launch(context.Background(), testDigest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := workload.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.String() != "I'm in a podman container!\n" {
		t.Fatalf("output = %q", output.String())
	}
	create := strings.Join(calls[2], " ")
	if !strings.Contains(create, "--log-driver=k8s-file") || !strings.Contains(create, "--log-opt=max-size=64kb") {
		t.Fatalf("unbounded logging: %s", create)
	}
	if calls[len(calls)-1][0] != "rm" {
		t.Fatal("logs prevented cleanup")
	}
}

func TestRemoveOrphansRemovesOnlyJobContainers(t *testing.T) {
	engine := testEngine(t)
	orphan := "compute-node-" + strings.Repeat("ab", 16)
	stopped := "compute-node-" + strings.Repeat("0f", 16)
	var calls [][]string
	engine.run = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, args)
		if args[0] == "ps" {
			// A provider container that only shares the prefix must survive.
			return orphan + "\ncompute-node-dashboard\n" + stopped + "\n", nil
		}
		return "", nil
	}
	removed, err := engine.RemoveOrphans(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(removed, []string{orphan, stopped}) {
		t.Fatalf("removed = %v", removed)
	}
	want := [][]string{
		{"ps", "--all", "--filter", "name=^compute-node-", "--format", "{{.Names}}"},
		{"rm", "--force", "--ignore", "--time=0", "--", orphan},
		{"rm", "--force", "--ignore", "--time=0", "--", stopped},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v", calls)
	}
}

func TestRemoveOrphansReportsFailures(t *testing.T) {
	engine := testEngine(t)
	engine.run = func(_ context.Context, args ...string) (string, error) {
		return "", errors.New("podman unavailable")
	}
	if _, err := engine.RemoveOrphans(context.Background()); err == nil {
		t.Fatal("RemoveOrphans succeeded without Podman")
	}

	first, second := "compute-node-"+strings.Repeat("1", 32), "compute-node-"+strings.Repeat("2", 32)
	engine.run = func(_ context.Context, args ...string) (string, error) {
		switch {
		case args[0] == "ps":
			return first + "\n" + second + "\n", nil
		case args[len(args)-1] == first:
			return "", errors.New("container is busy")
		}
		return "", nil
	}
	removed, err := engine.RemoveOrphans(context.Background())
	if err == nil || !strings.Contains(err.Error(), first) {
		t.Fatalf("err = %v, want the failed container named", err)
	}
	if !reflect.DeepEqual(removed, []string{second}) {
		t.Fatalf("removed = %v; one failure must not stop the sweep", removed)
	}
}
