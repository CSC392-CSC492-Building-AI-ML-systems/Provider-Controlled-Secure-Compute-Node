# Curated Ollama Inference Container

This directory contains the curated inference image for the provider node.
By default the image runs one inference job against one approved model and
exits; it can also run the Ollama HTTP API for development. The model is read
from a Podman volume.

The base image is Ollama `0.40.6`, pinned to its immutable multi-architecture
OCI digest. This prevents a later tag update from silently changing the
software that runs on a provider node.

## Status

| Area | State |
| --- | --- |
| Job runner (`jobrunner/`) | Unit-tested with `go test` against a fake Ollama server |
| Image build, provisioning, job and serve modes | Verified on Linux with rootless Podman and CPU inference |
| GPU inference | Verified on Intel Iris Xe using Vulkan and on NVIDIA GeForce RTX 2070 using direct device mounts and CDI with Podman 5.3.0 and crun 1.31. AMD Vulkan requires hardware verification. |
| Image distribution | Digest-pinned push and pull verified with a local TLS registry |
| Node-agent integration | Verified with a requester prompt and structured CPU, Intel GPU and NVIDIA CDI GPU results through the running node agent (see [the requester guide](../../docs/requester-jobs.md)) |

The first step on a Linux host with rootless Podman is to run
[`smoke-test.sh`](#smoke-test) and fix anything it reports. Podman on macOS
(`podman machine`) can run the CPU checks too.

## Approved model

The approved development model is **TinyLlama 1.1B**:

| Property | Value |
| --- | --- |
| Ollama identifier | `tinyllama:1.1b` |
| Format | GGUF, `Q4_0` quantization |
| Parameters | 1.1 billion |
| Context length | 2,048 tokens |
| Weight digest | `sha256:2af3b81862c6be03c769683af18efdadb2c33f60ff32ab6f83e42c043d6c7816` |
| Download size | 638 MB (637,699,456 bytes) |
| Disk space to reserve | 1 GB |
| Memory to reserve | 2 GB minimum, 4 GB recommended for CPU inference |
| License | Apache License 2.0 |

TinyLlama is a compact Llama-architecture model published by the TinyLlama
project. Its project license is Apache License 2.0:

- Project: <https://github.com/jzhang38/TinyLlama>
- License: <https://github.com/jzhang38/TinyLlama/blob/main/LICENSE>
- Ollama library entry: <https://ollama.com/library/tinyllama:1.1b>

The model is small enough for a CPU smoke test. It is a development model, not
the final production model. Replacing it requires editing
`approved-model.env`, rebuilding the image, and provisioning the new model.
That rebuild changes the image digest.

The model is stored in the named Podman volume `ollama-models`, not copied
into the image. The volume is mounted read-only while the service runs, so a
request cannot save a different model into it.

`approved-model.env` pins the model's entire manifest: every entry's role
(media type), digest and size, in order. At startup the job runner
(`ollama-job verify-model`) decodes the installed manifest as JSON, the same
way Ollama reads it, and requires its entries to match exactly. Duplicate or
unknown JSON keys are rejected, so no other parser can read the manifest
differently. It then hashes every referenced file (config, weights, prompt
template, system prompt and parameters) with SHA-256. It rejects a missing
model, an added, removed, reordered or reassigned layer, a size or digest
mismatch, and any additional model manifest, including a symlinked one.

## Current scope

The image has two modes, selected by the container command:

- **`job` (default)** runs one inference job and exits. The request is read
  from `/job/input/request.json` and the result is written to
  `/job/output/response.json`. Ollama listens only on the container's
  loopback interface, so the container needs no network. This is the mode the
  node agent uses. The request and response formats, limits and exit codes
  are defined in [JOB_CONTRACT.md](JOB_CONTRACT.md).
- **`serve`** runs the Ollama HTTP API on port `11434` until it is stopped.
  It is meant for local development and manual testing.

Both modes verify the provisioned TinyLlama manifest and blob digests before
starting Ollama. Job mode exposes only the verified model files to Ollama.
The rootless Podman smoke test checks startup through the HTTP API.

The image is designed to run the way the node agent runs workloads: as
UID/GID `65534:65534`, with a read-only root filesystem, all capabilities
dropped and no network. `HOME` points at `/tmp`, Ollama does not prune the
read-only model volume, and provisioning makes the model files readable by
that user.

GPU inference is opt-in: pass the GPU with a CDI device (see
[GPU inference](#gpu-inference)). Without one, Ollama runs on the CPU. The
model is not downloaded during `podman build`.

## Requirements

- Podman
- `curl`, for the host-side readiness check in `serve` mode
- Internet access while building the image and provisioning the model
- About 1 GB of free disk space and 2 GB of available memory

Podman on macOS runs containers inside a Linux virtual machine. This image can
be built and CPU-tested there, but GPU passthrough must be tested on the target
Linux provider node.

## Build

Run from the repository root:

```sh
podman build \
  --tag localhost/provider-node-ollama:0.3.0 \
  --file containers/ollama/Containerfile \
  containers/ollama
```

The build compiles the job runner in `jobrunner/` with a digest-pinned Go
image, then copies the static binary into the Ollama image.

## Provision the approved model

The provisioning command accepts no model name. It always installs the model
pinned in the image and writes the pinned manifest after the download. The
provisioning container checks every pinned digest and runs with all Linux
capabilities dropped and `no-new-privileges`. Job mode builds its temporary
model store from that manifest and those verified blobs.

```sh
containers/ollama/provision-model.sh
```

This creates the `ollama-models` volume if needed and downloads about 638 MB.
If the pinned model is already present, the command reuses its files,
prepares the index directory and makes the files readable by the inference
user. If a different or modified model is present, it stops without
downloading anything. If
a new download fails partway or fails verification, its files are removed so
the next provisioning run can try again.

## Run one inference job

Create a job directory. The container user must be able to read the request
and write to the output directory:

```sh
job=$(mktemp -d)
mkdir "$job/input" "$job/output"
printf '%s\n' '{"prompt": "Explain what a GPU is in one sentence."}' \
  > "$job/input/request.json"
chmod 0755 "$job" "$job/input"
chmod 0644 "$job/input/request.json"
chmod 0777 "$job/output"
```

Run the job with the same restrictions the node agent uses:

```sh
podman run --rm \
  --user 65534:65534 \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  --network none \
  --read-only \
  --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777 \
  --memory 2g \
  --pids-limit 128 \
  --volume ollama-models:/models:ro,Z \
  --volume "$job/input:/job/input:ro,Z" \
  --volume "$job/output:/job/output:rw,Z" \
  localhost/provider-node-ollama:0.3.0
echo "exit code: $?"
cat "$job/output/response.json"
```

The exit code and `response.json` report the outcome; see
[JOB_CONTRACT.md](JOB_CONTRACT.md). Delete the job directory afterward, since
it contains the prompt and the response:

```sh
rm -rf "$job"
```

## Run the API server (development)

```sh
podman run --rm \
  --name provider-node-ollama \
  --user 65534:65534 \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  --read-only \
  --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777 \
  --publish 127.0.0.1:11434:11434 \
  --volume ollama-models:/models:ro,Z \
  localhost/provider-node-ollama:0.3.0 serve
```

Binding to `127.0.0.1` prevents the API from being exposed on every host
network interface. The read-only model mount prevents the running container
from installing another model.

The container exits before serving requests when the approved model is missing
or does not match the pinned digest.

### Verify readiness

In another terminal:

```sh
curl --fail --silent --show-error \
  http://127.0.0.1:11434/api/tags
```

The response should contain `tinyllama:1.1b` and no other model.

### Stop

Press `Ctrl+C` in the terminal running the container, or run:

```sh
podman stop provider-node-ollama
```

The entrypoint uses `exec`, so Ollama receives the stop signal directly and
can shut down cleanly. The model remains in the `ollama-models` volume for the
next run.

## GPU inference

Use `-job-require-gpu` with `-job-gpu-device` to select one GPU. Use an
NVIDIA CDI device such as `nvidia.com/gpu=0`, or select the AMD or Intel DRM
render node, such as `/dev/dri/renderD128`. An AMD or Intel render node enables
Vulkan in the pinned Ollama image, which includes the runtime and Mesa drivers.
The agent passes only the selected device to the container.

### AMD and Intel host setup

1. Install the Linux GPU driver, Mesa Vulkan drivers, and `vulkan-tools`.
   On Ubuntu, the userspace packages are `mesa-vulkan-drivers` and
   `vulkan-tools`. Run `vulkaninfo --summary` as the provider account and
   check that it lists the physical AMD or Intel GPU.
2. Give the provider account read/write access to the accelerator's
   `/dev/dri/renderD*` device. The default rootless path uses the `crun`
   runtime and retains the provider's supplemental groups. Add the provider
   account to the device's group (typically `render`) and restart its login
   or systemd user session so the agent inherits that group.
3. Start the requester listener as described in the
   [requester guide](../../docs/requester-jobs.md) with `-job-require-gpu` and the
   device argument, for example `-job-gpu-device /dev/dri/renderD128`.
   On hosts that grant the provider access through a per-user device ACL, add
   `-job-vulkan-use-provider-uid`. This opt-in maps the provider UID/GID to
   container UID/GID 65534 for Vulkan jobs. Use a dedicated low-privilege
   provider account when enabling it. Podman's other isolation flags still
   apply. The dashboard's GPU readiness probe checks the render-node access
   prerequisites for the configured mode.

   The flag only applies when no better access exists. A render node that is
   world-accessible, or that grants the provider's supplemental groups under
   `crun`, keeps using that path and the UID mapping is not applied.

The selected GPU must support the Vulkan backend and have enough memory for
full model offload. Integrated GPUs use shared memory. The capacity reported
by host Vulkan can exceed the memory available to a job.

### NVIDIA host setup

1. Install the NVIDIA driver and confirm `nvidia-smi` works on the host.
2. For CDI mode, install the NVIDIA Container Toolkit by following NVIDIA's instructions
   for adding its apt repository, then:

   ```sh
   sudo apt-get install -y nvidia-container-toolkit
   ```

3. Generate the CDI specification and list the devices it defines:

   ```sh
   sudo nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml
   nvidia-ctk cdi list
   ```

   The list should include `nvidia.com/gpu=0` and `nvidia.com/gpu=all`.
   Regenerate the file after every driver upgrade.

Podman supports CDI starting with version 4.1 and reads `/etc/cdi`
automatically. Compatibility with newer CDI spec fields depends on the Podman
version: Podman 4.9.3 rejected `additionalGids` in NVIDIA Container Toolkit
1.20.2's v0.7 spec, while Podman 5.3.0 accepted it. Podman 5.3.0 emits OCI
spec 1.2.0; crun 1.14.1 did not recognize that version, while crun 1.31 worked.
If an older crun remains at `/usr/bin/crun`, select the newer one with
`[engine.runtimes]` and `crun = ["/usr/local/bin/crun"]` in `containers.conf`.
On Ubuntu 24.04, a Podman installed outside `/usr/bin` also needs an AppArmor
profile that allows user namespaces; without one, rootless commands can fail
with `failed to reexec: Permission denied`.
No change to the container's capabilities or privileges is needed. The
direct-device smoke-test mode below does not use or modify the CDI
specification.

### Run an image directly with NVIDIA CDI

Pass only the GPU the job is assigned, and set `OLLAMA_JOB_REQUIRE_GPU=1` so
the job fails with exit code 32 (`gpu_unavailable`) instead of quietly
running on the CPU:

```sh
podman run --rm \
  --device nvidia.com/gpu=0 \
  --env OLLAMA_JOB_REQUIRE_GPU=1 \
  ...the other options from "Run one inference job"... \
  localhost/provider-node-ollama:0.3.0
```

Without `OLLAMA_JOB_REQUIRE_GPU`, the job still reports where it ran in the
`processor` field of `response.json`: `gpu`, `cpu`, `partial` or `unknown`.

To run the NVIDIA image smoke test:

```sh
SMOKE_GPU=1 containers/ollama/smoke-test.sh
```

For rootless Podman installations that cannot use the generated NVIDIA CDI
specification, the smoke test also supports direct device and driver-library
mounts. This mode does not modify system CDI files or require `sudo`:

```sh
SMOKE_GPU=1 SMOKE_GPU_MODE=nvidia-direct \
  SMOKE_CGROUPNS=host containers/ollama/smoke-test.sh
```

`SMOKE_GPU_INDEX` selects the `/dev/nvidia*` device (default `0`). Direct mode
uses the host linker cache to locate NVIDIA libraries and mounts them
read-only. `SMOKE_CGROUPNS=host` is a workaround for hosts where rootless
`nomap` containers cannot create a private cgroup namespace; it shares the
host cgroup namespace and weakens that isolation boundary. Leave
`SMOKE_CGROUPNS` unset when the private namespace works.

### Troubleshooting

| Symptom | Likely cause and fix |
| --- | --- |
| `unresolvable CDI devices nvidia.com/gpu=0` | The CDI spec is missing or stale. Rerun `nvidia-ctk cdi generate` and check `nvidia-ctk cdi list`. |
| `processor` is `cpu`, or exit code 32 | Check the container logs for GPU discovery and verify access as the provider user. Use `nvidia-smi` for NVIDIA or `vulkaninfo --summary` for AMD and Intel. |
| Permission denied on a Vulkan render node | Check the provider session's render group and Podman's OCI runtime. For a per-user ACL, use the provider UID flag above. |
| `processor` is `partial` | The model did not fit in free GPU memory. Check other processes in `nvidia-smi`. |
| `nvidia-smi` fails on the host after an update | The driver and kernel module versions differ. Reboot, then regenerate the CDI spec. |
| Permission denied on `/dev/nvidia*` | The device nodes must be readable and writable by all users (mode `0666`), which is the driver's default. |

## Smoke test

On a Linux host with rootless Podman, `curl` and `jq`, run from the
repository root:

```sh
containers/ollama/smoke-test.sh
```

It builds the image, provisions the model, and then checks both modes using
the node agent's container restrictions:

- `serve` mode answers its HTTP readiness probe, `/api/tags` lists only
  `tinyllama:1.1b`, `/api/generate` returns text, and `podman stop` shuts
  Ollama down without a forced kill;
- `job` mode completes a valid request with a nonempty response, and rejects a
  malformed request and a request that tries to choose a model.

It removes its containers and job files and exits nonzero on the first failed
check. Set `SKIP_BUILD=1` to test an image you have already built.

## Provider smoke test

Run this from the repository root on a test provider with Go 1.23.4 or
later, rootless Podman, OpenSSL, and `jq`. The test takes a pinned reference
from a TLS registry trusted by Podman. It pulls the image, provisions or
verifies the `ollama-models` volume, starts a temporary node agent on loopback,
and submits a real prompt with `job-request`. It prints the matching accepted
and completed events after checking for CPU inference, nonempty output, and
generated tokens from `tinyllama:1.1b`. Set `SMOKE_GPU=1` to require full GPU
inference. Set `SMOKE_GPU_DEVICE` to the selected device. It defaults to
`nvidia.com/gpu=0`. Set `SMOKE_VULKAN_USE_PROVIDER_UID=1` to use a DRM node
accessible through a per-user ACL. The model volume stays available for
later runs. Run on a test provider because provisioning uses the node agent's
shared `ollama-models` volume.

```sh
containers/ollama/provider-smoke-test.sh 'REGISTRY/REPOSITORY@sha256:DIGEST'
SMOKE_GPU=1 SMOKE_GPU_DEVICE=/dev/dri/renderD128 SMOKE_VULKAN_USE_PROVIDER_UID=1 \
  containers/ollama/provider-smoke-test.sh 'REGISTRY/REPOSITORY@sha256:DIGEST'
```

For an isolated test without a registry account, the following Bash session
builds the image and publishes it to a temporary loopback TLS registry. It
also requires `curl`. The registry and its certificate are removed on exit.

```bash
(
  set -euo pipefail
  work=$(mktemp -d)
  registry=
  cleanup() {
    if [[ -n $registry ]]; then
      podman --remote=false rm --force --ignore --volumes "$registry" >/dev/null
    fi
    rm -rf -- "$work"
  }
  trap cleanup EXIT
  openssl req -x509 -nodes -newkey rsa:2048 -days 1 -subj /CN=127.0.0.1 \
    -addext subjectAltName=IP:127.0.0.1 -keyout "$work/key.pem" -out "$work/cert.pem"
  registry=$(podman --remote=false run --detach --rm --publish 127.0.0.1::5000 \
    --volume "$work:/certs:ro,Z" \
    --env REGISTRY_HTTP_TLS_CERTIFICATE=/certs/cert.pem \
    --env REGISTRY_HTTP_TLS_KEY=/certs/key.pem docker.io/library/registry:2)
  address=$(podman --remote=false port "$registry" 5000/tcp)
  curl --fail --silent --show-error --retry 5 --retry-connrefused \
    --cacert "$work/cert.pem" "https://$address/v2/" >/dev/null

  image=localhost/provider-node-ollama:provider-smoke
  podman --remote=false build --tag "$image" --file containers/ollama/Containerfile containers/ollama
  repository="$address/test/provider-node-ollama"
  export SSL_CERT_FILE="$work/cert.pem"
  podman --remote=false push --tls-verify=true --digestfile "$work/digest" "$image" "docker://$repository:smoke"
  containers/ollama/provider-smoke-test.sh "$repository@$(cat "$work/digest")"
)
```

## Publish and allowlist the image

Provider nodes only run images listed by digest in their allowlist, and the
node agent pulls them from a registry with TLS verification. A local
`localhost/...` build cannot be used by the node agent.

The suggested registry is the GitHub Container Registry (`ghcr.io`) under the
project's GitHub organization. Log in with a personal access token that has
the `write:packages` scope:

```sh
podman login ghcr.io
```

Then publish from a clean checkout:

```sh
containers/ollama/publish-image.sh \
  ghcr.io/csc392-csc492-building-ai-ml-systems/provider-node-ollama
```

The script:

1. refuses to run if `containers/ollama` has uncommitted changes, so every
   published digest corresponds to a commit (recorded in the
   `org.opencontainers.image.revision` label);
2. builds for `linux/amd64` (set `PLATFORMS=linux/amd64,linux/arm64` for
   both; building for another architecture than the host's needs
   `qemu-user-static`);
3. fixes file timestamps to the commit time, so rebuilding the same commit
   produces the same layers;
4. tags the image with the version from the Containerfile's
   `org.opencontainers.image.version` label and refuses to replace an
   existing version when `skopeo` is installed;
5. pushes the image and prints its digest and the allowlist entry:

   ```json
   {"digest": "sha256:<64 hex characters>", "image": "ghcr.io/csc392-csc492-building-ai-ml-systems/provider-node-ollama"}
   ```

Add that entry to the `images` array of the provider's allowlist file. New
GitHub packages are private: either make the package public or log in on each
provider node with a read-only token.

### Updating the image

A digest is a hash of the image's content, so any change (a script, the
approved model, the base image) gives a new digest. Nodes keep refusing the
new image until a provider allowlists it. To release a change:

1. Commit the change and bump `org.opencontainers.image.version` in the
   Containerfile.
2. Run the smoke test against the new build.
3. Run `publish-image.sh` and add the printed entry to each provider's
   allowlist.
4. Remove the old digest from the allowlist once no leases use it.

## Develop the job runner

The job runner is a small Go program with no dependencies outside the
standard library. Its tests use a fake Ollama server, so they run without
Podman or a model:

```sh
cd containers/ollama/jobrunner
go test ./...
```
