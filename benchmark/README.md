# Results of the benchmarks

A workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).

<!-- results -->
### This version and the last release, server for a team

**Worse by more than the noise**

- Start, until it says that it is ready: 0.71 before, 1.03 s now
- Start, until the first query is answered: 0.93 before, 1.27 s now

|  | last release, 0.8.0 | Plotgres v0.9.1 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.6 | 14.7 | +1% |  |
| Images, on the disk (MB) | 35.9 | 36.2 | +1% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.23 | 1.13 | -8% |  |
| Start, until it says that it is ready (s) | 0.71 (0.51 – 2.53) | 1.03 (0.83 – 2.64) | +45% | **worse** |
| Start, until the first query is answered (s) | 0.93 (0.66 – 2.92) | 1.27 (1.02 – 3.08) | +37% | **worse** |
| Idle: memory of the application (MB) | 40.0 (39.4 – 40.8) | 40.1 (39.7 – 40.8) | +0% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.5 (35.2 – 36.1) | 35.5 (35.2 – 36.4) | 0% |  |
| Idle: memory of the database and the queue (MB) | 61.8 (60.7 – 64.5) | 62.8 (60.8 – 64.8) | +2% |  |
| Idle: processor, application (% of one) | 0.34 | 0.34 (0.34 – 0.35) | +0% |  |
| Idle: processor, database and queue (% of one) | 0.25 (0.07 – 0.48) | 0.31 (0.11 – 0.53) | +24% |  |
| Team: highest memory of the application (MB) | 52.5 (50.8 – 55.0) | 52.1 (51.3 – 56.6) | -1% |  |
| Team: highest memory of the database and the queue (MB) | 163.8 (142.6 – 181.8) | 147.5 (141.4 – 187.9) | -10% |  |
| Team: processor, application (% of one) | 3.9 (3.6 – 4.1) | 4.0 (3.7 – 4.1) | +2% |  |
| Team: processor, database and queue (% of one) | 13.1 (12.0 – 13.9) | 13.6 (11.7 – 14.7) | +4% |  |
| Team: a card, median (ms) | 45 (44 – 51) | 45 (44 – 47) | -0% |  |
| Team: a card, 95 of 100 are quicker (ms) | 143 (118 – 321) | 151 (107 – 240) | +5% |  |
| Team: the whole dashboard, median (ms) | 155 (133 – 181) | 152 (127 – 162) | -2% |  |
| Team: a query in the editor, median (ms) | 10 (9 – 13) | 10 (9 – 12) | +7% |  |
| Team: queries on the database with the data, for each that was asked | 0.94 (0.93 – 0.96) | 0.94 (0.93 – 0.98) | -0% |  |
| Without pauses: cards and queries (per second) | 105.6 (98.1 – 116.3) | 109.6 (102.3 – 120.3) | +4% |  |
| Without pauses: highest memory of the application (MB) | 64.2 (62.9 – 66.1) | 64.5 (63.3 – 67.2) | +0% |  |
| Without pauses: processor time of the application for each (ms) | 1.92 (1.87 – 2.00) | 1.90 (1.87 – 1.92) | -1% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.01 – 0.09) | 0.01 (0.00 – 0.02) | -55% |  |
| 500,000 rows as CSV: until the end (s) | 0.47 (0.45 – 0.57) | 0.45 (0.44 – 0.50) | -4% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 73.7 (66.1 – 75.9) | 73.3 (65.2 – 77.8) | -1% |  |
| 10 seconds after the work: memory of the application (MB) | 61.4 (60.2 – 64.2) | 62.4 (61.0 – 64.5) | +2% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T15:45:49.064Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.5 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.8.0` | 40.0 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.8 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.9.1` | 40.8 |

</details>

### This version and the last release, small server

Nothing is worse by more than the noise.

|  | last release, 0.8.0 | Plotgres v0.9.1 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.6 | 14.7 | +1% |  |
| Images, on the disk (MB) | 35.9 | 36.2 | +1% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 0.95 | 0.97 | +3% |  |
| Start, until it says that it is ready (s) | 0.45 (0.42 – 1.85) | 0.43 (0.40 – 0.59) | -4% |  |
| Start, until the first query is answered (s) | 0.58 (0.54 – 1.95) | 0.55 (0.51 – 0.73) | -5% |  |
| Idle: memory of the application (MB) | 40.3 (39.6 – 43.7) | 40.0 (39.4 – 40.9) | -1% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.3 (35.4 – 39.4) | 35.7 (35.3 – 36.5) | -2% |  |
| Idle: memory of the database and the queue (MB) | 62.7 (60.7 – 66.0) | 63.0 (60.8 – 65.9) | +1% |  |
| Idle: processor, application (% of one) | 0.30 (0.29 – 0.30) | 0.30 (0.29 – 0.30) | -0% |  |
| Idle: processor, database and queue (% of one) | 0.07 (0.06 – 0.40) | 0.07 (0.05 – 0.45) | +7% |  |
| Team: highest memory of the application (MB) | 51.9 (49.1 – 52.9) | 50.0 (48.8 – 54.8) | -4% |  |
| Team: highest memory of the database and the queue (MB) | 144.3 (142.3 – 148.6) | 144.6 (141.4 – 148.5) | +0% |  |
| Team: processor, application (% of one) | 3.3 (3.0 – 3.3) | 3.2 (3.1 – 3.3) | -1% |  |
| Team: processor, database and queue (% of one) | 8.4 (7.6 – 9.2) | 8.6 (8.0 – 9.0) | +2% |  |
| Team: a card, median (ms) | 37 (36 – 38) | 38 (37 – 39) | +1% |  |
| Team: a card, 95 of 100 are quicker (ms) | 83 (80 – 88) | 85 (82 – 87) | +2% |  |
| Team: the whole dashboard, median (ms) | 125 (123 – 129) | 125 (121 – 128) | -0% |  |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | 9 (9 – 10) | -4% |  |
| Team: queries on the database with the data, for each that was asked | 0.95 (0.93 – 0.96) | 0.94 (0.93 – 0.96) | -1% |  |
| Without pauses: cards and queries (per second) | 150.7 (148.6 – 153.0) | 150.6 (149.3 – 152.3) | -0% |  |
| Without pauses: highest memory of the application (MB) | 65.4 (62.8 – 69.9) | 65.9 (64.3 – 68.2) | +1% |  |
| Without pauses: processor time of the application for each (ms) | 1.51 (1.49 – 1.54) | 1.50 (1.49 – 1.53) | -0% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.00 (0.00 – 0.01) | 0.00 (0.00 – 0.01) | -4% |  |
| 500,000 rows as CSV: until the end (s) | 0.49 (0.49 – 0.50) | 0.50 (0.48 – 0.51) | +1% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 70.4 (63.2 – 79.3) | 73.1 (66.6 – 82.9) | +4% |  |
| 10 seconds after the work: memory of the application (MB) | 61.8 (61.1 – 63.0) | 61.4 (60.8 – 63.1) | -1% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on INTEL(R) XEON(R) PLATINUM 8573C with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T15:45:46.200Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 66.0 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.8.0` | 39.9 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.9 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.9.1` | 40.9 |

</details>

### Plotgres, Metabase and Redash, server for a team

All rounds are complete.

|  | Plotgres v0.9.1 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.7 | 859.2 | 537.1 |
| Images, on the disk (MB) | 36.2 | 1,124.3 | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 359.2 |
| First start, with an empty database (s) | 1.20 | 52.53 | 33.91 |
| Start, until it says that it is ready (s) | 0.62 (0.43 – 0.68) | 47.09 (43.49 – 48.64) | 31.30 (29.71 – 31.91) |
| Start, until the first query is answered (s) | 0.80 (0.56 – 0.85) | 47.96 (44.26 – 49.45) | 32.88 (31.06 – 33.37) |
| Idle: memory of the application (MB) | 40.5 (39.8 – 40.6) | 1,668.6 (1,481.3 – 1,677.1) | 3,171.5 (3,170.8 – 3,171.8) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.6 (35.4 – 36.0) | 1,645.0 (1,458.4 – 1,653.6) | 3,009.9 (3,009.3 – 3,010.4) |
| Idle: memory of the database and the queue (MB) | 66.0 (64.8 – 67.7) | 70.6 (68.9 – 72.6) | 48.4 (46.4 – 52.2) |
| Idle: processor, application (% of one) | 0.37 (0.35 – 0.37) | 1.03 (0.98 – 1.12) | 0.61 (0.50 – 0.68) |
| Idle: processor, database and queue (% of one) | 0.08 (0.07 – 0.14) | 0.05 (0.05 – 0.13) | 0.38 (0.36 – 0.39) |
| Team: highest memory of the application (MB) | 51.9 (51.8 – 52.3) | 1,740.0 (1,563.2 – 1,755.0) | 3,256.6 (3,255.8 – 3,256.6) |
| Team: highest memory of the database and the queue (MB) | 146.2 (145.3 – 147.9) | 123.8 (118.9 – 125.3) | 74.9 (73.4 – 76.5) |
| Team: processor, application (% of one) | 4.2 (4.1 – 4.4) | 70.9 (65.6 – 74.1) | 162.8 (162.1 – 167.6) |
| Team: processor, database and queue (% of one) | 12.9 (12.8 – 14.1) | 10.7 (9.8 – 10.8) | 33.7 (32.7 – 34.2) |
| Team: a card, median (ms) | 45 (44 – 45) | 82 (74 – 85) | 1,448 (1,360 – 1,556) |
| Team: a card, 95 of 100 are quicker (ms) | 114 (107 – 125) | 180 (149 – 189) | 2,314 (1,931 – 2,470) |
| Team: the whole dashboard, median (ms) | 142 (133 – 150) | 237 (209 – 253) | 3,037 (2,878 – 3,309) |
| Team: a query in the editor, median (ms) | 10 (9 – 11) | 38 (33 – 41) | 1,209 (1,084 – 1,209) |
| Team: queries on the database with the data, for each that was asked | 0.96 (0.95 – 0.96) | 1.00 | 0.55 (0.53 – 0.58) |
| Without pauses: cards and queries (per second) | 111.4 (95.6 – 114.6) | 60.9 (57.3 – 62.2) | 8.9 (8.7 – 9.8) |
| Without pauses: highest memory of the application (MB) | 66.7 (65.3 – 67.7) | 1,751.1 (1,559.0 – 1,764.1) | 3,256.3 (3,256.1 – 3,258.3) |
| Without pauses: processor time of the application for each (ms) | 1.99 (1.92 – 2.13) | 30.16 (29.30 – 32.27) | 216.56 (200.88 – 223.69) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 | 0.03 (0.02 – 0.03) | 17.54 (16.52 – 19.53) |
| 500,000 rows as CSV: until the end (s) | 0.47 (0.46 – 0.47) | 5.12 (5.04 – 5.24) | 17.58 (16.56 – 19.57) |
| 500,000 rows as CSV: highest memory of the application (MB) | 73.5 (72.6 – 74.8) | 1,755.3 (1,574.5 – 1,764.6) | 4,578.2 (4,574.9 – 4,585.1) |
| 10 seconds after the work: memory of the application (MB) | 62.3 (62.1 – 64.2) | 1,743.3 (1,558.9 – 1,752.5) | 3,492.6 (3,471.8 – 3,508.2) |
| Requests that failed | 0 | 0 | 0 |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T15:45:55.016Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 66.0 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.9.1` | 39.8 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 68.9 |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | 1677.1 |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 37.6 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 14.6 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 997.7 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 373.3 |
| redash | scheduled-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 519.3 |
| redash | adhoc-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 758.5 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 521.9 |

</details>

### Plotgres, Metabase and Redash, small server

**To know**

- metabase, install: fetch failed; metabase exited, code 137, out of memory
- metabase has no complete round
- redash, round 1, the large result: Error: redash: /api/query_results: status 4
- redash, round 1: server: 2 processes ended for want of memory
- redash, round 1: worker: 8 processes ended for want of memory
- redash, round 2, the large result: Error: redash: /api/query_results: status 4
- redash, round 2: worker: 1 processes ended for want of memory
- redash, round 3, the large result: Error: redash: /api/query_results: status 4
- redash, round 3: server: 1 processes ended for want of memory
- redash, round 3: worker: 8 processes ended for want of memory
- redash: 39 requests failed

|  | Plotgres v0.9.1 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.7 | – | 537.1 |
| Images, on the disk (MB) | 36.2 | – | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | – | 359.2 |
| First start, with an empty database (s) | 1.60 | – | 13.95 |
| Start, until it says that it is ready (s) | 1.42 (0.87 – 1.84) | – | 17.90 (16.84 – 19.39) |
| Start, until the first query is answered (s) | 1.63 (1.04 – 1.99) | – | 39.26 (24.96 – 59.25) |
| Idle: memory of the application (MB) | 40.4 (40.1 – 40.4) | – | 1,007.0 (1,004.4 – 1,014.5) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.9 (35.6 – 36.0) | – | 992.1 (991.8 – 992.5) |
| Idle: memory of the database and the queue (MB) | 65.2 (64.1 – 66.1) | – | 39.5 (38.9 – 40.0) |
| Idle: processor, application (% of one) | 0.31 (0.30 – 0.31) | – | 0.44 (0.28 – 0.51) |
| Idle: processor, database and queue (% of one) | 0.07 (0.06 – 0.11) | – | 0.40 (0.39 – 0.51) |
| Team: highest memory of the application (MB) | 53.1 (49.2 – 54.5) | – | 1,038.3 (1,038.1 – 1,041.7) |
| Team: highest memory of the database and the queue (MB) | 146.5 (145.2 – 203.1) | – | 47.3 (45.6 – 47.6) |
| Team: processor, application (% of one) | 3.2 (3.2 – 3.4) | – | 28.0 (24.2 – 29.1) |
| Team: processor, database and queue (% of one) | 9.8 (9.7 – 10.2) | – | 12.0 (10.6 – 12.0) |
| Team: a card, median (ms) | 39 (37 – 40) | – | 56,974 (38,307 – 72,073) |
| Team: a card, 95 of 100 are quicker (ms) | 105 (102 – 122) | – | 67,441 (40,211 – 91,626) |
| Team: the whole dashboard, median (ms) | 129 (124 – 145) | – | 92,377 (52,509 – 130,538) |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | – | – |
| Team: queries on the database with the data, for each that was asked | 0.95 (0.95 – 0.96) | – | 0.36 (0.35 – 0.38) |
| Without pauses: cards and queries (per second) | 124.7 (114.2 – 129.8) | – | 0.2 (0.2 – 0.9) |
| Without pauses: highest memory of the application (MB) | 66.5 (64.2 – 66.6) | – | 1,070.7 (1,040.4 – 1,071.5) |
| Without pauses: processor time of the application for each (ms) | 1.55 (1.53 – 1.56) | – | 1,184.43 (261.45 – 1,307.21) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.01 – 0.02) | – | – |
| 500,000 rows as CSV: until the end (s) | 0.45 (0.44 – 0.46) | – | – |
| 500,000 rows as CSV: highest memory of the application (MB) | 65.4 (63.7 – 68.8) | – | – |
| 10 seconds after the work: memory of the application (MB) | 60.3 (60.0 – 61.2) | – | 1,010.4 (1,005.7 – 1,026.8) |
| Requests that failed | 0 | – | 17 (0 – 22) |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T15:45:50.099Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.2 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.9.1` | 40.1 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | – |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | – |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 32.1 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 7.9 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 257.6 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 242.2 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 504.6 |

</details>

### All runs

Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.

**Server for a team**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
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
