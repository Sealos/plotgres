# 1. Backend language

Status: accepted

## Context

Plotgres targets under 100 MB of idle memory and under 256 MB for a small team, on 1 vCPU and 1 GB of RAM. Go and Rust were compared with equivalent prototypes that stream typed PostgreSQL rows as NDJSON, each limited to 1 CPU and 256 MB. The method and limitations are in [stack-backend.md](../research/stack-backend.md).

| Median (range) | Go 1.27, pgx 5 | Rust 1.100, axum |
|---|---|---|
| Idle memory (RSS) | 10.4 MiB (10.3-10.5) | 2.1 MiB (2.1-2.1) |
| Peak memory (RSS), 20 clients | 21.9 MiB (20.7-27.4) | 4.0 MiB (3.8-4.2) |
| Startup to healthy | 7.9 ms (5.3-16.7) | 4.5 ms (2.8-7.3) |
| Binary, arm64 | 11.5 MB | 4.1 MB |
| Release build, clean | 3.4 s | 32.8 s |
| Release build after a one-line change | 0.24 s | 28.0 s (10.4 s without LTO) |

Go also streamed rows faster in these runs, but they were too short, on a shared machine, to support a conclusion. Throughput is not a reason for this decision. Both prototypes stopped every query on the server within 32 ms of the client disconnecting.

## Decision

Go, with the standard `net/http` server and pgx 5.

Both languages meet the memory targets with a wide margin, so memory does not decide. Two things do:

- **Arbitrary column types.** Users can run any SQL. pgx can request text results for a query with bound parameters, so one code path handles every PostgreSQL type. tokio-postgres always requests binary results for such queries, which needs a decoder per type.
- **Development speed.** Builds are much faster, and cross-compilation needs no extra toolchain.

## Alternatives

- **Rust**: uses about a fifth of the memory and gives stronger compile-time guarantees. With a lower memory target it would win. Here it would save megabytes that users will not notice, at the cost of slower iteration.

## Consequences

- Memory depends on how the code buffers. Every feature that handles results must stream, and memory is measured from M1.
- Setting a 64 MiB memory limit with periodic garbage collection off used less CPU but raised peak memory to 70 MiB, so Plotgres keeps the default collector.
- The binary is built without cgo.
