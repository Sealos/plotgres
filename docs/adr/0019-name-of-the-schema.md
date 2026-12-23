# 19. The name of the metadata schema

Status: accepted

## Context

Plotgres keeps its data in a schema called `plotgres`. Some servers have rules for names, and two installations can share a database, so the name has to be a setting. Hundreds of statements contain it, and so do the released migrations, whose files and checksums must never change.

The metadata has hashes of passwords. Until now, the protections that keep it away from people who write SQL recognised it by its name.

## Decision

**The name is put in on the way to the server.** All SQL says `plotgres.`. `internal/store/schema` changes it in the messages of the PostgreSQL protocol that carry the text of a statement, on the connections of the metadata pool. `pgx` has a hook for the part that writes these messages. One of its modes writes batches past that part, so a tracer changes those. With the default name, neither is installed, and nothing is different from before.

- A small lexer finds the name, so that strings, comments and quoted names stay as they are. Values travel in other messages. Only in the simple protocol are they in the text, as strings.
- The name is always quoted as an identifier. Inside a string it is also escaped as one.
- A statement is changed when it is prepared. `pgx` caches prepared statements by their original text, so later uses cost nothing.

**Locks contain the name.** The advisory lock of the migrations has its old key for the default name, so that version 0.1 and later ones never migrate at once, and a key made from any other name. Most other locks are made from a text that starts with `plotgres`, where the name is put in too. One is a number written in the SQL. It stays a number for the default name, which version 0.2.0 has too, and becomes a text with the name for any other.

**Metadata is recognised by its content**: a schema that has a table `schema_migrations` with the column `checksum`, and a table `instance_settings` with the column `setup_token_hash`. A schema called `plotgres` needs only the first table, as before. This holds for every version. It reads only the system catalogs, through indexes. A connection is refused if its role can read one of these schemas, and the schema browser and the query builder do not show them.

**A new installation warns** at each start until it has a user, if the database has another one. That is what happens if somebody changes the setting and forgets to rename the schema.

## Alternatives

- **A placeholder or a function in every query**: hundreds of changes, one more thing to remember in each new query, and the released migrations would still need something else.
- **`search_path`** and SQL without the name: the same changes, and the setting is lost or shared by others behind a connection pooler in transaction mode. A table of someone else with the same name could be found first.
- **A wrapper around the pool and its transactions**: every package would use its own type instead of the one of `pgx`, for something that hardly anyone sets. It would have to know every way to send a statement.
- **A wrapper around the network connection**: the simplest one, and nothing could pass by. But `pgx` then no longer binds the password exchange to the TLS connection, which protects against somebody in between.
- **A comment or a table that marks the metadata**: old installations and restored backups do not have it, and a role that may only create tables cannot comment on the schema.

## Consequences

- SQL has to be written in the few forms that the lexer knows. [Development](../development.md#the-name-of-the-schema) lists them. A mistake shows as a missing table in the tests with another name, which CI runs. A lock whose key is a parameter or two numbers shows nowhere: two installations would wait for each other.
- Whoever may create tables with exactly these columns in a schema of the data can make Plotgres refuse a role that can read them. Before, a schema called `plotgres` did the same.
- Version 0.2.0 and older recognise only the name `plotgres`. Every Plotgres that connects to a database with metadata under another name needs a version with this decision.
- Copies of single tables of the metadata are not recognised, as before.
- `$$` in a name is refused, because it would end the block of code in the first migration.
