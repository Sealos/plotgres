//go:build !(js && nodehost)

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// whenAnswered is for a host that can stop the program after an answer. This one does not.
func whenAnswered(func(context.Context)) {}

// untilStopped returns a context that ends when somebody wants the program to stop. In a Node process, which has its own
// signals, node_js.go has the same name for it.
func untilStopped(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}
