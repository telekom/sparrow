// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package sparrow

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/telekom/sparrow/internal/logger"
	"github.com/telekom/sparrow/pkg/api"
	"github.com/telekom/sparrow/pkg/checks/runtime"
	"github.com/telekom/sparrow/pkg/config"
	"github.com/telekom/sparrow/pkg/db"
	"github.com/telekom/sparrow/pkg/sparrow/metrics"
	"github.com/telekom/sparrow/pkg/sparrow/targets"
)

const shutdownTimeout = time.Second * 90

// Sparrow is the main struct of the sparrow application
type Sparrow struct {
	// config is the startup configuration of the sparrow
	config *config.Config
	// db is the database used to store the check results
	db db.DB
	// api is the sparrow's API
	api api.API
	// loader is used to load the runtime configuration
	loader config.Loader
	// tarMan is the target manager that is used to manage global targets
	tarMan targets.TargetManager
	// metrics is used to collect metrics
	metrics metrics.Provider
	// controller is used to manage the checks
	controller *ChecksController
	// cRuntime is used to signal that the runtime configuration has changed
	cRuntime chan runtime.Config
	// cErr is used to handle non-recoverable errors of the sparrow components
	cErr chan error
	// cDone receives the result of the shutdown once it is complete
	cDone chan error
	// cTargets is used to signal when the target list has changed
	cTargets chan struct{}
	// runtimeConfig stores the latest runtime configuration for reapplication
	runtimeConfig runtime.Config
	// configMutex protects access to runtimeConfig
	configMutex sync.RWMutex
	// shutOnce is used to ensure that the shutdown function is only called once
	shutOnce sync.Once
}

// New creates a new sparrow from a given configfile
func New(cfg *config.Config) *Sparrow {
	m := metrics.New(cfg.Telemetry)
	dbase := db.NewInMemory()

	sparrow := &Sparrow{
		config:     cfg,
		db:         dbase,
		api:        api.New(cfg.Api),
		metrics:    m,
		controller: NewChecksController(dbase, m),
		cRuntime:   make(chan runtime.Config, 1),
		cErr:       make(chan error, 1),
		cDone:      make(chan error, 1),
		cTargets:   make(chan struct{}, 1),
		shutOnce:   sync.Once{},
	}

	if cfg.HasTargetManager() {
		gm := targets.NewManager(cfg.SparrowName, cfg.TargetManager, m, sparrow.cTargets)
		sparrow.tarMan = gm
	}
	sparrow.loader = config.NewLoader(cfg, sparrow.cRuntime)

	// Register instance metadata as Prometheus info metric (once per instance)
	if err := metrics.RegisterInstanceInfo(m.GetRegistry(), cfg.SparrowName, cfg.Metadata); err != nil {
		// Non-fatal: instance can run without the info metric
		// Logging requires context; use background with logger for startup
		log := logger.FromContext(context.Background())
		log.Error("Failed to register sparrow_instance_info metric", "error", err)
	}

	return sparrow
}

// Run starts the sparrow
func (s *Sparrow) Run(ctx context.Context) error {
	ctx, cancel := logger.NewContextWithLogger(ctx)
	log := logger.FromContext(ctx)
	defer cancel()

	err := s.metrics.InitTracing(ctx)
	if err != nil {
		return fmt.Errorf("failed to initialize tracing: %w", err)
	}

	go func() {
		s.cErr <- s.loader.Run(ctx)
	}()
	go func() {
		if s.tarMan != nil {
			s.cErr <- s.tarMan.Reconcile(ctx)
		}
	}()

	go func() {
		s.cErr <- s.startupAPI(ctx)
	}()

	go func() {
		s.cErr <- s.controller.Run(ctx)
	}()

	// cause records the first component error that made the sparrow stop.
	// Cancellation by the caller is a normal shutdown, so it is not recorded.
	var cause error
	for {
		select {
		// New runtime configuration available
		case cfg := <-s.cRuntime:
			s.applyRuntimeConfig(ctx, cfg)
		// Targets changed
		case <-s.cTargets:
			s.reapplyTargets(ctx)
		case <-ctx.Done():
			s.shutdown(ctx)
		case err := <-s.cErr:
			if err != nil && ctx.Err() == nil {
				log.Error("Non-recoverable error in sparrow component", "error", err)
				if cause == nil {
					cause = err
				}
				s.shutdown(ctx)
			}
		case err := <-s.cDone:
			log.InfoContext(ctx, "Sparrow was shut down")
			return errors.Join(cause, err)
		}
	}
}

// applyRuntimeConfig stores the runtime configuration without global targets
// and reconciles the checks with the enriched configuration.
func (s *Sparrow) applyRuntimeConfig(ctx context.Context, cfg runtime.Config) {
	s.configMutex.Lock()
	s.runtimeConfig = cfg
	s.configMutex.Unlock()
	s.controller.Reconcile(ctx, s.enrichTargets(ctx, cfg))
}

// reapplyTargets reconciles the checks with the stored runtime configuration
// enriched with the current global targets.
func (s *Sparrow) reapplyTargets(ctx context.Context) {
	s.configMutex.RLock()
	cfg := s.runtimeConfig
	s.configMutex.RUnlock()
	if cfg.Empty() {
		return
	}
	s.controller.Reconcile(ctx, s.enrichTargets(ctx, cfg))
	logger.FromContext(ctx).DebugContext(ctx, "Reapplied configuration due to target changes")
}

// enrichTargets updates the targets of the sparrow's checks with the
// global targets. Per default, the two target lists are merged.
// The enriched check configs are copied so that the caller's runtime.Config
// (and therefore runtimeConfig) is never mutated. Traceroute is not enriched,
// so its config is still shared with the caller.
func (s *Sparrow) enrichTargets(ctx context.Context, cfg runtime.Config) runtime.Config {
	l := logger.FromContext(ctx)
	if cfg.Empty() || s.tarMan == nil {
		return cfg
	}

	// Deep-copy the pointer fields so we never mutate the stored runtimeConfig.
	if cfg.Health != nil {
		h := *cfg.Health
		h.Targets = slices.Clone(cfg.Health.Targets)
		cfg.Health = &h
	}
	if cfg.Latency != nil {
		lat := *cfg.Latency
		lat.Targets = slices.Clone(cfg.Latency.Targets)
		cfg.Latency = &lat
	}
	if cfg.Dns != nil {
		d := *cfg.Dns
		d.Targets = slices.Clone(cfg.Dns.Targets)
		cfg.Dns = &d
	}

	for _, gt := range s.tarMan.GetTargets() {
		u, err := url.Parse(gt.Url)
		if err != nil {
			l.Error("Failed to parse global target URL", "error", err, "url", gt.Url)
			continue
		}

		hostWithoutPort := u.Hostname()
		// Registrations are keyed by DNS name; ports do not distinguish instances.
		if strings.EqualFold(hostWithoutPort, s.config.SparrowName) {
			continue
		}

		if cfg.HasHealthCheck() && !containsURL(cfg.Health.Targets, u) {
			cfg.Health.Targets = append(cfg.Health.Targets, u.String())
		}
		if cfg.HasLatencyCheck() && !containsURL(cfg.Latency.Targets, u) {
			cfg.Latency.Targets = append(cfg.Latency.Targets, u.String())
		}
		if cfg.HasDNSCheck() && !containsHost(cfg.Dns.Targets, hostWithoutPort) {
			cfg.Dns.Targets = append(cfg.Dns.Targets, hostWithoutPort)
		}
	}

	return cfg
}

// containsURL compares URLs using normalizeURL without changing stored targets.
func containsURL(urls []string, u *url.URL) bool {
	want := normalizeURL(u)
	return slices.ContainsFunc(urls, func(raw string) bool {
		t, err := url.Parse(raw)
		if err != nil {
			return raw == u.String()
		}
		return normalizeURL(t) == want
	})
}

// containsHost reports whether hosts contains host, ignoring case.
func containsHost(hosts []string, host string) bool {
	return slices.ContainsFunc(hosts, func(h string) bool { return strings.EqualFold(h, host) })
}

// normalizeURL folds scheme and host case and supplies a missing root slash.
// Explicit ports, trailing dots, and non-root paths are preserved.
func normalizeURL(u *url.URL) string {
	n := *u
	n.Scheme = strings.ToLower(n.Scheme)
	n.Host = strings.ToLower(n.Host)
	if n.Path == "" && n.Opaque == "" {
		n.Path = "/"
	}
	return n.String()
}

// shutdown shuts down the sparrow and all managed components gracefully.
// It returns an error if one is present in the context or if any of the
// components fail to shut down.
func (s *Sparrow) shutdown(ctx context.Context) {
	errC := ctx.Err()
	log := logger.FromContext(ctx)
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	s.shutOnce.Do(func() {
		log.InfoContext(ctx, "Shutting down sparrow")
		var errTarMan error
		if s.tarMan != nil {
			errTarMan = s.tarMan.Shutdown(ctx)
		}
		err := errors.Join(errTarMan, s.api.Shutdown(ctx), s.metrics.Shutdown(ctx))
		s.loader.Shutdown(ctx)
		s.controller.Shutdown(ctx)

		if err != nil {
			log.ErrorContext(ctx, "Failed to shutdown gracefully", "contextError", errC, "error", err)
			err = fmt.Errorf("failed to shut down gracefully: %w", err)
		}
		s.cDone <- err
	})
}
