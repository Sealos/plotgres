# How much memory does a self-hosted BI tool need?

<!--
title: How much memory a self-hosted BI tool needs, measured
description: How much RAM Metabase, Redash and Plotgres use on your own server: official requirements, benchmark results, and how to measure it yourself.
-->

Use these requirements and benchmark results to choose a server for Metabase, Redash or Plotgres, or to check whether one of them fits next to your application and its database.

We make Plotgres and ran the benchmark ourselves. [Its method, limits and raw results](../benchmarks.md) are public, and you can repeat it.

## Official requirements

| | Minimum | For more people |
|---|---|---|
| Metabase | [1 CPU and 1 GB](https://www.metabase.com/learn/metabase-basics/administration/administration-and-operation/metabase-in-production), plus 1 CPU and 2 GB for its database | 1 more CPU and 2 GB for every 20 people using it at the same time |
| Redash | [4 GB](https://redash.io/help/open-source/setup) | Not specified |
| Plotgres | 1 CPU and 1 GB, including its database, [as tested](../benchmarks.md) | Not specified |

## Benchmark results

Ten simulated users opened a dashboard and ran queries at the same time. Each application had 2 CPUs:

| | Plotgres 0.6.1 | Metabase 0.66.3 | Redash 26.9.0 |
|---|---:|---:|---:|
| Memory when idle | 39 MB | 1,627 MB | 3,169 MB |
| Peak memory with ten people | 50 MB | 1,707 MB | 3,256 MB |
| Image size, compressed | 14.3 MB | 859 MB | 537 MB |
| Containers | 1 | 1 | 5, plus its queue |

These numbers are for the application only. Each tool also needs a PostgreSQL database for its own data. Under load, that database used up to 142 MB with Plotgres and 121 MB with Metabase. Redash's database and queue used up to 80 MB together.

Metabase runs on Java, so its memory use depends mostly on the heap size you choose. We set the heap to 2 GB, which [its documentation](https://www.metabase.com/docs/latest/troubleshooting-guide/running) recommends for a server with 4 GB. A smaller heap uses less memory. Redash also needs less if you run fewer worker processes; we used the number from its [official setup](https://github.com/getredash/setup).

The test was short, with ten people and one dashboard, so it doesn't tell you how much memory the tools use with 100 people or after a month.

## On a server with 1 GB

We repeated the test with 1 CPU and 1 GB shared by all of a tool's containers, including its own database. That is less than Metabase and Redash recommend.

Plotgres completed the test. Metabase didn't get through its setup, whether we gave it a Java heap of 300, 400 or 512 MB. Redash's five containers don't fit on a server this small, so we ran it with three: one web process, the scheduler and one worker. It finished with errors, because some of its processes ran out of memory.

On a real server, you also need memory for the operating system, and for your application and its database if they run there.

## Measure it yourself

`docker stats` shows how much memory each container uses:

```sh
docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}'
```

Run it after a few hours of real use, and add up the memory of all the tool's containers, including its queue and database.

If the tool shares a server with your database, give the tool a memory limit, for example `mem_limit: 512m` in a Compose file. Otherwise it can take memory that the database needs. Metabase needs memory beyond the Java heap, so keep the heap well below the limit: `JAVA_OPTS=-Xmx1g` for a limit of 2 GB, for example.

<a id="is-memory-the-right-reason"></a>

## Other differences

To compare features and licences, see how Plotgres differs from [Metabase](metabase-alternative.md) and [Redash](redash-alternative.md), or read [who Plotgres is for](../who-it-is-for.md).
