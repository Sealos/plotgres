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
	"errors"
	"syscall/js"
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
	host.Set("request", js.FuncOf(request))
}

// await waits for a promise.
func await(promise js.Value) error {
	done := make(chan error, 1)
	resolved := js.FuncOf(func(js.Value, []js.Value) any {
		done <- nil
		return nil
	})
	defer resolved.Release()
	rejected := js.FuncOf(func(_ js.Value, reasons []js.Value) any {
		done <- errors.New(js.Global().Get("String").Invoke(reasons[0]).String())
		return nil
	})
	defer rejected.Release()
	promise.Call("then", resolved, rejected)
	return <-done
}

func toBytes(array js.Value) []byte {
	data := make([]byte, array.Get("length").Int())
	js.CopyBytesToGo(data, array)
	return data
}

func fromBytes(data []byte) js.Value {
	array := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(array, data)
	return array
}
