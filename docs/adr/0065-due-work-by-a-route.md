# 65. Due work by a route

Status: accepted. It builds on [10](0010-operations.md), [11](0011-scheduled-jobs.md), [12](0012-messages.md) and [64](0064-in-a-node-process.md).

## Context

As [a part of a Node.js application](0064-in-a-node-process.md), Plotgres can be on a host for functions, such as Vercel. Such a host starts a process with a request, stops it between two, runs several at once, and ends them without a signal. A loop in the background never runs there. An alert that somebody makes would never be checked, and nobody would know.

## Decision

`PLOTGRES_DUE_WORK` says who does what is due: `background` as before, `route`, or `off`. It is a setting of the server and not only of the packages, because the code is there anyway, and some people want one cron for everything.

### The route

- `GET` or `POST /api/due-work` runs schedules, sends messages, and deletes old records, until nothing is due or the time is over.
- **There is no second version of the work.** `jobs.Work` and `jobs.WorkDue` are one loop, which ends when nothing is due in the second case. The same is true for `delivery.Run` and `SendDue`. What a feature does regularly is in `now`, and its loop calls it.
- **So the locks of [ADR 11](0011-scheduled-jobs.md) count here too.** Two calls at once share the work. If the host ends the process, the lease ends after two minutes, and the next call takes the run. It counts as lost, as after a crash of a container. An entry of the history that says "running" ends in the same way.
- **After a day without a call**, a schedule runs once, for the latest time that it missed. This is also as before.
- **Only what was due at the beginning of a call runs in it.** Otherwise a schedule whose next time comes in the meantime would run twice.
- The limits for jobs at the same time are those of the instance, also if several calls work there: four, half of them for alerts, and one report.
- Time: with 50 seconds, jobs begin for 25 seconds and are given back after 33. Messages begin for 37 seconds, and each has 10, with one and a half to record it. So one that a job makes at its very end still leaves, and none is cut off in the middle, after which it could arrive twice. If the caller hangs up, jobs are given back, but a message that began goes on.
- **A failure in a call is the last attempt** if the run before failed too, or if calls are an hour or more apart and the next one probably comes after the next regular time. Otherwise the last attempt, the only one that people hear of, would never come: nothing is tried between two calls, and the next regular time replaces the run. The first rule needs no guess about the next call, so it holds for the first call ever and for irregular ones. The second one tells people on the same day. With calls every few minutes, a short failure is tried again first.
- **A job that is stopped because the time of a call is over failed once.** After five attempts it is given up and people hear why, or it would begin again with each call. If the server stops, the caller hangs up, or the time was over before the job began, that is no attempt.
- **A call ends only after a round in which no channel had a message**, and which began after all jobs and all messages before had ended: a message to Slack that fails for good makes an email. It does not rely on being woken up, because the sender for messages about accounts can hear that in its place.
- All who send on an instance share one line for each channel, so two calls at once keep the pause of a second between messages too.
- The time of the call is noted within a second or not at all, because somebody can hold a lock on that row.
- `GET` changes something, against our rule. Vercel can send nothing else. No other site can make a browser send the secret, and `HEAD` is refused.
- **The secret** has at least 16 characters and is compared by its hash in constant time. A right one always works, also from an address with too many wrong ones: otherwise anyone could keep the caller out where all addresses look the same. So the limit makes guessing slow, but the length is what protects.
- The answer has only numbers, because whoever reads the log of a cron job may not know more.

### Honest about time

Nothing runs more often than somebody calls, and Plotgres cannot know how often that will be. So everyone who plans something is told that it can be later. Administrators see when the last call was, and since when something is due. There is no warning after a certain time: a call once a day is all that some plans allow.

### Off

Creating, changing and resuming a schedule fails with the name of the setting. The check is in `internal/jobs`, which every way leads to: the app, the API, files, the MCP server and the import. Existing schedules stay, can be removed, and the app says that nothing runs. Old records are deleted once at each start, or the database would grow for ever.

### What goes on after an answer

- An invitation or a link for a forgotten password cannot wait for a call that comes once a day. In these modes, each process sends messages about accounts when somebody causes one, and nothing else.
- The answer to "forgot password" comes before anyone looks whether the account exists, so that its time tells nothing. The email is therefore always sent after the answer. The server counts such work, and `waitUntil` gives the host a promise for it. The counting is in Go (`internal/afterwards`), and has two parts: the requests whose handler still works, because a call for due work goes on for a moment after its client has gone, and the messages about accounts. The promise settles when both have ended, after 100 seconds without any step, or after 5 minutes. A message about an account that a stopping call gives back wakes up whoever sends those, so it is counted again. Without `waitUntil`, a process that stands still sends it when it is woken up, or the next call does.

### Connections after a pause

While a process stands still, a router can forget its connections, and neither side hears of it. In these modes, each connection to the metadata is tried before it is used, for 3 seconds at most, and connections to other databases are used again only within 10 seconds. The limit of 3 seconds is there in every mode now: before, a connection that was forgotten kept a request waiting for minutes.

Requests to a process that is starting wait for it, up to 10 seconds. Before, they got the status 503, and a call by cron would have been lost.

## Alternatives

- **To do due work with ordinary requests of people**, as some systems do: their requests become slow, and at night nothing runs.
- **To refuse schedules on such hosts** is `off`. It is simple, but alerts are a reason to have Plotgres.
- **A queue of the host** differs with each host.
- **To hold back an answer until the email has left** needs no `waitUntil`, but shows by the time who has an account.
- **`plotgres run-due`**, a command for cron, needs the program on the machine, with all settings.

## Consequences

- A question that needs longer than the time for jobs never ends there, and neither does a report whose cards need longer together. The answer counts it as interrupted each time, and the run fails after five attempts.
- Limits that are kept in memory, such as those on wrong passwords, count for each process.
- What this ADR says about such hosts was simulated (`node/test/due-work.test.ts`), and never tried on one.
