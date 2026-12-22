# Backend language spike: Go and Rust

Date: 2026-12-22. Issue: #3. Throwaway prototypes; the code is not part of the repository.

## Conclusion

**Recommendation: Go.** Both languages meet the memory targets by a wide margin, so memory does not decide this. Go has two advantages that matter for this product: pgx can request text results for parameterised queries, which covers every PostgreSQL type without a decoder per type, and rebuilds take a fraction of a second.

**Main counterargument:** Rust used about 5 times less memory (4 MB against 22 MB peak with 20 clients), its binary is about a third of the size, and its throughput varied less between rounds. If a memory footprint in single-digit megabytes were a product goal in itself, Rust would win.

The throughput results favour Go, but they are the weakest part of this spike (see [Limitations](#limitations)). They should not be used as the reason for the choice.

## Prototypes

Both have the same behaviour:

- `GET /healthz`
- `GET /` serves an embedded 1 MiB file
- `GET /query?rows=N` runs a parameterised query through a pool of 20 connections and streams NDJSON in chunks of about 32 KiB. The columns are `int8`, `numeric`, `text`, `timestamptz` and `jsonb`.
- Client disconnect cancels the query on the server and keeps the pooled connection.
- Encoding is chosen at runtime from the column type. `numeric` is sent as a JSON string to keep its precision.
- `mode=text` is an extra path that forwards PostgreSQL's own text representation.

For 200,000 rows, the output of the two was identical once `created_at` was removed. Timestamps differ only in trailing zeros.

| | Go | Rust |
|---|---|---|
| Toolchain | Go 1.27.5 (`golang:1.27.5-alpine`) | Rust 1.100.1 (`rust:1.100.1-alpine`, musl) |
| HTTP | `net/http` | axum 0.8.9, tokio 1.55.0 |
| PostgreSQL | pgx 5.13.0 with pgxpool | tokio-postgres 0.7.19, deadpool-postgres 0.15.0 |
| TLS to PostgreSQL | standard library, linked in | rustls 0.23.49 with ring, linked in |
| Build | `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` | `cargo build --release --locked`, thin LTO, 1 codegen unit, stripped |
| Final image | `scratch` | `scratch` |
| Source size, non-blank and non-comment lines | 202 | 238 |
| Third-party packages | 6 modules | 190 lock file entries, including the project and other platforms; 146 resolved for Linux arm64 |

TLS was linked in but not used: all connections were plaintext on a private container network.

## Method

- Host: Apple silicon Mac, Docker through OrbStack (Linux arm64 VM, 12 CPUs, 31 GB).
- Database: PostgreSQL 18.7 in its own container without CPU limit, `shared_buffers=512MB`, `jit=off`, `max_parallel_workers_per_gather=0`, `synchronize_seqscans=off`. The table has 1,000,000 rows (167 MB) and was prewarmed.
- Application: `--cpus 1 --memory 256m --memory-swap 256m`, a new container for each test.
- Client: a small Go program in a separate container without CPU limit. It counts rows and failures. Every run returned exactly 1,000,000 rows with no failures.
- **Memory metric: process RSS from `/proc/<pid>/status`, for both languages.** `VmRSS` is used for idle and `VmHWM` for peak. RSS includes the mapped pages of the binary. The cgroup `memory.peak` is given as a second view.
- CPU: `usage_usec` from the cgroup `cpu.stat`.
- Seven rounds, with the order of the variants rotated in each round.

Commands, with placeholders in angle brackets:

```sh
docker build -t plotgres-spike-<variant> <dir>
docker run -d --name plotgres-spike-app --network plotgres-spike-net \
  --cpus 1 --memory 256m --memory-swap 256m -e DATABASE_URL=<url> plotgres-spike-<variant>
load get 'http://plotgres-spike-app:8080/query?rows=1000000' 1    # one client
load get 'http://plotgres-spike-app:8080/query?rows=50000' 20     # 20 clients
load startup /app                                                 # start process, poll /healthz
```

### Host load

Other unrelated work was running on the machine. One-minute load average during each round (12 CPUs):

| Round | Load | Used in the tables |
|---|---|---|
| 0 | 6–8 | yes |
| 1 | 4–5 | yes |
| 2 | 3–4 | yes |
| 3 | 6–7 | yes |
| 4 | 16–53 | **affected, excluded** |
| 5 | 23–47 | **affected, excluded** |
| 6 | 6–9 | yes |

The tables show the median and range of the five other rounds. Including rounds 4 and 5 changes no median by more than about 16%, but widens the ranges. An earlier trial round at a load above 100 was discarded.

## Results

### Size and startup

| | Go | Rust | Rust with mimalloc |
|---|---|---|---|
| Static binary, arm64 | 11.47 MB | 4.07 MB | 4.21 MB |
| Final image | 11.5 MB | 4.07 MB | 4.21 MB |
| Process start to healthy, 10 runs | 7.9 ms (5.3–16.7) | 4.5 ms (2.8–7.3) | 4.7 ms (3.0–8.6) |

Sizes include the 1 MiB asset. Startup includes opening one database connection. Load was between 7 and 8.

### Memory and streaming

Median (range) of five rounds. MB here means MiB.

| | Go | Rust | Rust with mimalloc |
|---|---|---|---|
| Idle RSS, MB | 10.4 (10.3–10.5) | 2.1 (2.1–2.1) | 8.2 (8.2–8.3) |
| of which anonymous | 1.9 | 0.2 | 6.2 |
| **1 client, 1M rows**: peak RSS, MB | 15.9 (15.5–16.5) | 2.5 (2.3–2.7) | 10.4 (10.3–10.4) |
| cgroup peak, MB | 9.3 (8.3–20.1) | 4.5 (4.3–6.0) | 10.4 (9.2–13.6) |
| duration, s | 0.42 (0.39–0.66) | 0.57 (0.56–0.61) | 0.51 (0.50–0.52) |
| million rows/s | 2.40 (1.52–2.57) | 1.77 (1.63–1.80) | 1.95 (1.92–1.99) |
| application CPU, s | 0.37 (0.35–0.62) | 0.54 (0.53–0.58) | 0.49 (0.48–0.49) |
| **20 clients, 50k rows each**: peak RSS, MB | 21.9 (20.7–27.4) | 4.0 (3.8–4.2) | 12.7 (12.5–14.8) |
| cgroup peak, MB | 14.5 (13.2–20.3) | 4.1 (3.7–4.5) | 13.5 (11.8–17.9) |
| duration, s | 0.43 (0.40–0.63) | 0.62 (0.61–0.64) | 0.58 (0.56–0.58) |
| million rows/s, total | 2.32 (1.59–2.50) | 1.60 (1.56–1.65) | 1.72 (1.71–1.79) |
| application CPU, s | 0.49 (0.44–0.64) | 0.56 (0.54–0.58) | 0.52 (0.51–0.53) |
| slowest first byte, ms | 126 (107–394) | 61 (46–66) | 52 (48–64) |
| RSS 3 s after the load, MB | 16.9 (16.3–18.2) | 3.4 (3.3–3.5) | 12.7 (12.5–14.8) |

Go had the better median, but not in every round: in round 1 its single-client run took 0.66 s against 0.57 s for Rust.

### Text path

| | Go | Rust |
|---|---|---|
| 1 client: application CPU, s | 0.21 (0.17–0.28) | 0.25 (0.25–0.28) |
| 1 client: peak RSS, MB | 10.6 | 2.5 |
| 20 clients: application CPU, s | 0.17 (0.16–0.18) | 0.25 (0.24–0.26) |
| 20 clients: peak RSS, MB | 15.0 | 3.8 |

Text results cost the application roughly half the CPU of decoding and re-encoding binary values. Part of that work moves to PostgreSQL: its CPU for one client rose from about 0.32 s to 0.41 s (Go) and from 0.33 s to 0.38 s (Rust).

### GOMEMLIMIT

| Go setting | 20 clients: peak RSS, MB | 20 clients: application CPU, s |
|---|---|---|
| default | 21.9 (20.7–27.4) | 0.49 (0.44–0.64) |
| `GOMEMLIMIT=200MiB` | 23.8 (20.3–33.8) | 0.49 (0.45–0.81) |
| `GOMEMLIMIT=64MiB GOGC=off` | 69.9 (67.1–71.7) | 0.38 (0.37–0.55) |

`GOMEMLIMIT=200MiB` had no visible effect because the heap never came near it. It is still a sensible safety setting. Turning `GOGC` off exchanges about 48 MB for about 20% less CPU, which is not worthwhile here.

### Build time

All 12 CPUs, dependencies already downloaded.

| | Go | Rust |
|---|---|---|
| Clean release build, 3 runs | 3.4 s (3.3–3.6) | 32.8 s (30.8–36.0) |
| Release build after a one-line change, 5 runs | 0.24 s (0.22–0.25) | 28.0 s (22.5–40.8) |
| Clean debug build, 3 runs | same as release | 11.5 s (10.8–11.9) |
| Debug build after a one-line change, 5 runs | same as release | 1.25 s (1.22–1.26) |
| Check only after a one-line change, 5 runs | 0.10 s (`go vet`) | 0.12 s (`cargo check`) |
| Release without LTO, 16 codegen units: clean / one-line change | not applicable | 29.5 s / 10.4 s |

**The Rust times are affected by host load.** Load was about 8 when they began and 13 when they ended, with a five-minute average of 45. The Go builds ran at 7 to 8. The gap is far larger than that effect, but the exact ratio is not reliable.

## Query cancellation

Checked with `pg_stat_activity`, sampled about every 10 ms, using 10 simultaneous clients that disconnect. Three repeats per case.

| Case | State before | Go | Rust | Rust with mimalloc |
|---|---|---|---|---|
| Client stops reading during the stream | 10 active, waiting on `ClientWrite` | none active after 20–25 ms | 17–28 ms | 17–32 ms |
| Client leaves before the first row (`pg_sleep`) | 10 active, waiting on `PgSleep` | none active after 10–16 ms | 8–16 ms | 7–18 ms |

- PostgreSQL logged 180 `canceling statement due to user request` errors, which is every query in the test.
- All 10 pooled connections survived, and the next 20 queries succeeded.
- `ClientWrite` shows that backpressure reaches PostgreSQL. With 10 stalled clients, RSS stayed at 16–17 MB (Go), 7–8 MB (Rust) and 13–17 MB (Rust with mimalloc).
- The clients disconnected by exiting. A proxy that keeps the upstream connection open, or a network that drops silently, was not tested.

## Ergonomics for this product

**Arbitrary column types.** This is the most important difference, because users can run any SQL.

- pgx accepts a result format per query. With text format, one code path handled ranges, `inet`, `interval`, enums, arrays, records, `money`, `NaN` and `1e40`, with bound parameters.
- tokio-postgres always requests binary results for parameterised queries; the format is fixed in its source. Text is only available through the simple query protocol, which has no parameters. The Rust text path had to put the integer into the SQL string, which is not acceptable for general user parameters.
- In Rust, the alternatives are a binary decoder per type, or wrapping the user's query and casting columns to `text`.
- `rust_decimal` has a 96-bit mantissa, so it cannot hold every PostgreSQL `numeric`. pgx's `Numeric` can.
- The binary path in both prototypes handles only the five benchmark types plus text. Both returned an error for the query with unusual types.

**Cancellation.** pgx has a built-in handler that sends the cancel request and keeps the connection. It must be configured, and the context must be cancelled before `rows.Close()`, which otherwise reads the rest of the result. In Rust this needed a hand-written guard of about 35 lines that cancels on drop and waits before returning the connection to the pool.

**COPY.** From reading the APIs, not from a test: pgx writes `COPY TO` output to an `io.Writer`, and tokio-postgres exposes it as a stream of bytes. Both suit CSV export. `COPY` takes no bound parameters in either.

**Cryptography.** Not tested. Go has AES-GCM and TLS in its standard library. Rust needs separate crates. The compiler warned that the rustls `ring` provider is deprecated because it lacks post-quantum algorithms; the alternative, `aws-lc-rs`, was not built here.

**Embedded assets.** Simple in both: `go:embed` and `include_bytes!`. Go can also embed a directory from the standard library; Rust needs a crate for that.

**Cross-compiling from arm64 to amd64.**

- Go: worked by setting `GOARCH=amd64`. Binary: 12.10 MB.
- Rust: the plain build failed because `ring` needs a C compiler for the target. It worked after adding the target, installing `clang` and using `rust-lld` as the linker. Binary: 4.49 MB.
- Both amd64 binaries started under emulation and answered a query.

**Maturity.** All the main libraries had a release or commit in the last few weeks, except `tokio-postgres-rustls`, which was last updated in May 2026 and is a small project (43 GitHub stars). tokio-postgres and axum are still at version 0.x.

**Licences.** All permissive.

- Go: MIT (pgx and its helpers) and BSD-3-Clause (`golang.org/x`).
- Rust: mostly MIT or Apache-2.0, with some ISC, BSD, Zlib and Unicode-3.0. `webpki-roots` is CDLA-Permissive-2.0, a permissive data licence. The one package without a licence is the prototype itself.

## Limitations

- **The streaming runs are too short for reliable throughput under a CPU limit.** Most took 0.1–0.7 s, and Docker enforces the limit in periods of 100 ms. In the Go text run with 20 clients, the application used 0.17 s of CPU in 0.14 s, which is more than one CPU. CPU seconds are a better comparison than rows per second.
- Longer runs, with eight requests per client, were prepared but **not run**: host load rose to nearly 800.
- A Rust build with glibc was built (42.4 MB image on `distroless/cc`) but **not measured**. musl may explain part of Rust's higher CPU use. The cause was not investigated, so this spike does not show that Go is faster than Rust in general.
- Only arm64 was measured. Nothing ran on a real server with 1 vCPU and 1 GB.
- The database shared the machine with the application and had no CPU limit.
- There was no authentication, metadata storage, TLS traffic, compression or large values. The finished product will use more memory than these prototypes.
- `sqlx` was not tried.
- One prototype per language, written by the same author, without profiling or tuning.
