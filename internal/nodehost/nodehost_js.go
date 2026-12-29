//go:build nodehost

// Package nodehost lets the server run in a Node process, for the npm package. It is compiled only with the build tag
// nodehost for JavaScript, so no released program has it. The other half is in the folder node.
//
// Go has no operating system there: internal/sockets lets Node open connections, internal/jshost passes requests on,
// and this package takes the settings, the authorities for TLS and the wish to stop from JavaScript.
package nodehost

import (
	"context"
	"crypto/x509"
	"net"
	"os"
	"syscall/js"
	"time"
	_ "time/tzdata" // Windows has no files with time zones, and small images have none either.

	"github.com/Sealos/plotgres/internal/jshost"
	"github.com/Sealos/plotgres/internal/sockets"
)

// stopped ends when JavaScript wants the server to stop.
var stopped, stop = context.WithCancel(context.Background())

// Connect must be called before the server starts. It expects this in the global object plotgresHost, and adds the
// functions request, see jshost.NewRequest, and stop:
//
//	settings: [name, value][]
//	certificates: string        authorities as PEM
//	peer: string                address from which requests seem to come
//	sockets                     see node/packages/core/src/sockets.ts
func Connect() {
	host := js.Global().Get("plotgresHost")
	// Not the environment of wasm_exec.js, which has room for 8 kB.
	settings := host.Get("settings")
	for i := range settings.Length() {
		if err := os.Setenv(settings.Index(i).Index(0).String(), settings.Index(i).Index(1).String()); err != nil {
			panic(err)
		}
	}
	authorities := x509.NewCertPool()
	authorities.AppendCertsFromPEM([]byte(host.Get("certificates").String()))
	x509.SetFallbackRoots(authorities) // Go finds none by itself, so these are those of the system for it.

	sockets.Connect(host.Get("sockets"))
	host.Set("request", jshost.NewRequest(&net.TCPAddr{IP: net.ParseIP(host.Get("peer").String())}))
	host.Set("stop", js.FuncOf(func(js.Value, []js.Value) any {
		stop()
		return nil
	}))
}

// WhenAnswered gives JavaScript the function settled. It gets a callback, which is called when nothing goes on any more
// that an answer has left behind, or after some time. wait returns then.
func WhenAnswered(wait func(context.Context)) {
	js.Global().Get("plotgresHost").Set("settled", js.FuncOf(func(_ js.Value, arguments []js.Value) any {
		callback := arguments[0]
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), longestWork)
			defer cancel()
			wait(ctx)
			callback.Invoke()
		}()
		return nil
	}))
}

// longestWork is a little more than a message to an email server can take.
const longestWork = 45 * time.Second

// UntilStopped returns a context that ends when JavaScript calls stop.
func UntilStopped(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	context.AfterFunc(stopped, cancel)
	return ctx, cancel
}
