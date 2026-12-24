# 39. Earlier versions of questions and dashboards

Status: accepted

## Context

People change questions and dashboards that others use. They want to see who changed what and when, compare, and go back. A question is spread over 21 tables and a dashboard over 9, and nearly every new feature adds a column or a table to one of them. So the way to store a version has to stay right when somebody adds a setting and does not think of the history. The worst mistakes are a setting that is missing in the history without anybody noticing, and a version that shows somebody what they may not see.

The rule of this project is that there are no JSON columns: what has a known shape is stored in typed columns.

## How a version is stored

| | Copies of the rows, in tables of the same shape | One document for each version | Only the differences |
|---|---|---|---|
| Size of a version | All rows again, each with its key and header. About 25 rows for a dashboard with 10 cards | One row. 1 to 5 KB for most, which PostgreSQL compresses from 2 KB on. 100 KB of SQL take about 20 to 30 | The smallest |
| A new setting | A second column or table in the same migration, and the code to copy it there and back | Nothing in the database. The code that reads and writes the setting is what the API needs too | A way to describe and apply its difference |
| A forgotten setting | It is lost when a version is restored | The same, but there is only one place to forget it, and a test finds it | The same, and every later version is wrong too |
| Constraints | The database checks old rows by rules that are newer than they are. A migration has to change what people once saved, or drop the rule | None. What is restored is checked like anything that somebody saves | None |
| Reading an old version | The present code | A setting that did not exist has its default | All later differences, in their order. None may be missing |
| Deleting old versions | Simple | Simple | The oldest one has to be written anew first |
| SQL can look into it | Yes, and nothing needs it | Badly, and nothing needs it | No |

**A version is one document**, in the column `content` of `question_versions` or `dashboard_versions`. Its type is `json`. This is an exception from the rule, for these reasons:

- The database never looks into it. No query has a condition on it, joins it or changes a part of it. It is written once and read as a whole.
- What the database has to know is in typed columns beside it: who, when, which version, and what decides who may see it.
- Typed tables would double 27 tables, and each later migration of them. Seven changes that were made at the same time as this one would each have needed it.

`json` and not `jsonb`: it is stored as it was written, and nothing needs an index. It is not a text or bytes either, because that would only hide what it is.

**The document is what an editor would send.** For a question, it is the body of the request that saves it. For a dashboard, it is all of its cards and filters with their identifiers, whoever may see them. The functions that read a question or a dashboard for the API make it, and restoring hands it to the function that saves one. So there is no second description of a question that could be different from the first.

**Only what was replaced is stored.** Right before a change, in its transaction, the present state becomes a version. The newest entry in the list is the question or the dashboard itself. So what never changes costs nothing, what existed before Plotgres had a history needs no migration, and the newest entry is never out of date.

### What finds a forgotten setting

- `TestEveryColumnIsInTheVersions` asks the database for all tables that belong to a question or a dashboard, by their foreign keys. It changes every column of them, one after the other, also those of a primary key, and expects another content each time. A new column that is not read, and a new table that the example of the test does not use, fail it. So does a table that refers to one of them and is not deleted with it, until somebody says what it is. Whoever adds something that is no part of a version writes the reason into the list `notInVersions`.
- `TestEverythingComesBack` saves questions and dashboards that use all of it, empties and restores them, and expects the same content. A request that leaves something out can keep it, as with the tabs of a dashboard. So the test sends empty lists, and the example has values that are not the default.
- In the web app, the words for a comparison are tables with an entry for each setting, and the types refuse one without an entry. These types are made from those of the API. If the types do not know a setting either, the comparison names it as the API does, so that no change is silent.

### Documents of older versions of Plotgres

They stay as they are. A setting that is missing has the value for a request that leaves it out, which the API needs anyway for programs that do not know it. If a default means something else than before, or a setting gets another name or shape, `readContent` in the package has to translate it. `testdata/versions` has documents as they were written, and a test reads them. Add one when the shape changes, and never change one that is there.

## Who may see a version

- Only people who may change the question or the dashboard as it is now. Others have no use for it, and a removed description can be removed for a reason. For a question this is also the level that shows its SQL.
- A version of a question on another connection also needs the level there. If that connection was deleted, nobody sees the version any more, because nobody knows who could.
- What was replaced while the item was in a personal folder stays with whoever owned it then and the administrators, also after it was shared or got another owner. What was there when it was shared is for everybody who can change it.
- The cards of a version of a dashboard follow the rules for its present cards: without access to the question there is only the place, which includes the tab, also for a question that is private or in the archive. So do its filters and their lists. Where a list came from is told to nobody once that was deleted.
- A card also needs access to the connection that its question had when the version was replaced. Its title and its filters are about what was there, and somebody without that access never saw them. This holds only for what was replaced before the question moved: a title that stayed was there for everybody to read after it. It is the same for a question in the archive. If that connection was deleted, nobody sees the card in the version, as with a version of a question.
- The names of what a version refers to are not stored. A link of a table has the name that its dashboard has now, if whoever sees the question can open it, and a built question has the name of the question that it reads if the person can see that one now.
- Visitors with a public link or a signed token have no versions. The routes are for editors who are signed in.
- The list says that there are versions which the person cannot see. The gaps in the numbers say it anyway.

## Restoring

It saves the version once more, with the next number. Nothing in the past changes. It goes through the same function as a change in the editor, so it needs the same access, keeps the same promises to others, deletes the stored result if the question asks something else, records a change of something public, and is refused if somebody saved a newer version meanwhile.

- A question of the builder is checked against the database, so it is refused if a table is gone. It is also refused if it reads another question that is gone, in the archive or hidden from the person: without it, nothing is left to ask.
- A card, a filter or a tab that was removed gets its old identifier back. Otherwise the next comparison would say that all of them are new.
- A card does not come back if its question was deleted or is in the archive, or if the person cannot see it. Neither does a list of values whose source is gone, in the archive or hidden from them, of a dashboard or a question. A link of a table stays, but leads nowhere until somebody chooses another dashboard or filter, as when these are deleted. What the question or the dashboard has now can always stay. A filter does not come back to a card whose question has no such parameter any more. The answer says what is missing.
- A card that is still there, but has another question since a transfer, or that the person cannot see, is only moved. The answer says so if its title, text or filters were others.
- A filter that the person may not know of stays as it is, and the answer does not say so: that would tell of it. One that they see now, but may not know of in the version, stays too, if it still acts on something. The answer names it, also if it goes.
- **Restoring can take something away, but never without saying so before.** A card that goes takes the public links to it along, a filter goes with the last card on which it acts, and reports, links of tables and embeds stand on filters. So the server restores the version in a transaction, looks at what stands on the dashboard before and after, and answers with the difference. For the dialog it then rolls everything back. There is no second description of what a restore does, and a new foreign key needs an entry only where the two states are compared, in `internal/dashboards/effects.go`. What the person may not see on this dashboard, such as a card on another connection or a filter that acts only there, has no name in the answer, but they learn that there is something. They could see its place before. It is different for what is private: a question, a dashboard, an alert or a report of somebody else is left out, also of the numbers, because nobody learns that it exists. This is the rule of `internal/library/readers.go`. A link to a card that is gone is not kept: it would show nothing, and somebody would have to notice that it works again.
- Whether visitors with a public link can choose the value of a filter depends on its list and on that of the parameter, see [ADR 43](0043-lists-that-a-link-does-not-show.md). The answer has how many filters they can choose less or more than before, and how many cards show no data to them then. It has no names, because the person may not know of all of these filters.
- A report is looked at as its owner sees the dashboard, and an embed also while it does not work, because a signed filter that goes ends it for good.
- For a question, nobody knows before it runs which columns it has. So the answer only counts the questions, alerts and lists of values that read its result, as far as the person may know of them.
- Between the dialog and the confirmation, somebody can make another link or report. The answer after the restore says what really happened.
- What visitors see changes with it, and the audit log has the change of a public or embedded dashboard. Which cards an embed shows is decided at each request, so one on which a signed filter does not act stays hidden. If the signed filter itself was deleted, the embed shows nothing, also after the filter came back with its identifier: somebody has to choose it again.
- A private question on a dashboard that others see is refused, as it is in the editor.

The folder, the owner, schedules, alerts, reports and public links are not in a version. The library and the audit log have what happens to them.

## Deleting old versions

By age, 365 days (`PLOTGRES_VERSION_DAYS`), and by number, 100 for each question and each dashboard (`PLOTGRES_VERSION_MAX_COUNT`). The age counts from when a version was replaced: something that was right for two years, until yesterday, is what people want back. The number is enforced with each change, in its transaction, and the age by the hourly job. What is deleted for good takes its versions along.

## What this does not do

- It does not show the result of an earlier version. Rows are not kept.
- An import that updates a question or a dashboard makes a version, by whoever imports. Going back to an earlier one is a change here, as in the editor, also to one that an import wrote. So the next import leaves it alone until somebody wants it from there again. A version of a dashboard also has as what an import knows each card: a card that comes back is connected with the import again, which then changes it and does not make a new one. Public links to it go on.
- An administrator who renames a tag makes no new version. The comparison then shows the change with the next one that somebody saves, and restoring brings the old name back.
- If a private question is copied because its dashboard gets another owner, the cards have another question from then on. The dashboard gets one version for that, by whoever gave it away.
