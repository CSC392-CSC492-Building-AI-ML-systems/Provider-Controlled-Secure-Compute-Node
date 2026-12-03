#!/usr/bin/env bash
# Single-machine demo helper: local control socket + live dashboard smoke.
# Optional --podman also runs scripts/smoke-podman.sh (Linux + rootless Podman).
set -euo pipefail

cd "$(dirname "$0")/.."
root=$PWD

run_podman=0
while [[ $# -gt 0 ]]; do
	case "$1" in
	--podman) run_podman=1 ;;
	-h | --help)
		cat <<'EOF'
Usage: ./scripts/demo-single-machine.sh [--podman]

  (default)  Build node-agent, gpu-ctl and job-request, start -serve with a
             loopback dashboard and requester API, exercise status / drain /
             resume / reclaim via gpu-ctl and HTTP, submit a job with an
             unapproved digest and expect rejection, then stop the agent.
             No GPU required.

  --podman   Also run scripts/smoke-podman.sh (Linux, rootless Podman).

See docs/single-machine-demo.md for the full graded walkthrough.
EOF
		exit 0
		;;
	*)
		echo "Unknown option: $1 (try --help)" >&2
		exit 2
		;;
	esac
	shift
done

if command -v go >/dev/null; then
	go_tool=go
elif [[ -x /tmp/go/bin/go ]]; then
	go_tool=/tmp/go/bin/go
else
	echo 'Install Go 1.23.4 or newer first.' >&2
	exit 1
fi

demo_dir=$(mktemp -d /tmp/node-single-machine-demo.XXXXXX)
echo "Demo files: $demo_dir"
cleanup() {
	if [[ -n "${agent_pid:-}" ]] && kill -0 "$agent_pid" 2>/dev/null; then
		kill "$agent_pid" 2>/dev/null || true
		wait "$agent_pid" 2>/dev/null || true
	fi
}
trap cleanup EXIT

# Placeholder digest is enough for status/drain/resume/reclaim (no container pull).
printf '%s\n' '{
  "images": [
    {
      "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
      "image": "registry.example/team/demo-placeholder"
    }
  ]
}' >"$demo_dir/allowlist.json"

export GOCACHE="${GOCACHE:-/tmp/compute-node-go-cache}"
"$go_tool" build -o "$demo_dir/node-agent" ./cmd/node-agent
"$go_tool" build -o "$demo_dir/gpu-ctl" ./cmd/gpu-ctl
"$go_tool" build -o "$demo_dir/job-request" ./cmd/job-request

socket=$demo_dir/control.sock
dash_addr=127.0.0.1:18080
job_addr=127.0.0.1:18081
export NODE_JOB_TOKEN=$(od -An -tx1 -N32 /dev/urandom | tr -d ' \n')
web_dir=$root/web/dist
if [[ ! -d $web_dir ]]; then
	web_dir=$demo_dir/missing-web
	mkdir -p "$web_dir"
	echo "Note: web/dist missing; serving dashboard API only (cd web && npm ci && npm run build for the UI)."
fi

"$demo_dir/node-agent" -serve \
	-allowlist "$demo_dir/allowlist.json" \
	-socket "$socket" \
	-dashboard "$dash_addr" \
	-job-listen "$job_addr" \
	-web "$web_dir" \
	>"$demo_dir/agent.log" 2>&1 &
agent_pid=$!

ready=0
for _ in $(seq 1 50); do
	if curl -sf "http://${dash_addr}/api/status" >"$demo_dir/status.json"; then
		ready=1
		break
	fi
	if ! kill -0 "$agent_pid" 2>/dev/null; then
		echo 'node-agent exited before the dashboard was ready:' >&2
		cat "$demo_dir/agent.log" >&2
		exit 1
	fi
	sleep 0.1
done
if [[ $ready -ne 1 ]]; then
	echo 'Timed out waiting for http://'"$dash_addr"'/api/status' >&2
	cat "$demo_dir/agent.log" >&2
	exit 1
fi

echo '--- gpu-ctl status ---'
"$demo_dir/gpu-ctl" -socket "$socket" status
echo '--- gpu-ctl images ---'
"$demo_dir/gpu-ctl" -socket "$socket" images
echo '--- gpu-ctl drain ---'
"$demo_dir/gpu-ctl" -socket "$socket" drain
echo '--- gpu-ctl resume ---'
"$demo_dir/gpu-ctl" -socket "$socket" resume
echo '--- HTTP drain ---'
curl -sf -X POST "http://${dash_addr}/api/control/drain" \
	-H 'content-type: application/json' -d '{}' | tee "$demo_dir/drain.json"
echo
# Reclaim with no active job returns 409; that still proves the live control path.
echo '--- HTTP reclaim (expect 202 with a job, or 409 when idle) ---'
reclaim_code=$(curl -s -o "$demo_dir/reclaim.json" -w '%{http_code}' \
	-X POST "http://${dash_addr}/api/control/reclaim" \
	-H 'content-type: application/json' -d '{}')
cat "$demo_dir/reclaim.json"
echo
case "$reclaim_code" in
202 | 409) echo "reclaim HTTP $reclaim_code (ok for this smoke)" ;;
*)
	echo "unexpected reclaim HTTP $reclaim_code" >&2
	exit 1
	;;
esac
echo '--- gpu-ctl resume (after drain) ---'
"$demo_dir/gpu-ctl" -socket "$socket" resume

echo '--- requester job with an unapproved digest (expect rejection) ---'
if "$demo_dir/job-request" -url "http://${job_addr}" -digest "sha256:$(printf 'f%.0s' {1..64})" >"$demo_dir/rejected.jsonl" 2>&1; then
	echo 'unexpected: provider accepted an unapproved image' >&2
	exit 1
fi
cat "$demo_dir/rejected.jsonl"
grep -q '"type":"rejected"' "$demo_dir/rejected.jsonl"
echo 'requester job rejected by provider policy (ok)'

grep -q '"state"' "$demo_dir/status.json"
echo "PASS: control + live dashboard on http://${dash_addr} (API). Open that URL if web/dist is built."
echo "Agent log: $demo_dir/agent.log"

if [[ $run_podman -eq 1 ]]; then
	echo '--- smoke-podman.sh ---'
	./scripts/smoke-podman.sh
fi

echo 'PASS: single-machine demo checks finished. Full walkthrough: docs/single-machine-demo.md'
