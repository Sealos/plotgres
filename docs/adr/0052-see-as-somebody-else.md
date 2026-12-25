# 52. Seeing Plotgres as somebody else

Status: accepted. It builds on [7](0007-authentication.md), [17](0017-library.md), [44](0044-firm-row-level-security.md) and [49](0049-pasted-lists.md).

## Context

"Why does she not see this card?" An administrator sees everything, so they cannot answer this by looking. With row-level security it is worse: nobody can check whether the policies give a person the right rows, except by asking them for a screenshot, or for their password.

Products that let administrators "act as" others make it easy to change something in the name of somebody, or to forget that one still does.

## Decision

An administrator can **look** as somebody else. They see the library, dashboards and questions as that person does, with the rows that the database gives to that person. They can change nothing.

### A look is a state of the session

The table `looks` has at most one row for each session. `Authenticate` then returns the other person for all requests of this session, with `server.User.Look`. So everything that decides about access works as it is: it gets the role, the email and the access levels of the person.

- **All tabs change together.** A header for each tab was the alternative. Then an administrator could change something in one tab while another one shows the page of somebody else, and nobody could say as whom a request was meant. The web app already names in each request for whom its page is. A tab of before gets 409 `other_user`, as if somebody else had signed in, and loads the page again. The same happens to a tab that is left after the end.
- A request that was on its way when the look began, or ended, is checked again in its transaction, as after signing out. It changes nothing and reads nothing.
- Other browsers of the administrator, their access tokens and AI applications are not touched. None of them can begin a look: the route takes only a session.

### It only looks, by one rule

**A route works during a look only if it says so**, with `WhileLooking`. The server refuses every other one with 403 `only_looking`, before its handler runs. So a route that somebody adds next year is refused without anybody thinking of it. The server does not start if such a route can change something: it has to be a `GET`, or one with `OnlyReads`.

- Refused are also exports, everything about the person's own account, their history, alerts and reports, SQL that is not saved, and every way to sign in, also as somebody else.
- Printing and [pictures of charts](0035-dashboards-as-a-file.md) are not offered either. The server could not refuse them, because they only use what the page has. But they are files as an export is, with the rows of somebody else and nothing that says so. The browser can still print the page as it is, with the bar.
- Two routes end a look: the one for that, and signing out.
- Public links and embeds never ask who is signed in. They only read, and the server does not start if a new one changes something.
- The addresses to which programs send [events](0056-events-from-programs.md) never ask either. A program goes on as if nobody looked, and the pages about these addresses are refused as everything else.
- As a second wall, each check in the transaction of a change refuses a user who only looks.

### What is private stays private

`docs/security.md` promises that administrators do not see private lists and events. They can find and open private questions and dashboards of others, as themselves.

**During a look, nothing private is shown**: no question, dashboard, list or event in the personal folder of the person, nor any of the administrator. They answer 404, as if they did not exist, and no list, number, filter or search differs. Favourites are left out too. The bar always says that private things are missing, whether there are some or not.

The reason is the rows. An administrator who opens a private question today sees what *they* may see. During a look they would see it with the rows of its owner, which is more than was promised. And what a person keeps to themself is not needed to find out why they do not see something of the team.

**During a look, `server.User.ID` is nobody's**, and `AccessID` is the person, for the role and the access levels. At first it was the other way round: the ID was the person's, and each query for something private had to ask for another one. The first change from another branch forgot that, and showed the name of a private question. Now code that knows nothing of looks shows too little, and never too much.

### As whom

As every active editor or viewer. Not as another administrator: they see the same, except for private things. Not as oneself, and not from one look into the next.

### How it ends

| | |
|---|---|
| By hand | In the bar, from every tab |
| By itself | After 15 minutes. Nothing makes it longer. Another look is another entry in the audit log |
| At once | If one of the two signs out or is signed out, in any browser, gets another role or is deactivated, or the session of the administrator ends |

`access.ValidLook` is the only condition for all of this. It is asked with each request, in each transaction and, for a query that runs, every second. So a look does not go on because something failed to delete a row.

"Signs out" of the person means everything that ends sessions of theirs on purpose: signing out, a new password, or an administrator who ends them. That one of their sessions expires ends nothing: the person needs no session to be looked at. A change of a role ends the look in the same transaction, so it does not go on if somebody takes the change back.

### What is recorded

- The audit log has the beginning and the end, with both names and why it ended. Whoever ends a look notes it. An end without a request, such as the time, is noted within a minute, but the look stops working at once.
- A query during a look belongs to the administrator, with the name of the person beside it. The person does not find it among their own queries.
- The log of the server has the identifier of the administrator in each entry.

### No answer of the wrong person

- Queries that run at the same time are shared, and lists of values are kept in memory, by `server.User.Principal`. A look has one of its own. It is another one for each look, so nothing is shared with the person, the administrator or the next look.
- The database gets the email of the person, also signed. The signature is for one transaction.
- Stored results exist only on connections that do not tell who asks, where they are the same for everybody.
- The API is never cached by browsers, and the web app forgets everything when the person changes. Unsaved work of the administrator stays, and nothing is stored for the person.

## Alternatives

- **A list of forbidden routes**: one is forgotten sooner or later.
- **Reading only through a database transaction that cannot write**: queries write the history, and messages to others are no writes at all.
- **A password, or a second factor, before each look**, as for access tokens. A look gives an administrator nothing that they do not have already, except for the rows of row-level security. It lasts 15 minutes and is recorded. Whoever steals the session of an administrator can do much more without it.
- **Asking the person, or telling them.** Whether that is needed depends on the company. The audit log has it, and an administrator can say so.
- **A page that explains why somebody sees something**: useful, but it repeats the rules and can be wrong. A look uses the rules themselves.

## Consequences

- **An administrator can now read the rows that row-level security shows to somebody else.** They could before, by changing the email of a user. Now it is easy, and the audit log says it. If the administrators of Plotgres must not see such rows, do not put them behind Plotgres.
- A question runs as the person, also if somebody wrote SQL that passes on what they see. See [ADR 44](0044-firm-row-level-security.md#what-it-does-not-close).
- The pages are those of somebody who may change nothing, also for an editor. The builder and the SQL editor are not shown.
- A new route that people need during a look has to get `WhileLooking`, and a place in the list of `TestWhileLookingOnlyLookingWorks`.
