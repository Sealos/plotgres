# 11. Scheduled jobs

Status: accepted

## Context

Stored results, alerts and reports all need work that runs at certain times, without anyone waiting for it. It has to work with several instances, survive a stop at any moment, and need nothing besides PostgreSQL. An installation without schedules must not pay for it.

## Decision

**One module, many kinds.** `internal/jobs` knows when a job runs, as whom, and what happened. What it does is a `Kind`, which a feature registers. The feature keeps what its schedules are about in a table of its own that refers to `schedules`, so there is no JSON column.

**Times**

- A schedule is an interval of elapsed time, or a time of day in a time zone: daily, on days of the week, or on a day of the month. The 31st means the last day of a shorter month.
- PostgreSQL turns the time of day into a point in time. All instances then agree on the rules of the time zones. When the clocks go forward and skip the time, the job runs as much later: 02:30 becomes 03:30. When they go back and the time comes twice, the job runs once, the second time.
- An interval does not know days or time zones. It counts from when the schedule was saved, which also spreads the load.
- Every comparison uses the time of the database. An instance measures only durations with its own clock.

**Claiming**

- Each schedule has one column that is indexed, `due_at`: when an instance has to do something. That is the next regular time, the next attempt of a run that failed, or the end of the lease of a run in progress.
- An instance takes the schedule that has been due longest with `FOR UPDATE SKIP LOCKED`, and moves `due_at` to the end of a lease of two minutes, in one short transaction. No transaction is open while a job runs. A unique index allows only one open run for each schedule.
- While the job runs, its instance renews the lease every 30 seconds. If it dies, another instance takes the run after two minutes at most, plus the minute until it looks.
- If the instance cannot renew the lease, it stops the job before the lease ends. Each claim of a run has a number. Whoever has an old one can record nothing, and `Run.Save` refuses what the job wants to store.
- An instance that is asked to stop gives its runs back at once. Jobs have 5 seconds for that in total, while requests end. If one does not listen, its run is taken after the lease.
- An instance runs at most four jobs at a time. A kind of which there can be very many, such as alerts, has at most two of them. One that takes long, such as [reports](0021-scheduled-reports.md), has one, and its owners take turns: the schedule of whoever had one least recently is next, whatever has been due longest. `claimed_at` has the last time of each schedule.

**Failures**

- A run has five attempts, with 1, 2, 4 and 8 minutes between them. Only attempts that failed, or were lost with their instance, count. A run that is given back because the server stops, or because the owner changed, goes on at once with as many attempts left as before. A kind can say that another attempt is useless.
- When a regular time has come, it replaces the run that is still open, whatever that one waits for. The old run ends as `replaced`, or as `failed` if it had no attempt left. The new one has its own time and all five attempts. A run in progress is not stopped for that.
- A job that crashes Plotgres does not do so for ever. The schedule counts how often in a row an instance disappeared while it ran, also across runs that replace each other. After five times it is paused, and administrators see why. It starts again when someone changes it, gives it to another owner or resumes it. One that an administrator paused does not start again when its owner changes it. Any attempt that ends by itself, well or not, sets the count back to zero. One that is given back by a requested stop leaves it as it is.
- A kind can have a history of its own. It is told about every run that ended without success, and about the times that passed without one, in the same transaction.
- After downtime a schedule runs once, for the latest time that it missed, and then at its next regular time.

**Owners**

- A job has the current access of the owner of its schedule. The owner is read again for each attempt. If the role or the email changes meanwhile, the attempt is stopped and another one starts. The kind checks the access as a request would.
- Schedules of a deactivated user stand still. A run in progress is told to stop within half a minute and ends as `canceled`. A query of a [scheduled question](0014-stored-results.md) stops sooner. An administrator can give the schedule to someone else, which is an audit event. A schedule that is overdue then runs once, soon.

**People first**

- Queries of jobs set `query.Request.Background`. They count within all limits of people. In addition, they get at most half of the slots of a connection and of the instance, and a free slot goes to them only if no person waits for it.
- A query of a job that gets no slot in 10 seconds fails, and the run is tried again later.

**What administrators see**

The API lists schedules, runs and failures, changes owners, and pauses schedules and starts them again. The screen is under **Activity**. [ADR 14](0014-stored-results.md) has the first kind of job.

## Alternatives

- **An advisory lock or a leader** that runs all jobs: one instance does all the work, and a lock of a session does not work through a pooler in transaction mode.
- **A transaction that stays open while the job runs** needs no lease. But it holds a connection for each job, keeps PostgreSQL from cleaning up, and is cut by an idle timeout.
- **`LISTEN` and `NOTIFY`** would start new schedules at once. [ADR 10](0010-operations.md) has the reasons against it.
- **`pg_cron`** is an extension that many managed databases do not have, and cannot call Plotgres.
- **Cron expressions** are compact, but hard to read, to validate and to show in a form. Typed columns say the same.
- **A library for job queues** brings its own tables, migrations and workers for far more than is needed here.
- **Time zones in Go** would need the list in the binary or the image, and could differ between instances during an update.

## Consequences

- Without a kind of job, nothing runs. With one, each instance sends one short transaction a minute while nothing is due.
- A job can run twice: if the outcome of a run that succeeded cannot be recorded, it runs again. What it stores must replace what was there. An email can arrive twice.
- Plotgres cannot tell which of the jobs that ran at the same time brought it down. Another job that is lost each time together with the guilty one is paused too.
- A new schedule is found within a minute. If its first time is sooner, that run is late by as much.
- On a connection that allows one query at a time, a job and people share that one slot. People then wait until its query ends, or are told after 10 seconds that the connection is busy. A running query of a job is not stopped for them.
- A schedule whose job takes longer than its interval runs again as soon as it ends, or a minute later if it failed.
- If PostgreSQL does not know a time zone any more, the schedule runs once a day, and the log says so.
- Runs are deleted with the history of queries, after the same time and with a limit of the same number.
