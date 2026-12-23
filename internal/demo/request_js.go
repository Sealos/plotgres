package demo

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"syscall/js"
)

// client reaches the server of this program. With a dialer of its own, the transport
// does not use the fetch function of the browser.
var client = &http.Client{
	Transport: &http.Transport{
		DialContext:        new(net.Dialer).DialContext,
		DisableCompression: true,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// request sends a request to the server. Its arguments are the method, the URL, the
// headers as an array of pairs, the body or null, and the callbacks
//
//	onHead(status, headers), onData(bytes), onEnd(error or null)
//
// It returns a function that gives the request up.
func request(_ js.Value, arguments []js.Value) any {
	method, url, headers := arguments[0].String(), arguments[1].String(), arguments[2]
	onHead, onData, onEnd := arguments[4], arguments[5], arguments[6]
	var body []byte
	if !arguments[3].IsNull() {
		body = toBytes(arguments[3])
	}
	header := make(http.Header)
	for i := range headers.Length() {
		header.Add(headers.Index(i).Index(0).String(), headers.Index(i).Index(1).String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	var release js.Func
	release = js.FuncOf(func(js.Value, []js.Value) any {
		cancel()
		return nil
	})
	go func() {
		defer release.Release()
		defer cancel()
		if err := send(ctx, method, url, header, body, onHead, onData); err != nil {
			onEnd.Invoke(err.Error())
			return
		}
		onEnd.Invoke(js.Null())
	}()
	return release
}

func send(ctx context.Context, method, url string, header http.Header, body []byte, onHead, onData js.Value) error {
	r, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header = header
	response, err := client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	pairs := js.Global().Get("Array").New()
	for name, values := range response.Header {
		for _, value := range values {
			pairs.Call("push", js.ValueOf([]any{name, value}))
		}
	}
	onHead.Invoke(response.StatusCode, pairs)
	buffer := make([]byte, 64<<10)
	for {
		n, err := response.Body.Read(buffer)
		if n > 0 {
			onData.Invoke(fromBytes(buffer[:n]))
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
