# Provider-Controlled Secure Compute Node

A hardened Linux compute node that lets an organization safely contribute GPUs to a federated GPU commons, while keeping full control over its own machines.

## Table of Contents

- [Background](#background)
- [Description](#description)
- [Relationship to Project 7b (Coordinator)](#relationship-to-project-7b-coordinator)
- [Node Lifecycle](#node-lifecycle)
- [Scope (MVP)](#scope-mvp)
- [Outcome](#outcome)
- [Deliverables](#deliverables)

## Background

The biggest challenge in building a federated GPU commons is **trust**. Organizations will only share GPUs if they:

- retain control over their machines,
- avoid exposing internal systems, and
- can reclaim resources at any time.

This project builds the **secure provider node** that will allow a machine to safely participate in the federation. [Project 7b (Group 16)](#relationship-to-project-7b-coordinator) builds the **coordinator** that manages these nodes.

## Description

Students build a hardened Linux compute node using technologies such as **rootless Podman**, **Tailscale/Headscale**, and **Ollama/llama.cpp**. The node should:

1. **Register** with the federation and report capabilities (GPU, VRAM, drivers, runtimes).
2. **Run only allowlisted, digest-pinned** container workloads.
3. **Communicate** with the coordinator through heartbeat and lease protocols.
4. **Support provider-controlled** accept/reject, drain, and reclaim operations.
5. **Protect the host** through container isolation and private networking.

## Relationship to Project 7b (Coordinator)

This repository is the **node (provider) side** of the federation. **Project 7b (Group 16)** builds the **coordinator**, the central service that schedules work across all registered nodes. The two projects meet at the registration, heartbeat, and lease protocols.

### What the coordinator does

| Responsibility | Description |
| --- | --- |
| **Node registry** | Accepts node registrations and stores each node's reported capabilities (GPU model, VRAM, drivers, runtimes). |
| **Health tracking** | Consumes node heartbeats and marks nodes unhealthy or lost when heartbeats stop. |
| **Scheduling** | Matches queued inference jobs to eligible nodes based on capabilities, availability, and the provider's accept/reject and drain state. |
| **Lease management** | Grants time-bound leases to nodes, tracks their expiry or renewal, and reassigns work when a lease lapses. |
| **Reclaim handling** | Honors provider-initiated drain and reclaim, so no new work is scheduled and running work is wound down. |

The coordinator decides *what should run where*. The node always has the final say on whether to run it.

## Node Lifecycle

The node implements the following lifecycle states:

`register` → `heartbeat` → `lease` → `execute` → `complete` → `drain`

Failure paths are also handled and documented: container crashes, lost heartbeat, and emergency reclaim.

## Scope (MVP)

The MVP focuses on **curated inference workloads only**. The following are out of scope:

- Training
- Notebooks
- Arbitrary code execution

The curated inference image is in [`containers/ollama`](containers/ollama/README.md).

## Outcome

A deployable prototype of a secure compute node that demonstrates provider-controlled participation in a GPU commons. The design should be suitable for future adoption by organizations such as UofT labs, nonprofits, and research groups contributing underused GPUs.

## Deliverables

- [x] **Working compute node software** with registration, heartbeat, lease, execution, and drain lifecycle — local lease/Podman path, `node-agent -serve`, registration/heartbeat when a coordinator URL is set; coordinator **offer polling** is still open ([docs/way-forward.md](docs/way-forward.md))
- [x] **Single-machine demonstration:** node accepts a lease, runs an allowlisted container, reports completion, and drains cleanly — [docs/single-machine-demo.md](docs/single-machine-demo.md) and [`scripts/demo-single-machine.sh`](scripts/demo-single-machine.sh) (optional registration/heartbeat when Project 7b is reachable)
- [x] **Security checklist** covering protections such as rootless containers, image pinning, host isolation, and resource limits — [docs/security-checklist.md](docs/security-checklist.md)
- [x] **Provider configuration guide** explaining setup, controls, and reclaim procedures — [docs/provider-guide.md](docs/provider-guide.md)
- [x] **Failure-case documentation** covering container crashes, lost heartbeat, and emergency reclaim — [docs/failure-cases.md](docs/failure-cases.md)

## Quickstart

1. Follow the [provider configuration guide](docs/provider-guide.md).
2. Copy [examples/allowlist.json](examples/allowlist.json) and replace the
   placeholder digest with an approved image.
3. Run the [single-machine demo](docs/single-machine-demo.md) (`./scripts/demo-single-machine.sh`), or a single offer / `node-agent -serve` with `gpu-ctl` as in the guide.
4. Before lending hardware, complete the [security checklist](docs/security-checklist.md)
   and review [failure cases](docs/failure-cases.md).

## Run an accepted workload

The node agent can accept one JSON offer on stdin, pull its allowlisted image by
SHA-256 digest, and run it with local rootless Podman. See the
[execution guide](docs/podman-execution.md) for setup, the command, isolation
policy, and the current coordinator integration boundary.
