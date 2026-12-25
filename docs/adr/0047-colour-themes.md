# 47. Colour themes

Status: accepted

## Context

People look at Plotgres for hours, and like different colours. Some need more contrast. Until now there were light and dark, both in pastel yellow.

## Decision

**A theme is three colours and a switch.** An accent, a tint for the background, the left bar, and stronger contrast. The browser works out the other shades, for light and dark. They are as light as those of the default, with another hue, and are corrected until every text has the contrast of 4.5 that WCAG 2 asks for. So nobody can make a theme that cannot be read, and a new colour of Plotgres does not break the themes of before.

**What has a meaning does not change.** The colours of charts, success, warnings and errors are the same in every theme: two people who talk about one dashboard have to mean the same blue. If an accent looks like the colour of warnings, also with a colour vision deficiency, the editor says so. It does not refuse, because warnings always have an icon or a text too.

**Each person chooses for themselves.** The choice belongs to the account and comes with the answer to who is signed in. Public links, embedded dashboards and emails keep the usual colours, because their visitors did not choose any.

**The default sets nothing.** Its colours are those of `tokens.css`. The other themes set variables on the root element.

**The derived colours are also kept in the browser**, so that the next page has them before its first paint. A script in a file applies them, as the content security policy forbids inline ones. It accepts only names of colours and values of two hexadecimal colours. The sign-out removes them.

**Typed columns.** Own themes are rows of `user_themes`. JSON is only the format of the file with which people share a theme. The browser and the server both check it, with the same cases in their tests, and accept nothing but the known fields.

## Alternatives

- **All of about 60 colours can be set.** More freedom, but it is easy to make text that nobody can read, light and dark are twice the work, and each new colour breaks old themes.
- **Only ready themes.** Smaller, but nobody can have the colours of their company.
- **A theme for the whole installation.** It would not help those who need something else than the others.
- **The server writes the colours into the page.** Then nothing would have to be kept in the browser. But the page would be another one for each person, and need the database before anything is shown.

## Consequences

- If a session ended without a sign-out, the page that says **Opening Plotgres** has the last colours for a moment, until the server says that nobody is signed in.
- After an update that changes how colours are derived, the first page has the earlier ones for a moment.
- Changes of themes are not in the activity log, because they concern nobody else.
- The themes need `light-dark()` of CSS, so Chrome 123, Firefox 120 or Safari 17.5. Older browsers show the default.
- An older version of the web app that does not know a ready theme shows the default.
