# 64. In a Node process

Status: accepted. It builds on [8](0008-outbound-connections.md), [15](0015-demo.md) and [63](0063-below-a-path.md).

## Context

Many teams have an application in Node.js and one PostgreSQL, and nobody who wants to run another container. Tools such as dashboards for job queues are a middleware there: one line, and the tool is below a path of the application. Plotgres is a Go server, which such an application cannot call.

The [demo](0015-demo.md) already runs the same server as WebAssembly in a browser. In Node, it can also open connections. So the first version of the packages had only that. It worked everywhere, but needed five to eight times the memory of the program, and answered a quarter of the queries.

## Decision

- **The packages bring the Go program for the usual systems and start it as a child process.** It is the program of the release, byte for byte, with the web app inside.
- **Where that is not possible, the same server runs as WebAssembly** in a worker thread, so that its work does not stop the application. It is always in `@plotgres/core`. There is no second implementation of anything.
- For the application, nothing differs but the speed and the memory. Both versions take the same messages from the same code (`messages.ts`), and all tests run with both.
- **What only WebAssembly in Node needs is in no program**: it has the build tag `nodehost` and `GOOS=js`. `GOOS=js` alone is the demo. A test looks at the packages of every build.
- **Three places know about WebAssembly**, each with one implementation for the operating system and one for Node: `internal/sockets` opens connections and looks up names, `untilStopped` in `cmd/plotgres` waits for the end, and `internal/nodehost` takes the settings and authorities from JavaScript. `internal/jshost` passes requests on, for the demo too.

### Which one runs

- Each system has a package of its own, such as `@plotgres/linux-x64`, with `os` and `cpu`. They are optional dependencies of the core with exactly its version, so a package manager installs only the one that fits. No script runs at the installation, and nothing is downloaded later. The program is static, so there is one for glibc and musl.
- **The first thing that the program does is to say hello.** It has not read a setting then. If the hello does not come, because the package is missing, the file may not be executed, or the system ends it, the WebAssembly takes over, and the log says why. **After the hello, nothing takes its place**: the reason of a failure is then a setting or the database, and a second attempt would hide it and start twice.
- `runAs` or `PLOTGRES_RUN_AS` asks for one of the two. If that one is not possible, it is an error.
- The packages do not change files in `node_modules`, for example to make the program executable.

### The program and the application

- **They speak through the standard input and output of the program.** There is no port, no socket with a name and no temporary file, so there is nothing that another user could connect to, no secret for that, no path that is too long, and nothing that is left after a crash. Node makes these pipes before the program starts, and closes its ends when it starts anything else.
- It is a small protocol of our own (`internal/nodepipe`): frames with the number of a request, which are the messages that the worker gets too. Requests go through Go's HTTP client and server inside the program, as in the other version, so all limits are the same. Many requests share the pipe, and at most 256 kB of each answer wait for its client.
- No frame that Node sends has more than 1 MB, and the program refuses larger ones, except the settings. A body goes in parts of at most 256 kB, each when the server wants it, also if the application has all of it in memory. So the limits for bodies count before the program has room for them.
- Whether something goes on after an answer, such as an email, is also asked through the pipe ([ADR 65](0065-due-work-by-a-route.md)). An address for that would show whether an account exists.
- **The program ends when its input ends**, and the operating system sees to that, however the application ends. Then it cancels its queries and hands back its work in the background. This took 0.2 seconds in tests, and after 5 seconds it ends in any case. On Windows, Node ends it together with the application, so it can do neither: a query goes on until PostgreSQL has finished it or its time limit ends it, and work in the background goes on elsewhere when its lease ends. It is not detached, and nothing watches process numbers.
- It ignores the signals that a terminal or a supervisor sends to all processes at once, because the application decides what they mean. `close()` sends a message, which also works on Windows.
- **The settings come through the pipe, after the hello.** The arguments have only `in-node`, and the environment has nothing of the application. On Windows, Node adds the folders of the system and the name of the user. The program refuses settings that do not begin with `PLOTGRES_`.
- This mode can be started only with that argument, not with a variable, and it needs a pipe. It listens nowhere, so a program that someone starts like this by mistake does nothing but wait.

What protects against whom:

| Who | What they can do |
|---|---|
| Other users of the machine | They see that the program runs, and its path. They cannot connect to it, read its environment or memory, or end it. A test tries that in a container |
| The same user, and root | Everything, as with every process of their own. They could also read the memory of the application, which has the same secrets |
| The application and its packages | Everything. See [the guide](../node.md#security) |

### Connections of the WebAssembly

- Go's `net` package connects only within the program in JavaScript. So Node opens every connection to the outside. **The policy of [ADR 8](0008-outbound-connections.md) stays in Go**: `pgdial` looks up a name with Node, checks each address, and connects to that address. `internal/sockets` and its JavaScript both refuse a name, so nothing can be looked up a second time without a check. TLS and SSH are in Go too.
- A connection of Go that nobody gave a dialer reaches only the program itself. Go's HTTP client would use `fetch` in this case, so the worker has none.
- Node stops reading from a connection when 256 kB wait for Go, and Go waits when Node's own buffer is full. There is one callback for each kind of event, and not for each connection, so none can be forgotten.

### Authorities for TLS

- Both versions get one list, with `x509.SetFallbackRoots`: what Node trusts, with `NODE_EXTRA_CA_CERTS`, and what the system does. In the program it replaces the list that Go would read, so that a connection does not depend on which version runs. Small images have no list of their own, and get that of Node.
- Before version 22.15, Node cannot tell what the system trusts, so only its own list counts, in both versions.
- The container and the program alone trust only the system. On macOS and Windows, they also ask it to check the certificate, and the packages do not.

### Requests

- Requests go through Go's HTTP client and server inside the program, as in the demo, so limits, time limits and the end of the server are the same. Bodies and answers are streams. At most 256 kB of an answer wait for a client.
- **The server sees each request come from 192.0.2.1**, which is reserved for examples, and trusts this address as a proxy. The JavaScript adds the address of the connection to `X-Forwarded-For`. So `PLOTGRES_TRUSTED_PROXIES` works as always, and a proxy on 127.0.0.1 is not trusted unless somebody names it. With 127.0.0.1 for the requests of the program itself, everyone who connects from there could choose an address.
- A framework that knows the address from its own list of proxies can say it. Settings with which it believes everybody do not count.
- **A body that something has read before** is written again only if it is certain: as JSON or as a form, with the length that the client sent, and without numbers that JavaScript changes. Otherwise the request fails and says what to change.

### Two forms and several packages

- `@plotgres/core` has two forms of the same handler: for the request and response of Node, and for those of the web standards. Every framework that we looked at has one of them.
- The adapters for Express, Fastify, Koa, Hono, NestJS and Next.js are packages of their own, because each needs the types of its framework. They know the original address, where the framework has a body that was read, whom it trusts, and when it ends. Others are a few lines in [the guide](../node.md#other-frameworks).
- All have one version, that of Plotgres, and need exactly the same version of the core.

### Settings and life

- Settings are options or variables, whose names all begin with `PLOTGRES_`. Nothing else of the environment reaches the server: it can be about the application, such as `DATABASE_URL`, or `PGPASSWORD`, which the PostgreSQL driver would read.
- **`DEBUG` is the only variable without `PLOTGRES_` in front that counts.** Everybody who looks for a fault in an application with Node tries it first, and there it has to name `plotgres` itself, so it cannot be about something else, as `DATABASE_URL` can. The package turns it into `PLOTGRES_LOG_LEVEL=debug`, if no level is set. The server never sees it, and the Go program alone does not read it.
- There is one instance in a process of Node for each database and schema. Development servers load modules again and again, and would otherwise start one each time.
- If the server ends by itself, it is not started again. A wrong setting would do so for ever, and whoever runs the application has something that restarts it.
- The packages listen for no signal, because that would change how the application ends.

## What it costs

Medians of 7 runs in turns, on 30 December 2026, in containers with Linux and Node 24 on an Apple M-series processor, while other programs ran on it. `node/test/measure.ts` measures it. The first number of the memory is that of the application with Express, and the second that of the program.

| | As a program | As WebAssembly | The program alone |
|---|---|---|---|
| Memory at the start | 74 + 37 MB | 269 MB | 36 MB |
| Memory after 8 seconds of queries | 186 + 63 MB | 380 MB | 63 MB |
| Ready after | 0.45 s | 0.93 s | 0.41 s |
| Sign-in | 31 ms | 51 ms | 29 ms |
| A chart with 4 rows | 3.7 ms | 5.6 ms | 3.2 ms |
| 2,000 rows | 5.9 ms | 11 ms | 5.6 ms |
| 50,000 rows | 49 ms | 123 ms | 67 ms |
| Queries a second, six at a time | 990 | 510 | 1,390 |

- The number of queries depends most on what else runs: it was between 840 and 1,270 for the program in Node, and between 980 and 1,460 for the program alone. On 29 December, with less work beside it, the program alone had 2,230.
- **The way through Node costs a third of the queries**, and nearly nothing for one at a time. The large result is faster than alone, perhaps because the program passes it on in larger parts. We did not look into it.
- The memory of Node grows under load, because all answers pass through it. Most of it is probably garbage that it has not collected yet: we did not check.

### The memory of the WebAssembly

Of the memory at the start, 47 MB are Node, and about 60 MB the WebAssembly file, which V8 keeps because it compiles each function only when it is called. The memory of Go itself is 38 MB, and 80 MB under load. What helped, and what did not:

- **To unpack the file into one buffer of the right size** and compile that: 107 MB after compiling, in place of 151 to 189 with a stream, which leaves pieces that the process never gives back.
- **A limit for new objects in the worker** (`maxYoungGenerationSizeMb: 12`): 40 MB less under load, and not slower.
- The flags of the demo make the file only 5% smaller and save about 10 MB, but calculations take a third longer. So the packages have the flags of the program.
- `GOGC` and `GOMEMLIMIT` changed less than two runs differ, so their defaults stay. `memoryLimitMegabytes` sets the second one.
- Without the web app in the file, about 13 MB would be saved. It would then have to come from about 500 files at each start.

Sizes: the WebAssembly has 53 MB, and 11 MB with Brotli. The programs have 30 to 33 MB, and are downloads of 12 to 14 MB. An installation has the core and one program: 24 MB to download, and 41 to 44 MB on the disk.

## Alternatives

- **Only WebAssembly**, as at first: the numbers above say what that costs.
- **Only the program** would leave out the hosts that let an application start no other one, systems without a package, and everybody whose package manager left the package out.
- **A Unix socket in a folder of its own**, and a named pipe on Windows: Node could use its HTTP client. But there is the folder to make, to protect and to remove, paths can have only 104 bytes on a Mac, the folder for temporary files can be missing, and Go has no named pipes in its library.
- **A port on 127.0.0.1 with a secret** is open to every user of the machine, who can also fill it with connections.
- **To download the program at the installation or at the start** fails in networks without a way out, and is what attackers do too.
- **A client of the API** still needs the container.
- **A native addon** (Go as a C library) needs a build for each system and version of Node. Go's runtime would share the process with that of Node, with its own signals and threads, and a crash would end the application.
- **To write the server again in TypeScript** would be a second one, with its own mistakes in security.
- **One package with all adapters** would need the types of all frameworks, or none.

## Consequences

- **The program has a limit of its own for memory and processors**: it uses all processors, and its memory is not that of Node. In a container both count together.
- If the application gives up rights after its start (`process.setuid`), the program keeps those from before.
- Every platform is another file that has to work. Tests in CI start those for Linux on x64, for Windows on x64 and for macOS on x64. That for macOS on arm64 is tried by hand, and Windows on arm64 by nobody.
- Like the program alone, that in the package has no certificate of Apple or Microsoft. npm does not mark what it installs as coming from the internet, so macOS starts it. A virus scanner or a policy can refuse it, and then the WebAssembly runs.
- **Whoever can change the application can read the encryption key and all data.** The container separates them, and this cannot.
- New code that connects somewhere has to use `pgdial`, or it does not work as WebAssembly. The tests of the packages find this only for what they try.
- The authorities are those at the start.
- `plotgres password-link`, `export` and `apply` still need the container or the program of the release. The packages do not say how to start theirs.
