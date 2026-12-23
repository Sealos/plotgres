# 27. Building with tokens, and from an AI application

Status: accepted. It extends [23](0023-public-api.md), where every tool only read, and the API wrote little.

## Context

People want to say "make a dashboard of our sales" to an AI application, and get one in Plotgres. The API and the MCP server could read, run and rename. An MCP client is a program outside of Plotgres that acts for a person, and a model decides what it does. That model reads rows, comments and descriptions that other people wrote, and any of them can contain instructions.

## Decision

**One implementation**

- `internal/publicapi/building.go` has the types and one method for each operation. The addresses below `/api/v1` and the tools of the MCP server call the same methods with the same types. The schema of a tool is made from these types, as the OpenAPI description is.
- The rules stay with the packages that own things. A change of a dashboard becomes the input that the editor of the web app would send, and goes the same way from there: access, hidden cards, locked filters, versions, audit log.
- The definition of a built question, the visualization and the lists of values are part of `/api/v1` now, with types of their own. ADR 23 left them out because they still changed. Without them, nobody can build anything.

**Tools for a model**

- Few tools, each for something that a person would ask for. A change has only what should change, because a model that has to repeat a whole dashboard forgets parts of it.
- `try_question` checks everything that saving checks, and also whether the chart names columns that the result has. Only a result can tell that.
- Cards have a width and a height in words, and flow as words do. Nobody calculates a grid. An exact place is possible.
- Errors say what to correct. Notes say what is probably not meant, such as a filter that acts on nothing.
- A change needs the version that was read, as in the app.
- Where something new is saved has to be said, and the description recommends the personal folder. So nothing is shared by accident.
- The annotations of the protocol say which tools only read, which add and which change, so that an application can ask its person. They protect nothing: an application can ignore them.

**Scopes**

- `library:write` is for making and changing questions, dashboards and folders. It was in no release before, so its meaning could grow.
- **To save a question that asks something new needs `sql:run` too, also if it is built without SQL.** Whoever can save one and run it can read all that the connection can. With `library:write` alone, a token could otherwise read tables by building questions. A list of values from a column needs it as well: with "only these values", each guess tells whether a value is there. The access is still decided by the level: Explore is enough for a question without SQL.
- **Schedules and alerts have a scope of their own, `schedule:write`.** Everything else that a token does ends with the token. These go on, with the access of the person. The form for a new token says so.

**What a token cannot do**

- **It changes nothing that leaves Plotgres by itself**: a dashboard with a public link or a report to others, a question on such a dashboard or in a list there, or a question with an alert to others. A person who edits a public dashboard sees that it is public, and decides. A model that was led by a row in the database would publish the data of the company with one call, and nobody would look at it before. `library.KeepInside` decides it, in the transaction of the change. Also names and texts count, because data can be in them. A link or a report that stands still, because the dashboard is private or in the archive, counts too: it goes on later, and nobody would know what changed meanwhile. So does a schedule, because others would then see results as old as it makes them. Tags do not. The API has the same rule as the MCP server: a script and a model use the same tokens, and with two rules the model would take the weaker way.
- **Alerts tell only their person**, in the app or with an email to the address of the account. In the app a person can choose other addresses and channels. With a token, that would be a way to send data out again and again, also after the token was revoked.
- It takes over no schedule. In the app, whoever changes the schedule of a colleague becomes its owner, and it then runs with other access.
- It neither archives nor deletes. A card can be removed, and its question stays.
- **A service token still owns nothing**, so it makes no questions, dashboards, schedules or alerts. It can change what the team shares. An owner decides who sees something private, whose access a schedule uses and who can be asked. To let the administrator who made the token own its work would give it the access of that person, and end it when they leave, which is what service tokens avoid.

## Alternatives

- **Writing only through the MCP server**: a script would have to speak the protocol of a model for what is a simple request.
- **A generic tool that sends any request to the API**: one tool, and no application could tell reading from writing.
- **The whole dashboard in each change**, as in the web app: simpler here, and every answer that was cut would delete cards.
- **Warnings in place of the refusal for what is public**: the model reads the warning, and not the person.
- **A setting that turns the refusal off**: possible later with a setting. It is easier to open something than to close it.
- **A draft that a person has to accept**: strong, and needs a new state for questions and dashboards. The personal folder does most of it.

## Consequences

- Who wants to change a dashboard with a weekly report from an AI application has to do it in the app, or let it make a new one.
- With `library:write`, a model can change every question and dashboard that its person can, if it does not leave Plotgres. The version before is not kept. So it is a scope to give with care, and the guide says so.
- A person who makes a public link in the same moment in which a token changes a question can publish the change. The change of a question does not lock dashboards, because that would be the wrong order.
- A new way in which something leaves Plotgres has to be added to `library.KeepInside`.
- The definition of a built question is a promise now. New parts can be added to it.
