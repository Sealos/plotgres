# 2. Frontend

Status: accepted

## Context

The web app is embedded in the server binary, so its size affects both the image and the first load. It needs a SQL editor, large tables and a drag-and-drop dashboard. Measurements are in [stack-frontend.md](../research/stack-frontend.md).

## Decision

React 19 and TypeScript, built with Vite, with react-router, CodeMirror 6, TanStack Virtual, react-grid-layout and sql-formatter.

- The editor, dashboard and formatter load only when needed. The measured starting point is 80 KiB gzip for the first load and 387 KiB for everything loaded later, before application code.
- Assets are compressed at build time and served compressed from the binary.
- react-grid-layout can resize by keyboard but not move, so Plotgres adds keyboard moving.
- The formatter must be given the `{{name}}` parameter grammar, otherwise it fails. When SQL is invalid the text is left unchanged.

## Alternatives

- **Preact**: 66 KiB smaller on first load, but react-router 8 does not build on it, and each library upgrade risks the same.
- **Svelte or Solid**: smaller runtimes, but without the React-only libraries chosen here. Solid 2 is also very new.
- **Monaco**: at least five times the size of CodeMirror.
- **A custom grid**: rendering is easy, but collisions, touch and accessibility are not.

## Consequences

- React's runtime is most of the first load. It is cached after the first visit.
- react-grid-layout 3 is a recent major version. Touch has not been tested yet and must be before M3 closes.
