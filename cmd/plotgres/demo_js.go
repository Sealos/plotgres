package main

import "github.com/Sealos/plotgres/internal/demo"

// The name of this file keeps it out of every program that does not run in a browser.
func init() { demo.Connect() }
