package recovery

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
)

// Startup is what Run needs to clean up after a previous agent.
type Startup struct {
	Journal *Journal
	// RemoveContainers removes job containers and returns their names.
	RemoveContainers func(context.Context) ([]string, error)
	// RemoveWorkspaces removes job files and returns their paths.
	RemoveWorkspaces func() ([]string, error)
	Logger           *log.Logger
}

// Run cleans up after an agent that exited without doing so. Call it once at
// startup, while holding the control socket and before any lease can be
// accepted, since it removes every job container and job file it finds.
//
// Order matters: containers go first because they mount the job files, and
// the interrupted lease is reported last, once the node is clean.
//
// Run fails only if a leftover container could not be removed, since it may
// still be using the GPU; the node then refuses to start, as the lease
// manager stays reserved when a workload cannot be removed. Without Podman
// installed there can be no containers, so that is only logged. Failures to
// remove job files are logged. If the report fails, the node starts but
// refuses new leases, retrying the report on each offer, until it succeeds;
// the journal keeps the lease for the next start in case the agent exits first.
func Run(ctx context.Context, startup Startup) error {
	logger := startup.Logger
	if logger == nil {
		logger = log.Default()
	}
	if startup.RemoveContainers != nil {
		removed, err := startup.RemoveContainers(ctx)
		for _, name := range removed {
			logger.Printf("recovery: removed leftover job container %s", name)
		}
		switch {
		case errors.Is(err, exec.ErrNotFound):
			logger.Printf("recovery: Podman not found; skipping the leftover container check")
		case err != nil:
			return fmt.Errorf("recovery: %w; remove it with podman rm --force before starting the agent", err)
		}
	}
	if startup.RemoveWorkspaces != nil {
		removed, err := startup.RemoveWorkspaces()
		for _, path := range removed {
			logger.Printf("recovery: removed leftover job files %s", path)
		}
		if err != nil {
			logger.Printf("recovery: %v", err)
		}
	}
	if startup.Journal == nil {
		return nil
	}
	leaseID, err := startup.Journal.Interrupted()
	if err != nil {
		logger.Printf("recovery: %v", err)
	}
	if leaseID == "" {
		return nil
	}
	if err := startup.Journal.ReportInterrupted(ctx, leaseID); err != nil {
		logger.Printf("recovery: %v; refusing new leases until it is reported", err)
		return nil
	}
	logger.Printf("recovery: lease %s was interrupted when the agent last exited; reported it as failed", leaseID)
	return nil
}
