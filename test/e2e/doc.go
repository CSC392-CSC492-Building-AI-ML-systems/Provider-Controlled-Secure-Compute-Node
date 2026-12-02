// Package e2e holds end-to-end tests that build and run the real node-agent
// and job-request binaries. Podman is replaced by a shell script, so the
// tests run anywhere Go and /bin/sh do, but they do not exercise real
// containers; see docs/failure-cases.md for the drills on a Linux host.
package e2e
