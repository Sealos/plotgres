# 69. In a Go program

Status: accepted. It builds on [63](0063-below-a-path.md), [64](0064-in-a-node-process.md) and [65](0065-due-work-by-a-route.md).

## Context

Applications in Node.js can have Plotgres below a path. Those in Go could not, although Plotgres is written in it: all of its code is in `internal`, which nobody else may import, and the web app is built and not in Git.

## Decision

- **The package is a second module in this repository, in the folder `go`**, with the path `github.com/Sealos/plotgres/go` and the name `plotgres`. Go lets it use `internal` of the main module, because its path begins with the same words. So there is one server, and the only thing that others can depend on is the small package.
- **The built web app is only in the commit of a release**, to which the tag `go/v1.2.3` leads. It has 7 MB in 516 files, which would come to the history of `master` with every change. No branch has that commit. `scripts/go-package.sh` makes it from the commit of `v1.2.3`.
- **On `master`, a page that says that the web app is missing takes its place**, in the same folder. So nothing but the files differs, and there is no build tag. The program has one (`webapp`), but whoever runs `go get` should not have to know of it.
- **On `master`, `go/go.mod` has a `replace` for the main module.** Go ignores it for those who import the package, so it cannot be fetched from a branch: the version that it needs does not exist. In the commit of a release it is gone, and the main module is needed in the version of the same number. A `go.work` would have changed what commands at the root do, also in the Dockerfile.
- The zip of the module has the `LICENSE` of the repository, which Go puts into every module in a folder that has none. `THIRD-PARTY-LICENSES.txt` is only about the web app: Go fetches the other modules from where they are, with their licences.

### In the process of somebody else

`internal/app` puts the server together. `Serve` is for the program and `Embed` for this package, with the same areas and the same `http.Handler`. What differs is what belongs to a whole process or a whole server.

- **It changes nothing that is there once in a process**: no signals, no `os.Exit`, no default logger, no standard output, no limit of memory, no list of authorities.
- **A panic ends only Plotgres.** In a request, the server has always caught it. Elsewhere, it would end the application. So every goroutine runs through `internal/guard`, which stops this instance and tells the application. Without a `Guard`, as in the program, a panic ends the process as before, and a container starts again. A test counts the goroutines without one, and the list there says which are so small that they need none.
- **`New` returns before the start is over**, like `plotgres()` in Node.js: an application does not wait for the tables of Plotgres, and works without them. Requests wait for up to 10 seconds. After a failure, they get 503, and it does not start again by itself.
- **The context of `New` does not stop anything later.** Many people give a function such as this one a context with a time limit, and cancel it on return.
- `Close` does what the program does after SIGTERM, with the same 8 seconds. It returns after 20 in any case, because a goroutine cannot be ended from outside.

### The server of the application

| What `internal/server` sets for its own server | In an application |
|---|---|
| Time for a body, 30 seconds | The same, for each request |
| Time for each write, 30 seconds, and none for the whole answer | The same. It replaces the limits of the application, which would cut queries |
| Cancelling requests at the end | The same, with a context for each request |
| Time for the header, for connections without a request, size of the header | Only the application can set them, see [the guide](../go.md#limits-of-your-server) |
| At most 2,000 connections, of which the one that was idle longest goes first | As above |

- **Middleware can hide the connection**, if its writer has no `Unwrap`. Then the time limits of Plotgres count for nothing, and the log says so once. Such a request is served all the same. To keep the limits all the same would take a second goroutine for each request and a copy of every write: a lot of code in the busiest place, for a mistake of the middleware.
- **`Close` depends on no request.** After 8 seconds it cuts them off, and 2 seconds later it goes on without those that still hang on their client. If the pool of the database then waits for a query, its connections are cut. So what hangs holds nothing but itself, and `Close` returns an error.
- Between two writes there is no deadline. HTTP/2 ends an answer at its deadline even if nobody writes, and a query can pause for longer than 30 seconds. The program speaks only HTTP/1.1, where a deadline counts only during a write, so this never happened there.
- `Close` waits for the application's function for errors, which is not called later. If that function panics, the log says so, because the application could not catch it.
- A framework can catch the panic with which a handler tells `net/http` to cut an answer off, and end the answer as if it were whole. So the connection cannot be written to any more before that panic goes on. Otherwise a part of an export would look like all of it.
- A path that `http.StripPrefix` took off comes back, but only if it is exactly that of `PLOTGRES_PUBLIC_URL`, by the address as it was sent.
- Middleware can put an address without a port into `RemoteAddr`. It counts. The program never sees one.

### Different from Node.js on purpose

- **There can be two instances for one database in a process.** In Node.js there is one, because development servers load modules again and again. Nothing does that in Go.
- `PGPASSWORD` and the other variables of PostgreSQL count for what the database URL leaves out. The driver reads them, and a package cannot take them out of the environment of its application. For databases that people connect in Plotgres, they never count.
- There is no `waitUntil`. No common host for Go has something like it. With due work by a route, an email about an account can wait until the process gets time again.
- There is no option for memory, because the limit of Go is for the whole process.
- `DEBUG` means nothing in Go.

## Alternatives

- **A repository of its own** for the package would need everything from `internal` in a place that others can import, or a copy of it.
- **The web app on `master`**, or in Git LFS, which `go get` does not read.
- **A program as a child process**, as in Node.js, keeps the memory apart. But Go would have to bring programs for every system, and the server is a library already.
- **To download the web app at the start** fails in networks without a way out.

## Consequences

- **Whoever can change the application can read the encryption key and all data**, as in Node.js.
- The versions of the modules that both need are chosen by Go: the newer one wins. So an application can run Plotgres with a newer pgx than we have tried.
- The tag of a release cannot be corrected. The proxy of Go keeps what it saw first, so a mistake needs a new version.
- A goroutine that a dependency starts has no guard.
- pkg.go.dev shows no documentation for the package, because it does not know the Commons Clause as a licence. The guide has to be complete.
