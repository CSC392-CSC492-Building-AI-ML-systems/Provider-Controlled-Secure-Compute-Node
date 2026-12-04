# Project Contributions

This summary describes the work attributed to each contributor in the
repository's Git history and [AI usage log](docs/AI_USAGE.md). It groups
contributors' related implementation, testing, and documentation work into
project areas; it is not a ranking or an estimate of effort. Git author names
and usernames vary, so aliases that clearly refer to the same person are
consolidated.

## Contributors

### Peter Nguyen

- Researched tools and commands used to obtain information about capability-discovery
- Contributed early capability-discovery and dashboard groundwork, including
  wiring discovery results into the dashboard and exploring runtime reporting
  and job-execution/control components.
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

- Implemented major parts of the node's runtime path: rootless Podman workload
  execution, container isolation and cleanup, lease supervision, and the
  single-offer and interactive node-agent workflows.
- Developed coordinator and heartbeat functionality, including heartbeat
  result handling and behavior when the coordinator is unavailable.
- Built and improved provider inference and requester submission flows,
  including authenticated job submission, Ollama setup and readiness checks,
  provider drain/reclaim behavior, and lease-expiry reporting.
- Expanded GPU support and readiness reporting, including NVIDIA CDI
  compatibility, render-device access checks, and AMD/Intel Vulkan discovery
  and inference paths.
- Added or updated tests and operational documentation for Podman execution,
  GPU handling, requester jobs, and provider setup.

### Jayant Saini

- Developed NVIDIA GPU discovery and dashboard metrics, including parsing GPU
  identity, memory, utilization, temperature, and driver information.
- Implemented provider lifecycle and inference functionality: drain/reclaim,
  isolated job workspaces, the standalone curated-inference path, structured
  result collection, and provider-controlled GPU selection.
- Contributed GPU allocation/restricted-access documentation and tests for
  workload execution and provider controls.
- Added GitHub Actions CI and its documentation, and worked on recovery
  behavior that preserves pending job results and prevents new leases from
  overwriting results that have not yet been delivered.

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
