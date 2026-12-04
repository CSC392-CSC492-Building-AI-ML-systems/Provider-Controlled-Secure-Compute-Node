# Project Test Runbook

## Dependencies to Install or Download First (Ubuntu)

Run package installation on Ubuntu as a regular user with `sudo` access:

```bash
sudo apt update
sudo apt install -y podman uidmap slirp4netns fuse-overlayfs \
  build-essential curl openssl jq ca-certificates
```

Use the test account without `sudo` for all Podman and `node-agent` commands.
The account needs subordinate UID/GID ranges in `/etc/subuid` and `/etc/subgid`,
and rootless Podman must work:

```bash
podman --remote=false info --format '{{.Host.Security.Rootless}}'
```

Expected: `true`. If it prints `false` or errors, fix rootless Podman setup
before testing; do not run `node-agent` with `sudo`.

The project requires Go 1.23.4 or newer and Node.js 20 with npm. Check versions:

```bash
go version
node --version
npm --version
```

Ubuntu's repository versions may be older than the project requires. If Go is
missing or older than 1.23.4, download the matching Linux archive from
[go.dev/dl](https://go.dev/dl/) and follow its installation instructions. If
Node is missing or older than 20, install Node 20 from the official Node.js
distribution or use nvm; nvm is optional, not a project dependency. Do not
assume Ubuntu's default `golang-go`, `nodejs`, and `npm` packages meet these
version requirements.

If using nvm in a new shell, load it and select Node 20:

```bash
source ~/.nvm/nvm.sh
nvm install 20
nvm use 20
```

Optional GPU inference test:

- A configured NVIDIA GPU and NVIDIA CDI device access.
- A digest-pinned Ollama image in a TLS-trusted registry.
- `jq`, OpenSSL, and curl (installed above).

Tailscale is optional; without it, the dashboard's `overlay_network` probe
warns that the Tailscale CLI is not installed.

On the current Ubuntu 24.04 test PC, Go 1.27.3, Node 20.20.2/npm 10.8.2, and
rootless Podman are available. Node is installed at:
`$HOME/.local/lib/node-v20.20.2-linux-x64/bin`.

## Get the Intended Project Revision onto the PC

The Ubuntu test PC has no Git. Form your local machine, pull the repo and zip it up to scp it into the lab machine.
Once ssh'd into the lab machine, unzip and cd into the repo there.

On the your local machine:
```bash
git clone https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node [repo name]
# Zip up [repo name] for scp
scp [zip file] [user]@dh3037pc03.utm.utoronto.ca:~
```

On the lab machine after ssh-ing:
```bash
unzip [zip file]
cd [repo]
```

For the x86_64 Node 20.20.2 installation used on this PC, add its `bin`
directory to `PATH`. If you install another version or
architecture, adjust the path accordingly.

On the PC, from the project root (adjust if you used a different target):

```bash
export PATH="/usr/local/go/bin:$HOME/.local/lib/node-v20.20.2-linux-x64/bin:$PATH"
export GOCACHE="$HOME/.cache/compute-node-go-cache"
mkdir -p "$GOCACHE"
cd ~/verify
```

Confirm the prerequisites:

```bash
go version
node --version
npm --version
podman --remote=false info --format '{{.Host.Security.Rootless}}'
```

## Step 1: Automated Checks

From the project root:

```bash
go vet ./... && go test -count=1 ./...
go test -race ./internal/containerengine ./internal/lease ./internal/jobpush ./cmd/node-agent
(cd web && npm ci && npm run lint && npm run build)
```

**Pass criteria:** vet, all Go tests, race tests, web lint, and web build
complete without errors. `npm ci` installs the web packages; it does not
install Node. The web build creates `web/dist`, used by the live dashboard.

## Step 2: Local Demos

These exercise provider controls/dashboard API, policy rejection, and a real
rootless Podman container. On this copy the shell scripts have CRLF line endings
and are not executable, so run them through Bash without modifying the
repository:

```bash
(cd scripts && tr -d '\r' < demo-single-machine.sh | bash -s)
(cd scripts && tr -d '\r' < smoke-podman.sh | bash -s)
```

**Expected:** the control/dashboard demo prints `PASS` lines; the Podman smoke
prints `Hello Podman World` and an outcome of `completed`, then prints `PASS`.

## Step 3: Live Requester and Dashboard Walkthrough

To test the node-agent, use three terminals. Keep the generated job token private. Terminals A and C
must be on the PC and use the same token. This is an example of running using an example image quay.io/podman/hello. For arbitrary job tests, see the [Ollama README](containers/ollama/README.md). It runs through how to upload an image and to get it into the allowlist.

### Terminal A: Start the provider

Run from the project root:

```bash
mkdir -p "$HOME/provider-jobs"
go build -o "$HOME/provider-jobs/" ./cmd/node-agent ./cmd/job-request ./cmd/gpu-ctl
podman pull quay.io/podman/hello:latest
reference=$(podman image inspect quay.io/podman/hello:latest --format '{{index .RepoDigests 0}}')
digest=${reference##*@}
printf '{"images":[{"digest":"%s","image":"quay.io/podman/hello"}]}\n' "$digest" > "$HOME/provider-jobs/job-allowlist.json"
umask 077
openssl rand -hex 32 > "$HOME/provider-jobs/job-token"
export NODE_JOB_TOKEN="$(cat "$HOME/provider-jobs/job-token")"
"$HOME/provider-jobs/node-agent" -serve -allowlist "$HOME/provider-jobs/job-allowlist.json" \
  -dashboard 127.0.0.1:8080 -web web/dist -job-listen 127.0.0.1:8081
```

Ports 8080 and 8081 must be free. If Terminal A fails to start, check for an
existing `node-agent` with `pgrep -u "$USER" -af node-agent` and stop it first.

Leave Terminal A running.

### Terminal B: Tunnel the dashboard from the local machine

```bash
ssh -N -L 8080:127.0.0.1:8080 "$USER"@dh3037pc03.utm.utoronto.ca
```

Open [http://127.0.0.1:8080](http://127.0.0.1:8080) in the browser.

### Terminal C: Submit jobs and exercise controls

Run each check below in order in the same Terminal C on the PC, from the
project root. The first commands set the token and digest used by later checks:

```bash
export NODE_JOB_TOKEN="$(cat "$HOME/provider-jobs/job-token")"
reference=$(podman image inspect quay.io/podman/hello:latest --format '{{index .RepoDigests 0}}')
digest=${reference##*@}
```

#### Check node state and approved image

```bash
$HOME/provider-jobs/gpu-ctl status
$HOME/provider-jobs/gpu-ctl images
```

Confirm the node is idle and `quay.io/podman/hello` appears in the approved
image list.

#### Submit an approved image

```bash
$HOME/provider-jobs/job-request -url http://127.0.0.1:8081 -digest "$digest" -seconds 60
```

Expect an `accepted` event followed by a `completed` result.

#### Confirm an unapproved digest is rejected

```bash
$HOME/provider-jobs/job-request -url http://127.0.0.1:8081 \
  -digest "sha256:$(printf 'f%.0s' {1..64})"
```

Expect a rejection with reason `digest_not_allowed`. The requester exits
nonzero for a rejected job; that is expected for this check.

#### Confirm drain refuses new jobs, then resume

```bash
$HOME/provider-jobs/gpu-ctl drain
$HOME/provider-jobs/job-request -url http://127.0.0.1:8081 -digest "$digest" -seconds 60
$HOME/provider-jobs/gpu-ctl resume
```

Expect the job submitted during drain to be rejected with reason `draining`.
Resume should return the node to idle and allow new jobs.

#### Confirm reclaim while idle

```bash
$HOME/provider-jobs/gpu-ctl reclaim
```

Expect a message that there is no active workload to reclaim.

#### Check dashboard status and probes

```bash
curl -s http://127.0.0.1:8080/api/status
curl -s -X POST http://127.0.0.1:8080/api/probes/run
```

The probe matrix should show eight passes and a warning for `overlay_network`
if Tailscale is not installed. The dashboard in the browser should show the
node status.

When finished, stop `node-agent` with Ctrl-C in Terminal A, stop the SSH tunnel
with Ctrl-C in Terminal B, then remove the temporary token:

```bash
rm -f $HOME/provider-jobs/job-token
```

## Step 4: Optional GPU Inference

This is a separate, resource-intensive test. It needs a digest-pinned Ollama
image in a TLS-trusted registry and a configured GPU. The helper builds the image,
serves it from a temporary TLS registry on loopback, and runs the GPU test
against that digest:

```bash
containers/ollama/gpu-smoke-test.sh
```

To test an image from your own registry instead, run
`SMOKE_GPU=1 containers/ollama/provider-smoke-test.sh 'REGISTRY/REPOSITORY@sha256:DIGEST'`.

See [the Ollama README](containers/ollama/README.md#provider-smoke-test)
for the local TLS registry workflow to build and publish a temporary test
image.

**Expected:** the job completes and the result reports `"processor":"gpu"`.
Do not count GPU capability discovery or the Podman hello smoke as a completed
GPU inference test; they are different checks.

For additional Ollama-specific tests, see the
[Ollama README](containers/ollama/README.md). It documents the
image smoke test (including NVIDIA CDI and direct-device modes), model and
inference checks, and provider smoke tests.

## Step 5: Failure Drill (Isolated Test Host Only)

Do not run `pkill catatonit` on a shared PC; it can affect unrelated
workloads. Only perform the failure drill in an isolated test VM/host, identify
the specific process first, and stop only that PID. Then rerun the local demo
and confirm it still passes.

On the current shared test host, inspection found Catatonit processes owned by
multiple users, including another user's process. Step 5 was not run here, and
no processes were stopped. Do not run the drill on this host; use a dedicated
isolated test machine.

## Results from the Test Session on 2026-12-03

**Passed:** Go vet/full tests, Go race tests, web install/lint/build, local
control/dashboard demo, rootless Podman hello smoke, and live requester/
dashboard API checks (eight probe passes plus the expected Tailscale warning).

**Not run:** actual Ollama GPU inference and the failure drill. The dashboard
API was checked over HTTP; an interactive browser/tunnel walkthrough was not
performed.
