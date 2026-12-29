# 66. One required check, and a plan for the others

Status: accepted. It changes how results reach `master` in [ADR 42](0042-benchmarks.md).

## Context

GitHub can refuse to merge a pull request until certain checks have passed. It knows them by their names. Eleven checks counted as required, but only because people agreed on it, and four places had the list. Whoever renamed a job, or added one, had to think of all of them.

There was a second problem. GitHub takes a job that was skipped for one that succeeded, and a skipped job with a matrix has no names for its parts. So every job started, asked a script whether it had something to do, and often ended after a few seconds. Three jobs did nothing but collect the results of others.

The tests were shared out by their number. One of three parts took 381 seconds, and another 119. The longest part decides how long people wait.

## Decision

**The job `Plan` decides everything at the start.** `scripts/checks/plan.mjs` looks at the changed files and says which jobs run, and with how many parts. The others ask for its answer and are skipped as a whole. The plan is in the summary of the job.

**What nobody wrote down makes everything run.** The rules say for a folder what a change in it can break. A file that fits no rule could break anything. So a mistake costs time and not safety, unless a rule is wrong. Two things catch that: a test compares the rules with the files that tests read, and every push to `master` runs everything except the website. That has a workflow of its own there, which runs only if something changed that it shows. So a link that breaks because a file elsewhere moved is found in the pull request or not before the next publication. For this reason nearly every rule includes the website.

**The job `Required` is the only check that the rules of `master` need.** It always runs, needs all others and fails unless each succeeded. A skipped job is fine only if the plan left it out. A test fails if a job of `ci.yml` is missing in its list.

**Parts are made from measured times.** `scripts/checks/times.json` has the seconds of each test, and `parts.mjs` gives the longest first, always to the part that has least so far. Each part does this by itself from the list that Go itself gives, or from the files of the browser tests. As the list and the rule are the same everywhere, each test is in exactly one part, also a new one. A test without a time counts as a short one, and those are spread evenly.

Go runs 8 tests at once in a package, and most of them wait. The time from the start of a test to its end therefore says little. `go-output.mjs` shares out every moment among the tests that run in it, so that all times together are the time of the machine.

**A workflow renews the times once a week**, from the last five successful runs on `master`. It changes the file only if the longest part became more than 15% longer than the average, and new times help.

**Workflows change `master` like everybody else**, with a pull request that needs the same check. `scripts/change-master.sh` does this for the results of the benchmark and for the times. GitHub starts no checks for a pull request that a workflow made, except if the workflow starts them itself. So it starts CI for its branch, waits, and merges if `Required` passed. The rules do not count a check that was started like this, but they count a status, so the script writes the result down as one, for exactly the commit that was checked.

**The checks of the website are a called workflow.** `check-website.yml` runs as a part of CI for pull requests, and of `website.yml` for what is published.

## Other ways

| | One required check with a plan | Several required checks | Filters by path in each workflow | A service that splits tests |
|---|---|---|---|---|
| A renamed or a new job | Nothing to do, a test looks after the list | The rules of the repository change with it | The same | The same |
| Documents only | Skipped jobs | Each job starts and ends | The check never comes, and GitHub waits for it for ever | Depends |
| What it needs | About 500 lines here | Discipline | Little | An account, and our results go to somebody else |

- **A second required check for the website** would have been less work. But it needs a second plan and a second job that collects, and people would look in two places.
- **To calculate the parts in the plan** needs the list of the tests before anything is compiled. Reading it from the source is a guess, and compiling takes a minute in which everybody waits.
- **The way of Playwright and Go to share tests out** is by number. That is what we had.
- **A workflow that may pass the rules** is not possible with the token that GitHub gives it. A key that may do it would be one more secret, and one that can write anything to `master`.

## Consequences

- A pull request waits for the plan first, which takes about 20 seconds.
- `Required` says nothing about the title of a pull request, which is a workflow of its own, because the title can change without a new commit.
- One test that takes three minutes keeps its part at three minutes. More parts do not help then.
- More parts are not always quicker: GitHub gives this account 20 jobs at once. Each part also starts PostgreSQL and compiles, which takes about a minute.
- The results of a benchmark reach `master` after the checks, and not at once.
