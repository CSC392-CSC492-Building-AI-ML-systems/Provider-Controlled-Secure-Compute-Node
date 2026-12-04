# Project Contributions

This summary describes the work attributed to each contributor in the
repository's Git history and [AI usage log](docs/AI_USAGE.md). It groups
contributors' related implementation, testing, and documentation work into
project areas; it is not a ranking or an estimate of effort. Git author names
and usernames vary, so aliases that clearly refer to the same person are
consolidated.

## Contributors

### Peter Nguyen

- Contributed early capability-discovery and dashboard groundwork, including
  wiring discovery results into the dashboard and exploring runtime reporting
  and job-execution/control components.
- Worked on the Ollama smoke-test flow, including a GPU-oriented Podman test
  path and documenting how to save test output.
- Updated the AI-use table and Ollama documentation with the latest reported
  NVIDIA CDI and Podman/crun verification.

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

- Built the coordinator-facing lease reporting path, mapping provider lease
  acceptance, rejection, and completion outcomes to coordinator requests.
- Implemented coordinator registration/heartbeat and lease-endpoint tests,
  including behavior for disconnected or dropping coordinators.
- Created the Ollama inference container and job contract, including approved
  model provisioning and verification, unprivileged execution, GPU-inference
  checks, image publishing support, and smoke tests.
- Added tests and documentation for the coordinator and container workflows.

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
