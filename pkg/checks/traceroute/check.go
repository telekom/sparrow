// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package traceroute

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/telekom/sparrow/internal/helper"
	"github.com/telekom/sparrow/internal/logger"
	"github.com/telekom/sparrow/pkg/checks"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

var _ checks.Check = (*Traceroute)(nil)

const CheckName = "traceroute"

type Target struct {
	// The address of the target to traceroute to. Can be a DNS name or an IP address
	Addr string `json:"addr" yaml:"addr" mapstructure:"addr"`
	// The port to traceroute to
	Port int `json:"port" yaml:"port" mapstructure:"port"`
}

func (t Target) String() string {
	return fmt.Sprintf("%s:%d", t.Addr, t.Port)
}

func NewCheck() checks.Check {
	c := &Traceroute{
		CheckBase: checks.CheckBase{
			Mu:       sync.Mutex{},
			DoneChan: make(chan struct{}, 1),
		},
		config:     Config{},
		traceroute: TraceRoute,
		metrics:    newMetrics(),
	}
	c.tracer = otel.Tracer(c.Name())
	return c
}

type Traceroute struct {
	checks.CheckBase
	config     Config
	traceroute tracerouteFactory
	metrics    metrics
	tracer     trace.Tracer
}

type tracerouteConfig struct {
	Dest    string
	Port    int
	Timeout time.Duration
	MaxHops int
	Rc      helper.RetryConfig
}

type tracerouteFactory func(ctx context.Context, cfg tracerouteConfig) (map[int][]Hop, error)

type result struct {
	// The minimum number of hops required to reach the target
	MinHops int `json:"min_hops" yaml:"min_hops" mapstructure:"min_hops"`
	// The path taken to the destination
	Hops map[int][]Hop `json:"hops" yaml:"hops" mapstructure:"hops"`
}

// Run runs the check in a loop sending results to the provided channel
func (tr *Traceroute) Run(ctx context.Context, cResult chan checks.ResultDTO) error {
	ctx, cancel := logger.NewContextWithLogger(ctx)
	defer cancel()
	log := logger.FromContext(ctx)

	interval := tr.GetConfig().(*Config).Interval
	log.InfoContext(ctx, "Starting traceroute check", "interval", interval.String())
	for {
		select {
		case <-ctx.Done():
			log.ErrorContext(ctx, "Context canceled", "error", ctx.Err())
			return ctx.Err()
		case <-tr.DoneChan:
			return nil
		case <-time.After(interval):
			res := tr.check(ctx)
			cResult <- checks.ResultDTO{
				Name: tr.Name(),
				Result: &checks.Result{
					Data:      res,
					Timestamp: time.Now(),
				},
			}
			log.DebugContext(ctx, "Successfully finished traceroute check run")

			// Re-read interval in case config was updated
			interval = tr.GetConfig().(*Config).Interval
		}
	}
}

// GetConfig returns a copy of the current configuration of the check
func (tr *Traceroute) GetConfig() checks.Runtime {
	tr.Mu.Lock()
	defer tr.Mu.Unlock()
	// Return a copy to prevent race conditions when the config is read while being updated
	configCopy := tr.config
	return &configCopy
}

func (tr *Traceroute) check(ctx context.Context) map[string]result {
	res := make(map[string]result)
	log := logger.FromContext(ctx)

	// Get a copy of the config to avoid race conditions
	cfg := tr.GetConfig().(*Config)

	type internalResult struct {
		addr string
		res  result
	}

	cResult := make(chan internalResult, len(cfg.Targets))
	var wg sync.WaitGroup
	start := time.Now()
	wg.Add(len(cfg.Targets))

	for _, t := range cfg.Targets {
		go func(t Target) {
			defer wg.Done()
			l := log.With("target", t.String())
			l.DebugContext(ctx, "Running traceroute")

			c, span := tr.tracer.Start(ctx, t.String(), trace.WithAttributes(
				attribute.String("target.addr", t.Addr),
				attribute.Int("target.port", t.Port),
				attribute.Stringer("config.interval", cfg.Interval),
				attribute.Stringer("config.timeout", cfg.Timeout),
				attribute.Int("config.max_hops", cfg.MaxHops),
				attribute.Int("config.retry.count", cfg.Retry.Count),
				attribute.Stringer("config.retry.delay", cfg.Retry.Delay),
			))
			defer span.End()

			s := time.Now()
			hops, err := tr.traceroute(c, tracerouteConfig{
				Dest:    t.Addr,
				Port:    t.Port,
				Timeout: cfg.Timeout,
				MaxHops: cfg.MaxHops,
				Rc:      cfg.Retry,
			})
			elapsed := time.Since(s)

			if err != nil {
				l.ErrorContext(ctx, "Error running traceroute", "error", err)
				span.RecordError(err)
				span.SetStatus(codes.Error, err.Error())
			} else {
				span.SetStatus(codes.Ok, "success")
			}

			l.DebugContext(ctx, "Ran traceroute", "result", hops, "duration", elapsed)

			res := result{
				Hops:    hops,
				MinHops: cfg.MaxHops,
			}
			for ttl, hop := range hops {
				for _, attempt := range hop {
					if attempt.Reached && attempt.Ttl < res.MinHops {
						res.MinHops = ttl
					}
				}
			}

			span.AddEvent("Traceroute completed", trace.WithAttributes(
				attribute.Int("result.min_hops", res.MinHops),
				attribute.Int("result.hop_count", len(hops)),
				attribute.Stringer("result.elapsed_time", elapsed),
			))

			if tr.recordIfConfigured(t, func() {
				tr.metrics.CheckDuration(t.Addr, elapsed)
				tr.metrics.MinHops(t.Addr, res.MinHops)
			}) {
				cResult <- internalResult{addr: t.Addr, res: res}
			}
		}(t)
	}

	wg.Wait()
	close(cResult)

	for r := range cResult {
		res[r.addr] = r.res
	}

	elapsed := time.Since(start)
	log.InfoContext(ctx, "Finished traceroute check", "duration", elapsed)
	return res
}

// recordIfConfigured calls record while holding the check's lock if target is still configured,
// so a target removed while its traceroute was running doesn't get its metrics back.
// It reports whether target is still configured.
func (tr *Traceroute) recordIfConfigured(target Target, record func()) bool {
	tr.Mu.Lock()
	defer tr.Mu.Unlock()
	if !slices.Contains(tr.config.Targets, target) {
		return false
	}
	record()
	return true
}

// Shutdown is called once when the check is unregistered or sparrow shuts down
func (tr *Traceroute) Shutdown() {
	tr.DoneChan <- struct{}{}
	close(tr.DoneChan)
}

// UpdateConfig is called once when the check is registered
// This is also called while the check is running, if the remote config is updated
// This should return an error if the config is invalid
func (tr *Traceroute) UpdateConfig(cfg checks.Runtime) error {
	if c, ok := cfg.(*Config); ok {
		tr.Mu.Lock()
		defer tr.Mu.Unlock()

		for _, target := range tr.config.Targets {
			// The metrics are labeled by Addr only, so keep them while another target still uses it.
			if !slices.ContainsFunc(c.Targets, func(n Target) bool { return n.Addr == target.Addr }) {
				if err := tr.metrics.Remove(target.Addr); err != nil {
					if _, ok := errors.AsType[checks.ErrMetricNotFound](err); !ok {
						return err
					}
				}
			}
		}

		tr.config = *c
		return nil
	}

	return checks.ErrConfigMismatch{
		Expected: CheckName,
		Current:  cfg.For(),
	}
}

// Schema returns an openapi3.SchemaRef of the result type returned by the check
func (tr *Traceroute) Schema() (*openapi3.SchemaRef, error) {
	return checks.OpenapiFromPerfData(map[string]result{})
}

// GetMetricCollectors allows the check to provide prometheus metric collectors
func (tr *Traceroute) GetMetricCollectors() []prometheus.Collector {
	return tr.metrics.List()
}

// Name returns the name of the check
func (tr *Traceroute) Name() string {
	return CheckName
}

// RemoveLabelledMetrics removes the metrics which have the passed
// target as a label
func (tr *Traceroute) RemoveLabelledMetrics(target string) error {
	return tr.metrics.Remove(target)
}
