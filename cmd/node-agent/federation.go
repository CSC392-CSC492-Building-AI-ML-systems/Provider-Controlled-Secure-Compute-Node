package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/agent"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/capability"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/config"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/coordinator"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// discoverFunc collects the capability report used to register.
type discoverFunc func(ctx context.Context, gpuDevice string, vulkanUseProviderUID bool) dashboard.CapabilityReport

// discoverCapabilities returns the host report for coordinator registration.
func discoverCapabilities(ctx context.Context, gpuDevice string, vulkanUseProviderUID bool) dashboard.CapabilityReport {
	report, _ := capability.NewGPUCollector(gpuDevice, vulkanUseProviderUID).Capabilities(ctx)
	return report
}

// newHeartbeat discovers capabilities and builds the registration payload.
func newHeartbeat(ctx context.Context, cfg config.Config, client coordinator.Client, discover discoverFunc, opts jobPushOptions, logger *log.Logger) (*agent.Heartbeat, error) {
	report := discover(ctx, opts.requiredGPUDevice(), opts.vulkanUseProviderUID)
	registration, err := agent.BuildRegistration(report, agent.RegistrationOptions{
		AcceptedTiers: cfg.AcceptedTiers,
		ExtraRuntimes: cfg.Runtimes,
		CPUOnly:       cfg.CPUOnly,
	})
	if err != nil {
		for _, probeErr := range report.ProbeErrors {
			logger.Printf("capability probe %s: %s", probeErr.Probe, probeErr.Error)
		}
		return nil, fmt.Errorf("cannot register with coordinator: %w", err)
	}
	caps := registration.Capabilities
	logger.Printf("registering as %s: gpu_model=%q vram_mb=%d driver=%s runtimes=%v tiers=%v",
		cfg.ProviderID, caps.GPUModel, caps.VRAMMB, caps.DriverVersion, caps.Runtimes, registration.AcceptedTiers)

	return &agent.Heartbeat{
		Client:       client,
		Registration: registration,
		Interval:     time.Duration(cfg.HeartbeatInterval),
		LostAfter:    time.Duration(cfg.LostAfter),
		Log:          slog.New(slog.NewTextHandler(logger.Writer(), nil)).With("provider_id", cfg.ProviderID),
	}, nil
}
