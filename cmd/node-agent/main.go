// Command node-agent runs a single coordinator offer supplied as JSON on stdin,
// or, with -serve, stays running so gpu-ctl can start, drain and reclaim work
// and, when configured, registers and heartbeats with the coordinator.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/agent"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/allowlist"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/config"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/containerengine"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/control"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/coordinator"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/jobpush"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/jobworkspace"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/recovery"
)

func main() {
	configPath := flag.String("config", "", "node config JSON file (coordinator, provider_id, tiers, heartbeat)")
	allowlistPath := flag.String("allowlist", "", "provider-owned JSON allowlist file (required unless set in -config)")
	showOutput := flag.Bool("show-output", false, "print bounded container logs to stderr after exit")
	interactive := flag.Bool("interactive", false, "configure a local workload through the interactive menu")
	serveMode := flag.Bool("serve", false, "keep the agent running for local gpu-ctl commands and coordinator heartbeats")
	socketPath := flag.String("socket", control.DefaultSocketPath(), "local control socket (with -serve)")
	dashboardAddr := flag.String("dashboard", "", "loopback address for the live dashboard API (with -serve)")
	webDir := flag.String("web", "web/dist", "built web app to serve with -dashboard, skipped if missing")
	coordinatorConfig := registerCoordinatorFlags(flag.CommandLine)
	jobPush := registerJobPushFlags(flag.CommandLine)
	flag.Parse()
	if err := jobPush.validate(*serveMode); err != nil {
		log.Fatal(err)
	}
	if *serveMode && *interactive {
		log.Fatal("-serve and -interactive cannot be used together")
	}
	if *dashboardAddr != "" && !*serveMode {
		log.Fatal("-dashboard requires -serve")
	}
	if coordinatorConfig.url != "" && !*serveMode {
		log.Fatal("-coordinator requires -serve")
	}
	if coordinatorConfig.url != "" && *configPath != "" {
		log.Fatal("-coordinator and -config cannot be used together")
	}
	var cfg config.Config
	if coordinatorConfig.url == "" {
		var err error
		cfg, err = config.Load(*configPath)
		if err != nil {
			log.Fatal(err)
		}
	}
	if *allowlistPath != "" {
		cfg.AllowlistPath = *allowlistPath
	}
	var input io.Reader = os.Stdin
	if *interactive {
		menu, err := promptConfig(bufio.NewReader(os.Stdin), Config{Allowlist: cfg.AllowlistPath, ShowOutput: *showOutput})
		if err != nil {
			if errors.Is(err, errQuit) || errors.Is(err, io.EOF) {
				return
			}
			log.Fatal(err)
		}
		offerFile, err := os.Open(menu.OfferPath)
		if err != nil {
			log.Fatal(err)
		}
		defer offerFile.Close()
		input = offerFile
		cfg.AllowlistPath, *showOutput = menu.Allowlist, menu.ShowOutput
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var workloadOutput io.Writer
	if *showOutput {
		workloadOutput = os.Stderr
	}
	if *serveMode {
		opts := serveOptions{
			dashboard: dashboardOpts{Addr: *dashboardAddr, WebDir: *webDir, ProviderID: cfg.ProviderID},
			jobPush:   *jobPush,
		}
		var err error
		if coordinatorConfig.url != "" {
			opts.dashboard.ProviderID = coordinatorConfig.providerID
			err = serveWithHeartbeat(ctx, cfg.AllowlistPath, *socketPath, os.Stdout, workloadOutput, log.Default(), coordinatorConfig.heartbeat(), false, opts)
		} else {
			err = serve(ctx, cfg, *socketPath, os.Stdout, workloadOutput, log.Default(), opts)
		}
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(ctx, cfg.AllowlistPath, input, os.Stdout, workloadOutput); err != nil {
		log.Fatal(err)
	}
}

// discover is the capability discovery serve registers with; tests replace it.
var discover discoverFunc = discoverCapabilities

// startupSweeps removes job containers and job files left by an agent that
// exited without cleaning up. Tests replace it so they never touch the
// host's real containers or job files.
var startupSweeps = func(engine *containerengine.Engine) recovery.Startup {
	return recovery.Startup{
		RemoveContainers: engine.RemoveOrphans,
		RemoveWorkspaces: func() ([]string, error) { return jobworkspace.RemoveStale("") },
	}
}

// agentResourceLockPath is shared by all node-agent instances for this user.
// The lock protects the provider-wide Podman store and temporary workspace
// directory, which are broader than any one control socket path.
func agentResourceLockPath() (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find agent lock directory: %w", err)
	}
	return filepath.Join(cacheDir, "compute-node", "agent.lock"), nil
}

// acquireAgentResourceLock prevents two agents for the same provider user
// from sweeping or using the shared container/workspace resources at once.
// The returned file must remain open for the lifetime of the agent.
func acquireAgentResourceLock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create agent lock directory: %w", err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("restrict agent lock directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open agent resource lock: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("restrict agent resource lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errors.New("another node agent already owns the provider resources")
		}
		return nil, fmt.Errorf("lock agent resources: %w", err)
	}
	return file, nil
}

type serveOptions struct {
	dashboard dashboardOpts
	jobPush   jobPushOptions
}

// serve runs the lease manager until ctx is cancelled, taking commands from
// gpu-ctl on the control socket. Lease events are written to output as JSON
// lines. Stopping the agent cancels and removes any running workload.
//
// When cfg names a coordinator, serve also registers and heartbeats on its
// own goroutine (H3). The node refuses leases until registration succeeds
// (R1), and serve fails if the node cannot register as configured.
func serve(ctx context.Context, cfg config.Config, socketPath string, output io.Writer, workloadOutput io.Writer, logger *log.Logger, opts serveOptions) error {
	var heartbeat *agent.Heartbeat
	if cfg.Federated() {
		client := coordinator.NewP16(cfg.CoordinatorURL, cfg.ProviderID, cfg.APIKey)
		var err error
		if heartbeat, err = newHeartbeat(ctx, cfg, client, discover, opts.jobPush, logger); err != nil {
			return err
		}
		logger.Printf("heartbeating to %s every %s", cfg.CoordinatorURL, time.Duration(cfg.HeartbeatInterval))
	}
	if opts.dashboard.ProviderID == "" {
		opts.dashboard.ProviderID = cfg.ProviderID
	}
	return serveWithHeartbeat(ctx, cfg.AllowlistPath, socketPath, output, workloadOutput, logger, heartbeat, true, opts)
}

func serveWithHeartbeat(ctx context.Context, path, socketPath string, output, workloadOutput io.Writer, logger *log.Logger, heartbeat *agent.Heartbeat, stopOnRegistrationFailure bool, opts serveOptions) error {
	lockPath, err := agentResourceLockPath()
	if err != nil {
		return err
	}
	resourceLock, err := acquireAgentResourceLock(lockPath)
	if err != nil {
		return err
	}
	defer func() {
		_ = syscall.Flock(int(resourceLock.Fd()), syscall.LOCK_UN)
		_ = resourceLock.Close()
	}()

	dash := opts.dashboard
	dash.VulkanUseProviderUID = opts.jobPush.vulkanUseProviderUID
	dash.GPUDevice = opts.jobPush.requiredGPUDevice()
	if dash.Addr != "" && !isLoopbackAddr(dash.Addr) {
		return fmt.Errorf("refusing non-loopback dashboard address %q", dash.Addr)
	}
	checker, err := allowlist.Load(path)
	if err != nil {
		return err
	}
	bus := dashboard.NewBus()
	var next lease.Coordinator = &localReporter{encoder: json.NewEncoder(output)}
	if dash.Addr != "" {
		next = &dashboard.EventReporter{Next: next, Bus: bus}
	}
	recorder := control.NewRecorder(next)
	var reporter lease.Coordinator = recorder
	var pushReporter *jobpush.Reporter
	if opts.jobPush.addr != "" {
		pushReporter = &jobpush.Reporter{Coordinator: recorder}
		reporter = pushReporter
	}
	engine := containerengine.New(checker)
	engine.VulkanUseProviderUID = opts.jobPush.vulkanUseProviderUID
	engine.Output = workloadOutput
	// The journal sits next to the control socket: that directory is private,
	// and holding the socket means no other agent is using it.
	journal := recovery.NewJournal(filepath.Dir(socketPath), reporter)
	manager := lease.NewManager(checker, engine, journal)
	if heartbeat != nil {
		manager.SetCoordinatorConnected(false)
	}
	server := control.NewServer(manager, recorder, checker.Entries(), logger)

	listener, err := control.Listen(socketPath)
	if err != nil {
		return err
	}
	defer listener.Close()
	// Clean up after a previous agent before anything can accept a lease.
	startup := startupSweeps(engine)
	startup.Journal, startup.Logger = journal, logger
	if err := recovery.Run(ctx, startup); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	adapter, err := startDashboard(ctx, dash, manager, checker, socketPath, bus, logger)
	if err != nil {
		return err
	}
	stopPush, err := startJobPush(ctx, opts.jobPush, manager, checker, pushReporter, logger)
	if err != nil {
		return err
	}
	defer func() {
		cancel(nil)
		stopPush()
	}()

	heartbeatDone := make(chan struct{})
	if heartbeat != nil {
		heartbeat.OnRegistered = func() { manager.SetCoordinatorConnected(true) }
		heartbeat.OnLost = func() {
			manager.SetCoordinatorConnected(false)
			logger.Print("coordinator lost; refusing new work")
		}
		heartbeat.OnRecovered = func() {
			manager.SetCoordinatorConnected(true)
			logger.Print("coordinator reachable again; accepting new work")
		}
		heartbeat.OnStatus = func(status coordinator.ProviderStatus) {
			server.SetCoordinatorStatus(status)
			if adapter != nil {
				adapter.SetCoordinatorStatus(string(status))
				adapter.NoteHeartbeat(time.Now())
			}
		}
		go func() {
			defer close(heartbeatDone)
			if err := heartbeat.Run(ctx); err != nil && ctx.Err() == nil {
				// Removal keeps local controls online in either startup mode.
				if stopOnRegistrationFailure && !errors.Is(err, coordinator.ErrRemoved) {
					cancel(fmt.Errorf("coordinator: %w", err))
				} else {
					logger.Printf("coordinator heartbeat stopped; refusing new work: %v", err)
				}
			}
		}()
	} else {
		close(heartbeatDone)
	}
	logger.Printf("node agent listening on %s with %d approved image(s); control it with gpu-ctl", socketPath, len(checker.Entries()))
	err = server.Serve(ctx, listener)
	if err != nil {
		cancel(err)
	}
	<-heartbeatDone
	if cause := context.Cause(ctx); err == nil && cause != nil && !errors.Is(cause, context.Canceled) {
		return cause
	}
	return err
}

// This local handoff exercises the lease boundary without inventing the remote
// coordinator protocol. Stdout contains decisions/results, never workload output.
func run(ctx context.Context, path string, input io.Reader, output io.Writer, workloadOutput io.Writer) error {
	checker, err := allowlist.Load(path)
	if err != nil {
		return err
	}
	offer, err := decodeOffer(input)
	if err != nil {
		return err
	}
	reporter := &localReporter{encoder: json.NewEncoder(output)}
	engine := containerengine.New(checker)
	engine.Output = workloadOutput
	manager := lease.NewManager(checker, engine, reporter)
	if err := manager.ReceiveOffer(ctx, offer); err != nil {
		return err
	}
	return manager.Wait(ctx)
}

func decodeOffer(input io.Reader) (lease.Offer, error) {
	var offer lease.Offer
	contents, err := io.ReadAll(io.LimitReader(input, 64*1024+1))
	if err != nil {
		return offer, fmt.Errorf("read offer: %w", err)
	}
	if len(contents) > 64*1024 {
		return offer, fmt.Errorf("offer exceeds 64 KiB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&offer); err != nil {
		return offer, fmt.Errorf("decode offer: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return offer, fmt.Errorf("expected exactly one JSON offer")
	}
	return offer, nil
}

type localReporter struct {
	encoder *json.Encoder
	mu      sync.Mutex
}

func (reporter *localReporter) encode(event any) error {
	if reporter.encoder == nil {
		return errors.New("local reporter encoder is not configured")
	}
	reporter.mu.Lock()
	defer reporter.mu.Unlock()
	return reporter.encoder.Encode(event)
}

func (reporter *localReporter) ReportAccepted(_ context.Context, id string) error {
	return reporter.encode(map[string]any{"type": "accepted", "lease_id": id})
}
func (reporter *localReporter) ReportRejected(_ context.Context, id string, reason lease.RejectionReason) error {
	return reporter.encode(map[string]any{"type": "rejected", "lease_id": id, "reason": reason})
}
func (reporter *localReporter) ReportResult(_ context.Context, result lease.Result) error {
	return reporter.encode(map[string]any{
		"type":      "result",
		"lease_id":  result.LeaseID,
		"outcome":   result.Outcome,
		"exit_code": result.ExitCode,
		"inference": result.Inference,
	})
}
