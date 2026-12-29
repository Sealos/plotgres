# 64. In a Node process

Status: accepted. It builds on [8](0008-outbound-connections.md), [15](0015-demo.md) and [63](0063-below-a-path.md).

## Context

Many teams have an application in Node.js and one PostgreSQL, and nobody who wants to run another container. Tools such as dashboards for job queues are a middleware there: one line, and the tool is below a path of the application. Plotgres is a Go server, which such an application cannot call.

The [demo](0015-demo.md) already runs the same server as WebAssembly in a browser. In Node, it can also open connections.

## Decision

- **The npm packages have the whole server, compiled to WebAssembly**, with the web app inside. It runs in a worker thread, so that its work does not stop the application. There is no second implementation of anything.
- **The program that people install does not change.** What only Node needs has the build tag `nodehost` and `GOOS=js`. `GOOS=js` alone is the demo. A test looks at the packages of every build.
- **Three places know about it**, each with one implementation for the operating system and one for Node: `internal/sockets` opens connections and looks up names, `untilStopped` in `cmd/plotgres` waits for the end, and `internal/nodehost` takes the settings and authorities from JavaScript. `internal/jshost` passes requests on, for the demo too.

### Connections

- Go's `net` package connects only within the program in JavaScript. So Node opens every connection to the outside. **The policy of [ADR 8](0008-outbound-connections.md) stays in Go**: `pgdial` looks up a name with Node, checks each address, and connects to that address. `internal/sockets` and its JavaScript both refuse a name, so nothing can be looked up a second time without a check. TLS and SSH are in Go too.
- A connection of Go that nobody gave a dialer reaches only the program itself. Go's HTTP client would use `fetch` in this case, so the worker has none.
- Node stops reading from a connection when 256 kB wait for Go, and Go waits when Node's own buffer is full. There is one callback for each kind of event, and not for each connection, so none can be forgotten.
- Go finds no authorities for TLS there. It gets those of Node with `x509.SetFallbackRoots`, so also those of `NODE_EXTRA_CA_CERTS`.

### Requests

- Requests go through Go's HTTP client and server inside of the program, as in the demo, so limits, time limits and the end of the server are the same. Bodies and answers are streams. At most 256 kB of an answer wait for a client.
- **The server sees each request come from 192.0.2.1**, which is reserved for examples, and trusts this address as a proxy. The JavaScript adds the address of the connection to `X-Forwarded-For`. So `PLOTGRES_TRUSTED_PROXIES` works as always, and a proxy on 127.0.0.1 is not trusted unless somebody names it. With 127.0.0.1 for the requests of the program itself, everyone who connects from there could choose an address.
- A framework that knows the address from its own list of proxies can say it. Settings with which it believes everybody do not count.
- **A body that something has read before** is written again only if it is certain: as JSON or as a form, with the length that the client sent, and without numbers that JavaScript changes. Otherwise the request fails and says what to change.

### Two forms and several packages

- `@plotgres/core` has two forms of the same handler: for the request and response of Node, and for those of the web standards. Every framework that we looked at has one of them.
- The adapters for Express, Fastify, Koa, Hono, NestJS and Next.js are packages of their own, because each needs the types of its framework. They know the original address, where the framework has a body that was read, whom it trusts, and when it ends. Others are a few lines in [the guide](../node.md#other-frameworks).
- All have one version, that of Plotgres, and need exactly the same version of the core.

### Settings and life

- Settings are options or variables, whose names all begin with `PLOTGRES_`. Nothing else of the environment reaches the worker: it can be about the application, such as `DATABASE_URL`, or `PGPASSWORD`, which the PostgreSQL driver would read.
- There is one instance in a process for each database and schema. Development servers load modules again and again, and would otherwise start one each time.
- If the server ends by itself, it is not started again. A wrong setting would do so for ever, and whoever runs the application has something that restarts it.
- The packages listen for no signal, because that would change how the application ends.

## What it costs

Medians of 5 runs in turns, on 29 December 2026, in containers with Linux and Node 24 on an Apple M-series processor, while other programs ran on it. `node/test/measure.ts` measures it.

| | In Node, with Express | The program |
|---|---|---|
| Memory at the start | 274 MB | 36 MB |
| Memory after 8 seconds of queries | 397 MB | 76 MB |
| Ready after | 0.8 s | 0.3 s |
| Sign-in | 50 ms | 25 ms |
| A chart with 4 rows | 4.6 ms | 1.7 ms |
| 2,000 rows | 9.5 ms | 4.8 ms |
| 50,000 rows | 119 ms | 61 ms |
| Queries a second, six at a time | 580 | 2,230 |

Of the memory at the start, 47 MB are Node, and about 60 MB the WebAssembly file, which V8 keeps because it compiles each function only when it is called. The memory of Go itself is 38 MB, and 80 MB under load. What helped, and what did not:

- **To unpack the file into one buffer of the right size** and compile that: 107 MB after compiling, in place of 151 to 189 with a stream, which leaves pieces that the process never gives back.
- **A limit for new objects in the worker** (`maxYoungGenerationSizeMb: 12`): 40 MB less under load, and not slower.
- The flags of the demo make the file only 5% smaller and save about 10 MB, but calculations take a third longer. So the packages have the flags of the program.
- `GOGC` and `GOMEMLIMIT` changed less than two runs differ, so their defaults stay. `memoryLimitMegabytes` sets the second one.
- Without the web app in the file, about 13 MB would be saved. It would then have to come from about 500 files at each start.

The server has 53 MB, and 11 MB with Brotli.

## Alternatives

- **To start the Go program as a child process** needs a file for each system and processor, and a port or a socket. It would be faster and smaller. But many hosts allow no other program, its end and its log have to be watched, and packages with programs inside are what scanners warn about.
- **A client of the API** still needs the container.
- **A native addon** (Go as a C library) needs a build for each system and version of Node. Go's runtime would share the process with that of Node, with its own signals and threads, and a crash would end the application.
- **To write the server again in TypeScript** would be a second one, with its own mistakes in security.
- **One package with all adapters** would need the types of all frameworks, or none.

## Consequences

- It needs five to eight times the memory, and one processor does everything, so it answers a quarter of the queries. The guide says when the container is better.
- **Whoever can change the application can read the encryption key and all data.** The container separates them, and this cannot.
- New code that connects somewhere has to use `pgdial`, or it does not work in Node. The tests of the packages find this only for what they try.
- The authorities are those at the start.
- `plotgres password-link`, `export` and `apply` need the program or the container.
