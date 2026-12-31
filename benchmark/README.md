# Results of the benchmarks

A workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).

<!-- results -->
### This version and the last release, server for a team

Nothing is worse by more than the noise.

|  | last release, 0.9.1 | Plotgres v0.10.0 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.7 | 14.8 | +0% |  |
| Images, on the disk (MB) | 36.2 | 36.2 | +0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.99 | 1.61 | -19% |  |
| Start, until it says that it is ready (s) | 0.64 (0.49 – 1.70) | 0.50 (0.40 – 1.32) | -21% |  |
| Start, until the first query is answered (s) | 1.00 (0.63 – 1.83) | 0.63 (0.54 – 1.69) | -37% |  |
| Idle: memory of the application (MB) | 40.1 (39.4 – 40.6) | 40.1 (39.7 – 40.8) | +0% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.6 (34.8 – 36.1) | 35.9 (35.4 – 36.2) | +1% |  |
| Idle: memory of the database and the queue (MB) | 62.3 (60.6 – 64.6) | 62.7 (60.5 – 64.4) | +1% |  |
| Idle: processor, application (% of one) | 0.36 (0.34 – 0.37) | 0.35 (0.20 – 0.36) | -2% |  |
| Idle: processor, database and queue (% of one) | 0.23 (0.10 – 0.49) | 0.23 (0.12 – 0.48) | -1% |  |
| Team: highest memory of the application (MB) | 52.1 (51.1 – 55.3) | 54.5 (51.6 – 56.1) | +4% |  |
| Team: highest memory of the database and the queue (MB) | 156.7 (143.9 – 169.0) | 144.8 (142.3 – 152.6) | -8% |  |
| Team: processor, application (% of one) | 4.2 (3.9 – 4.4) | 4.2 (4.0 – 4.4) | -0% |  |
| Team: processor, database and queue (% of one) | 14.1 (13.0 – 16.6) | 13.8 (13.0 – 15.0) | -2% |  |
| Team: a card, median (ms) | 44 (42 – 46) | 44 (42 – 56) | +2% |  |
| Team: a card, 95 of 100 are quicker (ms) | 130 (105 – 229) | 108 (95 – 345) | -17% |  |
| Team: the whole dashboard, median (ms) | 137 (131 – 167) | 135 (128 – 271) | -2% |  |
| Team: a query in the editor, median (ms) | 10 (9 – 11) | 9 (9 – 16) | -1% |  |
| Team: queries on the database with the data, for each that was asked | 0.96 (0.93 – 0.97) | 0.95 (0.93 – 0.97) | -1% |  |
| Without pauses: cards and queries (per second) | 106.1 (91.4 – 113.4) | 104.9 (90.0 – 109.4) | -1% |  |
| Without pauses: highest memory of the application (MB) | 64.4 (62.6 – 65.1) | 64.6 (62.9 – 66.0) | +0% |  |
| Without pauses: processor time of the application for each (ms) | 2.04 (1.87 – 2.14) | 2.01 (1.92 – 2.22) | -1% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.02) | 0.01 (0.00 – 0.02) | +2% |  |
| 500,000 rows as CSV: until the end (s) | 0.46 (0.45 – 0.47) | 0.47 (0.46 – 0.49) | +2% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 75.3 (71.0 – 83.0) | 75.7 (67.8 – 79.8) | +1% |  |
| 10 seconds after the work: memory of the application (MB) | 62.3 (59.4 – 65.7) | 61.4 (60.7 – 63.9) | -1% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-31T11:24:44.157Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.6 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.9.1` | 40.6 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.4 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.10.0` | 39.7 |

</details>

### This version and the last release, small server

Nothing is worse by more than the noise.

|  | last release, 0.9.1 | Plotgres v0.10.0 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.7 | 14.8 | +0% |  |
| Images, on the disk (MB) | 36.2 | 36.2 | +0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.22 | 1.07 | -12% |  |
| Start, until it says that it is ready (s) | 0.47 (0.41 – 0.84) | 0.55 (0.43 – 0.88) | +17% |  |
| Start, until the first query is answered (s) | 0.57 (0.52 – 1.05) | 0.65 (0.54 – 1.00) | +14% |  |
| Idle: memory of the application (MB) | 40.3 (39.3 – 41.1) | 39.9 (38.9 – 41.7) | -1% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.0 (35.0 – 36.9) | 35.9 (34.9 – 37.8) | -0% |  |
| Idle: memory of the database and the queue (MB) | 62.3 (60.6 – 64.7) | 63.0 (59.4 – 65.0) | +1% |  |
| Idle: processor, application (% of one) | 0.30 (0.30 – 0.31) | 0.31 (0.30 – 0.32) | +1% |  |
| Idle: processor, database and queue (% of one) | 0.19 (0.07 – 0.41) | 0.10 (0.07 – 0.46) | -49% |  |
| Team: highest memory of the application (MB) | 50.6 (49.1 – 54.7) | 49.9 (49.3 – 56.7) | -1% |  |
| Team: highest memory of the database and the queue (MB) | 147.9 (141.5 – 173.6) | 145.9 (141.1 – 230.6) | -1% |  |
| Team: processor, application (% of one) | 3.2 (3.0 – 3.4) | 3.2 (3.0 – 3.5) | -0% |  |
| Team: processor, database and queue (% of one) | 10.5 (9.2 – 11.2) | 10.2 (9.2 – 11.3) | -2% |  |
| Team: a card, median (ms) | 37 (34 – 40) | 37 (34 – 38) | +1% |  |
| Team: a card, 95 of 100 are quicker (ms) | 94 (70 – 175) | 86 (71 – 111) | -9% |  |
| Team: the whole dashboard, median (ms) | 124 (118 – 133) | 124 (117 – 126) | -0% |  |
| Team: a query in the editor, median (ms) | 9 (9 – 11) | 9 (8 – 11) | -2% |  |
| Team: queries on the database with the data, for each that was asked | 0.96 (0.95 – 0.98) | 0.97 (0.95 – 0.99) | +1% |  |
| Without pauses: cards and queries (per second) | 122.8 (109.7 – 126.7) | 124.7 (117.1 – 128.4) | +2% |  |
| Without pauses: highest memory of the application (MB) | 65.0 (63.5 – 66.2) | 64.0 (63.9 – 68.2) | -2% |  |
| Without pauses: processor time of the application for each (ms) | 1.58 (1.53 – 1.62) | 1.55 (1.50 – 1.63) | -2% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.01) | 0.01 (0.00 – 0.02) | +72% |  |
| 500,000 rows as CSV: until the end (s) | 0.45 (0.44 – 0.46) | 0.44 (0.43 – 0.45) | -1% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 71.8 (66.8 – 77.1) | 71.3 (68.6 – 73.8) | -1% |  |
| 10 seconds after the work: memory of the application (MB) | 61.4 (59.2 – 62.3) | 61.7 (60.1 – 62.3) | +0% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-31T11:24:47.622Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.7 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.9.1` | 39.5 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.0 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.10.0` | 38.9 |

</details>

### Plotgres, Metabase and Redash, server for a team

All rounds are complete.

|  | Plotgres v0.10.0 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.8 | 859.2 | 537.1 |
| Images, on the disk (MB) | 36.2 | 1,124.3 | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 359.2 |
| First start, with an empty database (s) | 1.36 | 60.26 | 43.39 |
| Start, until it says that it is ready (s) | 0.59 (0.58 – 0.60) | 44.11 (43.97 – 45.67) | 37.16 (36.91 – 40.32) |
| Start, until the first query is answered (s) | 0.77 (0.75 – 0.78) | 44.94 (44.85 – 46.51) | 38.62 (38.27 – 41.86) |
| Idle: memory of the application (MB) | 40.9 (40.2 – 41.0) | 1,617.2 (1,616.0 – 1,713.0) | 3,171.7 (3,168.7 – 3,171.7) |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.2 (35.5 – 36.5) | 1,594.2 (1,592.9 – 1,689.6) | 3,009.0 (3,006.7 – 3,009.9) |
| Idle: memory of the database and the queue (MB) | 66.1 (63.9 – 66.9) | 67.4 (67.0 – 70.8) | 48.4 (44.7 – 51.0) |
| Idle: processor, application (% of one) | 0.43 (0.43 – 0.44) | 0.64 (0.42 – 0.65) | 0.55 (0.46 – 0.61) |
| Idle: processor, database and queue (% of one) | 0.12 (0.08 – 0.13) | 0.06 (0.05 – 0.06) | 0.53 (0.45 – 0.54) |
| Team: highest memory of the application (MB) | 53.2 (53.0 – 56.1) | 1,688.3 (1,687.6 – 1,784.0) | 3,255.5 (3,255.1 – 3,255.8) |
| Team: highest memory of the database and the queue (MB) | 175.0 (164.1 – 176.2) | 122.8 (119.4 – 124.1) | 72.8 (71.6 – 77.1) |
| Team: processor, application (% of one) | 5.3 (5.3 – 5.6) | 90.2 (87.4 – 93.1) | 170.7 (169.3 – 171.9) |
| Team: processor, database and queue (% of one) | 16.0 (15.9 – 16.5) | 11.7 (11.2 – 11.8) | 34.9 (34.6 – 35.1) |
| Team: a card, median (ms) | 57 (54 – 58) | 107 (106 – 110) | 1,757 (1,501 – 1,786) |
| Team: a card, 95 of 100 are quicker (ms) | 135 (131 – 137) | 263 (213 – 265) | 2,734 (2,710 – 2,813) |
| Team: the whole dashboard, median (ms) | 181 (170 – 184) | 328 (309 – 354) | 3,719 (3,270 – 3,735) |
| Team: a query in the editor, median (ms) | 10 (10 – 13) | 68 (53 – 74) | 1,172 (1,165 – 1,301) |
| Team: queries on the database with the data, for each that was asked | 0.93 | 1.00 | 0.52 (0.51 – 0.55) |
| Without pauses: cards and queries (per second) | 94.6 (88.8 – 94.6) | 48.5 (46.4 – 49.9) | 13.9 (8.5 – 14.4) |
| Without pauses: highest memory of the application (MB) | 65.2 (64.0 – 67.1) | 1,698.6 (1,691.2 – 1,790.3) | 3,256.6 (3,255.8 – 3,258.9) |
| Without pauses: processor time of the application for each (ms) | 2.52 (2.48 – 2.63) | 36.32 (36.23 – 37.85) | 139.22 (136.11 – 234.08) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 | 0.04 (0.03 – 0.05) | 22.59 (20.61 – 23.82) |
| 500,000 rows as CSV: until the end (s) | 0.62 (0.61 – 0.67) | 6.99 (6.91 – 7.07) | 22.65 (20.67 – 23.88) |
| 500,000 rows as CSV: highest memory of the application (MB) | 69.9 (65.7 – 71.8) | 1,694.4 (1,693.3 – 1,794.5) | 4,659.8 (4,581.9 – 4,683.1) |
| 10 seconds after the work: memory of the application (MB) | 62.1 (61.3 – 63.9) | 1,687.6 (1,685.9 – 1,783.4) | 3,560.4 (3,474.2 – 3,606.6) |
| Requests that failed | 0 | 0 | 0 |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 7763 64-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-31T11:24:42.158Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 66.1 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.10.0` | 40.9 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 67.0 |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | 1616.0 |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 37.3 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 13.8 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 990.2 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 381.7 |
| redash | scheduled-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 519.6 |
| redash | adhoc-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 758.4 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 521.8 |

</details>

### Plotgres, Metabase and Redash, small server

**To know**

- metabase, install: fetch failed; metabase exited, code 137, out of memory
- metabase has no complete round
- redash, round 1, the large result: Error: redash: /api/query_results: status 4
- redash, round 1: server: 2 processes ended for want of memory
- redash, round 1: worker: 15 processes ended for want of memory
- redash, round 2, the large result: Error: redash: /api/query_results: status 4
- redash, round 2: server: 1 processes ended for want of memory
- redash, round 2: worker: 1 processes ended for want of memory
- redash, round 3, the large result: Error: redash: /api/query_results: status 4
- redash, round 3: server: 1 processes ended for want of memory
- redash, round 3: worker: 2 processes ended for want of memory
- redash: 90 requests failed

|  | Plotgres v0.10.0 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.8 | – | 537.1 |
| Images, on the disk (MB) | 36.2 | – | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | – | 359.2 |
| First start, with an empty database (s) | 1.35 | – | 16.95 |
| Start, until it says that it is ready (s) | 0.53 (0.52 – 0.54) | – | 13.45 (13.43 – 13.69) |
| Start, until the first query is answered (s) | 0.68 (0.67 – 0.69) | – | 25.81 (20.75 – 39.02) |
| Idle: memory of the application (MB) | 39.5 (39.4 – 39.9) | – | 1,014.8 (1,006.8 – 1,017.9) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.3 (35.3 – 35.8) | – | 992.5 (991.6 – 993.8) |
| Idle: memory of the database and the queue (MB) | 64.8 (63.3 – 66.2) | – | 40.1 (39.3 – 40.9) |
| Idle: processor, application (% of one) | 0.40 (0.39 – 0.40) | – | 0.54 (0.45 – 0.86) |
| Idle: processor, database and queue (% of one) | 0.08 (0.07 – 0.13) | – | 0.55 (0.52 – 0.64) |
| Team: highest memory of the application (MB) | 54.2 (50.7 – 56.7) | – | 1,040.4 (1,038.7 – 1,055.1) |
| Team: highest memory of the database and the queue (MB) | 175.2 (166.3 – 186.5) | – | 46.2 (44.8 – 48.5) |
| Team: processor, application (% of one) | 4.2 (4.1 – 4.2) | – | 51.7 (49.6 – 57.1) |
| Team: processor, database and queue (% of one) | 12.4 (11.9 – 13.0) | – | 23.4 (22.3 – 27.6) |
| Team: a card, median (ms) | 48 (47 – 48) | – | 23,423 (17,776 – 122,450) |
| Team: a card, 95 of 100 are quicker (ms) | 97 (95 – 111) | – | 35,576 (25,032 – 135,303) |
| Team: the whole dashboard, median (ms) | 157 (156 – 160) | – | 41,643 (37,243 – 46,043) |
| Team: a query in the editor, median (ms) | 11 (10 – 11) | – | 3,808 |
| Team: queries on the database with the data, for each that was asked | 0.95 (0.95 – 0.96) | – | 0.40 (0.36 – 0.49) |
| Without pauses: cards and queries (per second) | 99.1 (98.3 – 104.2) | – | 0.9 (0.0 – 1.2) |
| Without pauses: highest memory of the application (MB) | 64.6 (64.2 – 66.1) | – | 1,057.4 (1,048.4 – 1,058.7) |
| Without pauses: processor time of the application for each (ms) | 2.07 (1.93 – 2.09) | – | 641.36 (469.57 – 35,300.00) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 | – | – |
| 500,000 rows as CSV: until the end (s) | 0.60 (0.58 – 0.60) | – | – |
| 500,000 rows as CSV: highest memory of the application (MB) | 70.5 (64.1 – 75.0) | – | – |
| 10 seconds after the work: memory of the application (MB) | 61.1 (60.4 – 61.6) | – | 1,011.5 (1,011.5 – 1,024.6) |
| Requests that failed | 0 | – | 2 (1 – 87) |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-31T11:24:47.801Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.8 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.10.0` | 39.9 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | – |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | – |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 31.8 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 8.3 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 263.3 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 244.8 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 509.9 |

</details>

### All runs

Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.

**Server for a team**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [2026-12-31](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-31T1124-a78d702) | v0.10.0 | AMD EPYC 9V74 80-Core Processor | 36.2 | 0.50 | 35.9 | 54.5 | 64.6 | 44 | 104.9 |
| [2026-12-30](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-30T1545-a9a9773) | v0.9.1 | AMD EPYC 9V74 80-Core Processor | 36.2 | 1.03 | 35.5 | 52.1 | 64.5 | 45 | 109.6 |
| [2026-12-30](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-30T1108-6ea992a) | v0.8.0 | AMD EPYC 9V45 96-Core Processor | 35.9 | 0.40 | 36.0 | 51.2 | 65.0 | 34 | 127.6 |
| [2026-12-29](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-29T1911-79d1dfe) | master 79d1dfe | Intel(R) Xeon(R) 6975P-C | 35.0 | 0.59 | 35.6 | 50.8 | 68.2 | 21 | 221.3 |
| [2026-12-28](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-28T1114-df68a50) | master df68a50 | AMD EPYC 9V74 80-Core Processor | 35.0 | 0.71 | 35.5 | 52.1 | 63.0 | 46 | 101.8 |
| [2026-12-26](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-26T2037-30cdc34) | v0.7.0 | AMD EPYC 7763 64-Core Processor | 35.0 | 0.60 | 35.6 | 54.9 | 63.4 | 57 | 87.5 |
| [2026-12-26](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-26T0040-50c48ea) | v0.6.1 | AMD EPYC 9V74 80-Core Processor | 34.8 | 0.43 | 35.5 | 52.3 | 60.4 | 51 | 62.1 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T2237-4af53b8) | v0.6.0 | AMD EPYC 9V45 96-Core Processor | 34.7 | 0.37 | 35.5 | 51.3 | 60.8 | 32 | 93.5 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T1933-6e9cb13) | v0.5.0 | AMD EPYC 9V74 80-Core Processor | 31.8 | 0.41 | 31.8 | 47.1 | 55.7 | 44 | 69.2 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T1535-0764875) | master 0764875 | AMD EPYC 7763 64-Core Processor | 31.8 | 0.56 | 31.7 | 49.0 | 56.7 | 60 | 51.8 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T1052-9293f9b) | v0.4.1 | AMD EPYC 9V45 96-Core Processor | 30.7 | 0.37 | 30.7 | 46.7 | 54.7 | 33 | 86.6 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T2242-1a43b6e) | v0.4.0 | Intel(R) Xeon(R) 6975P-C | 30.7 | 0.56 | 30.8 | 44.3 | 56.8 | 21 | 142.7 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T2241-1a43b6e) | master 1a43b6e | Intel(R) Xeon(R) 6973P-C | 30.7 | 0.42 | 31.0 | 44.6 | 55.0 | 32 | 92.8 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T1712-1c4ab11) | master 1c4ab11 | AMD EPYC 7763 64-Core Processor | 30.7 | 0.47 | 30.4 | 46.2 | 54.6 | 58 | 54.2 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T1255-b892d42) | master b892d42 | AMD EPYC 7763 64-Core Processor | 30.6 | 0.54 | 30.8 | 57.3 | 84.1 | 86 | 41.0 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T1107-7964b21) | master 7964b21 | AMD EPYC 9V74 80-Core Processor | 27.6 | 0.73 | 27.8 | 37.5 | 42.9 | 55 | 64.0 |

**Small server**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [2026-12-31](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-31T1124-a78d702) | v0.10.0 | AMD EPYC 9V74 80-Core Processor | 36.2 | 0.55 | 35.9 | 49.9 | 64.0 | 37 | 124.7 |
| [2026-12-30](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-30T1545-a9a9773) | v0.9.1 | INTEL(R) XEON(R) PLATINUM 8573C | 36.2 | 0.43 | 35.7 | 50.0 | 65.9 | 38 | 150.6 |
| [2026-12-30](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-30T1108-6ea992a) | v0.8.0 | INTEL(R) XEON(R) PLATINUM 8573C | 35.9 | 0.54 | 35.8 | 54.7 | 64.8 | 41 | 123.6 |
| [2026-12-29](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-29T1911-79d1dfe) | master 79d1dfe | AMD EPYC 9V45 96-Core Processor | 35.0 | 0.41 | 36.4 | 48.6 | 62.9 | 28 | 144.7 |
| [2026-12-28](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-28T1114-df68a50) | master df68a50 | Intel(R) Xeon(R) 6975P-C | 35.0 | 0.61 | 35.9 | 52.1 | 64.7 | 24 | 153.7 |
| [2026-12-26](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-26T2037-30cdc34) | v0.7.0 | INTEL(R) XEON(R) PLATINUM 8573C | 35.0 | 0.66 | 35.8 | 49.1 | 64.7 | 43 | 124.2 |
| [2026-12-26](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-26T0040-50c48ea) | v0.6.1 | Intel(R) Xeon(R) 6975P-C | 34.8 | 0.59 | 36.7 | 49.8 | 62.7 | 25 | 136.4 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T2237-4af53b8) | v0.6.0 | AMD EPYC 9V74 80-Core Processor | 34.7 | 0.41 | 35.5 | 51.7 | 61.1 | 38 | 97.9 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T1933-6e9cb13) | v0.5.0 | AMD EPYC 9V74 80-Core Processor | 31.8 | 0.42 | 32.3 | 45.5 | 56.5 | 38 | 95.4 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T1535-0764875) | master 0764875 | AMD EPYC 7763 64-Core Processor | 31.8 | 0.51 | 32.4 | 45.2 | 56.2 | 51 | 72.2 |
| [2026-12-25](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-25T1052-9293f9b) | v0.4.1 | AMD EPYC 9V74 80-Core Processor | 30.7 | 0.84 | 31.5 | 46.3 | 56.4 | 41 | 98.1 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T2242-1a43b6e) | v0.4.0 | Intel(R) Xeon(R) 6975P-C | 30.7 | 0.55 | 31.9 | 42.9 | 58.1 | 23 | 147.3 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T2241-1a43b6e) | master 1a43b6e | AMD EPYC 9V45 96-Core Processor | 30.7 | 0.40 | 31.4 | 42.4 | 56.4 | 25 | 140.9 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T1712-1c4ab11) | master 1c4ab11 | AMD EPYC 9V74 80-Core Processor | 30.7 | 0.53 | 31.2 | 44.5 | 55.9 | 38 | 97.2 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T1255-b892d42) | master b892d42 | INTEL(R) XEON(R) PLATINUM 8573C | 30.6 | 0.64 | 31.3 | 52.4 | 76.0 | 58 | 69.1 |
| [2026-12-24](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-24T1107-7964b21) | master 7964b21 | Intel(R) Xeon(R) 6975P-C | 27.6 | 0.58 | 28.1 | 39.1 | 45.4 | 29 | 121.5 |
