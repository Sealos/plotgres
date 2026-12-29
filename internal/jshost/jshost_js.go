// Package jshost connects the HTTP server with JavaScript, where Go's net package connects only within the program.
// Both hosts of the server use it: internal/demo in a browser, and internal/nodehost in a Node process. It is compiled
// only for them, so no released program has it.
package jshost

import (
	"errors"
	"syscall/js"
)

// Await waits for a promise. JavaScript has to settle every one, also if nobody needs it any more.
func Await(promise js.Value) (js.Value, error) {
	type result struct {
		value js.Value
		err   error
	}
	done := make(chan result, 1)
	resolved := js.FuncOf(func(_ js.Value, values []js.Value) any {
		done <- result{value: values[0]}
		return nil
	})
	defer resolved.Release()
	rejected := js.FuncOf(func(_ js.Value, reasons []js.Value) any {
		done <- result{err: errors.New(js.Global().Get("String").Invoke(reasons[0]).String())}
		return nil
	})
	defer rejected.Release()
	promise.Call("then", resolved, rejected)
	r := <-done
	return r.value, r.err
}

// ToBytes copies a Uint8Array.
func ToBytes(array js.Value) []byte {
	data := make([]byte, array.Get("length").Int())
	js.CopyBytesToGo(data, array)
	return data
}

// FromBytes copies data into a new Uint8Array.
func FromBytes(data []byte) js.Value {
	array := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(array, data)
	return array
}
