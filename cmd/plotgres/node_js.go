//go:build nodehost

package main

import "github.com/Sealos/plotgres/internal/nodehost"

// The build tag keeps this file out of every program but the one in the npm package.
func init() { nodehost.Connect() }

var (
	untilStopped = nodehost.UntilStopped
	whenAnswered = nodehost.WhenAnswered
)
