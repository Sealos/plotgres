# How much memory does a self-hosted BI tool need?

<!--
title: How much memory a self-hosted BI tool needs, measured
description: The memory that Metabase, Redash and Plotgres need on your own server: what their makers ask for, what we measured, and how to measure it yourself.
-->

A dashboard tool for a small team often shares a server with the application and its database. Then its memory decides whether it fits, or which server you rent. This page has what the makers ask for, what we measured, and how to measure your own.

We make one of the three products, Plotgres. So everything that we did is public: [the method, its limits and the raw values](../benchmarks.md).

## What the makers ask for

Read on 29 December 2026:

| | At least | More |
|---|---|---|
| Metabase | [1 processor and 1 GB](https://www.metabase.com/learn/metabase-basics/administration/administration-and-operation/metabase-in-production), and 1 processor and 2 GB for its own database | 1 processor and 2 GB more for each 20 people at the same time |
| Redash | [4 GB](https://redash.io/help/open-source/setup) | "Reasonable" processors, without a number |
| Plotgres | [One container and one PostgreSQL](../installation.md). We test it with 1 processor and 1 GB for both together | |

## What we measured

On 26 December 2026, with Plotgres 0.6.1, Metabase 0.66.3 and Redash 26.9.0. The application had 2 processors, and ten people opened dashboards and ran queries. All values are medians of three rounds:

| | Plotgres | Metabase | Redash |
|---|---:|---:|---:|
| Containers of the application | 1 | 1 | 5, beside its queue |
| Image, compressed | 14.3 MB | 859 MB | 537 MB |
| Memory when nobody works | 39 MB | 1,627 MB | 3,169 MB |
| Highest memory with ten people | 50 MB | 1,707 MB | 3,256 MB |

The memory is that of the application. Each also needs a PostgreSQL for its own data. With ten people, that of Plotgres had the most, 142 MB. That of Metabase had 121 MB, and that of Redash 80 MB with its queue.

**Read these numbers with care:**

- **The number for Metabase is mostly our choice.** It runs on Java, which takes a heap of a fixed largest size and keeps it. We gave it 2 GB, as its [page about memory](https://www.metabase.com/docs/latest/troubleshooting-guide/running) says for a machine with 4 GB. With less, it uses less.
- **Redash runs several processes** for the web and for queries. We took the numbers of its [setup](https://github.com/getredash/setup). With fewer processes it needs less, and does less at the same time.
- **It was one machine, one dashboard and ten people**, for a few minutes. It says nothing about 100 people, or about a month without a restart.
- **Metabase and Redash can do things that Plotgres cannot**, such as reading other databases than PostgreSQL. Memory is one reason among others.

## On a server with 1 GB

We tried this too, with 1 processor and 1 GB for all containers together, and no swap space:

- **Plotgres** completed all rounds.
- **Metabase** ran out of memory while it was set up, with a heap of 400 MB. With 300 and 512 MB it came less far.
- **Redash** completed the work with failures, although it had only three containers. Processes were ended for lack of memory.

Both ask for more than that, so this is no surprise. A real server also has an operating system, and often your own database, so plan for these too.

## Measure it yourself

`docker stats` shows the memory of each container, without most of the files that the kernel keeps:

```sh
docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}'
```

- **Look after some hours of work**, and not after the start. Programs in Java, and many others, do not give memory back.
- **Count all containers**: the queue, the workers and the database of the tool too.
- **Look at the highest value, and not the average.** That is when the server ends a process. The kernel keeps it for each container:

```sh
docker exec <container> cat /sys/fs/cgroup/memory.peak
```

This number is in bytes and includes the files in memory, so it is higher than that of `docker stats`. It needs cgroup v2 and Linux 5.19 or later.

**Set a limit**, so that a mistake in the tool does not end your database. In a Compose file, `mem_limit: 512m` does it. For Java, set the heap below the limit too, for example with `JAVA_OPTS=-Xmx1g` for a limit of 2 GB.

## What else decides

Memory is quick to compare, and rarely the best reason alone. Look at what each product does better, for [Metabase](metabase-alternative.md) and for [Redash](redash-alternative.md), or at [who Plotgres is for](../who-it-is-for.md).
