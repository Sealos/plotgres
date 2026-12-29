//go:build !nodehost

package main

import "github.com/Sealos/plotgres/internal/demo"

// The name of this file keeps it out of every program that does not run in JavaScript, and the tag out of the npm package.
func init() { demo.Connect() }
