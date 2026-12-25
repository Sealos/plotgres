# 54. Help with SQL

Status: accepted

## Context

People who know their data but little SQL want help from a language model, in the editor. The [MCP server](0023-public-api.md) is the other direction: there, an application that somebody connects asks Plotgres. Here, Plotgres asks a model, so something leaves the server. What a model answers can be wrong, and what it reads can try to steer it.

## Decision

**Two decisions, both off at first.** Whoever runs the server, or an administrator, chooses the model, as for [Slack](0012-messages.md). An administrator then allows it for each connection, because one database can have harmless names and another one not. Without both, the editor shows nothing of it, the browser loads no code of it, and nothing is sent.

**Two interfaces.** Chat completions, which most services and programs for one's own server have, and the Messages API of Anthropic. Each needs one request and a few fields of the answer, so there is no library for them. The requests have only fields that every such server knows. That is why the length of an answer has no limit with chat completions but the time: the field for it has two names, and servers refuse one or the other.

**Only what `compose` writes is sent**: the task, what the person wrote, their SQL, and the names, types, keys and comments of tables. The server decides that, and not the page. A request has no field for anything else, and one with more fields is refused.

- **The text of an error is not sent.** It can quote a value, as in `invalid input syntax for type integer: "Ada"`, and a function can raise any text with any code. The code, its name from a list of our own, and the place in the SQL say enough: the model has the SQL and the schema.
- **The values of an enum and of a `CHECK` are not sent**, although they belong to the schema and would help. They are values, and some name customers or illnesses.
- **The names of pasted lists are replaced** where the SQL or the text has `{{list:name}}`, and then wherever else the name is in both, because a list can be private. They come back in the answer. The new names occur nowhere in the schema, the SQL and the text, or the answer about a real table would come back with the name of a list. If a table or a column has the same name, or it is a word of SQL that stands where SQL has it, only the places change, so that the SQL keeps its meaning.
- **A name of a list that somebody only mentions is sent as they typed it.** We could look for the names of all lists that they see. But lists are called `goals` or `customers`, so ordinary words would be replaced in every question, and nobody would understand the preview. The preview shows the name, and the guide says it.
- **Values that somebody writes into their SQL are sent.** Finding them reliably needs a parser, and SQL without them is hard to correct. The dialog and the guide say so.

**People read it before.** The preview and the request come from the same function. The first time on a connection, the text is shown and has to be sent from there. The browser remembers to which model somebody agreed. A request names that model, and the server refuses it if there is another one by now.

**An answer is a proposal.** It is shown as text, with the difference to the present SQL. Taking it puts it into the editor, where undo works. It never runs by itself, and is then ordinary SQL with the rights and limits of the person.

**Names and comments in a database are not trusted.** A comment is written as one string of JSON, so it cannot look like the end of the schema, and the instructions say that it is no order. Neither is a protection: a model can still follow it. What protects is that an answer has no effect. Links and pictures are text, because loading a picture could tell somebody what was asked. Characters that nobody can see, or that change the direction of a text, are removed, because the SQL would not be what it looks like. Those that the SQL of the person has already stay, or a proposal would change a string without showing it.

**Large schemas are cut in an order that people can understand**: tables that the text or the SQL names, those with a key to or from them, those with a similar name, then the others by name. A table is sent as a whole or not at all. The dialog says how many there are and names those left out.

**Limits** count in the database, so they hold for all instances: requests of one person in an hour, and of all in a day. A request counts before it is sent, in the transaction that also checks whether the connection still allows it. What fails or is stopped counts too, because the provider may charge for it. A request has a size and a time limit. It ends when the person closes the dialog or loses the access.

**One row for each request** has who, when, which kind and how much. Neither it nor the log or the audit log has a text.

**Outbound requests** follow [ADR 8](0008-outbound-connections.md). Only the environment can choose an address without TLS: with one from the app, an administrator could reach services inside the network that trust everybody. An error shows the status and the kind of error, never the text of the answer, which could repeat what was sent.

## Alternatives

- **Send the text of an error after removing what is in quotes**: PostgreSQL translates its messages, and functions write their own. One mistake would send a value.
- **Let the model look up tables by itself, with several requests**: it finds more in large schemas, but nobody could read before what is sent.
- **Show the answer while it is written**: nicer to wait for, but both interfaces do it differently, and a half proposal cannot be compared.
- **Refuse proposals that are no `SELECT`**: nothing runs without the person, and the rules of the connection apply. A filter would suggest a safety that it does not give.

## Consequences

- The model does not know the values of a column, so it can write `'Paid'` where the data has `'paid'`.
- Whoever changes the model changes it for every connection that allows the help. The settings name these connections, and everybody reads again what is sent.
- Someone who may write SQL can send any text to the model, within the limits. They could do the same without Plotgres.

## Later

- Choosing the tables by hand, for large schemas
- Allowing the values of enums, or results, for a connection
- Going on with a question after the first answer, and showing an answer while it is written
- Help in the builder, for charts and for names and descriptions
- Limits for groups of people
