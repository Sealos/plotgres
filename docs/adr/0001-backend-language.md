# 1. Backend language

Status: accepted

## Context

Plotgres targets under 100 MB of idle memory and under 256 MB for a small team, on 1 vCPU and 1 GB of RAM. Go and Rust were compared with equivalent prototypes that stream typed PostgreSQL rows as NDJSON, each limited to 1 CPU and 256 MB. The method and limitations are in [stack-backend.md](../research/stack-backend.md).

| Median (range), 7 rounds | Go 1.27, pgx 5 | Rust 1.100, axum |
|---|---|---|
| Idle memory (RSS) | 10.4 MB (10.3-10.5) | 2.1 MB (2.1-2.1) |
| 1M rows, one client | 0.42 s (0.39-0.66) | 0.57 s (0.56-0.61) |
| 20 clients, 50k rows each | 0.43 s (0.39-0.77) | 0.62 s (0.59-0.64) |
| Peak memory (RSS), 20 clients | 22.6 MB (20.7-27.4) | 4.0 MB (3.8-4.2) |
| Startup to healthy | 7.9 ms (5.3-16.7) | 4.5 ms (2.8-7.3) |
| Binary, arm64 | 11.5 MB | 4.1 MB |
| Release build, clean | 3.4 s | 32.8 s |
| Release build after a one-line change | 0.24 s | 28.0 s (10.4 s without LTO) |

The host was shared with other work, so differences of a few tens of percent in throughput should not be over-interpreted.

## Decision

Go, with the standard `net/http` server and pgx 5.

Both languages meet the memory targets with a wide margin, so memory does not decide. Go builds are much faster, cross-compilation needs no extra toolchain, and pgx decodes column types unknown at compile time, which is what a SQL tool does all day.

## Alternatives

- **Rust**: uses about a fifth of the memory and gives stronger compile-time guarantees. With a lower memory target it would win. Here it would save megabytes that users will not notice, at the cost of slower iteration.

## Consequences

- Memory depends on how the code buffers. Every feature that handles results must stream, and memory is measured from M1.
- Setting a high memory limit with garbage collection off made Go faster but used 70 MB, so Plotgres keeps the default collector.
- The binary is built without cgo.
