# 59. Cards on the screen first

Status: accepted

## Context

A dashboard runs three cards at once on a connection, and five in all. They ran in the order of the dashboard, from the top. Somebody who scrolled down, or changed a filter while looking at the end of a long dashboard, waited for all the cards above, which nobody saw.

`make measure-browser` compares two versions with 24 cards, whose queries take 0.2 seconds each. The queries for cards that nobody saw, which began before the last one of a card on the screen:

| | Before | With this decision |
|---|---:|---:|
| Open it on a desktop and scroll to the end at once | 15 | 0 |
| The same on a phone | 18 | 0 |
| Change a filter at the end of the page | 18 | 0 |

The cards on the screen were there after 0.8, 0.8 and 0.6 seconds, in place of 2.3, 2.1 and 2.1. These are medians of three turns on a busy computer. The time until all 24 cards were there did not change beyond chance.

## Decision

**Whenever a place is free, a card on the screen gets it.** Among several, and among those off the screen, the connection with the fewest running queries comes first, as before. Then comes the card that is nearest to the screen, above or below, and then the order of the dashboard. A connection still has no more than its three places in one browser, so cards off the screen can use what a slow connection leaves free.

**The rest runs afterwards, without waiting for somebody to scroll.** So "Updated at", refreshing by itself, printing, a screen on a wall, Cancel and the search of the browser stay as they were: every card gets its result.

- Running a card only when it comes near the screen would save queries on the database of the customer if somebody never scrolls. But then the page would show results of different ages after each refresh, a print would have to start queries first, and somebody who scrolls would always wait. The number of queries for a dashboard that is looked at to its end is the same.
- A query that runs is not stopped for a card that comes onto the screen. Its work would be lost, and it would have to run again.

**The page is asked where the cards are at the moment when a place is free.** An `IntersectionObserver` would tell of it later, and has told nothing yet when the first cards start, for example after Back leads to the middle of a page. Nothing has to be remembered, so nothing can be out of date. It reads the places of all cards once for each query that begins while several cards wait for that place. A row that is completely under the bar at the top of the page counts as on the screen.

The page of a public link does the same, with its two places.

**Charts off the screen are still drawn.** We tried to draw each one only when it comes near. On a phone, 3 canvases were there in place of 18, with 9 MB of pixels in place of 51, and 11 MB of JavaScript objects in place of 15. On a desktop, it was 6 in place of 18, 3 MB in place of 8, and 13 MB in place of 16. That lasts only until somebody has scrolled through the page. The cards on the screen did not come sooner, and the work of the page differed by less than chance. Whoever waits for a chart by its name, such as a screen reader, would find an empty card. If dashboards on phones run out of memory, this is where to begin.

## Consequences

- Another site can make the frame of an embedded dashboard as high as the whole dashboard. All cards are on the screen for the page in the frame, so they run in their order.
- A page with cards has to put their keys into `data-card`. A card without it runs last, as one of a tab that somebody left in the editor.
- A card that the server refuses or that fails says so in its place, on or off the screen, until somebody refreshes. That is as before, and so is the number of queries that one browser runs at once.
- The order within the server is not changed: it does not know what is on a screen.
