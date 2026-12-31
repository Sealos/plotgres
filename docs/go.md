# In a Go application

<!--
title: Run Plotgres inside a Go application
description: Mount Plotgres as an http.Handler in your Go application with net/http, chi, Gin or Echo, below a path such as /analytics, with PostgreSQL and no container.
-->

You can mount Plotgres in your Go application, for example at `https://example.com/analytics`. The package is an `http.Handler` with the complete server and web app, so you don't need a container. You need Go 1.27.5 or later and a PostgreSQL database, version 14 or later, which can be the one your application already uses.

```sh
go get github.com/Sealos/plotgres/go
```

```go
import plotgres "github.com/Sealos/plotgres/go"

analytics, err := plotgres.New(ctx)
if err != nil {
	return err
}
defer analytics.Close()

mux := http.NewServeMux()
mux.Handle("/analytics/", analytics)
```

Set the [three env variables](#required-settings), start the application, open `http://localhost:8080/analytics` and [create the administrator](#create-the-administrator).

## Required settings

Plotgres needs three settings, as env variables or as [options](#options):

```sh
PLOTGRES_DATABASE_URL=postgres://user:password@localhost:5432/database
PLOTGRES_ENCRYPTION_KEY="<output of: openssl rand -base64 32>"
PLOTGRES_PUBLIC_URL=http://localhost:8080/analytics
```

`PLOTGRES_DATABASE_URL` is the database where Plotgres stores its own data, such as users, questions and dashboards. You can use your application's database, because Plotgres keeps its tables in [a separate schema](configuration.md#the-schema), `plotgres`. A role that can only use this schema is safer than your application's own role: see [With a PostgreSQL you already have](installation.md#with-a-postgresql-you-already-have). You add the databases that you want to query later, in the app.

`PLOTGRES_ENCRYPTION_KEY` encrypts the passwords of those databases and other secrets. Create it once, use the same key in every process, and keep a copy in a safe place. Without it, a backup of the database can't be fully restored.

`PLOTGRES_PUBLIC_URL` is the address that people open, including the path. In production, use the `https://` address. The path has to be the one where you mount the handler. Without a path, mount it with `mux.Handle("/", analytics)`.

### Create the administrator

As long as there are no users, Plotgres logs a new token each time it starts, in the field `setup_token`:

```json
{"level":"ERROR","msg":"setup needed: …","setup_token":"5dh3asVv-5r9_FjmfPoQwG2rup3wJHgiK-FkQ8L3dk4"}
```

Open the address and enter the token. [Getting started](getting-started.md) continues from here.

## Your router

Plotgres needs the whole path of a request. It also works if `http.StripPrefix` or a router has removed exactly the path of the public URL.

### net/http

This is a complete application that also stops cleanly:

```go
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	analytics, err := plotgres.New(ctx)
	if err != nil {
		return err
	}
	defer analytics.Close()

	mux := http.NewServeMux()
	mux.Handle("/analytics/", analytics)
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "Hello from the application")
	})

	server := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	// First the server, so that requests can finish. The deferred Close follows.
	shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
```

### chi

```go
router := chi.NewRouter()
router.Mount("/analytics", analytics)
```

### Gin

```go
router := gin.New()
router.Any("/analytics/*path", gin.WrapH(analytics))
own := router.Group("/", gin.Logger(), gin.Recovery())
```

`gin.Default()` adds an access log to every route, which would contain [secrets](#middleware).

### Echo

```go
router := echo.New()
router.Any("/analytics", echo.WrapHandler(analytics)) // Plotgres redirects it to the address with the slash.
router.Any("/analytics/*", echo.WrapHandler(analytics))
```

### Middleware

Keep middleware that compresses responses, sets security headers or reads request bodies away from Plotgres. It compresses its responses, sets its own headers and limits request bodies itself. In chi, put such middleware into a group with your own routes:

```go
router.Group(func(own chi.Router) {
	own.Use(middleware.Compress(5), middleware.Recoverer)
```

Leave Plotgres out of access logs that contain the whole path. Some of its paths are secrets, such as the [addresses for events from programs](daily-use.md#events-from-a-program). Plotgres logs its own requests, without these secrets.

Middleware that replaces the `http.ResponseWriter` needs a method `Unwrap` on its own writer, which returns the original one. Without it, only the [limits of your server](#limits-of-your-server) count, and a client that stalls holds its connection. The log warns about this once.

Don't wrap Plotgres in `http.TimeoutHandler`. It would cut off long queries, and hold every result in memory until it is complete.

### AI applications that sign in

If AI applications [sign in to the MCP server](reverse-proxy.md#applications-in-the-cloud), Plotgres also needs two addresses at the root of the host:

```go
mux.Handle("/.well-known/oauth-protected-resource/analytics/", analytics)
mux.Handle("/.well-known/oauth-authorization-server/analytics", analytics)
```

## Limits of your server

Plotgres sets time limits for its own requests: 30 seconds to receive a body, and 30 seconds for each write to the client. Your `ReadTimeout` and `WriteTimeout` don't cut off its queries, and its limits don't affect your other handlers.

Some limits apply to a whole connection, before a request reaches Plotgres, so you have to set them on your `http.Server`. The container uses these values:

| Setting | Value | Protects against |
|---|---|---|
| `ReadHeaderTimeout` | 10 seconds | Clients that send their headers very slowly and occupy connections |
| `IdleTimeout` | 2 minutes | Connections that stay open without requests |
| `MaxHeaderBytes` | 32 KB | Large headers that fill the memory. Go's default is 1 MB |
| Number of connections | 2,000 | Clients that open connections until your process runs out of memory or file descriptors. `http.Server` has no such limit: use [`netutil.LimitListener`](https://pkg.go.dev/golang.org/x/net/netutil#LimitListener), or set it in your reverse proxy |

## Protect the path

Plotgres has its own users and sign-in, and doesn't know who is signed in to your application. You can put your own authentication middleware in front of it:

```go
mux.Handle("/analytics/", requireEmployee(analytics))
```

People then sign in to your application first, and to Plotgres after that. If your application uses single sign-on, connect Plotgres to the same [provider](sign-in.md), so that nobody needs a second password.

Your middleware also blocks requests that don't come from a signed-in employee: [public links](sharing.md), [embedded dashboards](embedding.md), the [API and the MCP server](public-api.md), and the [route for due work](#hosts-that-pause-your-process). If you use any of these, let their paths through or leave out the middleware.

### What your application can access

**Anyone who can change your application or one of its modules can read everything in Plotgres**, including the encryption key, the database passwords and all results. The same is true for an attacker who can run code in your application. A container keeps the two apart.

In the browser, a script on any page of your application can act as the person who is signed in to Plotgres, because both have the same origin. An XSS vulnerability in your application is therefore also one in Plotgres. If that is too risky, [give Plotgres its own host name](security.md#other-applications-on-the-same-host).

Everything else in [Security](security.md) applies here too.

### The address of the client

Plotgres limits failed sign-ins per client IP address and shows the address in the history. It takes the address from `RemoteAddr` of the request. Behind [a reverse proxy](reverse-proxy.md), that is the proxy, until you name it in `PLOTGRES_TRUSTED_PROXIES`.

Middleware that sets `RemoteAddr`, such as `RealIP` of chi, works too, but only use it if your proxy always overwrites the headers that it reads. Otherwise clients can choose their address. A proxy that connects through a Unix socket counts as `127.0.0.1`.

The proxy has to forward the full path, as described in [Below a path](reverse-proxy.md#below-a-path).

## Options

You can set everything in code or with env variables. Options in code take precedence:

```go
analytics, err := plotgres.New(ctx,
	plotgres.WithDatabaseURL(databaseURL),
	plotgres.WithPublicURL("https://example.com/analytics"),
	plotgres.WithLogger(logger),
	plotgres.WithSettings(map[string]string{"PLOTGRES_SMTP_HOST": "smtp.example.com"}),
)
```

| Option | Env variable | Meaning |
|---|---|---|
| `WithDatabaseURL` | `PLOTGRES_DATABASE_URL` | Required. Database where Plotgres keeps its own data |
| `WithEncryptionKey` | `PLOTGRES_ENCRYPTION_KEY` | Required. 32 bytes in base64, from `openssl rand -base64 32` |
| `WithPublicURL` | `PLOTGRES_PUBLIC_URL` | Required. Address where people open Plotgres, including the path |
| `WithSettings` | their own names | All other [settings of Plotgres](configuration.md#all-settings), as a map |
| `WithDueWork` | `PLOTGRES_DUE_WORK` | How schedules, alerts and reports run: `DueInBackground` (default) runs them in Plotgres, `DueByRoute` only when an external caller such as cron asks for it, and `DueNever` never, so nobody can create any. See [due work](configuration.md#due-work) |
| `WithCronSecret` | `PLOTGRES_CRON_SECRET` | Secret that the caller of the route sends, at least 16 characters. Required with `DueByRoute` |
| `WithCronSeconds` | `PLOTGRES_CRON_SECONDS` | How many seconds one call to the route can take, from 15 to 3600. The default is 50 |
| `WithLogger` | | An `*slog.Logger` for [the log](#log) |
| `WithOnError` | | Function that gets the error if Plotgres can't start or stops unexpectedly |

A few things about env variables:

- `PLOTGRES_DATABASE_URL_FILE` is the path of a file that contains the database URL.
- `PLOTGRES_LISTEN_ADDRESS` is ignored, because your application does the listening.
- If you set a value or its `_FILE` variant in code, Plotgres ignores both in the environment.
- What the database URL leaves out, such as the password, comes from variables such as `PGPASSWORD` and from `~/.pgpass`, as in every program that uses pgx. If your application sets these for another database, write everything into the URL.
- To limit the memory, set `GOMEMLIMIT` for the whole application.

## Start and stop

`New` returns an error if a setting is missing or invalid. It doesn't wait for the database: Plotgres starts in the background, and requests that arrive in the meantime wait for up to 10 seconds. After that they get a response saying that Plotgres is starting.

If your application should only run with Plotgres, wait for it:

```go
if err := analytics.Ready(ctx); err != nil {
	return err
}
```

If Plotgres can't start, for example because it can't reach its database, or fails later, your application keeps running. Requests to Plotgres get a 503, the log has the reason, and the function from `WithOnError` is called. `Close` waits for that function, so don't call `Close` in it. Plotgres doesn't restart itself. Restart your application, or call `Close` and then `New` again.

The context that you pass to `New` is only for that call. To stop Plotgres, call `Close` after `Shutdown` of your server. It gives running requests 8 seconds to finish, then cancels their queries and stops the background work. New requests get a 503. `Close` returns after 20 seconds at the latest, and the database connections are closed by then. If your process exits without `Close`, schedules that were running start again two minutes later, in another process or after the restart.

Plotgres doesn't handle signals, listens on no port and doesn't change the default logger. A panic in Plotgres stops only Plotgres. As in every Go program, some errors end the whole process, such as running out of memory.

### Several instances

You can run several processes with the same database. Schedules, alerts and reports still run only once. Each process has its own [database connections](configuration.md#connections-to-the-database-of-plotgres).

One application can also have several installations, each with its own path, and its own database or [schema](configuration.md#the-schema). Call `New` for each, with options for what differs.

### Hosts that pause your process

Some hosts only give your process CPU time while it answers a request. Schedules, alerts and reports don't run there by themselves. Use `WithDueWork(plotgres.DueByRoute)` with a secret, and have something call `/analytics/api/due-work` regularly. [Due work](configuration.md#due-work) describes the route and has an example with cron.

On such a host, an email that a request causes, such as a link for a new password, can wait until the next request.

## Log

By default, Plotgres writes its log to stderr, with one JSON object per line. `PLOTGRES_LOG_LEVEL` sets the level: `debug`, `info` (default), `warn` or `error`.

With `WithLogger`, the log goes to your own `*slog.Logger`, whose handler decides about the level. The log contains no passwords, cookies or keys, except for the token for the first administrator.

## Update

Plotgres updates its tables when a new version starts. To go back to the old version, you need a backup.

1. [Make a backup](installation.md#back-up).
2. Stop all processes that use the database. In a rolling deployment, two versions would work on the same tables, which can show wrong results or lose changes.
3. Run `go get github.com/Sealos/plotgres/go@latest`, build your application and start it again.

## When to use the container

[The container](installation.md) runs the same server, separate from your application. It's the better choice if:

- people who can change your application shouldn't have access to [the data in Plotgres](#what-your-application-can-access)
- you deploy often, because each restart of your application also restarts Plotgres and cancels running queries
- you run many processes of your application, because each has its own Plotgres
- you want to update Plotgres or limit its CPU and memory separately.

## Limits

- The package doesn't include commands such as [`plotgres password-link`](sign-in.md#if-no-administrator-can-sign-in) and `plotgres export`. Run them with the [container or the binary](installation.md#without-docker) in the same version and with the same settings.
- An application with Plotgres has a binary of about 40 MB. You need no build tag and no cgo.
- `go get` only works with released versions, not with a branch. Without a version, it takes the newest release, or the newest pre-release if there is no release with the package yet.

The package is under the [licence of Plotgres](../LICENSE). `THIRD-PARTY-LICENSES.txt` in the module lists the licences of the software in the web app. If you pass on your binary, add both files and the licences of the Go modules in it.
