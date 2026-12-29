//go:build !(js && nodehost)

// Package sockets opens the connections of the server to everything outside. There are two implementations: this one
// uses the operating system, and the other one Node.js, for Plotgres in a Node process. See
// docs/adr/0064-in-a-node-process.md. Which addresses may be contacted is decided in pgdial.
package sockets

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var dialer = net.Dialer{KeepAliveConfig: net.KeepAliveConfig{
	// Finds a server that vanished before the next user waits for it.
	Enable: true, Idle: 15 * time.Second, Interval: 5 * time.Second, Count: 3,
}}

// Dial connects to an address, which is not a name.
func Dial(ctx context.Context, network, address string) (net.Conn, error) {
	return dialer.DialContext(ctx, network, address)
}

// Lookup returns the addresses of a name.
func Lookup(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
}

// Use makes pgconn connect like this package. Here it does so by itself.
func Use(*pgconn.Config) {}
