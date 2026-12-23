# 10. History, audit events and cancelling

Status: accepted

## Context

The history of queries grows with every refresh of a dashboard, administrators need to know who did what, and a query can run on another instance than the one that is asked to cancel it. All of this has to work with several instances, through a connection pooler, and cost next to nothing in a small installation.

## Decision

- **Retention** is a job in every instance. It runs at the start and once an hour, and deletes the oldest records in transactions of 1,000 rows, with a pause between them. Each transaction takes an advisory lock that ends with it. Whoever does not get the lock leaves the work to the one who has it. Locked rows are skipped, so nobody waits.
- The history has a limit of days and one of rows, because one busy dashboard can write more in a week than everyone else in a year. The SQL in it can also have at most 2,000 bytes on the disk for each row of that limit, 1 GB by default. This is for very long queries, and ordinary ones reach the others first. Audit events have only a limit of days: a limit of rows would let someone push out what they did. Failed sign-ins are the exception, with a limit of their own, because strangers cause them.
- **Audit events** are stored in the transaction of the change. If the event cannot be stored, the change does not happen. They have no foreign keys and keep names as they were. They name the fields that changed, and have values only for what decides what someone may do, such as roles and access levels. An export is recorded before its first row leaves.
- A failed sign-in names the account if it exists, but never the email that was tried, because people also type their password there.
- **Cancelling** sets `cancel_requested_at` on the execution, unless the asked instance runs it. An instance looks for that once a second, and only while it runs queries.
- **Access that ends** needs no message. In the same round, the instance checks whether the session, the user and the access level would still allow each request that waits for a result, and ends the others. If several requests share a query, it goes on for those that are left. Everything that takes access away changes these rows, so no route has to think of it, and it works for all instances. A session that expires changes nothing, so the check looks at its times as well. An instance that stops goes on looking until its last request has ended. What the builder reads for somebody is not in the history. The request that waits for it does the same check itself, once it takes longer than a second. The history gets a query once it has its place, so what waits is in memory only. Until 0.1.0 a query finished with the access it started with.

## Alternatives

- **`LISTEN` and `NOTIFY`** would cancel sooner. But each instance needs a connection that is always open, which a pooler in transaction mode does not allow, and a notification that is sent while it reconnects is lost.
- **`pg_cancel_backend` on the data server** needs the process identifier and a connection to it, and does not reach a query that waits for a slot.
- **Partitions by month** make deleting cheap. They do not help with a limit of rows, and every query and migration would have to know them.
- **One instance as the leader** needs a lease that is renewed. Here it does not matter who does the work.

## Consequences

- A cancellation through another instance takes up to a second longer. The query can still end normally before.
- The history can exceed its limits by what is written in an hour.
- Deleting frees space for new records, but does not shrink the files of the database.
