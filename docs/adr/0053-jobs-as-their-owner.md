# 53. Schedules, alerts and reports on connections that tell the database who asks

Status: accepted as a direction, not built. It builds on [14](0014-stored-results.md), [16](0016-alerts.md), [21](0021-scheduled-reports.md) and [44](0044-firm-row-level-security.md).

## Context

On a connection that tells the database who runs a query, row-level security shows each person their own rows. Nothing runs there without a person: no schedule, no alert, and reports leave out its cards. People ask for it all the same: "Tell me when one of *my* orders is late."

Every job has an owner, and runs with their access already. So it could also run with their name. The question is who gets to see the rows.

## The ways

| Way | What is dangerous |
|---|---|
| **1. As today**: not possible | Nothing. People build it elsewhere, with a user of the database that sees all rows |
| **2. A schedule stores the result of its owner** | Everybody who opens the question gets the rows of the owner. This is the leak that row-level security should prevent |
| **3. A stored result for each person** | No wrong rows, but a query for each person and each time, also for people who never look. Rows stay for someone whose rights in the database ended, because Plotgres does not learn of that |
| **4. Alerts and reports as their owner, to anybody** | The owner sends their rows to others, each day, without looking at them. What the owner may see can grow meanwhile |
| **5. Alerts and reports as their owner, only to themself** | Rows go only to who may see them. Two dangers stay, see below |
| **6. A name for the machine**, such as `reports@example.com`, that an administrator enters for a connection | The policies decide what it sees, and it is the same for everybody. But whoever reads the message sees rows by the choice of an administrator, and not by a policy for them. For a connection of its own with another role, this works today |

## The dangers of the fifth way

- **SQL that somebody else changes.** A question runs as whoever opens it, so its author can write SQL that passes on what they see ([ADR 44](0044-firm-row-level-security.md#what-it-does-not-close)). Today somebody has to open it, and can look at it before. A job opens it for them every hour, at night too, also after it was changed. This is the greatest danger.
- **Messages leave Plotgres.** Rows are then in a mailbox, where no policy holds. The history of alerts and what waits to be sent is encrypted with the key of Plotgres, but it is kept.
- **The email decides.** A job uses the email that the person has at that moment. If an administrator changes it, the next run sees other rows. That is so for people who sign in too.
- **An owner who left.** Jobs stop when their owner is deactivated. That works today.
- **Another owner.** An administrator can give a job to somebody else. It would then send other rows, to the address of the one before.

## Decision

**The fifth way is right, if somebody builds it. The others are not.** Its rules:

1. Only alerts and reports. **Never a schedule that stores a result**, because others read that.
2. **Only to the email of the owner**: no channel, no webhook, no other person. This is checked when it is saved, before each run and again when the message is sent. Giving the job to somebody else makes them the only one who gets it.
3. **It stops when somebody else changes the question**, or a question, a list or a dashboard that it reads. The owner gets a message without rows, looks at the change and starts it again. A job remembers the versions that its owner has seen.
4. The value of an alert is not in its history, as on connections that forbid storing results.
5. An administrator allows it for each connection. It is off at first.
6. It is not possible with a service token, and an administrator who [looks as somebody](0052-see-as-somebody-else.md) cannot make one.

**It is not built now.** The third rule needs versions for everything that a job reads, and the second one a check in three places of alerts, reports and deliveries, for every kind of destination. That is neither small nor safe to do in passing. Without the third rule it would be easy, and would turn every shared question into a way to collect the rows of others at night. Nothing is lost by waiting: refusing is what happens today.

## Consequences

- Schedules, stored results, alerts, reports, public links and embeds stay impossible on such connections. The messages in the interface stay as they are.
- Whoever needs a report with the same rows for everybody makes a second connection to the same database, with a role whose policies show just these rows, and without telling the database who asks. The guide says so.
- If this is built, the tests begin with rules 2 and 3.
