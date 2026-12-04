# Project Contributions

This summary describes the work attributed to each contributor in the
repository's Git history and [AI usage log](docs/AI_USAGE.md). It groups
contributors' related implementation, testing, and documentation work into
project areas; it is not a ranking or an estimate of effort. Git author names
and usernames vary, so aliases that clearly refer to the same person are
consolidated.

## Contributors

### Peter Nguyen

- Researched tools and commands used to obtain information about capability-discovery.
- Contributed early capability-discovery and dashboard groundwork, including
  wiring discovery results into the dashboard and exploring runtime reporting
  and job-execution/control components.
- Configured technical tools and dependencies on lab machine for testing.
- Worked on the Ollama smoke-test flow, including a GPU-oriented Podman test
  path and documenting how to save test output.
- Created detailed instructions pertaining to testing compute node features and functionality's correctness

### Bhavya Saini

- Built the dashboard foundation: its API contract, Go server and probe/event
  infrastructure, mock server, and React interface.
- Connected the live dashboard to the running node agent and lease manager
  through adapters, HTTP serving, capability and policy probes, and tests.
- Added dashboard probes and GPU-related behavior, including network-isolation
  checks, privilege-dropping validation, Vulkan discovery improvements, and
  related tests and documentation.
- Prepared user-facing project material, including the provider setup guide,
  security checklist, failure-case guide, live dashboard instructions, and
  single-machine demo runbook/script.
- Verified the NVIDIA GPU path end to end on the lab PC with Podman 5.3.0 and
  crun 1.31, and documented the host setup and results.
- Fixed lease reporting for launch failures, replaced the model volume probe,
  added a requester rejection check to the single-machine demo, and fixed the
  TA runbook paths with a GPU smoke helper.

### Guneev Pannu

- With Cursor and Codex assistance, contributed to rootless Podman workload
  execution, container isolation and cleanup, lease supervision, and the
  single-offer and interactive node-agent workflows. ([Podman execution](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/be722bc),
  [interactive CLI](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/1ed5e66), [CLI validation](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/cdb12bb))
- Developed the coordinator client and heartbeat loop, including heartbeat
  result handling and behavior when the coordinator is unavailable.
  ([Coordinator client](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/27fa698), [heartbeat](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/c508f48),
  [heartbeat results](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/6cde2ee))
- Built and improved provider inference and requester submission flows,
  including bearer-authenticated job submission, TLS for non-loopback listeners,
  streamed decisions and results, Ollama model verification and readiness,
  persistent drain/reclaim behavior, and lease-expiry reporting.
  ([Job submission](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/6a71075), [inference and reclaim](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/85665f3),
  [drain](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/f8ae8de), [expiry](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/c80530e),
  [readiness](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/b05bdc1))
- Expanded GPU support and readiness reporting, including NVIDIA CDI
  compatibility, provider-selected device and render-node access checks,
  and AMD/Intel Vulkan discovery and inference paths.
  ([Vulkan support](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/2ba46cc), [render-node access](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/323dcae),
  [NVIDIA CDI aliases](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/f9335a7))
- Added or updated tests and operational documentation for Podman execution,
  GPU handling, requester jobs, and provider setup.
  ([Podman tests and documentation](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/bb0aeea),
  [requester guide and smoke test](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/f8ace10),
  [GPU tests and documentation](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/2ba46cc))
- Personally verified the rootless Podman hello workload completed successfully
  ([smoke-test commit](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/bb0aeea); verification attribution in the
  [AI usage log](docs/AI_USAGE.md)). Requested AI review of PR #40's recovery
  changes; the review identified reporting and pending-result risks that were
  addressed in the PR ([review](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/pull/40#pullrequestreview-6143508777)).
- Used Cursor and Codex for implementation, documentation, tests, and reviews
  across this work. Codex agents also tested CPU and Intel GPU inference; the
  [AI usage log](docs/AI_USAGE.md) records their roles and verification details
  ([AI attribution commit](https://github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/commit/b5c71b7)).

### Jayant Saini

- Implemented NVIDIA GPU capability discovery and telemetry, including `nvidia-smi` parsing for GPU metadata, driver/CUDA information, VRAM usage, utilization, temperature, integer/decimal values, and dashboard-facing capability types.
- Improved the dashboard by contributing the dashboard API and server foundation, mock data and probes, host/status/validation panels, API wiring, and dashboard type updates needed to display GPU capabilities and live validation information.
- Researched and documented GPU isolation and allocation strategies, including CDI device selection, provider-controlled GPU assignment, MIG and device-sharing considerations, VRAM/compute isolation limits, and the security/design trade-offs recorded in the project documentation.
- Implemented provider lease controls for draining, reclaiming, resuming, and safely handling running or expired workloads, with focused lifecycle tests and provider-control documentation.
- Built the standalone AI inference path with validated inference requests, provider-owned job workspaces, request/response handling, structured inference results, rootless Podman integration, Ollama job contracts, and provider-controlled GPU access.
- Added restricted GPU access for requester jobs by validating and forwarding a single provider-selected CDI device, with privacy, edge-case, and integration tests.
- Added CI coverage for Go tests, race tests, `go vet`, and web checks, and updated the project roadmap and CI documentation.
- Implemented crash-recovery result handling so undelivered terminal results preserve their original outcome, exit code, and inference payload; added comprehensive recovery tests for retries, interruption, lease blocking, and restart behavior.
- Implemented provider-wide node-agent resource locking so agents using different control-socket paths cannot concurrently sweep shared Podman containers or job workspaces; added lock and two-agent integration tests.
- Reviewed and verified the related changes with focused tests, race detection, `git diff --check`, and the full repository test suite (`go test ./...`).

### Anas Habib

- Built the node's lease-receiving foundation: scaffolded the lease management
  components, validated incoming offers, reported rejected offers, recorded
  accepted lease details, launched accepted workloads, enforced a single active
  lease, and recovered from workload launch failures.
- Created the base Ollama inference container and the approved TinyLlama model
  provisioning, hashing model weights before accepting them, removing
  downloads that fail verification, and verifying the decoded model manifest.
- Defined the inference job contract for the Ollama container, running one job
  per container as an unprivileged user, adding GPU inference with CPU-fallback
  detection, fixing a job-runner hang when Ollama exits before it is ready, and
  adding a script that publishes the image and prints its allowlist entry.
- Built the coordinator-facing lease reporting path, integrating the
  coordinator client and mapping lease acceptance, rejection reasons, and
  results to coordinator requests.
- Implemented coordinator-loss handling: rejecting new offers and stopping new
  work while the coordinator is lost, adding `OnRegistered` and `OnRecovered`
  heartbeat hooks, and adding the `-serve` flag that runs the node agent as a
  daemon.
- Added tests and documentation across this work, including an end-to-end
  Ollama smoke test, registration/heartbeat and lease-endpoint tests,
  disconnected lease-manager and dropping-coordinator tests, documentation of
  the Ollama image's test coverage and coordinator-loss behavior, and the
  matching AI-use records.

### Sanjay Ram

- Implemented the image-digest allowlist and its validation tests, and fixed
  security and reliability issues in the Ollama container scripts.
- Built local provider controls: the long-running node-agent mode, private
  Unix-socket control service, `gpu-ctl` commands, and drain/resume/reclaim
  behavior.
- Added node configuration, capability-based registration, heartbeat startup,
  and lease gating until registration; coordinated integration with the
  coordinator client and heartbeat work.
- Added durable lease journaling and startup crash recovery, including
  reporting interrupted jobs, retaining results when delivery fails, and
  refusing new leases while a result remains pending.
- Added recovery and end-to-end tests, plus provider-control, configuration,
  coordinator, and recovery documentation.

## Attribution note

Names and scope here are based on the repository's Git history and [AI usage
log](docs/AI_USAGE.md). They may not capture uncommitted work, informal
collaboration, or every review contribution. For AI-assisted work, the AI-use
log describes both the tool's role and the member's review or verification
where recorded.
