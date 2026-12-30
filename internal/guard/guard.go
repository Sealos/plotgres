// Package guard keeps a panic from ending the process, where Plotgres is a part of another program. A panic outside of a
// request ends every program in Go, so each goroutine of Plotgres runs a function that Wrap returned.
//
// Plotgres as a program of its own has no Guard. It still ends with a panic, and whatever runs it starts it again.
package guard

import (
	"context"
	"runtime/debug"
)

// Guard learns of panics. All methods of a nil Guard work, and catch nothing.
type Guard struct {
	caught func(reason any, stack []byte)
}

// New returns a Guard that passes panics on to caught, which can be called several times and at the same time.
func New(caught func(reason any, stack []byte)) *Guard { return &Guard{caught} }

// Wrap returns f in a form that does not panic.
func (g *Guard) Wrap(f func()) func() {
	if g == nil {
		return f
	}
	return func() {
		defer func() {
			if reason := recover(); reason != nil {
				g.caught(reason, debug.Stack())
			}
		}()
		f()
	}
}

type key struct{}

// With returns a context that has g, for everything that one instance of Plotgres does.
func With(ctx context.Context, g *Guard) context.Context { return context.WithValue(ctx, key{}, g) }

// Of returns the Guard of a context, or nil.
func Of(ctx context.Context) *Guard {
	g, _ := ctx.Value(key{}).(*Guard)
	return g
}
