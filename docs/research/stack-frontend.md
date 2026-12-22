# Plotgres frontend stack spike (issue #3), 2026-12-22

## Method
- Throwaway prototypes, one Vite build per candidate. They are not part of this repository.
- Apple M4 Pro, 48 GB, Node 24.24.0, pnpm 12.30.1, Vite 8.4.5 production build, default minifier; at most 4 builds in parallel.
- Sizes in KiB (1024): raw, gzip -9, brotli q11, compressed per file then summed. JS + CSS only; "initial" = entry plus static imports and CSS, "lazy" = everything else (including workers).
- `gr-*` and `vt-*` builds leave React external, so they are the library's increment only.
- Versions, licences, release dates from the npm registry; repo activity from the GitHub API. No build-time or runtime-performance benchmarks.

## Versions, licences, maintenance (measured from registry/GitHub)
| package | version | licence | note |
|---|---|---|---|
| react / react-dom | 19.3.1 | MIT | released this month |
| react-router | 8.5.5 | MIT | active (37 releases in 12 months incl. v7 line) |
| wouter | 3.13.0 | **Unlicense** | public domain, but outside the MIT/BSD/Apache/ISC list |
| preact / preact-iso | 11.3.0 / 2.12.2 | MIT | active |
| solid-js / @solidjs/router | 2.0.6 / 2.0.1 | MIT | Solid 2 is weeks-to-months old (router 2.0.0 2026-11-17) |
| svelte / svelte-spa-router | 5.63.0 / 5.1.1 | MIT | active; router is third-party |
| echarts | 6.1.0 | Apache-2.0 | last release 2026-05; repo active, 1553 open issues/PRs |
| chart.js | 4.6.3 | MIT | active |
| uplot | 1.6.32 | MIT | no release since 2025-03 (repo pushed 2026-12) |
| @observablehq/plot | 0.6.19 | ISC | pre-1.0 |
| codemirror / lang-sql | 6.0.2 / 6.10.0 | MIT | maintained |
| monaco-editor | 0.58.0 | MIT | active, pre-1.0 |
| react-grid-layout | 3.1.0 | MIT | active (3.0 2026-12-16, very new major) |
| gridstack | 14.1.1 | MIT | active |
| sql-formatter | 15.10.1 | MIT | active |
| @wasm-fmt/sql_fmt | 0.3.0 | MIT OR Apache-2.0 | |
| @tanstack/react-virtual | 3.15.4 | MIT | active |
| react-window / react-virtuoso / virtua | 2.5.7 / 4.18.27 / 0.56.1 | MIT | active |

Transitive licences (walked `dependencies` of the candidate React/Preact set, 44 packages): MIT, Apache-2.0 (echarts), BSD-3-Clause (zrender, moo), 0BSD (tslib), CC0-1.0 (railroad-diagrams), Python-2.0 (argparse), Unlicense (wouter). argparse, moo, nearley, railroad-diagrams come from sql-formatter; argparse is used by its CLI (documentation/inference, not checked in the bundle). All permissive, but a strict allow-list must include 0BSD, CC0-1.0, Python-2.0.

## Results (measured)

| build | initial raw / gzip / br (KiB) | lazy raw / gzip / br (KiB) | lazy files | other assets raw/gz/br |
|---|---|---|---|---|
| app | 253.1 / 79.5 / 68.9 | 1210.1 / 386.9 / 330.3 | 4 | — |
| app-preact | 33.2 / 13.2 / 12.1 | 1209.0 / 386.9 / 330.4 | 4 | — |
| ch-chartjs | 201.9 / 69.1 / 59.9 | — | 0 | — |
| ch-chartjs-auto | 211.6 / 71.4 / 61.9 | — | 0 | — |
| ch-echarts-both | 599.5 / 200.2 / 169.1 | — | 0 | — |
| ch-echarts-canvas | 578.4 / 192.1 / 162.4 | — | 0 | — |
| ch-echarts-full | 1087.2 / 355.5 / 289.2 | — | 0 | — |
| ch-echarts-svg | 586.1 / 195.8 / 165.4 | — | 0 | — |
| ch-plot | 267.7 / 87.8 / 75.3 | — | 0 | — |
| ch-uplot | 52.1 / 22.3 / 20.1 | — | 0 | — |
| ed-cm | 360.8 / 116.3 / 100.4 | — | 0 | — |
| ed-cm-basic | 424.3 / 136.1 / 116.6 | — | 0 | — |
| ed-monaco | 2898.3 / 722.4 / 572.7 | 344.7 / 100.5 / 78.6 | 2 | — |
| ed-monaco-full | 4172.2 / 1029.8 / 801.9 | 9878.5 / 2275.8 / 1672.2 | 92 | 150.9 / 74.0 / 66.4 |
| fw-preact-iso | 20.9 / 8.6 / 7.8 | 0.1 / 0.1 / 0.1 | 1 | — |
| fw-preact-wouter | 32.9 / 13.0 / 11.9 | 0.1 / 0.1 / 0.1 | 1 | — |
| fw-react | 253.0 / 79.4 / 68.8 | 0.1 / 0.1 / 0.1 | 1 | — |
| fw-react-wouter | 221.1 / 68.8 / 59.4 | 0.1 / 0.1 / 0.1 | 1 | — |
| fw-solid | 67.0 / 26.2 / 23.9 | 0.1 / 0.1 / 0.1 | 1 | — |
| fw-svelte | 52.8 / 20.2 / 18.4 | 0.1 / 0.1 / 0.1 | 1 | — |
| gr-base | 0.8 / 0.5 / 0.4 | — | 0 | — |
| gr-gridstack | 101.6 / 28.1 / 24.8 | — | 0 | — |
| gr-rgl | 96.2 / 28.4 / 25.1 | — | 0 | — |
| sf-full | 257.1 / 72.6 / 59.4 | — | 0 | — |
| sf-pg | 67.9 / 19.3 / 17.0 | — | 0 | — |
| vt-tanstack | 45.4 / 12.9 / 11.7 | — | 0 | — |
| vt-virtua | 14.0 / 6.9 / 6.2 | — | 0 | — |
| vt-virtuoso | 62.7 / 20.4 / 18.1 | — | 0 | — |
| vt-window | 15.6 / 5.5 / 4.9 | — | 0 | — |

Integrated `app` chunks (gzip / br KiB): entry 79.5 / 68.9; dashboard (ECharts + grid) 218.6+1.0 / 185.4+0.8; editor (CodeMirror + virtualiser) 148.6 / 127.3; formatter (loaded on first click) 18.7 / 16.6.

## Findings

### 1. Framework
Same app: counter and filtered list, `/items/:id`, lazy `/settings`.
| stack | initial gzip / br |
|---|---|
| Preact + preact-iso | 8.6 / 7.8 |
| Preact compat + wouter | 13.0 / 11.9 |
| Svelte 5 + svelte-spa-router (hash routing) | 20.2 / 18.4 |
| Solid 2 + @solidjs/router | 26.2 / 23.9 |
| React 19 + wouter | 68.8 / 59.4 |
| React 19 + react-router 8 | 79.4 / 68.8 |

- **react-router 8.5.5 does not build on Preact 11.3 compat**: `useOptimistic` is not exported by `preact/compat` (measured). Preact therefore needs another router.
- React-only libraries (react-grid-layout, TanStack Virtual) are usable from React or Preact compat, not Solid/Svelte (those would use gridstack and a framework adapter).
- Toy apps measure runtime overhead only; they say nothing about how compiled Svelte/Solid output grows with many components.

### 2. Charts
| library | gzip / br | line | area | stacked bar | pie | scatter + tooltip | large series |
|---|---|---|---|---|---|---|---|
| ECharts, tree-shaken canvas | 192 / 162 | yes | yes | yes | yes | yes | `large`, `sampling`, progressive (docs) |
| ECharts, SVG renderer | 196 / 165 | same | | | | | docs advise canvas for large data |
| ECharts, both renderers | 200 / 169 | same | | | | | |
| ECharts, full import | 356 / 289 | same | | | | | |
| Chart.js (registered parts) | 69 / 60 | yes | yes (Filler) | yes | yes | yes | Decimation plugin, line only (docs) |
| Observable Plot | 88 / 75 | yes | yes | yes | **no native pie** (docs) | yes | SVG, one node per mark (docs) |
| uPlot | 22 / 20 | yes | yes | manual | **no** | tooltips are a plugin you write (docs) | strongest for time series (docs) |

"yes" reflects documented features; the ECharts and Chart.js builds compile with those types, and only ECharts line/area/scatter/slider zoom were rendered in a browser. The Plot and uPlot builds are partial (uPlot: line/area only), so their sizes understate a full feature set. Renderer choice barely affects size (~4 KiB); canvas is the sensible default.

### 3. SQL editor
| build | initial gzip / br | lazy gzip / br |
|---|---|---|
| CodeMirror 6 hand-picked extensions | 116 / 100 | 0 |
| CodeMirror 6 `basicSetup` | 136 / 117 | 0 |
| Monaco minimal (editor.api + pgsql + suggest + worker) | 722 / 573 | 101 / 79 (worker) |
| Monaco `import 'monaco-editor'` | 1030 / 802 | 2276 / 1672 (92 files) + 74 other |

Both used a PostgreSQL mode. CodeMirror's `lang-sql` `PostgreSQL` dialect takes a `schema` object for table/column completion (documented); Monaco's pgsql is a Monarch tokenizer only, and schema completion is a provider you write. Minimal Monaco is 5-6x CodeMirror and lacks find, hover etc. unless more features are imported. Autocomplete quality (aliases, CTEs, `search_path`) was not tested; lang-sql is grammar-light and `{{param}}` highlighting would need a small extension.

### 4. Dashboard grid
| | react-grid-layout 3.1.0 | gridstack 14.1.1 |
|---|---|---|
| increment gzip / br | 28.4 / 25.1 | 28.1 / 24.8 |
| React 19 | verified: mounts and resizes, no console errors | framework-agnostic DOM library; React integration is your wrapper (ownership of DOM nodes) |
| touch | `touchstart` handling in code, README claims touch drag/drop | native touch events, README claims mobile support |
| keyboard | resize handles are focusable `role="slider"` and arrow keys resize (verified with a real key press). **No keyboard move** (source inspection) | no keyboard move/resize found; `keydown` only handles Escape/rotate during a drag (source inspection) |
| responsive | `Responsive` with breakpoints/cols | `columnOpts.breakpoints` |

- react-draggable 5 still contains a `findDOMNode` fallback that fails on React 19; RGL passes `nodeRef`, so it is not hit. Anything else using react-draggable must pass `nodeRef`.
- pnpm: importing `react-resizable/css/styles.css` needs `react-resizable` as a direct dependency (the build failed without it).
- Touch was **not** tested on a device.
- A custom CSS-grid implementation would have to provide: pointer and touch drag and resize with capture, scroll-during-drag (`touch-action`), grid snapping, collision resolution and compaction, placeholder, min/max sizes, persisted `{x,y,w,h}` model, breakpoint layouts, auto-scroll at edges, Escape to cancel, chart resize notification, and keyboard move/resize with announcements. Rendering is easy; interaction and collision logic is the cost. It is the only option that gets keyboard moving for free by design, but adding "move" buttons/arrow handlers on top of RGL's controlled layout is much cheaper.

### 5. SQL formatter
`formatDialect(q, { dialect: postgresql, paramTypes: { custom: [{ regex: '\\{\\{\\s*\\w+\\s*\\}\\}' }] } })`: 19.3 / 17.0 KiB, versus 72.6 / 59.4 when importing `format` (all dialects).

Passed (only whitespace/keyword case changed, idempotent on all 14 valid samples): `{{param}}`, `{{ list }}`, params inside strings, `::` casts, `$$` and `$tag$` bodies (kept verbatim, not formatted inside), line/block/nested comments, jsonb operators (`-> ->> #> #>> @> <@ ? ?| ?& @? @@ #- || -`), `~* !~ ^@ && -|- <-> <=> <#> <<= |/`, E/U&/B/X strings, `$1`, array slices, CTE, FILTER, window, LATERAL, FOR UPDATE SKIP LOCKED.

Problems:
- Without the custom param regex, `{{p}}` **throws**. Dotted `{{a.b}}` throws with the `\w+` regex: the regex must match the product's parameter grammar.
- `:name` without `paramTypes.named` prints `a =:name`; declaring it fixes it.
- Optional-clause syntax `[[ ... ]]` is split into `[ [ ... ] ]`, which would corrupt such a template feature.
- Cosmetic: MERGE and `skip locked` laid out poorly; `COPY ... WITH` split oddly.
- Invalid SQL throws (incomplete, unterminated string): the UI must catch and keep the text.
- 500 statements (18 KB) formatted in 36 ms (Node, single run).

Lighter alternative tried: `@wasm-fmt/sql_fmt` (Rust sqlformat, ~263 KB wasm before compression, so not lighter): **breaks** `{{p}}` into `{{p} }`, rewrites `$q$a;b$q$` inside dollar quotes (changes the string), turns `U&'..'` into `U & '..'`. Rejected. Parser-based deparsers (libpg-query family, MBs) are expected to drop comments (inference, not tested). `sql-formatter-plus` (2022 or older) and `@sqltools/formatter` (2022) are stale.

### 6. Table virtualisation
| library | increment gzip / br | notes |
|---|---|---|
| react-window 2.5.7 | 5.5 / 4.9 | `Grid` virtualises rows and columns; fixed or function sizes |
| virtua 0.56.1 (`VGrid`) | 6.9 / 6.2 | 2D grid; pre-1.0 |
| TanStack Virtual 3.15.4 | 12.9 / 11.7 | headless, rows + columns, measured sizes, pairs with sticky headers/real table markup |
| react-virtuoso 4.18.27 | 20.4 / 18.1 | `TableVirtuoso` (rows only; my build does not virtualise columns) |

The integrated app virtualised a 100k-row list with TanStack (12 rows in the DOM; rows only). Result grids need both axes and resizable columns; TanStack is the most flexible, react-window the smallest adequate choice. Above roughly 1M rows x 28 px browsers hit element height limits (inference); server-side paging/limits are needed anyway. No scroll performance was measured.

## Recommendation
React 19 + TypeScript, react-router 8, ECharts 6 (core imports, canvas), CodeMirror 6 + lang-sql, react-grid-layout 3, sql-formatter (`formatDialect`, lazy), TanStack Virtual.

Measured integrated build: **initial 79.5 gzip / 68.9 br KiB; lazy 386.9 gzip / 330.3 br KiB**; all loaded about 466 / 399. It excludes app code, UI components, icons, data fetching and state libraries, so treat it as a floor.

Alternative: Preact compat + wouter (or preact-iso): initial 13.2 / 12.1, same lazy. Saves ~66 KiB gzip on first load (~16% of the fully loaded total). The integrated Preact build also mounted the grid, charts, editor, virtual list and formatter with no console errors and keyboard resize worked. Costs: compat risk on every React library upgrade (react-router 8 already fails), and wouter's Unlicense. For a self-hosted tool with assets served from the binary and cached, React is the lower-maintenance choice.

Tradeoffs: ECharts is the largest chunk (Chart.js would save ~123 KiB gzip but is weaker on large data and built-in interactions); RGL has no keyboard move, so Plotgres should add it; keep the lazy boundaries (dashboard, editor, formatter) from the start. Precompress assets at build time (br and gzip) for embedding.

## Limitations
- Sizes only; no render, scroll, memory or build-time benchmarks.
- Browser check was one smoke test in the desktop app's Chromium-based pane for the two integrated builds; no Firefox/Safari, touch device, or screen reader.
- Toy sources; feature claims marked (docs) were not exercised.
- Solid 2 and RGL 3 are very new majors; their stability is untested.
