//go:build !webapp

// Package web contains the built web app.
package web

import "io/fs"

// Files returns nil: without the webapp build tag, the backend compiles and
// runs its tests without a web build.
func Files() fs.FS { return nil }
