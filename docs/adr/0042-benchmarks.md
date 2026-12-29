# 42. Benchmarks that run by themselves

Status: accepted. Results reach `master` through a pull request since [ADR 66](0066-one-required-check.md).

## Context

Issue 1 set targets for memory and for small servers, and issue 20 asks for a comparison with Metabase and Redash. Without measuring, nobody notices when a change makes Plotgres heavier: each one adds only a little. The machines of GitHub cost nothing and are there every week, but they are shared, and differ from run to run.

Plotgres competes on features, not on speed. So this is a tool that tells us something, and no advertisement. The tables are on one page of the documentation, as plain measurements with their method and limits, and nowhere else on the website, such as the start page. [Benchmarks](../benchmarks.md) has the method and the numbers.

## Decision

**A program of our own in `e2e/benchmark`**, in TypeScript like the other tools there, without a new dependency. It uses each product as its web app does, over HTTP. Tools for load tests know neither the polling of Redash nor the last line of our streams, which says whether a query failed.

**The kernel counts.** Memory and processor time come from the control group of each container, read ten times a second. The memory is what `docker stats` shows. A control group around all containers of a product gives them one limit, as one server does. A limit for each container alone would give 1 GB to each.

**The application has processors of its own.** The machines have four. On the server for a team, the application has two, and everything else shares the other two: its database and queue, the database with the data and the program that makes the requests. On the small server, the application shares one with its database and queue, and the other two do not touch it.

### Noise

**Only numbers of the same machine are compared.** Both versions take turns in one job: round 1 begins with the release, round 2 with the new version. So a machine that is slow, or becomes slow, is slow for both. No verdict uses a number of last week. All runs are kept and shown, but only for people to look at.

**A pair is one round of each version, right after each other.** There are seven. A difference counts only if

1. the medians are further apart than a limit for this metric, in percent,
2. they are also further apart than a small amount, because 0.02% and 0.06% of a processor are both nothing, and
3. at least six of the seven pairs say the same. By chance, that happens to one metric in 16 in one direction, and the limits have to hold as well.

The limits come from four full runs on 23 December 2026, on four kinds of processors, in which both versions were the same program (0.3.0 has the code of `master` of that day). So every difference was noise. This is the largest one between two medians:

| | Largest difference of the same program | Limit |
|---|---|---|
| Size of the image | 0.0% | 5% |
| Idle memory of the application | 2.2% | 5% |
| Idle memory of the database | 1.2% | 10% |
| Highest memory of the application under work | 8.4% | 15% |
| Processor time for each card | 1.8% | 10% |
| A card, median | 3.2% | 25% |
| The whole dashboard, median | 14% | 25% |
| Start | 18% | 25% |
| Throughput | 11% | 20% |
| A card, 95 of 100 are quicker | 20% | 35% |

None of these runs named a difference. A run that compared 0.2.0 with 0.3.0 named eleven on each server, among them the size of the image, the idle memory and the time of a dashboard. The card with the median of 22 ms on one machine took 66 ms on another, which is why only numbers of one machine are compared.

**What fails a run.** A failed run writes an email to somebody, so it must mean something:

| | Named in the summary | Fails |
|---|---|---|
| Size of the image | 5% | 25% |
| Idle memory | 5% | 25% |
| A target of issue 1, measured for the new version alone | | When it is missed |
| A request or a download that fails, a container that stops or runs out of memory, a product without a complete round. For Metabase and Redash on the small server that is a result, and only named | | Always |
| Highest memory under work | 15% | |
| Processor time for each card | 10% | |
| Times and throughput | 20 to 35% | |

The size of an image is the same each time, so its limit is not about noise. A release with many features makes it larger by 10 or 20%, and that is a decision and no accident. Debug symbols or a wrong base image are an accident. Idle memory is the steadiest of the others, and it is a promise. Times are never a reason to fail: they depend on the machine most.

### When

Once a week for `master`, and for each release. CI starts it as its last step for a tag, because GitHub starts no workflow for a release that a workflow published. By then the release is complete. The job may fail without failing CI, and has only the right to start a workflow. The benchmark itself can only read.

Metabase and Redash are measured after a release and by hand. Their versions are pinned with a hash, and change only with a commit.

### Where the numbers go

**The folder [benchmark](../../benchmark/README.md) on `master`** has the values of each round of each run, and a page with all of them. A workflow adds one commit for each run that is complete and has no problem. Any other run changes nothing, and is only in the list of runs. The website takes the newest tables from the folder when it is built, and [benchmarks](../benchmarks.md) on GitHub links to it. The text there is written by hand.

Until 26 December 2026, the results were on a branch of their own, `benchmark-results`. Then the branch was deleted, probably while old branches were cleared, and the links on the start page led nowhere until it was restored. It stays, because the guides of 0.6.1 and 0.7.0 link to it, and gets nothing new after 0.7.0.

- One job writes, after all measurements, and has only the rights that a pull request and its checks need. Its commits reach `master` without a review, so its script adds nothing but this folder. It runs nothing that was built or downloaded: it reads numbers, and `publish.ts` accepts only numbers and simple texts. What another product answered when it failed is shortened, and keeps only letters, digits and simple marks. Another job, with only the right to start a workflow, then starts the one of the website, because a push with the token of a workflow starts nothing.
- No pull request starts the workflow. By hand, only people who may write to the repository can, and it writes only for `master` and the tags of releases.
- The commit reaches `master` with a pull request of the workflow, after the same checks as every other. The job starts them itself, because the token of a workflow starts none, and merges when they have passed. See `scripts/change-master.sh`.

| | The folder | A branch of its own | A pull request for `docs/benchmarks.md` | The archives of the runs |
|---|---|---|---|---|
| Work for people | None | None | Somebody merges it each week. Its checks do not start by themselves, because the token of a workflow made it | None |
| `master` | A commit with numbers each week, about 60 kB | Untouched | A commit with numbers each week | Untouched |
| Settings of the repository | Workflows must be allowed to open pull requests | None | Workflows must be allowed to open pull requests | None |
| Earlier results | All, in one place, and in each clone | All, until somebody deletes the branch | In the history of one file | Gone after 90 days |

## Alternatives

- **On each pull request**: 35 minutes for an answer that is mostly noise.
- **A machine of our own**: steadier numbers, but it costs money, and somebody has to look after it. A public repository should not run the code of strangers on it.
- **Counting instructions or allocations** is almost free of noise, but says nothing about the memory of a container or a database, and cannot be done for other products.
- **A chart of all runs**: each point would come from another machine, and a change of the machine would look like a change of ours. A table with the processor in each line does not look like that.
- **k6, wrk or similar**: another program to pin, and each product would still need its own script.

## Consequences

- A slow growth, 4% with each release, is never named as worse. The targets are absolute, and the table with all runs shows it.
- A new version of the API that the program uses needs a change here. Both versions get the same requests, so a new field that is required breaks the comparison with the last release until the next one.
- A new release can lie: if the last release was bad, the next one looks good.
