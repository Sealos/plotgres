# How much memory does a self-hosted BI tool need?

<!--
title: How much memory a self-hosted BI tool needs, measured
description: How much RAM Metabase, Redash and Plotgres use on your own server: official requirements, benchmark results, and how to measure it yourself.
-->

If your dashboards share a server with your application and its database, memory decides which server you need. This page compares Metabase, Redash and Plotgres.

We make Plotgres, so [the benchmark, its limits and the raw results](../benchmarks.md) are public.

## Official requirements

| | Minimum | For more people |
|---|---|---|
| Metabase | [1 CPU and 1 GB](https://www.metabase.com/learn/metabase-basics/administration/administration-and-operation/metabase-in-production), plus 1 CPU and 2 GB for its database | 1 more CPU and 2 GB for every 20 people using it at the same time |
| Redash | [4 GB](https://redash.io/help/open-source/setup) | Not specified |
| Plotgres | 1 CPU and 1 GB, including its database, [as tested](../benchmarks.md) | Not specified |

## Benchmark results

Ten people opened dashboards and ran queries at the same time. Each application had 2 CPUs:

| | Plotgres 0.6.1 | Metabase 0.66.3 | Redash 26.9.0 |
|---|---:|---:|---:|
| Memory when idle | 39 MB | 1,627 MB | 3,169 MB |
| Peak memory with ten people | 50 MB | 1,707 MB | 3,256 MB |
| Image size, compressed | 14.3 MB | 859 MB | 537 MB |
| Containers | 1 | 1 | 5, plus its queue |

These numbers are for the application only. Each one also needs a PostgreSQL database for its own data, which used 80 to 142 MB, and the most with Plotgres.

**What to keep in mind:**

- **Metabase can use less.** It runs on Java, which reserves a fixed amount of memory. We gave it 2 GB, as [its documentation](https://www.metabase.com/docs/latest/troubleshooting-guide/running) recommends for a server with 4 GB.
- **Redash can use less** with fewer worker processes. We used the numbers from its [official setup](https://github.com/getredash/setup).
- **This was a short test** with ten people and one dashboard. It does not show what happens with 100 people, or after a month.

## On a server with 1 GB

We repeated the test with 1 CPU and 1 GB for everything together, which is less than Metabase and Redash ask for:

- **Plotgres** completed the test.
- **Metabase** did not get through its setup. We tried a Java heap of 300, 400 and 512 MB.
- **Redash** completed it with errors, because some of its processes ran out of memory.

Your server also needs memory for the operating system, and often for your own database.

## Measure it yourself

`docker stats` shows how much memory each container uses:

```sh
docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}'
```

Do this after a few hours of real use, and add up all containers of the tool, including its queue and database.

To protect your database, give the tool a limit, for example `mem_limit: 512m` in a Compose file. For Metabase, keep the Java heap below that limit: `JAVA_OPTS=-Xmx1g` for a limit of 2 GB.

## Is memory the right reason?

It is easy to compare, but rarely the only thing that matters. See how Plotgres compares with [Metabase](metabase-alternative.md) and [Redash](redash-alternative.md), or [who Plotgres is for](../who-it-is-for.md).
