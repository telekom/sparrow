// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package dns

import (
	"context"
	"net"
	"time"
)

//go:generate go tool moq -out resolver_moq.go . Resolver
type Resolver interface {
	LookupAddr(ctx context.Context, addr string) ([]string, error)
	LookupHost(ctx context.Context, addr string) ([]string, error)
}

// NewResolver returns a resolver that gives up connecting to a DNS server after timeout.
func NewResolver(timeout time.Duration) Resolver {
	dialer := &net.Dialer{Timeout: timeout}
	return &net.Resolver{
		// Only the Go resolver uses Dial.
		PreferGo: true,
		Dial:     dialer.DialContext,
	}
}
