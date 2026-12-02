# Provider-Selected GPU Access

## Summary

The provider selects one GPU for requester inference. Podman receives that
exact device, such as `nvidia.com/gpu=0` for NVIDIA CDI or
`/dev/dri/renderD128` for AMD and Intel Vulkan.

The broad selector `nvidia.com/gpu=all` is rejected.

## Configuration

For requester-facing Ollama jobs, configure both flags:

```sh
node-agent -serve \
  -job-listen 127.0.0.1:8081 \
  -job-ollama-digest sha256:<approved-digest> \
  -job-require-gpu \
  -job-gpu-device nvidia.com/gpu=0
```

`-job-gpu-device` accepts one NVIDIA CDI selector or one AMD/Intel DRM render
node. The provider sets this policy. It is carried internally with the inference
request and is excluded from the JSON file mounted into the container.

If GPU inference is not required, no GPU device flag is added to the
container, even if an internal request happens to contain a device value.

## Validation and isolation

Use `nvidia.com/gpu=<device-id>` for CDI or `/dev/dri/renderD<number>`
for Vulkan. Validation rejects:

- an empty device when GPU inference is required;
- `nvidia.com/gpu=all`;
- multiple selectors;
- unsupported selectors and device paths;
- whitespace, path traversal, and option-injection characters.

Validation occurs before CDI detection and before any Podman command runs.
An NVIDIA workload receives:

```text
--device=nvidia.com/gpu=<selected-device>
--env=OLLAMA_JOB_REQUIRE_GPU=1
```

A Vulkan workload receives the selected render node and uses the GPU access
mode documented in [GPU inference](../containers/ollama/README.md#gpu-inference).

For automatic coordinator registration, NVIDIA CDI selectors for a full GPU
can use its index (including older aliases such as `gpu0`) or GPU UUID.
For a custom selector or MIG instance, supply the instance's capability values
using the node agent's manual coordinator flags.

## Files modified

- `cmd/node-agent/job_push.go` — adds and validates `-job-gpu-device`, then
  passes the provider policy into the requester handler.
- `internal/jobpush/server.go` — attaches the provider-selected device to the
  internal inference request; requester JSON cannot set it.
- `internal/lease/types.go` — adds internal-only `GPUDevice` metadata.
- `internal/containerengine/engine.go` — validates the selected CDI device and
  passes only that device to Podman.
- `containers/ollama/smoke-test.sh` — uses a configurable single CDI device
  through `SMOKE_GPU_DEVICE`, defaulting to `nvidia.com/gpu=0`.
- `docs/requester-jobs.md` — documents the provider GPU flags.
- `internal/containerengine/engine_test.go` — tests selected-device
  propagation, CPU-job isolation, invalid selectors, CDI ordering, and request
  file privacy.
- `internal/jobpush/server_test.go` — verifies selected-device propagation
  through the requester API.
- `cmd/node-agent/job_push_test.go` — tests command-line policy validation and
  invalid-device edge cases.

## Verification

The following checks pass:

```sh
go test ./...
git diff --check
```
