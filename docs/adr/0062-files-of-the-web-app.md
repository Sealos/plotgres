# 62. The files of the web app

Status: accepted. It builds on [2](0002-frontend.md) and [18](0018-public-links.md).

## Context

Pages load their code when they open. The bundler makes a file of its own for each group of modules that another combination of pages needs, so a dashboard with charts loaded 57 files of code and styles, most of them smaller than 1 kB. An installation without a proxy has no HTTP/2, and then a browser asks for only six files at once. On a slow phone each round takes 150 ms or more.

They also came one after the other: the app, the page, who is signed in, the dashboard, and the code of the charts only after the first result.

## Decision

**Small modules that the same large pages need are joined**, by `joinedFiles` in `web/loading.ts`:

- What the first page needs is in `app`, or in `base` if public links need it too. So is what more than half of all pages need.
- What at least two of dashboards, questions and public links need is in one file for each combination, such as `dashboard-question`.
- If a page that shows no results needs it as well, such as the settings, it is in a file with `basics` in its name. So that page does not load the charts.
- What the preview beside the list of questions needs is apart as well, with `preview` in the name. It draws nothing, and without this the list loaded 41 kB more in a wide window.
- The bundler decides about everything else.

A module is needed wherever a module is needed that imports it. So these files cannot import each other in a circle.

**What is needed anyway is asked for earlier.** A loader in `routes.tsx` asks who is signed in while the code of the page loads, and `SessionGate` takes the answer. The code that draws the charts loads once the kinds of the cards are known.

**The build fails if a first visit loads more than its limit**, in files or in bytes. The limits are in `web/loading.ts`.

## What it gives

Medians of 3 visits in turns, on 26 December 2026: headless Chrome with HTTP/1.1, 1.6 Mbit/s, 150 ms, a processor 4 times slower and nothing in the cache. The sizes are those of the code and styles, compressed.

| | Files | Size | Ready |
|---|---|---|---|
| Sign-in | 5 → 6 | 148 → 148 kB | 1.5 → 1.5 s |
| List of dashboards | 5 → 6 | 148 → 148 kB | 1.4 → 1.4 s |
| Dashboard with ten charts | 57 → 33 | 435 → 429 kB | 5.0 → 4.0 s |
| Dashboard with tables | 57 → 33 | 273 → 268 kB | 3.7 → 2.9 s |
| Question without SQL | 85 → 64 | 347 → 344 kB | 4.7 → 4.1 s |
| Question in SQL | 86 → 64 | 460 → 455 kB | 6.2 → 5.6 s |
| Settings | 26 → 27 | 176 → 183 kB | 2.1 → 2.0 s |
| Public link with charts | 30 → 17 | 331 → 328 kB | 3.3 → 3.1 s |

"Ready" is the first chart or table where there is one, and otherwise the title. Joining gave most of it: alone it took the dashboard to 4.2 s, and asking earlier alone to 4.6 s.

## Other ways

- **To let the bundler join by size** (`entriesAware` with a threshold) put parts of the signed-in app into the files of public links. The check in `vite.config.ts` stopped the build. That check is unchanged.
- **To copy small modules into each file that needs them** made every page larger, the sign-in by 10%.
- **To load the code of charts together with every dashboard** loads 180 kB for nothing where there are only tables.
- **To ask for the dashboard before its page is there** gained 0.06 s: the request waits behind the files. It would need a second way to hand over an answer that belongs to one person.

## Consequences

- A page without results loads at most about 8 kB more than before, if it writes numbers or dates the way results do.
- The page of a connection loads 10 kB more. It shows results, but not every kind that a dashboard has. It is ready after 2.8 s all the same, in place of 3.2 s, because there are eight files fewer. Files of its own for what it shares would make each dashboard slower.
- A change to one shared module makes browsers load a larger file again after an update.
- Bars alone do not start the code of the charts early. Many are drawn as a list that needs none, which only their rows tell.
- The demo has its own build, without joined files.
