//go:build clustertest

package main

import "github.com/davecarr1024/denden/internal/testkit/clusterwork"

// The image for the container tests can also fulfil the contracts for testing.
func init() { implementations = clusterwork.Implementations() }
