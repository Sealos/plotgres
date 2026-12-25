# 55. Questions, dashboards and settings in files

Status: accepted

## Context

A team wants its dashboards in git: to review a change before others see it, to take the same dashboards to another installation, and to get everything back after a loss. Others also want to declare connections and who may use them. Two places can then change the same thing, and a file can be wrong in a way that nobody sees until people outside do.

## The files

**YAML, one file for each item.** SQL is most of a question, and has to be readable in a review. JSON has no text over several lines, and SQL beside it in a second file would be two files for each question. YAML has blocks for that.

- Plotgres writes only a small part of YAML, always in the same way, so that a change is a small difference. It reads all of it, but for anchors and types of its own.
- To read it, there is one new dependency, `go.yaml.in/yaml/v3`. It has none itself. A parser of our own for files that people write would be the larger risk.
- A file says what it is with `kind`, so it can be in any directory. `plotgres.yaml` has the version of the format and the name of the source.
- **The fields are those that the API and the [earlier versions](0039-versions.md) have.** They are read from the same types. So a new setting is in the files without more work, and what a file leaves out has the value that a question has without it. An unknown field is refused, because a typing error would else be a setting that silently does nothing.
- What has its usual value is left out.
- **An item has an `id`, which never changes.** Its name and its folder can. What Plotgres exports has the identifier that it has there. In a file that somebody writes, it can be a word, such as `revenue`. Files refer to each other by it. A filter and a parameter are named, because SQL and addresses name them too.
- A format that this version does not know is refused. Fields that come later need no other format. When one changes its meaning, the format gets the next number, and the server converts what is older, in one place.

Not in the files: results, values of pasted lists, secrets, whatever is in a personal folder, also in one's own, and what sends or publishes: schedules, alerts, reports, public links and embeds. The export says what it left out.

Events that [programs send](0056-events-from-programs.md) are not in the files either, nor are their addresses and secrets. The program decides about such an event, so a file that names one changes nothing, and the report says so.

## One way in, shared with the import

The [import](0041-import-from-other-products.md) has solved much of this. The files use its tables for what an item outside became here, its functions that save within a larger change, its look at what people outside see, and its rule that only what somebody saw is done. They do not use what converts another product, because nothing is converted.

What is different:

| | Import | Files |
|---|---|---|
| Who decides | Whoever is in Plotgres. What was changed here stays | The files. What was changed here is replaced, and the dry run says so |
| Deleted here | Stays deleted | Is made again |
| In the archive here | Stays there | Stays there, and the report says so |
| Where it goes | Private at first | Into folders of the team |

**A dry run does everything in one transaction, and takes it back.** So it finds what a list of rules beside it would forget. Its report has a fingerprint. The real run does the same again, and stops if the fingerprint is another one, before anything is kept. So nothing is done that was not shown, and two runs at the same time cannot mix: the second one waits, sees that something changed, and stops. If one item has an error, nothing changes at all. The dry run goes on after an error, to say all of them at once.

## Who may do it

The command `plotgres` talks to a server with an access token of a person. A service token is nobody, and what it made would belong to nobody.

| Scope | What for |
|---|---|
| `library:read` | Export of questions, dashboards, folders and events, and a dry run of them |
| `files:write` | Apply those |
| `admin:read` | Export and dry run of connections, groups and users |
| `admin:write` | Apply those |

- A dry run needs no scope that can change anything. So the check of a pull request, which runs what somebody proposes, has a token that can do no harm.
- **`files:write` can change what people outside see.** Every other token is refused that ([27](0027-building-with-tokens.md)), because nobody looks at it before. Here somebody does: the difference in git and the dry run show it. So it is a scope of its own, and `library:write` does not have it.
- **`admin:` scopes are the exception to the rule that no token administers Plotgres.** Only an administrator can make such a token, with their password. It works only for the files, only while its person administers Plotgres, and every change is in the activity log.
- In the library, such a token still has the rights of an editor. What is private to others does not exist for it. If a file names such a thing, the answer is the same as for something that was deleted.
- Applications that people connect by signing in cannot get these scopes.

**Files never make or change an administrator, and never deactivate or delete anybody.** Otherwise a token that got lost could make somebody who opens everything, or lock everybody out. A new person in a file has a role of at most editor. People who are not in the files stay as they are.

**A new account from a file does not let anybody in with a password.** Its email is one that the file chose. If the person could ask for a password at the sign-in, whoever has a token could let themselves in, and stay when the token has ended. So the account waits (`users.needs_invitation`) until an administrator who is signed in invites the person or gives them a password. Until then, a request for a password sends nothing, and the answer does not say so, as for an address without an account. A sign-in through a provider works at once: there, the company says who somebody is, and only for the domains that an administrator listed.

**Access that files give to somebody who has an account already does stay** when the token has ended, as every change does. That is what `admin:write` is for, and why it is a scope of its own that only an administrator can give, with their password. The change is in the activity log with the name of the token, and in the access of the connection. It opens nothing for somebody who could not sign in before.

A list of members or of grants that is in a file is complete: whoever is missing in it loses the access, and the dry run names them. If the list is left out, nothing about it changes.

## Secrets

A file names a secret: `password: {env: PLOTGRES_SECRET_SHOP}` or `password: {file: shop-password}`. The server reads it, not the command, so that it is not in a pipeline.

- Whoever writes a file also chooses the host that gets the password. With any variable, they could send the encryption key of Plotgres to a server of theirs. So a variable has to begin with `PLOTGRES_SECRET_`, and a file has to be in the directory that `PLOTGRES_SECRETS_DIRECTORY` names. Without that setting, there are no files.
- A secret written into a file is refused, and the message does not repeat it. So is a private key anywhere in one.
- What a connection was given is remembered by its name, so that an export has it again.

## Items from files are marked, and not locked

Whoever opens such an item reads which source and which file it comes from, and that the next run replaces a change. They can still save.

A lock would be in the way when something is wrong on a Sunday, and whoever can repair it does not have the repository. It would also be no protection: they could copy the item. The change is not lost either, because the earlier versions have it, and the dry run says that somebody changed it here.

## When two things meet

- **Two sources for one item:** the second one is refused, unless it runs with `--take-over`.
- **Another name or folder:** the same item, because of its `id`. Another `id` is another item.
- **Names of files:** an export writes them into a repository, so a stored one could otherwise be `.git/hooks/post-checkout`. Only `.yaml` and `.yml` are possible, without a part that begins with a point. The command checks that again, because it does not trust what a server says, and never overwrites a file that it did not read as the same item.
- **Gone from the files:** it stays and is no longer marked, and each run names it. With `--archive-missing`, questions and dashboards go to the archive. Nothing else is ever removed.
- **Things that need each other:** a question that reads another one is written after it. If a link leads to something that is only made later, it is set at the end.
- **A connection that was deleted:** it is made again from its file. If there is no file, the questions on it are an error.
- **Public links and embeds** stay with their dashboard, which keeps its identifier, and so do its cards and filters. What ends is in the report, in the words of the import.
- **Lists:** a question that reads a pasted list needs the list to be there. So the administration can be applied alone before the library.

## Consequences

- A person has to stand behind the token of a pipeline. If they leave, it stops. The guide proposes an account for it.
- The databases are not asked. A question whose column is gone is saved, and says so when it runs.
- Three new scopes and one exception have to be kept in mind when something about tokens changes. `access.RequireAdministratorFor` is the only place that makes it.
- Later: schedules, alerts and reports, questions that give events, groups at providers, themes, a download in the web app, and a mark in lists.
