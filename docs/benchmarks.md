# Benchmarks

Plotgres is made to run on a small server, and [issue 1](https://github.com/Sealos/plotgres/issues/1) set [targets](#the-targets) for that. This page says how we measure them, what came out, and what the numbers cannot tell. Metabase and Redash are measured in the same way, so that we know where Plotgres stands. We choose features over speed, and these numbers are a tool for us, not a promise.

## Results

<!-- results -->
The workflow adds each complete run to a branch of its own, `benchmark-results`. Its first run on `master` creates it. From then on, the newest tables are in this place on the website, and those of all runs are in the `README.md` of the branch.
<!-- end of results -->

### The first run

[This run](https://github.com/Sealos/plotgres/actions/runs/51462656490) of 23 December 2026 (UTC) measured commit d7d33b3, which is 0.3.0 with groups of people, Metabase 0.66.3 and Redash 26.9.0. Each column is the median of three rounds. All products took turns on one machine, an AMD EPYC 9V74 with 4 processors and 16 GB. This is the server for a team:

| | Plotgres | Metabase | Redash |
|---|---:|---:|---:|
| Images of the application, on the disk | 26.5 MB | 1,124 MB | 1,701 MB |
| Images of the database and the queue | 319 MB | 319 MB | 359 MB |
| Containers of the application, and others | 1 and 1 | 1 and 1 | 5 and 2 |
| Start, until the first query is answered | 0.62 s | 45 s | 31 s |
| Idle: memory of the application | 30 MB | 1,806 MB | 3,169 MB |
| Idle: memory of the database and the queue | 48 MB | 66 MB | 46 MB |
| Idle: processor of the application, in % of one | 0.3 | 1.1 | 0.7 |
| Team: highest memory of the application | 39 MB | 1,924 MB | 3,256 MB |
| Team: processor of the application, in % of one | 5 | 67 | 162 |
| Team: processor of the database and the queue, in % of one | 15 | 10 | 34 |
| Team: a card, median | 51 ms | 77 ms | 1,619 ms |
| Team: a card, 95 of 100 are quicker | 163 ms | 175 ms | 2,450 ms |
| Team: a query in the editor, median | 10 ms | 34 ms | 1,092 ms |
| Without pauses: cards and queries per second | 64 | 61 | 9 |
| 500,000 rows as CSV, until the end | 0.3 s | 4.9 s | 16.6 s |
| 500,000 rows as CSV, highest memory of the application | 42 MB | 1,940 MB | 4,657 MB |

- Without pauses, Plotgres and Metabase do about the same amount. Metabase uses about 1.8 of its 2 processors for that, and Plotgres about 0.2. So something else than its processors holds Plotgres back here. We have not looked for what it is.
- Plotgres uses more processor time in its own database than Metabase does.
- [Redash is not measured in quite the same way](#what-is-not-the-same). With the large result it came near the limit of 5 GB.

On the small server, Plotgres completed all rounds. Metabase was ended for want of memory while it was set up. Redash completed the work with failures: 88 requests failed, processes were ended for want of memory in every round, and the large result never arrived. Its times there are those of a server that is overloaded, and say no more than that. Both ask for more memory than this server has.

### What 0.3.0 costs more than 0.2.0

[Another run](https://github.com/Sealos/plotgres/actions/runs/51556892456), of 24 December 2026, compared these two releases in seven rounds. Version 0.3.0 is heavier, and slower with dashboards. The two servers were different machines, so compare only within a server:

| | For a team: 0.2.0 | 0.3.0 | Small: 0.2.0 | 0.3.0 |
|---|---:|---:|---:|---:|
| Image, on the disk | 21.7 MB | 26.4 MB | 21.7 MB | 26.4 MB |
| Idle: memory of the application | 24.6 MB | 29.4 MB | 24.9 MB | 29.2 MB |
| Team: highest memory of the application | 29.7 MB | 35.5 MB | 28.4 MB | 34.7 MB |
| Team: processor of the database of Plotgres, in % of one | 7.2 | 17.8 | 3.5 | 8.5 |
| Team: a card, median | 55 ms | 67 ms | 16 ms | 24 ms |
| Team: the whole dashboard, median | 156 ms | 219 ms | 67 ms | 89 ms |
| Team: a query in the editor, median | 10 ms | 10 ms | 6 ms | 7 ms |
| Without pauses: cards and queries per second | 61 | 52 | 177 | 147 |

The difference of the card on the server for a team, 21%, and those without pauses are below [our limits for noise](adr/0042-benchmarks.md#noise). The others in this table are above them, except for the editor.

### The targets

The numbers of Plotgres are from the same run. They are medians of the two jobs with seven rounds.

| Target of issue 1 | For a team | Small | |
|---|---:|---:|---|
| Idle, below 100 MB for the application | 30 MB | 30 MB | Met |
| Small team, below 256 MB for the application | 36 MB | 35 MB | Met |
| Modest work on a server with 1 processor and 1 GB | | No request failed | Met, with 1 GB for the containers alone |

No target was missed. Without pauses and with a large result, which the issue does not name, we hold Plotgres to 256 MB too. In the highest round it had 44.9 MB on the first server and 51.2 MB on the second. For idle processor use, time to start, size of the image and large results, the issue asks for numbers and sets no target.

## What is measured

Each product runs with every container that it needs. The application is counted apart from its database and its queue. The database with the data of the customer belongs to no product, and is not counted.

| Server | Application | Its database and queue | Memory of all containers together |
|---|---|---|---|
| For a team | 2 processors | 2 others, shared with the two programs below | 5 GB |
| Small | 1 processor for everything | the same one | 1 GB, without swap space |

The data is a shop with 1,000,000 orders, 10,000 customers and 500 products, made by [data.sql](../e2e/benchmark/data.sql) from a fixed seed. Each run prints a checksum of it. Its server has indexes and enough memory, and runs on two processors, with the program that makes the requests. So queries are quick on purpose: the time that is left is mostly that of the product.

One round, for each product:

1. **Start.** The application starts with a database that is already set up, and with no file of the program in memory, as after a restart of the server. For that, the kernel drops all files that it keeps in memory, also those of other programs on the machine, which makes them slower for a moment. On a Mac this had no effect when we tried it, so it is left out there: a start is not cold, and the memory that `docker stats` shows is too low. It is the time until it says that it is ready, and until somebody who is signed in gets the answer to `SELECT 1`.
2. **Idle.** After a pause, nobody does anything. Memory is taken at the end, and processor time over the whole period.
3. **Team.** After a warm-up, ten people open a dashboard with eight cards, wait 1 to 4 seconds, run a query with up to 2,000 rows in the editor, wait 1 to 3 seconds, and begin again. The pauses come from a fixed seed.
4. **Without pauses.** The same ten people do not wait. This is as much as the product can do here.
5. **A large result.** One person downloads 500,000 rows as CSV, three times one after the other.
6. **After the work.** Memory, 10 seconds later.

Every answer is checked, and a request that fails is counted. Memory is what `docker stats` and Kubernetes show: all of it, without the files that the kernel would drop first. For an idle application there is also the memory that its processes have in use, with the files of the program itself (PSS). It leaves out what the kernel itself needs for the container, so it is a little less. A page that several processes share counts only once. `ps` shows another number (RSS), which counts it for each of them. "Highest" is the highest of ten looks each second, and the sum for several containers. The size of an image is that of all its files, and of the same files compressed with gzip. A registry compresses layers, so its download differs a little.

| | Two versions of Plotgres | Plotgres, Metabase and Redash |
|---|---|---|
| Rounds | 7, in turns | 3, in turns |
| Pause before "idle" | 20 seconds | 90 seconds |
| Warm-up | 10 seconds | 30 seconds |
| "Team", and without pauses | 30 and 15 seconds | 40 and 20 seconds |

## How the products are set up

The versions of all images, with their hashes, are in [images.ts](../e2e/benchmark/images.ts). All use the same PostgreSQL 18 for their own data, with its default settings.

- **Plotgres**: one container, as in the [installation](installation.md). Ten accounts with the role editor. The connection allows 10 queries at a time.
- **Metabase**: one container, as in [Running Metabase on Docker](https://www.metabase.com/docs/latest/installation-and-operation/running-metabase-on-docker) for production. Its [guide for production](https://www.metabase.com/learn/metabase-basics/administration/administration-and-operation/metabase-in-production) asks for 1 processor and 1 GB, with 1 processor and 2 GB more for each 20 people at the same time, and 1 processor and 2 GB for its database. The server for a team has that. The Java heap has 2 GB (`-Xmx2g`), as its [page about memory](https://www.metabase.com/docs/latest/troubleshooting-guide/running) says for a machine with 4 GB. For the small server Metabase recommends no heap, so we tried: with 512 MB it did not start, with 300 MB it crashed, and with 400 MB it got furthest. So it has 400 MB there. Usage statistics, the check for updates and the sample data are off.
- **Redash**: the five containers and the numbers of processes of its [setup](https://github.com/getredash/setup), with PostgreSQL and Redis. It asks for [at least 4 GB](https://redash.io/help/open-source/setup). The setup also has nginx, which is not needed here and not counted. On the small server it has three containers, with one process for the web and one for all other work. That is the least it can have, and our choice, because the recommended ones cannot fit.

The requests are those of the web app of each product, with as many cards at a time as it loads itself: 3 for Plotgres, 5 for Metabase, 6 for Redash, which is the limit of a browser. In Metabase and Redash, ten sessions of one account do the work. Neither has a limit for one person that this would touch.

## What is not the same

- **Redash answers in two steps.** Its web app asks once a second whether a query has ended, and so does the benchmark. So nearly every card takes a second or more, however quick the server is, and the ten people wait where others work. Its times are what people wait. They do not say how much its server could do.
- **Redash shows stored results** when a dashboard opens, and asks no database. That is quicker, and is other work. Here each card gets new results, as with its button "Refresh". If several people ask the same at the same moment, Redash runs the query once. The number of queries that arrived at the database is in the results.
- **Redash has no stream.** It stores the whole result in its database first and makes the file from that. The time until the first byte contains all of this.
- **Metabase shows at most 2,000 rows** of a query in SQL, so no query in the editor has more. A download has all rows in all three.
- **Java keeps memory** that it once had. The memory of Metabase depends on the size of the heap more than on the work.
- A dashboard of ours needs the web app first, and so do theirs. No browser is part of this, so files of the web app and the time to draw are not measured.

## Limits of the method

- The machines of GitHub are virtual, are shared with others and are not all alike. Times of two runs, or of two tables on this page, cannot be compared. Those within one table can: the products took turns on one machine.
- A round takes two to five minutes. Nothing here says how memory grows over days.
- Ten people, one dashboard, small library. What happens with 10,000 questions or 40 people is another question.
- "Without pauses" does not say how much a product can do. The databases and the program that makes the requests can be the limit.
- The small server has 1 GB for the containers alone. A real one also has an operating system and Docker, which need part of it.
- A restarted application is not one that has run for a week.
- Nothing between the containers is slow: they are on one machine, without TLS.

## The runs

[The workflow](https://github.com/Sealos/plotgres/actions/workflows/benchmark.yml) runs by itself:

| When | What |
|---|---|
| Every Monday | `master` and the newest release |
| After each release | The new release and the one before it, and also Metabase and Redash |
| By hand: `gh workflow run benchmark.yml` | The same as after a release, for `master` |

The summary of a run has a table for each server, and its archives have the values of each round as JSON. If the run is complete and nothing failed, the workflow adds them to the branch `benchmark-results`, and the website shows them on this page. Everything on this page but the tables is written by hand. No pull request and no release waits for a run. It fails if a target is missed, if a request or a download fails, if a container stops or runs out of memory, if a product has no complete round, or if the size of the image or the idle memory is much worse than in the last release. Problems of Metabase and Redash on the small server are a result, and only named. Everything else that is worse by more than the noise is only named. [ADR 42](adr/0042-benchmarks.md) has the limits and the reasons.

## Run it yourself

This needs Docker, Node 24, four processors and about 8 GB of memory. The computer should do nothing else.

```sh
make image
make benchmark
make benchmark SET=products MACHINE=small
```

| Variable | Default | Meaning |
|---|---|---|
| `SET` | `versions` | `versions` compares two versions of Plotgres, `products` compares Plotgres, Metabase and Redash |
| `MACHINE` | `team` | `team` or `small`, see [above](#what-is-measured) |
| `BEFORE`, `AFTER` | the newest release, and `plotgres:dev` | The images of Plotgres. `SET=products` uses only `AFTER` |
| `ROUNDS` | 7, or 3 for `products` | With fewer than 5, a difference between two versions is not judged |
| `TRIAL` | | With `1`, one short round with less data, to try the program. Its numbers mean nothing |
| `BENCHMARK_PORT` | 8095 | The first of two ports |

The results are in `e2e/test-results/benchmark`. To make the tables again from the raw values: `node e2e/benchmark/report.ts results.json`.
