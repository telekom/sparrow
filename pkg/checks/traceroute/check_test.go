// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package traceroute

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/telekom/sparrow/pkg/checks"
	"go.opentelemetry.io/otel"
)

func TestCheck(t *testing.T) {
	cases := []struct {
		name string
		c    *Traceroute
		want map[string]result
	}{
		{
			name: "Success 5 hops",
			c:    newForTest(success(5), 10, []string{"8.8.8.8"}),
			want: map[string]result{
				"8.8.8.8": {
					MinHops: 5,
					Hops: map[int][]Hop{
						1: {{Addr: HopAddress{IP: "0.0.0.1"}, Latency: 1 * time.Second, Reached: false, Ttl: 1}},
						2: {{Addr: HopAddress{IP: "0.0.0.2"}, Latency: 2 * time.Second, Reached: false, Ttl: 2}},
						3: {{Addr: HopAddress{IP: "0.0.0.3"}, Latency: 3 * time.Second, Reached: false, Ttl: 3}},
						4: {{Addr: HopAddress{IP: "0.0.0.4"}, Latency: 4 * time.Second, Reached: false, Ttl: 4}},
						5: {{Addr: HopAddress{IP: "123.0.0.123", Port: 53}, Name: "google-public-dns-a.google.com", Latency: 69 * time.Second, Reached: true, Ttl: 5}},
					},
				},
			},
		},
		{
			name: "Traceroute internal error fails silently",
			c:    newForTest(returnError(&net.DNSError{Err: "no such host", Name: "google.com", IsNotFound: true}), 10, []string{"google.com"}),
			want: map[string]result{
				"google.com": {MinHops: 10, Hops: map[int][]Hop{}},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := c.c.check(context.Background())

			if !cmp.Equal(res, c.want) {
				diff := cmp.Diff(res, c.want)
				t.Errorf("unexpected result: +want -got\n%s", diff)
			}
		})
	}
}

func newForTest(f tracerouteFactory, maxHops int, targets []string) *Traceroute {
	t := make([]Target, len(targets))
	for i, target := range targets {
		t[i] = Target{Addr: target}
	}
	return &Traceroute{
		CheckBase:  checks.CheckBase{Mu: sync.Mutex{}, DoneChan: make(chan struct{})},
		config:     Config{Targets: t, MaxHops: maxHops},
		traceroute: f,
		metrics:    newMetrics(),
		tracer:     otel.Tracer("tracer.traceroute"),
	}
}

// success produces a tracerouteFactory that returns a traceroute result with nHops hops
func success(nHops int) tracerouteFactory {
	return func(ctx context.Context, cfg tracerouteConfig) (map[int][]Hop, error) {
		hops := make(map[int][]Hop)
		for i := 1; i < nHops; i++ {
			hops[i] = []Hop{
				{
					Latency: time.Second * time.Duration(i),
					Addr:    HopAddress{IP: ipFromInt(i)},
					Name:    "",
					Ttl:     i,
					Reached: false,
				},
			}
		}
		hops[nHops] = []Hop{
			{
				Latency: 69 * time.Second,
				Addr: HopAddress{
					IP:   "123.0.0.123",
					Port: 53,
				},
				Name:    "google-public-dns-a.google.com",
				Ttl:     nHops,
				Reached: true,
			},
		}

		return hops, nil
	}
}

func returnError(err error) tracerouteFactory {
	return func(_ context.Context, _ tracerouteConfig) (map[int][]Hop, error) {
		return map[int][]Hop{}, err
	}
}

// ipFromInt takes in an int and builds an IP address from it
// Example:
// ipFromInt(300) -> 0.0.1.44
func ipFromInt(i int) string {
	b1 := i >> 24 & 0xFF
	b2 := i >> 16 & 0xFF
	b3 := i >> 8 & 0xFF
	b4 := i & 0xFF

	return net.IPv4(byte(b1), byte(b2), byte(b3), byte(b4)).String()
}

func TestTraceroute_UpdateConfig_RemovesTargetWithoutExistingMetrics(t *testing.T) {
	tr := &Traceroute{
		config:  Config{Targets: []Target{{Addr: "removed.example", Port: 80}}},
		metrics: newMetrics(),
	}

	if err := tr.UpdateConfig(&Config{}); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	if got := tr.GetConfig().(*Config).Targets; len(got) != 0 {
		t.Errorf("UpdateConfig() kept targets %v, want none", got)
	}
}

func TestTraceroute_UpdateConfig_KeepsMetricsOfSharedAddr(t *testing.T) {
	tr := &Traceroute{
		config:  Config{Targets: []Target{{Addr: "shared.example", Port: 80}, {Addr: "shared.example", Port: 443}}},
		metrics: newMetrics(),
	}
	tr.metrics.MinHops("shared.example", 3)
	tr.metrics.CheckDuration("shared.example", time.Second)

	if err := tr.UpdateConfig(&Config{Targets: []Target{{Addr: "shared.example", Port: 443}}}); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	for _, c := range tr.GetMetricCollectors() {
		if got := testutil.CollectAndCount(c); got != 1 {
			t.Errorf("metrics of the remaining target were removed: got %d series, want 1", got)
		}
	}
}

func TestTraceroute_RemovedTargetDoesNotRecreateMetricsAfterInFlightCheck(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	blocking := func(ctx context.Context, cfg tracerouteConfig) (map[int][]Hop, error) {
		close(started)
		<-release
		return success(3)(ctx, cfg)
	}
	tr := newForTest(blocking, 30, []string{"removed.example"})

	done := make(chan map[string]result, 1)
	go func() { done <- tr.check(t.Context()) }()
	<-started

	if err := tr.UpdateConfig(&Config{MaxHops: 30}); err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	close(release)

	if res := <-done; len(res) != 0 {
		t.Errorf("check() returned results for a removed target: %v", res)
	}
	for _, c := range tr.GetMetricCollectors() {
		if got := testutil.CollectAndCount(c); got != 0 {
			t.Errorf("metrics of a removed target were recreated: got %d series", got)
		}
	}
}

func TestIpFromInt(t *testing.T) {
	cases := []struct {
		In       int
		Expected string
	}{
		{In: 300, Expected: "0.0.1.44"},
		{In: 0, Expected: "0.0.0.0"},
		{In: (1 << 33) - 1, Expected: "255.255.255.255"},
	}

	for _, c := range cases {
		t.Run("ipFromInt", func(t *testing.T) {
			actual := ipFromInt(c.In)
			if c.Expected != actual {
				t.Errorf("expected: %v, actual: %v", c.Expected, actual)
			}
		})
	}
}
