# Benchmarks

<!--
title: Memory and speed of Plotgres, Metabase and Redash
description: How much memory Plotgres, Metabase and Redash use, how fast they answer with the same data, how the benchmark works, and what it can't tell you.
-->

The benchmark measures how much memory Plotgres, Metabase and Redash use and how fast they respond with the same data. You can [run it yourself](#run-it-yourself). If you only want to know which server you need, read [How much memory does a BI tool need?](guides/bi-tool-memory.md)

## Results

<!-- results -->
The latest tables and a list of all runs are in [the results folder](../benchmark/README.md).
<!-- end of results -->

### The targets

Plotgres is built to run on a small server, with memory targets set in [issue 1](https://github.com/Sealos/plotgres/issues/1). The table shows the medians of seven rounds from the [benchmark of version 0.6.1](../benchmark/runs/2026-12-26T0040-50c48ea). 1 MB is 1,000,000 bytes.

| Target | Team server | Small server | |
|---|---:|---:|---|
| Idle, below 100 MB for the application | 39 MB | 41 MB | Met |
| Small team, below 256 MB for the application | 52 MB | 50 MB | Met |
| Modest work on a server with 1 CPU and 1 GB | | No request failed | Met, with 1 GB for the containers alone |

The 256 MB limit also applies to requests without pauses and to large downloads. The highest reading in that run, including the comparison with Metabase and Redash below, was 85 MB on the team server and 89 MB on the small one. CPU use when idle, start time and image size are measured too, but have no target.

### Metabase and Redash

The same run compared Plotgres 0.6.1, Metabase 0.66.3 and Redash 26.9.0. These are medians of three rounds on the team server. The products took turns on one GitHub virtual machine, an Intel Xeon 6975P-C with 4 CPUs and 15 GB:

| | Plotgres | Metabase | Redash |
|---|---:|---:|---:|
| Application images, compressed | 14.3 MB | 859 MB | 537 MB |
| Start, until the first query is answered | 0.6 s | 25 s | 19 s |
| Idle: application memory | 39 MB | 1,627 MB | 3,169 MB |
| Team: peak application memory | 50 MB | 1,707 MB | 3,256 MB |
| Team: peak memory of the database and queue | 142 MB | 121 MB | 80 MB |
| Team: median time for a card | 23 ms | 57 ms | 1,206 ms |
| Without pauses: cards and queries per second | 129 | 78 | 12 |
| Download of 500,000 rows as CSV | 0.5 s | 3.9 s | 14.1 s |

Times depend on the machine, and so does the comparison with Metabase. Across nine runs with 0.6.1 and earlier versions, Plotgres handled between 0.8 and 1.8 times as many cards and queries per second as Metabase. On the slower machines, the two are close.

Metabase's memory use mostly reflects the 2 GB heap we gave it, following [its own advice](#how-the-products-are-set-up). Redash's times include the polling interval of its web app, so nearly every card takes a second or more [however fast the server is](#differences-between-the-products).

Under load, Plotgres used more memory in its own database than the other two. When idle, its database used less than Metabase's and more than Redash's database and queue.

On the small server, Plotgres completed all rounds. Metabase ran out of memory during setup. Redash finished its rounds with errors: 23 requests failed, processes ran out of memory in every round, and the large download never completed. Both need more memory than this server has.

### Growth between versions

The image and the memory use have grown as features were added. These are medians of seven rounds on the team server:

| | [0.2.0](https://github.com/Sealos/plotgres/actions/runs/51556892456) | [0.3.0](https://github.com/Sealos/plotgres/actions/runs/51556892456) | [0.6.1](../benchmark/runs/2026-12-26T0040-50c48ea) |
|---|---:|---:|---:|
| Image, on disk | 21.7 MB | 26.4 MB | 34.8 MB |
| Idle: application memory | 24.6 MB | 29.4 MB | 39.3 MB |
| Team: peak application memory | 29.7 MB | 35.5 MB | 52.3 MB |

You can compare sizes and memory between runs, but not times, because the machines differ. The results folder lists [all runs](../benchmark/README.md#all-runs) except the earliest, such as [the first](https://github.com/Sealos/plotgres/actions/runs/51462656490).

## What is measured

Each product runs with all the containers it needs. The application is measured separately from its own database and queue. The database with the shop data that the products query isn't counted for any of them.

| Server | Application | Its database and queue | Memory for all containers together |
|---|---|---|---|
| Team | 2 CPUs | 2 other CPUs, shared with the shop database and the program that sends the requests | 5 GiB |
| Small | 1 CPU | The same CPU | 1 GiB, without swap |

The test data is a shop with 1,000,000 orders, 10,000 customers and 500 products. [data.sql](../e2e/benchmark/data.sql) generates it from a fixed seed, and each run prints its checksum. The shop database has indexes and enough memory. On both servers, it runs on two CPUs that the application doesn't use, together with the program that sends the requests. Its queries are fast on purpose, so most of the time measured is spent in the product.

Each round has six phases for every product:

1. **Start.** The application starts with a database that is already set up. The kernel's file cache is dropped first, as after a server restart, which also slows down other programs on the machine for a moment. We measure the time until the application reports that it is ready, and until a signed-in user gets the result of `SELECT 1`. On a Mac the cache isn't dropped, so starts aren't cold and the memory shown by `docker stats` is too low.
2. **Idle.** After a pause, no requests are sent for 20 seconds, or 30 when comparing products. CPU time covers that whole period, and memory is read at the end.
3. **Team.** After a warm-up, ten people open a dashboard with eight cards, wait 1 to 4 seconds, run a query with up to 2,000 rows in the editor, wait 1 to 3 seconds, and start again. The pauses come from a fixed seed.
4. **Without pauses.** The same ten people work without waiting, to measure throughput under constant load.
5. **Large download.** One person downloads 500,000 rows as CSV, three times in a row.
6. **After the work.** Memory is read again 10 seconds later.

The timing depends on what is compared:

| | Two versions of Plotgres | Plotgres, Metabase and Redash |
|---|---|---|
| Rounds | 7, in turns | 3, in turns |
| Pause before "Idle" | 20 seconds | 90 seconds |
| Warm-up | 10 seconds | 30 seconds |
| "Team" and "Without pauses" | 30 and 15 seconds | 40 and 20 seconds |

Every response is checked, and failed requests are counted.

### How to read the numbers

Memory is what `docker stats` and Kubernetes show: everything except the cached files that the kernel would drop first. It is read ten times a second, and peak memory is the highest reading. If the application has several containers, their peaks are added up, even if they occurred at different moments.

For an idle application, the results also show the proportional set size (PSS) of its processes, which includes the program's own files. It is slightly lower, because it leaves out what the kernel needs for the container. PSS counts pages shared by several processes once, whereas the RSS shown by `ps` counts them for each process.

Image size is the size of all files in the image, uncompressed and compressed with gzip. The download from a registry differs slightly, because registries compress each layer.

## How the products are set up

The versions of all images, with their hashes, are in [images.ts](../e2e/benchmark/images.ts). Every product stores its own data in the same version of PostgreSQL 18 with default settings.

### Plotgres

One container, as in the [installation guide](installation.md), with ten editor accounts. The connection allows 10 queries at a time.

### Metabase

One container, set up for production as in [Running Metabase on Docker](https://www.metabase.com/docs/latest/installation-and-operation/running-metabase-on-docker). Usage statistics, update checks and sample data are off.

Its [production guide](https://www.metabase.com/learn/metabase-basics/administration/administration-and-operation/metabase-in-production) asks for 1 CPU and 1 GB, another 1 CPU and 2 GB for every 20 people using it at the same time, and 1 CPU and 2 GB for its database. The team server provides that. The Java heap is 2 GB (`-Xmx2g`), which its [page about memory](https://www.metabase.com/docs/latest/troubleshooting-guide/running) recommends for a machine with 4 GB.

Metabase doesn't recommend a heap size for a server with 1 GB, so we tried three. It didn't start with 512 MB and crashed with 300 MB. It got furthest with 400 MB, so the benchmark uses that.

### Redash

The five containers and the process counts from its [official setup](https://github.com/getredash/setup), plus PostgreSQL and Redis. Redash asks for [at least 4 GB](https://redash.io/help/open-source/setup). The setup also includes nginx, which isn't needed here and isn't part of the benchmark.

The five containers don't fit on the small server. There we run the minimum: three containers, with one web process and one worker for all other work.

### Requests

The benchmark sends the same requests as each product's web app. It also loads the same number of cards at once for each person: 3 in Plotgres, 5 in Metabase, and 6 in Redash, where the browser sets the limit. In Metabase and Redash, the ten people are ten sessions of one account. Neither has a per-user limit that this load would reach.

## Differences between the products

Redash's web app asks once a second whether a query has finished, and the benchmark does the same. The times therefore include the wait for the next check, as they do for people using Redash. They don't show how much the server could handle, because the ten people send fewer requests while they wait.

When you open a dashboard in Redash, it shows stored results without querying your database, which is faster. The benchmark requests new results for every card, like the **Refresh** button in Redash. If several people request the same query at the same moment, Redash runs it once. The results include the number of queries that reached the database.

Redash also doesn't stream downloads. It stores the whole result in its database and then creates the file, so its time until the first byte includes all of that.

Metabase shows at most 2,000 rows of an SQL query, so no query in the editor returns more. Downloads contain all rows in all three products.

Java holds on to memory it has used, so Metabase's memory depends more on the heap size than on the work.

## Limits of the method

- GitHub's virtual machines are shared and vary in speed. Compare times only within one table, where the products took turns on the same machine. Don't compare them between runs or between tables on this page.
- A round takes two to five minutes, so the results don't show how memory grows over days, or how an application behaves after running for a week.
- The test has ten people, one dashboard and a small library. It doesn't show what happens with 40 people or 10,000 questions.
- "Without pauses" isn't the maximum a product can do. The databases or the program that sends the requests can be the bottleneck.
- The small server gives its full 1 GiB to the containers. On a real server, the operating system and Docker need part of it.
- All containers run on one machine without TLS, so the times don't include the latency of a real network.
- No browser is involved. Loading the web app and drawing the charts aren't measured for any product.

## The runs

[The workflow](https://github.com/Sealos/plotgres/actions/workflows/benchmark.yml) runs automatically, and you can start it by hand:

| When | What |
|---|---|
| Every Monday | `master` and the newest release |
| After each release | The new release and the one before it, plus Metabase and Redash |
| By hand: `gh workflow run benchmark.yml` | The same as after a release, for `master` |

The summary of a run has a table for each server, and its artifacts contain the values of each round as JSON. If a run on `master` or a release is complete and nothing failed, the workflow adds the results to the [benchmark folder](../benchmark/README.md), and the website shows them on this page.

No pull request or release waits for a run. A run fails if:

- Plotgres misses a target
- a request or download fails
- a container stops or runs out of memory
- a product has no complete round
- the image size or idle memory has grown by more than 25% since the last release

Problems with Metabase and Redash on the small server are reported without failing the run, and so are smaller regressions and slower times. [ADR 42](adr/0042-benchmarks.md) has the exact limits and the reasons for them.

## Run it yourself

You need Docker, Node 24, four CPUs and about 8 GB of memory. Don't use the computer for anything else during the run.

```sh
make image
make benchmark
make benchmark SET=products MACHINE=small
```

| Variable | Default | Meaning |
|---|---|---|
| `SET` | `versions` | `versions` compares two versions of Plotgres, `products` compares Plotgres, Metabase and Redash |
| `MACHINE` | `team` | `team` or `small`, see [What is measured](#what-is-measured) |
| `BEFORE`, `AFTER` | the newest release, and `plotgres:dev` | The Plotgres images to compare. `SET=products` uses only `AFTER` |
| `ROUNDS` | 7, or 3 for `products` | With fewer than 5, differences between two versions aren't judged, except for the image size |
| `TRIAL` | | `1` runs one short round with less data, to check that the benchmark works. Don't compare its numbers with anything |
| `BENCHMARK_PORT` | 8095 | The first of two consecutive ports |

The results are written to `e2e/test-results/benchmark`. To create the tables again from the raw values, pass one of the JSON files to the report script, for example `node e2e/benchmark/report.ts e2e/test-results/benchmark/versions-team.json`.
