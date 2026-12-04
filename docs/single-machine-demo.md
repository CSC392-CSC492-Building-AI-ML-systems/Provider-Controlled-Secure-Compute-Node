# Single-machine demonstration

Runbook for showing the provider node lifecycle on one machine before the
software submission. It matches the README deliverable: the node accepts a
lease, runs an allowlisted container, reports completion, and drains cleanly.
Registration and heartbeats are included when a Project 7b coordinator is
reachable; otherwise the local control path still covers lease → execute →
drain → reclaim.

For API-only dashboard checks without a container, see
[Live dashboard testing](dashboard-live-testing.md). For rootless Podman host
prerequisites, see [Podman execution](podman-execution.md).

## What this demo proves

| Step | Local-only | With coordinator |
| --- | --- | --- |
| Capability discovery at startup | yes | yes |
| Register with the federation | — | yes (`-config` / `-coordinator`) |
| Heartbeat while serving | — | yes |
| Accept a lease (allowlisted digest) | `gpu-ctl run`, stdin offer, or requester push (`-job-listen`) | same; remote offer polling is out of scope for this demo ([way-forward](way-forward.md)) |
| Execute in rootless Podman | yes (Linux) | yes (Linux) |
| Report completion (local JSON / result) | yes | local path today; remote `LeaseReporter` wiring for polled leases is next |
| Drain / resume / reclaim | `gpu-ctl` or dashboard | same (local enforcement) |
| Live dashboard on loopback | `-dashboard` | same |

## Prerequisites

1. Go 1.23+ and (for the UI) Node.js with `npm`.
2. For the container path: Linux with **rootless** Podman (see
   [host prerequisites](podman-execution.md#host-prerequisites)). macOS can run
   the control/dashboard half; Podman execution needs Linux (or a Linux VM).
3. Repository checkout at the commit you want to demo.

## Automated helper

From the repository root:

```sh
./scripts/demo-single-machine.sh           # control + dashboard smoke (no GPU)
./scripts/demo-single-machine.sh --podman  # also runs scripts/smoke-podman.sh
./scripts/demo-single-machine.sh --help
```

The default mode builds `node-agent`, `gpu-ctl` and `job-request`, starts
`node-agent -serve` with a temporary allowlist, the live dashboard on
`127.0.0.1:18080` and the requester API on `127.0.0.1:18081`, exercises status /
drain / resume / reclaim through both `gpu-ctl` and HTTP, submits a requester
job with an unapproved digest and expects the provider to reject it, then stops
the agent. `--podman` adds the
existing rootless hello-container smoke (Linux only).

## Manual walkthrough (recommended for graders)

### A. Build

```sh
go build -o /tmp/node-agent ./cmd/node-agent
go build -o /tmp/gpu-ctl ./cmd/gpu-ctl
cd web && npm ci && npm run build && cd ..
```

### B. Local lease → execute → complete (no long-running agent)

Fastest proof that allowlist + Podman + result reporting work. On Linux:

```sh
./scripts/smoke-podman.sh
```

Expect `PASS` and an `"outcome":"completed"` event. That script pulls
`quay.io/podman/hello`, builds a one-shot allowlist, and runs
`node-agent` on a single stdin offer.

Equivalent one-liner shape (after you have `allowlist.json` + `offer.json`):

```sh
/tmp/node-agent -show-output -allowlist /path/to/allowlist.json < /path/to/offer.json
```

### C. Long-running agent: controls, drain, reclaim, dashboard

1. Prepare an allowlist. For a quick demo, reuse the digest from
   `smoke-podman.sh`, or copy [examples/allowlist.json](../examples/allowlist.json)
   and replace the placeholder with your approved inference image
   (`containers/ollama/publish-image.sh` when you have a registry digest).

2. Start the agent (local-only — no coordinator URL):

   ```sh
   /tmp/node-agent -serve -allowlist /path/to/allowlist.json \
     -dashboard 127.0.0.1:8080 -web web/dist
   ```

3. In a second terminal:

   ```sh
   /tmp/gpu-ctl status
   /tmp/gpu-ctl images
   /tmp/gpu-ctl run -for 2m 1          # Linux + pullable digest; creates lease local-…
   /tmp/gpu-ctl status                # expect running / busy
   /tmp/gpu-ctl drain                 # refuses new work; current job may finish
   /tmp/gpu-ctl resume
   /tmp/gpu-ctl reclaim               # stop active job immediately if still running
   ```

4. Open `http://127.0.0.1:8080`. Status should match `gpu-ctl status`. Use
   Drain / Reclaim in the UI and confirm state changes. Run the probe matrix.

5. HTTP checks (same as the live dashboard guide):

   ```sh
   curl -s http://127.0.0.1:8080/api/status
   curl -s -X POST http://127.0.0.1:8080/api/control/drain \
     -H 'content-type: application/json' -d '{}'
   curl -s -X POST http://127.0.0.1:8080/api/control/reclaim \
     -H 'content-type: application/json' -d '{}'
   ```

### D. Optional: register and heartbeat with Project 7b

When a coordinator is up (example URL `http://127.0.0.1:8000`):

1. Copy [examples/node-config.json](../examples/node-config.json), set
   `coordinator_url`, `provider_id`, `accepted_tiers`, `allowlist`, and
   `cpu_only` if the machine has no GPU.
2. Export `NODE_API_KEY` if the coordinator requires it.
3. Start serve with that config (see [Provider guide — federation](provider-guide.md#7-federation-registration-and-heartbeat)).
4. Confirm registration succeeds in the agent log and that `gpu-ctl status`
   shows a coordinator status. Heartbeats continue while the process runs.

Coordinator **offer polling** is out of scope for this demo. Registration is
optional and does not change how jobs run. For the job path, use requester
push ([requester guide](requester-jobs.md)) or `gpu-ctl run`, and see
[way-forward.md](way-forward.md) for the remaining poll and report work.

### E. Optional: curated Ollama inference image

When you have published a digest-pinned image from `containers/ollama/`:

1. Put that digest in the allowlist.
2. Prefer `gpu-ctl run` or a stdin offer that matches the
   [job contract](../containers/ollama/JOB_CONTRACT.md).
3. Follow [containers/ollama/README.md](../containers/ollama/README.md) for
   model volume provisioning. Until that image is published, the hello-image
   smoke above is the supported container proof on a fresh machine.

## Pass criteria (submission checklist)

| Check | Evidence |
| --- | --- |
| Allowlisted execution | `smoke-podman.sh` PASS or `gpu-ctl run` → completed/reclaimed |
| Drain | `gpu-ctl drain` or UI; new offers / `run` rejected until `resume` |
| Reclaim | Active job stopped; state returns toward idle after reclaim |
| Dashboard (optional but recommended) | `http://127.0.0.1:8080` mirrors `gpu-ctl status` |
| Registration / heartbeat (if coordinator available) | Startup register OK; heartbeats in logs / coordinator UI |
| Non-loopback dashboard refused | `-dashboard 0.0.0.0:8080` fails at startup |

## Related docs

| Topic | Doc |
| --- | --- |
| Provider bring-up | [provider-guide.md](provider-guide.md) |
| Drain / reclaim / socket | [provider-controls.md](provider-controls.md) |
| Live dashboard API smoke | [dashboard-live-testing.md](dashboard-live-testing.md) |
| Failure drills | [failure-cases.md](failure-cases.md) |
| Remaining federation gaps | [way-forward.md](way-forward.md) |
