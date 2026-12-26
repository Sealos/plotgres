# 60. When the first steps end

Status: accepted.

## Context

A new installation is of use once somebody else has looked at a dashboard. So the last of the first steps ends then, and the server has to know it.

The history of queries cannot say it. It does not know whether a question ran on a dashboard, a stored result leaves nothing there, old entries are deleted, and looking for one takes long in a large history.

## Decision

**One time for the whole installation**, `dashboard_seen_at` in `instance_settings`: when somebody else than its owner first got a result on a dashboard in a team folder. It is set once, and never changes.

- **Nothing says who it was, on which dashboard, or how often.** Nothing leaves the installation.
- Only a person who opens a dashboard counts, also with a stored result. An administrator who sees Plotgres as somebody else does not count, and neither do access tokens, visitors, schedules and reports.
- It is written after the answer, apart from it. If that fails, the card works, and the next one tries again. Once the time is there, the server remembers it and writes nothing more.
- Only administrators can ask for it, with `GET /api/first-steps`.

## Consequences

- An installation from before has no time yet. It gets one when somebody else opens a dashboard the next time.
- A private dashboard does not count, also if another administrator opens it.
- Until the time is there, a person who opens a dashboard causes one small statement a minute at most.
- A result without any row does not count.
