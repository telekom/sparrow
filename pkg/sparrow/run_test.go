// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package sparrow

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/telekom/sparrow/pkg/api"
	"github.com/telekom/sparrow/pkg/checks"
	"github.com/telekom/sparrow/pkg/checks/dns"
	"github.com/telekom/sparrow/pkg/checks/health"
	"github.com/telekom/sparrow/pkg/checks/latency"
	"github.com/telekom/sparrow/pkg/checks/runtime"
	"github.com/telekom/sparrow/pkg/config"
	"github.com/telekom/sparrow/pkg/db"
	"github.com/telekom/sparrow/pkg/sparrow/metrics"
	"github.com/telekom/sparrow/pkg/sparrow/targets"
	"github.com/telekom/sparrow/pkg/sparrow/targets/interactor"
	"github.com/telekom/sparrow/pkg/sparrow/targets/remote/gitlab"
	managermock "github.com/telekom/sparrow/pkg/sparrow/targets/test"
)

// TestSparrow_Run_FullComponentStart tests that the Run method starts the API,
// loader and a targetManager all start.
func TestSparrow_Run_FullComponentStart(t *testing.T) {
	c := &config.Config{
		Api: api.Config{ListeningAddress: ":9090"},
		Loader: config.LoaderConfig{
			Type:     "file",
			File:     config.FileLoaderConfig{Path: "../config/test/data/config.yaml"},
			Interval: time.Second * 1,
		},
		TargetManager: targets.TargetManagerConfig{
			Enabled: true,
			Type:    "gitlab",
			General: targets.General{
				CheckInterval:        time.Second * 1,
				RegistrationInterval: time.Second * 1,
				UnhealthyThreshold:   time.Second * 1,
			},
			Config: interactor.Config{
				Gitlab: gitlab.Config{
					BaseURL:   "https://gitlab.com",
					Token:     "my-cool-token",
					ProjectID: 42,
				},
			},
		},
	}

	s := New(c)
	ctx := context.Background()
	errCh := make(chan error, 1)
	go func() {
		err := s.Run(ctx)
		errCh <- err
	}()

	t.Log("Running sparrow for 10ms")
	time.Sleep(10 * time.Millisecond)

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Sparrow.Run() error = %v", err)
		}
	default:
		// No error received, all good
	}
}

// TestSparrow_Run_ContextCancel tests that a canceled context shuts the sparrow
// down cleanly and Run returns no error.
func TestSparrow_Run_ContextCancel(t *testing.T) {
	s := newRunTestSparrow(t)
	ctx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)
	go func() { errCh <- s.Run(ctx) }()

	time.Sleep(10 * time.Millisecond)
	cancel()

	if err := waitForRun(t, errCh); err != nil {
		t.Fatalf("Sparrow.Run() error = %v, want nil", err)
	}
}

// TestSparrow_Run_ContextCancel_ShutdownError tests that Run returns the error
// of a failed shutdown after the context was canceled.
func TestSparrow_Run_ContextCancel_ShutdownError(t *testing.T) {
	s := newRunTestSparrow(t)
	errUnregister := errors.New("failed to unregister")
	s.tarMan = &managermock.MockTargetManager{ShutdownErr: errUnregister}
	ctx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)
	go func() { errCh <- s.Run(ctx) }()

	time.Sleep(10 * time.Millisecond)
	cancel()

	if err := waitForRun(t, errCh); !errors.Is(err, errUnregister) {
		t.Fatalf("Sparrow.Run() error = %v, want %v", err, errUnregister)
	}
}

// TestSparrow_Run_ComponentError tests that Run returns the error of the component that caused the shutdown.
func TestSparrow_Run_ComponentError(t *testing.T) {
	s := newRunTestSparrow(t)
	errCh := make(chan error, 1)
	go func() { errCh <- s.Run(t.Context()) }()

	time.Sleep(10 * time.Millisecond)
	errComponent := errors.New("component failed")
	s.cErr <- errComponent

	if err := waitForRun(t, errCh); !errors.Is(err, errComponent) {
		t.Fatalf("Sparrow.Run() error = %v, want %v", err, errComponent)
	}
}

func newRunTestSparrow(t *testing.T) *Sparrow {
	t.Helper()
	s := New(&config.Config{
		Api: api.Config{ListeningAddress: ":0"},
		Loader: config.LoaderConfig{
			Type:     "file",
			File:     config.FileLoaderConfig{Path: "../config/test/data/config.yaml"},
			Interval: time.Second * 1,
		},
	})
	s.tarMan = &managermock.MockTargetManager{}
	return s
}

func waitForRun(t *testing.T, errCh <-chan error) error {
	t.Helper()
	select {
	case err := <-errCh:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Sparrow.Run() did not return after shutdown")
		return nil
	}
}

// TestSparrow_enrichTargets tests that the enrichTargets method
// updates the targets of the configured checks.
func TestSparrow_enrichTargets(t *testing.T) {
	t.Parallel()
	now := time.Now()
	testTarget := "https://localhost.de"
	gt := []checks.GlobalTarget{
		{
			Url:      testTarget,
			LastSeen: now,
		},
	}
	tests := []struct {
		name          string
		config        runtime.Config
		globalTargets []checks.GlobalTarget
		expected      runtime.Config
	}{
		{
			name:          "no config",
			config:        runtime.Config{},
			globalTargets: gt,
			expected:      runtime.Config{},
		},
		{
			name: "config with no targets",
			config: runtime.Config{
				Health: &health.Config{
					Targets: nil,
				},
				Latency: &latency.Config{
					Targets: nil,
				},
			},
			globalTargets: gt,
			expected: runtime.Config{
				Health: &health.Config{
					Targets: []string{testTarget},
				},
				Latency: &latency.Config{
					Targets: []string{testTarget},
				},
			},
		},
		{
			name: "config with empty targets",
			config: runtime.Config{
				Health: &health.Config{
					Targets: nil,
				},
				Latency: &latency.Config{
					Targets: nil,
				},
			},
			globalTargets: gt,
			expected: runtime.Config{
				Health: &health.Config{
					Targets: []string{testTarget},
				},
				Latency: &latency.Config{
					Targets: []string{testTarget},
				},
			},
		},
		{
			name: "config with targets (health + latency)",
			config: runtime.Config{
				Health: &health.Config{
					Targets: []string{"https://gitlab.com"},
				},
				Latency: &latency.Config{
					Targets: []string{"https://gitlab.com"},
				},
			},
			globalTargets: gt,
			expected: runtime.Config{
				Health: &health.Config{
					Targets: []string{"https://gitlab.com", testTarget},
				},
				Latency: &latency.Config{
					Targets: []string{"https://gitlab.com", testTarget},
				},
			},
		},
		{
			name: "config with targets (dns)",
			config: runtime.Config{
				Dns: &dns.Config{
					Targets: []string{"gitlab.com"},
				},
			},
			globalTargets: gt,
			expected: runtime.Config{
				Dns: &dns.Config{
					Targets: []string{"gitlab.com", "localhost.de"},
				},
			},
		},
		{
			name: "config has a target already present in global targets - no duplicates",
			config: runtime.Config{
				Health: &health.Config{
					Targets: []string{testTarget},
				},
			},
			globalTargets: gt,
			expected: runtime.Config{
				Health: &health.Config{
					Targets: []string{testTarget},
				},
			},
		},
		{
			name: "global targets contains self - do not add to config",
			config: runtime.Config{
				Health: &health.Config{
					Targets: []string{testTarget},
				},
			},
			globalTargets: append(gt, checks.GlobalTarget{
				Url:      "https://sparrow.com",
				LastSeen: now,
			}),
			expected: runtime.Config{
				Health: &health.Config{
					Targets: []string{testTarget},
				},
			},
		},
		{
			name: "global target differing only in host case or root path - no duplicates",
			config: runtime.Config{
				Health:  &health.Config{Targets: []string{"https://probe-a.example/"}},
				Latency: &latency.Config{Targets: []string{"HTTPS://probe-a.example"}},
				Dns:     &dns.Config{Targets: []string{"probe-a.example"}},
			},
			globalTargets: []checks.GlobalTarget{
				{Url: "https://Probe-A.example", LastSeen: now},
			},
			expected: runtime.Config{
				Health:  &health.Config{Targets: []string{"https://probe-a.example/"}},
				Latency: &latency.Config{Targets: []string{"HTTPS://probe-a.example"}},
				Dns:     &dns.Config{Targets: []string{"probe-a.example"}},
			},
		},
		{
			name: "global target with a different path or port - added",
			config: runtime.Config{
				Health: &health.Config{Targets: []string{"https://probe-a.example/"}},
			},
			globalTargets: []checks.GlobalTarget{
				{Url: "https://probe-a.example/health", LastSeen: now},
				{Url: "https://probe-a.example:8443", LastSeen: now},
			},
			expected: runtime.Config{
				Health: &health.Config{Targets: []string{
					"https://probe-a.example/",
					"https://probe-a.example/health",
					"https://probe-a.example:8443",
				}},
			},
		},
		{
			name: "global targets contains self with different case - do not add to config",
			config: runtime.Config{
				Health: &health.Config{Targets: []string{testTarget}},
			},
			globalTargets: append(gt, checks.GlobalTarget{
				Url:      "https://Sparrow.com",
				LastSeen: now,
			}),
			expected: runtime.Config{
				Health: &health.Config{Targets: []string{testTarget}},
			},
		},
		{
			name: "self identity uses the DNS name even on another port",
			config: runtime.Config{
				Health: &health.Config{Targets: []string{testTarget}},
			},
			globalTargets: []checks.GlobalTarget{{Url: "https://sparrow.com:8443", LastSeen: now}},
			expected: runtime.Config{
				Health: &health.Config{Targets: []string{testTarget}},
			},
		},
		{
			name: "global targets contains http and https - dns validation still works does not fail and splits off scheme",
			config: runtime.Config{
				Dns: &dns.Config{
					Targets: []string{},
				},
			},
			globalTargets: []checks.GlobalTarget{
				{
					Url:      "http://az1.sparrow.com",
					LastSeen: now,
				},
				{
					Url: "https://az2.sparrow.com",
				},
			},
			expected: runtime.Config{
				Dns: &dns.Config{
					Targets: []string{"az1.sparrow.com", "az2.sparrow.com"},
				},
			},
		},
		{
			name: "global target with an IPv6 literal and port - host is extracted without brackets and port",
			config: runtime.Config{
				Dns: &dns.Config{
					Targets: []string{},
				},
			},
			globalTargets: []checks.GlobalTarget{
				{
					Url:      "https://[2001:db8::1]:8080",
					LastSeen: now,
				},
			},
			expected: runtime.Config{
				Dns: &dns.Config{
					Targets: []string{"2001:db8::1"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Sparrow{
				tarMan: &managermock.MockTargetManager{
					Targets: tt.globalTargets,
				},
				config: &config.Config{
					SparrowName: "sparrow.com",
				},
			}
			got := s.enrichTargets(context.Background(), tt.config)
			assert.Equal(t, tt.expected, got)
		})
	}
}

func Test_containsURL(t *testing.T) {
	tests := []struct {
		name  string
		other string
		match bool
	}{
		{name: "identical", other: "https://probe.example/", match: true},
		{name: "scheme and host case", other: "HTTPS://Probe.Example/", match: true},
		{name: "missing root slash", other: "https://probe.example", match: true},
		{name: "explicit default port", other: "https://probe.example:443/"},
		{name: "trailing hostname dot", other: "https://probe.example./"},
		{name: "another port", other: "https://probe.example:8443/"},
		{name: "another path", other: "https://probe.example/health"},
		{name: "another scheme", other: "http://probe.example/"},
		{name: "query", other: "https://probe.example/?check=health"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.other)
			require.NoError(t, err)
			original := u.String()
			assert.Equal(t, tt.match, containsURL([]string{"https://probe.example/"}, u))
			assert.Equal(t, original, u.String(), "normalization must not rewrite the caller's URL")
		})
	}
}

// TestSparrow_deletedProbe_isForgotten is a regression test for the bug where a deleted
// probe was never removed from checks because runtimeConfig was stored as the enriched
// config (containing the probe's URL) instead of the base config.
func TestSparrow_deletedProbe_isForgotten(t *testing.T) {
	ctx := t.Context()
	now := time.Now()
	const (
		static = "https://static.example.com"
		probeA = "https://probe-a.sparrow.de"
		probeB = "https://probe-b.sparrow.de"
		probeC = "https://probe-c.sparrow.de"
	)

	mock := &managermock.MockTargetManager{
		Targets: []checks.GlobalTarget{
			{Url: probeA, LastSeen: now},
			{Url: probeB, LastSeen: now},
			{Url: probeC, LastSeen: now},
		},
	}
	s := &Sparrow{
		tarMan:     mock,
		config:     &config.Config{SparrowName: "sparrow.com"},
		controller: NewChecksController(db.NewInMemory(), metrics.New(metrics.Config{})),
	}
	t.Cleanup(func() { s.controller.Shutdown(ctx) })

	baseConfig := runtime.Config{
		Health: &health.Config{
			Targets:  []string{static},
			Interval: time.Hour,
			Timeout:  5 * time.Second,
		},
	}

	s.applyRuntimeConfig(ctx, baseConfig)
	assert.Equal(t, []string{static, probeA, probeB, probeC}, healthTargets(t, s.controller))
	assert.Equal(t, []string{static}, baseConfig.Health.Targets, "enrichTargets must not mutate the caller's config")
	assert.Equal(t, []string{static}, storedHealthTargets(s), "runtimeConfig must not contain global targets")

	mock.Targets = mock.Targets[:2]
	s.reapplyTargets(ctx)
	assert.Equal(t, []string{static}, storedHealthTargets(s), "runtimeConfig must not contain global targets")
}

func storedHealthTargets(s *Sparrow) []string {
	s.configMutex.RLock()
	defer s.configMutex.RUnlock()
	return s.runtimeConfig.Health.Targets
}

func healthTargets(t *testing.T, cc *ChecksController) []string {
	t.Helper()
	for _, c := range cc.checks.Iter() {
		if cfg, ok := c.GetConfig().(*health.Config); ok {
			return cfg.Targets
		}
	}
	t.Fatal("health check is not registered")
	return nil
}
