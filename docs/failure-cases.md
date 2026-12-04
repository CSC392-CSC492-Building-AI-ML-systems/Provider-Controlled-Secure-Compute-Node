# Failure cases

How the node should behave when something goes wrong. Local lease and Podman
paths are implemented today, including coordinator registration and heartbeat
handling (see [way-forward](way-forward.md) and
[coordinator requirements](coordinator-requirements.md)).

## Container crash or nonzero exit

**Symptom:** The curated job process exits with a nonzero code, or Podman
reports that the container stopped unexpectedly.

**Expected behavior:**

1. The lease manager collects the exit status (and, for inference images,
   validates `response.json` when present).
2. It reports `outcome=failed` with the exit code through the local reporter
   (and later through the coordinator client).
3. The container is force-removed; on successful cleanup the node returns to
   `idle` and can accept another offer.
4. If cleanup fails, the manager stays reserved so a second job cannot start
   while an orphan may still exist. The provider inspects with
   `podman ps -a --filter name=compute-node-` and reclaims or removes manually.

**How to exercise locally:** run an allowlisted image whose entrypoint exits
non-zero via `node-agent` stdin offer or `gpu-ctl run`, then check the JSON
`result` event and `gpu-ctl status`.

## Launch failure (pull / create / start)

**Symptom:** Digest is allowlisted but Podman cannot pull, create, or start.

**Expected behavior:** Acceptance may already have been reported; the manager
emits a failed result, attempts cleanup, and surfaces a command error for the
local single-offer path. The node must not remain forever in a half-launched
state without a result event.

## Lost heartbeat / coordinator unreachable

**Symptom:** Heartbeats fail longer than the coordinator stale timeout (P16
default 15s), or the coordinator returns `404` (forgotten provider) /
`409` after drain.

**Expected behavior:**

1. In federated mode, the node refuses leases until registration succeeds.
   The heartbeat loop logs failures and retries at the configured interval.
2. After `lost_after` (or `-lost-after` in flag mode), the node refuses new
   leases and cancels the current
   launch or wait so the workload can be removed. If cleanup fails, the lease
   stays reserved for manual reclaim.
3. On `404 NOT_FOUND`, the node immediately revokes its current lease and
   attempts to re-register. Successful re-registration or a successful
   heartbeat after a network outage restores lease admission once the prior
   workload has been cleared.
4. On `409`, the node shows `DRAINED` in `gpu-ctl status`, reclaims any active
   lease, and stops heartbeating and taking leases. The local control socket
   stays open. Restart the node agent to attempt registration again.

The coordinator field in `gpu-ctl status` shows the last reported status.

## Emergency reclaim

**Symptom:** Provider needs the GPU back immediately (security concern, local
workload, thermal, or demo interrupt).

**Expected behavior:**

1. `gpu-ctl reclaim` or dashboard **Reclaim** takes ownership of the active
   wait, force-removes the container, and reports `outcome=reclaimed`.
2. After cleanup succeeds, the node returns to `idle` unless it is draining.
3. A failed reclaim leaves the lease reserved so another offer cannot start.

See [Provider controls — reclaim](provider-controls.md#reclaim).

## Drain until resume

**Symptom:** Provider wants no new jobs but will finish the current one.

**Expected behavior:**

1. `gpu-ctl drain` (or dashboard **Drain**) sets state `draining`.
2. New offers are rejected with `draining`.
3. When the current job completes, fails, expires, or is reclaimed, the lease
   is cleared and the node stays `draining` until `gpu-ctl resume`.

## Agent crash / SIGTERM

**Symptom:** `node-agent` is stopped or killed while a job runs.

**Expected behavior:**

1. On SIGTERM or Ctrl-C, context cancellation cancels the active wait and
   removes the container and its job files before the agent exits.
2. An unclean exit (crash, `SIGKILL`, power loss) can leave the container,
   its job files, and a lease with no result. While a lease is active,
   `node-agent -serve` keeps its ID in `active-lease.json`, next to the
   control socket. The file is removed once the lease's result is reported.
3. When `node-agent -serve` next starts, before it takes any command or
   offer, it:
   1. force-removes every container named `compute-node-` followed by 32 hex
      digits, running or stopped. Other containers are left alone.
   2. deletes the provider's leftover `compute-node-job-*` job directories in
      the temporary directory.
   3. reports the lease in `active-lease.json` as `outcome=failed` with no
      exit code, through the same reporter the lease manager uses. Today that
      is the local JSON-line output only: `serve` does not yet send lease
      results to the coordinator (L3–L7 in [way-forward](way-forward.md)), so
      recovery inherits that. Once the coordinator reporter is wired in, this
      report follows it, mapped to `RUNTIME_ERROR`.
   Each step is logged with a `recovery:` prefix, and `gpu-ctl status` shows
   the failed lease as the last result.
4. If a leftover container cannot be removed, the agent refuses to start and
   says so, since the container may still hold the GPU. Remove it with
   `podman rm --force` and start again. If Podman is not installed, the
   container check is skipped. If the failed report cannot be delivered, the
   agent starts but refuses new leases, retrying the report on each offer
   until it succeeds. The journal keeps the lease, so the next start reports
   it again if the agent exits first.

Recovery runs only in `-serve` mode, which holds the control socket, so only
one agent recovers at a time. Do not run the single-offer `node-agent` (stdin)
while starting `-serve`: recovery cannot tell its container from an orphan.

**How to exercise locally:** start `node-agent -serve`, run a long job with
`gpu-ctl run`, `kill -9` the agent, then start it again. The logs show the
removed container and the failed lease, and `podman ps -a --filter
name=compute-node-` is empty.

## Coordinator reports / connectivity failures

**Symptom:** Local execution succeeds but `ReportAccepted` / `ReportResult`
fails (future network client).

**Expected behavior (target):** keep retrying durable reports without losing
local cleanup success; do not accept a second lease while reporting for the
first is still uncertain. Today the local reporter writes JSON lines to stdout
only—there is no network retry loop yet.
