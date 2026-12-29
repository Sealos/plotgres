// Package demo lets the server run in a browser, for the demo on the website. Its
// files are compiled only for JavaScript hosts, so no released program has them.
//
// Nothing in the server knows about it. In a browser, Go's net package connects only
// within the program. This package listens there as three PostgreSQL servers, which are
// PGlite, and gives JavaScript a function that sends requests to the HTTP server.
//
// The other half is in web/demo.
package demo

import (
	"syscall/js"

	"github.com/Sealos/plotgres/internal/jshost"
)

// Connect must be called before the server starts. It expects this in the global
// object plotgresDemo, and adds the function request to it:
//
//	databases: { address, exclusive, version, login, turn }[]
//	connect(index): Promise<void>
//	execute(index, message, onData): Promise<void>
//	restart(index): void
func Connect() {
	host := js.Global().Get("plotgresDemo")
	databases := host.Get("databases")
	turns := make(map[int]chan struct{}) // Databases with the same number take turns.
	for i := range databases.Length() {
		settings := databases.Index(i)
		turn := settings.Get("turn").Int()
		if turns[turn] == nil {
			turns[turn] = make(chan struct{}, 1)
		}
		serve(&database{
			host: host, index: i, turn: turns[turn],
			exclusive: settings.Get("exclusive").Bool(),
			version:   settings.Get("version").String(),
			login:     settings.Get("login").String(),
		}, settings.Get("address").String())
	}
	host.Set("request", jshost.NewRequest(nil))
}
