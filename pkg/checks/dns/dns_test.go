// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package dns

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
	"github.com/telekom/sparrow/internal/helper"
	"github.com/telekom/sparrow/pkg/checks"
	"github.com/telekom/sparrow/pkg/checks/health"

	"github.com/stretchr/testify/assert"
)

const (
	exampleURL = "www.example.com"
	sparrowURL = "www.sparrow.com"
	exampleIP  = "1.2.3.4"
	sparrowIP  = "4.3.2.1"
)

func TestDNS_Run(t *testing.T) {
	tests := []struct {
		name      string
		mockSetup func() *DNS
		targets   []string
		want      checks.Result
	}{
		{
			name: "success with no targets",
			mockSetup: func() *DNS {
				return &DNS{
					CheckBase: checks.CheckBase{
						Mu:       sync.Mutex{},
						DoneChan: make(chan struct{}, 1),
					},
				}
			},
			targets: []string{},
			want: checks.Result{
				Data: map[string]result{},
			},
		},
		{
			name: "success with one target lookup",
			mockSetup: func() *DNS {
				c := newCommonDNS()
				c.newResolver = staticResolver(&ResolverMock{
					LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
						return []string{exampleIP}, nil
					},
				})
				return c
			},
			targets: []string{exampleURL},
			want: checks.Result{
				Data: map[string]result{
					exampleURL: {Resolved: []string{exampleIP}},
				},
			},
		},
		{
			name: "success with multiple target lookups",
			mockSetup: func() *DNS {
				c := newCommonDNS()
				c.newResolver = staticResolver(&ResolverMock{
					LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
						return []string{exampleIP, sparrowIP}, nil
					},
				})
				return c
			},
			targets: []string{exampleURL, sparrowURL},
			want: checks.Result{
				Data: map[string]result{
					exampleURL: {Resolved: []string{exampleIP, sparrowIP}},
					sparrowURL: {Resolved: []string{exampleIP, sparrowIP}},
				},
			},
		},
		{
			name: "success with multiple target reverse lookups",
			mockSetup: func() *DNS {
				c := newCommonDNS()
				c.newResolver = staticResolver(&ResolverMock{
					LookupAddrFunc: func(ctx context.Context, addr string) ([]string, error) {
						return []string{exampleURL, sparrowURL}, nil
					},
				})
				return c
			},
			targets: []string{exampleIP, sparrowIP},
			want: checks.Result{
				Data: map[string]result{
					exampleIP: {Resolved: []string{exampleURL, sparrowURL}},
					sparrowIP: {Resolved: []string{exampleURL, sparrowURL}},
				},
			},
		},
		{
			name: "error - lookup failure for a target",
			mockSetup: func() *DNS {
				c := newCommonDNS()
				c.newResolver = staticResolver(&ResolverMock{
					LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
						return nil, fmt.Errorf("lookup failed")
					},
				})
				return c
			},
			targets: []string{exampleURL},
			want: checks.Result{
				Data: map[string]result{
					exampleURL: {Error: stringPointer("lookup failed")},
				},
			},
		},
		{
			name: "error - timeout scenario for a target",
			mockSetup: func() *DNS {
				c := newCommonDNS()
				c.newResolver = staticResolver(&ResolverMock{
					LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
						return nil, fmt.Errorf("context deadline exceeded")
					},
				})
				return c
			},
			targets: []string{exampleURL},
			want: checks.Result{
				Data: map[string]result{
					exampleURL: {Resolved: nil, Error: stringPointer("context deadline exceeded")},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			c := tt.mockSetup()

			cResult := make(chan checks.ResultDTO, 1)
			defer close(cResult)

			err := c.UpdateConfig(&Config{
				Targets:  tt.targets,
				Interval: 1 * time.Second,
				Timeout:  5 * time.Millisecond,
			})
			if err != nil {
				t.Fatalf("DNS.UpdateConfig() error = %v", err)
			}

			go func() {
				err := c.Run(ctx, cResult)
				if err != nil {
					t.Errorf("DNS.Run() error = %v", err)
					return
				}
			}()
			defer func() {
				c.Shutdown()
			}()

			r := <-cResult
			assert.IsType(t, tt.want.Data, r.Result.Data)

			got := r.Result.Data.(map[string]result)
			want := tt.want.Data.(map[string]result)
			if len(got) != len(want) {
				t.Errorf("Length of DNS.Run() result set (%v) does not match length of expected result set (%v)", len(got), len(want))
			}

			for tar, res := range got {
				if !reflect.DeepEqual(want[tar].Resolved, res.Resolved) {
					t.Errorf("Result Resolved of %s = %v, want %v", tar, res.Resolved, want[tar].Resolved)
				}
				if want[tar].Error != nil {
					if res.Error == nil {
						t.Errorf("Result Error of %s = %v, want %v", tar, res.Error, *want[tar].Error)
					}
				}
			}
		})
	}
}

func TestDNS_Run_Context_Done(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	c := NewCheck()
	cResult := make(chan checks.ResultDTO, 1)
	defer close(cResult)

	err := c.UpdateConfig(&Config{
		Interval: time.Second,
	})
	if err != nil {
		t.Fatalf("DNS.UpdateConfig() error = %v", err)
	}

	go func() {
		err := c.Run(ctx, cResult)
		t.Logf("DNS.Run() exited with error: %v", err)
		if err == nil {
			t.Error("DNS.Run() should have errored out, no error received")
		}
	}()

	t.Log("Running dns check for 10ms")
	time.Sleep(time.Millisecond * 10)

	t.Log("Canceling context and waiting for shutdown")
	cancel()
	time.Sleep(time.Millisecond * 30)
}

func TestDNS_Shutdown(t *testing.T) {
	cDone := make(chan struct{}, 1)
	c := DNS{
		CheckBase: checks.CheckBase{
			DoneChan: cDone,
		},
	}
	c.Shutdown()

	_, ok := <-cDone
	if !ok {
		t.Error("Shutdown() should be ok")
	}
}

func TestDNS_UpdateConfig(t *testing.T) {
	tests := []struct {
		name    string
		input   checks.Runtime
		want    Config
		wantErr bool
	}{
		{
			name: "simple config",
			input: &Config{
				Targets: []string{
					exampleURL,
					sparrowURL,
				},
				Interval: 10 * time.Second,
				Timeout:  30 * time.Second,
			},
			want: Config{
				Targets:  []string{exampleURL, sparrowURL},
				Interval: 10 * time.Second,
				Timeout:  30 * time.Second,
			},
			wantErr: false,
		},
		{
			name:    "empty config",
			input:   &Config{},
			want:    Config{},
			wantErr: false,
		},
		{
			name: "wrong type",
			input: &health.Config{
				Targets: []string{
					exampleURL,
				},
			},
			want:    Config{},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &DNS{}

			if err := c.UpdateConfig(tt.input); (err != nil) != tt.wantErr {
				t.Errorf("DNS.UpdateConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
			assert.Equal(t, tt.want, c.config, "Config is not equal")
		})
	}
}

func TestDNS_UpdateConfig_RemovesTargetWithoutExistingMetrics(t *testing.T) {
	d := &DNS{
		config:  Config{Targets: []string{exampleURL}},
		metrics: newMetrics(),
	}

	assert.NoError(t, d.UpdateConfig(&Config{}))
	assert.Empty(t, d.GetConfig().(*Config).Targets)
}

func TestDNS_RemovedTargetDoesNotRecreateMetricsAfterInFlightCheck(t *testing.T) {
	lookupStarted := make(chan struct{})
	finishLookup := make(chan struct{})
	d := NewCheck().(*DNS)
	d.newResolver = staticResolver(&ResolverMock{
		LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
			close(lookupStarted)
			<-finishLookup
			return []string{exampleIP}, nil
		},
	})
	assert.NoError(t, d.UpdateConfig(&Config{Targets: []string{exampleURL}, Timeout: time.Second}))

	checkDone := make(chan map[string]result, 1)
	go func() { checkDone <- d.check(t.Context()) }()
	<-lookupStarted

	updateErr := d.UpdateConfig(&Config{})
	close(finishLookup)
	results := <-checkDone

	assert.NoError(t, updateErr)
	assert.NotContains(t, results, exampleURL)
	for _, collector := range d.GetMetricCollectors() {
		assert.Zero(t, testutil.CollectAndCount(collector))
	}
}

func TestNewCheck(t *testing.T) {
	c := NewCheck()
	if c == nil {
		t.Error("NewLatencyCheck() should not be nil")
	}
}

// Overlapping runs used to reconfigure one shared resolver; run with -race to catch regressions.
func TestDNS_check_OverlappingRunsDoNotShareResolver(t *testing.T) {
	d := NewCheck().(*DNS)
	require.NoError(t, d.UpdateConfig(&Config{Targets: []string{exampleIP, exampleURL}, Timeout: time.Second}))

	// A canceled context makes the lookups fail without network access.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { d.check(ctx) })
	}
	wg.Wait()
}

func TestDNS_check_CreatesResolverWithConfiguredTimeout(t *testing.T) {
	const timeout = 3 * time.Second
	var got []time.Duration
	d := newCommonDNS()
	d.newResolver = func(timeout time.Duration) Resolver {
		got = append(got, timeout)
		return &ResolverMock{
			LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
				return []string{exampleIP}, nil
			},
		}
	}
	require.NoError(t, d.UpdateConfig(&Config{Targets: []string{exampleURL, sparrowURL}, Timeout: timeout}))

	d.check(t.Context())
	d.check(t.Context())

	assert.Equal(t, []time.Duration{timeout, timeout}, got)
}

func TestDNS_check_LookupTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	parentDeadline, _ := ctx.Deadline()
	var lookupDeadline time.Time
	d := NewCheck().(*DNS)
	d.newResolver = staticResolver(&ResolverMock{
		LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
			lookupDeadline, _ = ctx.Deadline()
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	require.NoError(t, d.UpdateConfig(&Config{Targets: []string{exampleURL}, Timeout: 10 * time.Millisecond}))

	results := d.check(ctx)

	assert.True(t, lookupDeadline.Before(parentDeadline), "the lookup must have its own shorter deadline")
	assert.NotNil(t, results[exampleURL].Error)
	assert.NoError(t, ctx.Err(), "the parent context should still be active")
}

func TestDNS_check_ParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var lookupErr error
	d := NewCheck().(*DNS)
	d.newResolver = staticResolver(&ResolverMock{
		LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
			<-ctx.Done()
			lookupErr = ctx.Err()
			return nil, lookupErr
		},
	})
	require.NoError(t, d.UpdateConfig(&Config{Targets: []string{exampleURL}, Timeout: time.Hour}))

	d.check(ctx)

	assert.ErrorIs(t, lookupErr, context.Canceled)
}

func TestDNS_check_ZeroTimeoutPreservesParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	parentDeadline, _ := ctx.Deadline()
	var lookupDeadline time.Time
	d := NewCheck().(*DNS)
	d.newResolver = staticResolver(&ResolverMock{
		LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
			lookupDeadline, _ = ctx.Deadline()
			return []string{exampleIP}, nil
		},
	})
	require.NoError(t, d.UpdateConfig(&Config{Targets: []string{exampleURL}}))

	results := d.check(ctx)

	assert.Equal(t, parentDeadline, lookupDeadline)
	assert.Nil(t, results[exampleURL].Error)
}

func TestDNS_check_RetryGetsFreshTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var lookupCount int
	var retryErr error
	d := NewCheck().(*DNS)
	d.newResolver = staticResolver(&ResolverMock{
		LookupHostFunc: func(ctx context.Context, addr string) ([]string, error) {
			lookupCount++
			if lookupCount == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			retryErr = ctx.Err()
			return []string{exampleIP}, retryErr
		},
	})
	require.NoError(t, d.UpdateConfig(&Config{
		Targets: []string{exampleURL},
		Timeout: 10 * time.Millisecond,
		Retry:   helper.RetryConfig{Count: 1},
	}))

	results := d.check(ctx)

	assert.Equal(t, 2, lookupCount)
	assert.NoError(t, retryErr)
	assert.Nil(t, results[exampleURL].Error)
	assert.Equal(t, []string{exampleIP}, results[exampleURL].Resolved)
}

func stringPointer(s string) *string {
	return &s
}

// staticResolver returns a resolver factory that always returns r.
func staticResolver(r Resolver) func(time.Duration) Resolver {
	return func(time.Duration) Resolver { return r }
}

func newCommonDNS() *DNS {
	return &DNS{
		CheckBase: checks.CheckBase{
			Mu:       sync.Mutex{},
			DoneChan: make(chan struct{}, 1),
		},
		metrics: newMetrics(),
	}
}
