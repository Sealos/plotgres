# Competitor analysis: self-hosted BI for PostgreSQL teams

Checked 2026-12-22. Issue: [#2](https://github.com/Sealos/plotgres/issues/2).

Checked again 2026-12-26: versions, licences and image sizes of all products, the features of Grafana and Lightdash, and the state of every linked issue. The ranking and the proposals are those of 22 December, before Plotgres had most of these features. For what is free or paid today, see [Is it for you?](../who-it-is-for.md#compared-with-others).

**Evidence labels**
- **[V]** vendor claim (project docs or repo).
- **[3P]** third-party report.
- **[R]** read from a registry, API or source file (size or code fact, not a performance measurement).
- **NF** not found.
- **[I]** our inference or recommendation.

No product was installed or measured for this page. Later we measured Metabase and Redash: see [Benchmarks](../benchmarks.md).

## Summary

- Metabase, Redash and Superset are the functional references. Their images are large, and Redash and Superset need several processes plus Redis for their full feature set.
- Lighter tools mostly drop the non-technical user (Shaper, Evidence, SQLPad) or are not general BI (Grafana).
- [I] The opening for Plotgres: one small container, a Postgres-only query builder, and database-enforced safety in the free product.

## Products

### Stack and status

Repository facts (language, licence, latest release) are [R] from each linked repository.

| Product | Main languages | Licence | Status |
|---|---|---|---|
| [Metabase](https://github.com/metabase/metabase) | Clojure (JVM), TypeScript | [AGPL, plus commercial `enterprise/`](https://raw.githubusercontent.com/metabase/metabase/master/LICENSE.txt) | v0.66.3, 2026-12-22 |
| [Redash](https://github.com/getredash/redash) | TypeScript, Python | BSD-2-Clause | v26.9.0, 2026-09-24 |
| [Superset](https://github.com/apache/superset) | Python, TypeScript | Apache-2.0 | 6.1.0, 2026-05-13; [7.0.0rc3](https://github.com/apache/superset/releases/tag/7.0.0rc3), 2026-11-19 |
| [Lightdash](https://github.com/lightdash/lightdash) | TypeScript | [MIT, plus commercial `ee/`](https://github.com/lightdash/lightdash/blob/3.556.0/LICENSE) | 3.556.0, 2026-12-26 |
| [Grafana](https://github.com/grafana/grafana) | Go, TypeScript | AGPL-3.0 | v13.4.1, 2026-12-22 |
| [Chartbrew](https://github.com/chartbrew/chartbrew) | JavaScript (Node) | [FSL-1.1-MIT, commercial for resale](https://github.com/chartbrew/chartbrew/blob/master/LICENSE.md) | v6.0.2, 2026-11-27 |
| [Shaper](https://github.com/taleshape-com/shaper) | Go, TypeScript | MPL-2.0 | v0.30.0, 2026-12-17 |
| [Rill](https://github.com/rilldata/rill) | Go, TypeScript, Svelte | Apache-2.0 | v0.93.7, 2026-12-14 |
| [Evidence](https://github.com/evidence-dev/evidence) | TypeScript, Svelte | MIT | [Core announced 2026-08-26](https://evidence.dev/blog/evidence-core); repo active |
| [SQLPad](https://github.com/sqlpad/sqlpad) | JavaScript, TypeScript | MIT | **Archived**; last release 2025-08-22 |

### Features

| Product | What it offers | Main gap for our users [I] |
|---|---|---|
| Metabase | [Query builder, SQL editor, dashboards, alerts, embedding, permissions, AI](https://github.com/metabase/metabase#readme). Builder does [joins, filters, summaries, custom columns, view SQL](https://www.metabase.com/docs/latest/questions/query-builder/editor) | Weight; several controls are paid |
| Redash | [SQL editor with schema browser, dashboards, scheduling, alerts, API](https://github.com/getredash/redash#readme); [charts, counter, pivot, cohort, funnel, map and more](https://redash.io/help/user-guide/visualizations/visualization-types) | SQL-first; no visual query builder listed |
| Superset | [No-code charts, SQL editor, semantic layer, caching, roles, many chart types](https://github.com/apache/superset#readme) | Operating complexity |
| Lightdash | [Semantic layer, BI as code, AI agents, embedding](https://github.com/lightdash/lightdash#readme). Needs dbt [or Lightdash YAML](https://docs.lightdash.com/get-started/quickstart). Self-hosted, [embedding, MCP and AI agents need a licence](https://docs.lightdash.com/self-host/enterprise-features) | Modelling required up front |
| Grafana | [Dashboards, template variables, explore, alerting](https://github.com/grafana/grafana#readme); [Postgres builder, for one table, and code mode](https://grafana.com/docs/grafana/latest/datasources/postgres/query-editor/). [SAML, reports, audit log and permissions for a data source are paid](https://grafana.com/docs/grafana/latest/introduction/grafana-enterprise/) | Monitoring-oriented |
| Chartbrew | ECharts front end ([docs](https://docs.chartbrew.com/quickstart)); [share links, SSO, MCP, API](https://docs.chartbrew.com/llms.txt) | Node plus Redis |
| Shaper | [Dashboards written in SQL (DuckDB), PDF/CSV/Excel, alerts, JWT row-level security](https://github.com/taleshape-com/shaper#readme) | SQL only |
| Rill | [YAML + SQL semantic layer on DuckDB or ClickHouse](https://github.com/rilldata/rill#readme) | OLAP layer; Postgres docs [describe ingestion](https://docs.rilldata.com/developers/build/connectors/data-source/postgres) |
| Evidence | SQL + Markdown reports; [direct Postgres connector when self-hosted](https://docs.evidence.dev/self-host), [basic auth only; roles are in the paid Studio](https://docs.evidence.dev/self-host) | Code authoring |
| SQLPad | [SQL editor and charts](https://github.com/sqlpad/sqlpad#readme) | Archived |

## Infrastructure and deployment

### Services

| Product | Services in the reference deployment | Deployment |
|---|---|---|
| Metabase | [app + PostgreSQL](https://www.metabase.com/docs/latest/installation-and-operation/running-metabase-on-docker) (embedded H2 if unset; data is lost with the container) | `docker run`; set `MB_DB_*` for production. The sample compose is for local use |
| Redash | [server, scheduler, 3 workers, Redis, PostgreSQL, nginx](https://raw.githubusercontent.com/getredash/setup/master/data/compose.yaml) (8) | [Run setup script as root](https://github.com/getredash/setup); [set up admin, mail, HTTPS](https://redash.io/help/open-source/setup/) |
| Superset | [app, init, worker, beat, Redis, PostgreSQL](https://raw.githubusercontent.com/apache/superset/master/docker-compose-image-tag.yml). Redis/worker/beat are [optional but needed for alerts, async queries, thumbnails](https://superset.apache.org/admin-docs/installation/architecture/) | Compose is [explicitly not production-ready](https://superset.apache.org/admin-docs/installation/docker-compose) |
| Lightdash | [app, PostgreSQL (pgvector), MinIO, headless browser](https://github.com/lightdash/lightdash/blob/main/docker-compose.yml). Production: [external Postgres and S3 required; browser, scheduler, NATS workers optional](https://docs.lightdash.com/self-host/production-deployment-checklist) | [Helm on Kubernetes](https://docs.lightdash.com/self-host/self-host-lightdash) |
| Grafana | Single server; [SQLite default, MySQL or PostgreSQL for production](https://grafana.com/docs/grafana/latest/setup-grafana/installation/) | Package or container |
| Chartbrew | [app, PostgreSQL 16, Redis 7](https://docs.chartbrew.com/deployment/run-on-docker.md) | `.env` with secrets, compose up, reverse proxy; client rebuilds at startup |
| Shaper | [Shaper (SQLite inside), Caddy for TLS; optional S3, NATS](https://taleshape.com/shaper/docs/deploy-to-production/) | Compose on a VM; **auth is off by default** |
| Rill | [Local binary with embedded or external OLAP](https://github.com/rilldata/rill#readme) | Install script, `rill start` |
| Evidence | [One container (`evidencedev/serve`)](https://docs.evidence.dev/self-host) | Dockerfile that copies the project in |
| SQLPad | [One container with embedded database](https://github.com/sqlpad/sqlpad#readme) | `docker run` |

### Documented minimum resources

| Product | Memory / CPU | Label |
|---|---|---|
| Metabase | [1 core, 1 GB; +1 core and 2 GB per 20 concurrent users; app DB from 1 core, 2 GB](https://www.metabase.com/learn/metabase-basics/administration/administration-and-operation/metabase-in-production) | [V] |
| Metabase 60+ | [at least 2 GB RAM](https://www.clever.cloud/developers/changelog/2026/05-06-metabase-60-ram/) | [3P]; conflicts with the row above |
| Redash | [minimum 4 GB RAM](https://redash.io/help/open-source/setup/) | [V]; page is dated (cites 8.0.0 images) |
| Superset | No minimum found. Docs warn it [may be very slow under 16 GB](https://superset.apache.org/admin-docs/installation/docker-compose) | minimum NF |
| Lightdash | [backend 1.5–4 Gi, 2+ replicas; browser 2 CPU, 4 Gi; scheduler 1425 Mi](https://docs.lightdash.com/self-host/production-deployment-checklist) | [V], Kubernetes production sizing |
| Grafana | [512 MB, 1 core](https://grafana.com/docs/grafana/latest/setup-grafana/installation/), described as an evaluation floor | [V] |
| Chartbrew, Shaper, Rill, Evidence, SQLPad | NF ([Chartbrew](https://docs.chartbrew.com/deployment/run-on-docker.md), [Shaper](https://taleshape.com/shaper/docs/deploy-to-production/), [Evidence](https://docs.evidence.dev/self-host) pages state none) | NF |

Metabase memory behaviour [V]: the [JVM takes a quarter of machine RAM by default and does not release it](https://www.metabase.com/docs/latest/troubleshooting-guide/running), so container RSS says little about actual use. Benchmarks must record heap settings. [I]

### Compressed image size

[R] linux/amd64, MB (10^6 bytes), from the Docker Hub tag API. These are download sizes, not memory use.

| Image | MB |
|---|---|
| [metabase/metabase:v0.66.3](https://hub.docker.com/v2/repositories/metabase/metabase/tags/v0.66.3) | 867 |
| [redash/redash:26.9.0](https://hub.docker.com/v2/repositories/redash/redash/tags/26.9.0) | 540 |
| [apache/superset:6.1.0](https://hub.docker.com/v2/repositories/apache/superset/tags/6.1.0) | 323 |
| [lightdash/lightdash:latest](https://hub.docker.com/v2/repositories/lightdash/lightdash/tags/latest) | 3006 |
| [grafana/grafana:latest](https://hub.docker.com/v2/repositories/grafana/grafana/tags/latest) | 517 |
| [razvanilin/chartbrew:latest](https://hub.docker.com/v2/repositories/razvanilin/chartbrew/tags/latest) | 1132 |
| [rilldata/rill:latest](https://hub.docker.com/v2/repositories/rilldata/rill/tags/latest) | 794 |
| [taleshape/shaper:latest](https://hub.docker.com/v2/repositories/taleshape/shaper/tags/latest) | 203 |
| [sqlpad/sqlpad:latest](https://hub.docker.com/v2/repositories/sqlpad/sqlpad/tags/latest) | 123 |
| [evidencedev/serve:latest](https://hub.docker.com/v2/repositories/evidencedev/serve/tags/latest) | 80 (base image, without project) |

Note: [`redash/redash:latest` dates from 2019](https://hub.docker.com/v2/repositories/redash/redash/tags/latest) [R], so users must pin a version.

## Pain points

An issue shows that a problem was reported, not how common it is.

### Operational
- **Memory failures.** Metabase: [recurring heap OOM since v56](https://github.com/metabase/metabase/issues/65668) (open). Redash: [worker used all of about 15 GB on one query](https://github.com/getredash/redash/issues/7048), and [a >3M-row result killed the worker](https://github.com/getredash/redash/issues/6608) (both open).
- **Schema sync cost.** Metabase: [PostgreSQL primary-key detection via `information_schema` ran tens of minutes](https://github.com/metabase/metabase/issues/82569) (open); [request to disable or reschedule sync](https://github.com/metabase/metabase/issues/10398) (open since 2019, reported on SQL Server).
- **Connection control.** [Admins want a per-database connection cap](https://github.com/metabase/metabase/issues/2172) (open).
- **Dashboard load bursts.** Lightdash [fired all tile queries at once](https://github.com/lightdash/lightdash/issues/24233) (closed as completed).
- **Many moving parts.** See the services table; Superset's [compose is not for production](https://superset.apache.org/admin-docs/installation/docker-compose).
- **Security of user-supplied connections.** Metabase had a [pre-auth RCE through setup-time database validation and the H2 driver](https://www.metabase.com/blog/vulnerability-post-mortem) (2023), and a [vulnerability in versions 58 to 63](https://www.metabase.com/blog/security-update-6-aug-2026) that attackers used before it was corrected (2026). Redash had an [authenticated SSRF through a data source](https://discuss.redash.io/t/important-security-update-cve-2020-12725-authenticated-server-side-request-forgery-ssrf-in-the-json-data-source-internal-addresses-restriction-bypass/6458) (2020) and a [2026 parameter SQL injection](https://osv.dev/vulnerability/CVE-2026-42093).

### Usability
- **Paid basics.** Metabase reserves [data-level permissions](https://www.metabase.com/docs/latest/permissions/data), [role impersonation](https://www.metabase.com/docs/latest/permissions/impersonation) and [per-question/dashboard cache policies](https://www.metabase.com/docs/latest/configuring-metabase/caching) for paid plans.
- **Postgres identifiers.** Metabase autocomplete [does not quote case-sensitive names](https://github.com/metabase/metabase/issues/13693) (open).
- **Silent limits.** Metabase: [PDF export caps tables at 20 rows while captioning the full count](https://github.com/metabase/metabase/issues/82070); [no warning on truncated export](https://github.com/metabase/metabase/issues/73054); [injected limit differs from the limit sent](https://github.com/metabase/metabase/issues/27855).
- **SQL questions are second class.** Metabase's [drill-through that rewrites the query works only on builder questions](https://www.metabase.com/docs/latest/questions/visualizations/drill-through).
- **Parameters.** Redash: [text parameters are injectable, need full data-source access, and block embedding](https://redash.io/help/user-guide/querying/query-parameters); [optional parameters](https://github.com/getredash/redash/issues/3011) and [drill-down](https://github.com/getredash/redash/issues/3013) are long-open requests.
- **Long-requested analysis features.** Metabase: [percent of total](https://github.com/metabase/metabase/issues/2120), [pivot sort by value](https://github.com/metabase/metabase/issues/16505), [admin-defined constants](https://github.com/metabase/metabase/issues/4564).
- **Ownership and editing.** Redash: [permissions redesign](https://github.com/getredash/redash/issues/3284), [ownership handover](https://github.com/getredash/redash/issues/1387).
- **Builder/SQL round trip.** Grafana [discards code edits when switching back to the builder](https://grafana.com/docs/grafana/latest/datasources/postgres/query-editor/). Metabase [conversion to SQL is one-way](https://www.metabase.com/docs/latest/questions/query-builder/editor).

## Feature ranking for PostgreSQL-only teams [I]

Ranked by judgement from the evidence above; no user research was done.

| # | Feature | When |
|---|---|---|
| 1 | Simple deploy: one container, existing Postgres for metadata | MVP |
| 2 | Safe connections: TLS, read-only role check, encrypted secrets, timeouts, row/byte caps, SSRF controls | MVP |
| 3 | SQL editor: correct quoting, autocomplete, format, cancel, history, CSV stream | MVP |
| 4 | Fast introspection with keys and comments; schema browser | MVP |
| 5 | Visual builder with FK-based joins, group, aggregate, percent of total, view SQL | MVP |
| 6 | Table, line/area, bar, pie, scatter, KPI, pivot (sortable) | MVP |
| 7 | Dashboards with shared filters and bounded tile concurrency | MVP |
| 8 | Typed, bound parameters, including optional ones | MVP |
| 9 | Users, roles, per-connection permissions | MVP |
| 10 | EXPLAIN view | MVP |
| 11 | Per-user database role (`SET ROLE`) so RLS applies | Later; reserve in the permission model now |
| 12 | Result caching with visible age | Later (basic TTL may be MVP if benchmarks need it) |
| 13 | Scheduled reports and alerts | Later |
| 14 | Drill-down on builder and SQL results | Later |
| 15 | SSO, embedding, API/MCP, Git-versioned dashboards, importers | Later |
| 16 | AI SQL generation | Later |
| 17 | Other database engines, cross-database joins in the app ([Metabase's top open request](https://github.com/metabase/metabase/issues/3953)) | Never; users can use `postgres_fdw` |
| 18 | Built-in OLAP engine or data copy | Never |
| 19 | Mandatory modelling layer or YAML before first chart | Never |

## PostgreSQL capabilities to exploit

| Capability | What competitors do | Plotgres proposal [I] |
|---|---|---|
| Server-side cursors / `COPY` | Redash's runner [uses a plain cursor and builds every row in memory](https://github.com/getredash/redash/blob/master/redash/query_runner/pg.py) [R] | Fetch in batches, stop at cap, stream CSV |
| `statement_timeout`, read-only transactions | The same Redash file sets neither [R] (it may be enforced elsewhere for timeouts) | Set both per transaction; still require a read-only role, since session settings are not a boundary |
| `pg_catalog`: foreign keys, comments, views, materialized views | Redash's schema query [returns tables and columns, no keys or comments](https://github.com/getredash/redash/blob/master/redash/query_runner/pg.py) [R]; Metabase's `information_schema` path [can be very slow](https://github.com/metabase/metabase/issues/82569) | Read `pg_catalog`; FKs drive joins, `COMMENT ON` drives labels |
| Planner statistics (`pg_stats`, `reltuples`) | Metabase [samples rows to fingerprint columns](https://www.metabase.com/docs/latest/databases/connections/postgresql) | Use statistics for row estimates and filter hints; respect privileges |
| Roles and RLS | Metabase [supports this only on paid plans](https://www.metabase.com/docs/latest/permissions/impersonation) | `SET ROLE` per user, free |
| `EXPLAIN (FORMAT JSON)` | Not assessed | Plan view and cost warning |
| `pg_cancel_backend`, `application_name` | Not assessed (Redash [calls client cancel](https://github.com/getredash/redash/blob/master/redash/query_runner/pg.py)) | Cancel reliably; tag queries with user and chart for DBAs |
| `FOR UPDATE SKIP LOCKED`, `LISTEN/NOTIFY`, advisory locks | Redash and Chartbrew queue on Redis ([compose](https://raw.githubusercontent.com/getredash/setup/master/data/compose.yaml), [docs](https://docs.chartbrew.com/quickstart)) | Jobs, cache invalidation and leader election in metadata Postgres |
| Quoting rules | [Metabase autocomplete gap](https://github.com/metabase/metabase/issues/13693) | Quote identifiers when needed |

## Design consequences [I]

1. Bound memory per query (rows **and** bytes) from the first slice; this is the clearest repeated failure.
2. Introspect lazily or incrementally from `pg_catalog`, with a manual refresh and no data sampling.
3. Cap concurrency per connection and per dashboard.
4. Treat connection setup as an attack surface: admin-only, host/IP policy checked after DNS resolution, no file or script options in connection strings, no unauthenticated setup endpoint after first run.
5. Always show truncation and result age.
6. Ship authentication on by default.
7. Benchmark against pinned Metabase and Redash versions, record JVM heap and worker counts, and report app and database memory separately.

## Limits of this research

- Nothing was installed or measured for this page.
- Resource minimums are uneven and often dated; most light tools publish none.
- Metabase's 2 GB requirement for v60+ is not confirmed by a Metabase source.
- Pain points come from targeted searches, not a systematic sample. Issue states are as of 2026-12-26.
- Lightdash, Chartbrew, Rill and Evidence features rest on vendor pages only.
