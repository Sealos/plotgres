# Results of the benchmarks

A workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).

<!-- results -->
### This version and the last release, server for a team

Nothing is worse by more than the noise.

|  | last release, 0.7.0 | Plotgres master 79d1dfe | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 14.4 | +0% |  |
| Images, on the disk (MB) | 35.0 | 35.0 | 0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 0.60 | 0.60 | -1% |  |
| Start, until it says that it is ready (s) | 0.60 (0.58 – 0.63) | 0.59 (0.58 – 0.61) | -2% |  |
| Start, until the first query is answered (s) | 0.68 (0.67 – 0.71) | 0.67 (0.66 – 0.69) | -1% |  |
| Idle: memory of the application (MB) | 39.9 (39.1 – 40.7) | 39.6 (39.3 – 40.2) | -1% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.6 (35.1 – 36.4) | 35.6 (35.5 – 36.2) | -0% |  |
| Idle: memory of the database and the queue (MB) | 64.3 (61.7 – 66.6) | 64.2 (61.6 – 68.6) | -0% |  |
| Idle: processor, application (% of one) | 0.28 (0.27 – 0.28) | 0.28 (0.27 – 0.28) | -1% |  |
| Idle: processor, database and queue (% of one) | 0.28 (0.07 – 0.40) | 0.27 (0.06 – 0.40) | -1% |  |
| Team: highest memory of the application (MB) | 50.8 (50.3 – 54.8) | 50.8 (50.0 – 56.5) | -0% |  |
| Team: highest memory of the database and the queue (MB) | 142.0 (134.1 – 147.8) | 145.1 (135.3 – 151.0) | +2% |  |
| Team: processor, application (% of one) | 3.9 (3.6 – 4.1) | 3.9 (3.6 – 4.1) | +0% |  |
| Team: processor, database and queue (% of one) | 7.5 (7.1 – 8.2) | 7.8 (6.2 – 8.2) | +4% |  |
| Team: a card, median (ms) | 22 (21 – 22) | 21 (20 – 23) | -0% |  |
| Team: a card, 95 of 100 are quicker (ms) | 48 (46 – 53) | 47 (42 – 50) | -4% |  |
| Team: the whole dashboard, median (ms) | 76 (75 – 80) | 76 (75 – 78) | -0% |  |
| Team: a query in the editor, median (ms) | 8 (8 – 10) | 8 (8 – 9) | -0% |  |
| Team: queries on the database with the data, for each that was asked | 0.97 (0.94 – 0.99) | 0.98 (0.97 – 1.00) | +1% |  |
| Without pauses: cards and queries (per second) | 220.4 (208.6 – 228.4) | 221.3 (208.9 – 237.3) | +0% |  |
| Without pauses: highest memory of the application (MB) | 67.8 (66.3 – 68.4) | 68.2 (66.1 – 70.5) | +1% |  |
| Without pauses: processor time of the application for each (ms) | 1.75 (1.71 – 1.81) | 1.74 (1.68 – 1.83) | -0% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.01) | 0.01 (0.00 – 0.02) | +74% |  |
| 500,000 rows as CSV: until the end (s) | 0.46 (0.46 – 0.48) | 0.46 (0.45 – 0.47) | -1% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 72.9 (71.1 – 91.0) | 84.9 (69.7 – 89.6) | +16% |  |
| 10 seconds after the work: memory of the application (MB) | 62.9 (61.5 – 65.2) | 63.5 (62.5 – 64.9) | +1% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on Intel(R) Xeon(R) 6975P-C with 4 processors and 15 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1018-aws, Docker 28.0.4. Started 2026-12-29T19:11:30.753Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 66.6 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 39.1 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 68.6 |
| plotgres | plotgres | application | `plotgres:dev` | 39.7 |

</details>

### This version and the last release, small server

Nothing is worse by more than the noise.

|  | last release, 0.7.0 | Plotgres master 79d1dfe | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 14.4 | +0% |  |
| Images, on the disk (MB) | 35.0 | 35.0 | 0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 0.96 | 0.95 | -1% |  |
| Start, until it says that it is ready (s) | 0.43 (0.41 – 0.45) | 0.41 (0.39 – 0.43) | -6% |  |
| Start, until the first query is answered (s) | 0.52 (0.50 – 0.55) | 0.50 (0.48 – 0.54) | -5% |  |
| Idle: memory of the application (MB) | 40.3 (39.6 – 41.2) | 40.4 (39.6 – 40.8) | +0% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.3 (35.7 – 37.3) | 36.4 (35.7 – 36.9) | +0% |  |
| Idle: memory of the database and the queue (MB) | 62.6 (60.6 – 68.2) | 62.3 (60.6 – 66.1) | -0% |  |
| Idle: processor, application (% of one) | 0.25 (0.23 – 0.27) | 0.24 (0.23 – 0.27) | -5% |  |
| Idle: processor, database and queue (% of one) | 0.17 (0.06 – 0.37) | 0.09 (0.06 – 0.37) | -47% |  |
| Team: highest memory of the application (MB) | 52.2 (48.5 – 53.6) | 48.6 (48.5 – 49.2) | -7% |  |
| Team: highest memory of the database and the queue (MB) | 145.6 (141.2 – 152.7) | 144.2 (139.8 – 148.5) | -1% |  |
| Team: processor, application (% of one) | 2.8 (2.4 – 3.6) | 2.9 (2.7 – 3.5) | +1% |  |
| Team: processor, database and queue (% of one) | 8.8 (7.6 – 10.7) | 8.8 (7.8 – 10.3) | +0% |  |
| Team: a card, median (ms) | 28 (25 – 32) | 28 (27 – 32) | -1% |  |
| Team: a card, 95 of 100 are quicker (ms) | 56 (52 – 70) | 56 (52 – 72) | -0% |  |
| Team: the whole dashboard, median (ms) | 93 (85 – 104) | 92 (90 – 102) | -1% |  |
| Team: a query in the editor, median (ms) | 8 (7 – 9) | 8 (7 – 9) | -5% |  |
| Team: queries on the database with the data, for each that was asked | 0.98 (0.95 – 0.99) | 0.97 (0.95 – 0.99) | -0% |  |
| Without pauses: cards and queries (per second) | 152.8 (126.1 – 161.3) | 144.7 (124.6 – 154.0) | -5% |  |
| Without pauses: highest memory of the application (MB) | 64.4 (62.9 – 67.2) | 62.9 (61.6 – 65.0) | -2% |  |
| Without pauses: processor time of the application for each (ms) | 1.38 (1.24 – 1.81) | 1.46 (1.34 – 1.80) | +6% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.00 (0.00 – 0.01) | 0.01 (0.00 – 0.01) | +40% |  |
| 500,000 rows as CSV: until the end (s) | 0.35 (0.33 – 0.38) | 0.34 (0.33 – 0.37) | -2% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 68.5 (67.6 – 71.3) | 70.3 (66.9 – 73.1) | +3% |  |
| 10 seconds after the work: memory of the application (MB) | 61.3 (59.1 – 63.1) | 62.4 (60.8 – 64.1) | +2% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on AMD EPYC 9V45 96-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-29T19:11:18.970Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 68.2 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 40.9 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 66.1 |
| plotgres | plotgres | application | `plotgres:dev` | 40.4 |

</details>

### Plotgres, Metabase and Redash, server for a team

All rounds are complete.

|  | Plotgres master 79d1dfe | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 859.2 | 537.1 |
| Images, on the disk (MB) | 35.0 | 1,124.3 | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 359.2 |
| First start, with an empty database (s) | 0.93 | 39.85 | 26.42 |
| Start, until it says that it is ready (s) | 0.45 (0.44 – 0.48) | 27.00 (26.89 – 27.59) | 23.75 (23.28 – 24.43) |
| Start, until the first query is answered (s) | 0.57 (0.56 – 0.60) | 27.57 (27.34 – 28.20) | 25.01 (24.58 – 25.77) |
| Idle: memory of the application (MB) | 40.0 (39.2 – 40.8) | 1,702.1 (1,671.6 – 1,765.4) | 3,171.2 (3,170.7 – 3,171.4) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.3 (34.9 – 36.2) | 1,678.7 (1,648.1 – 1,742.0) | 3,009.2 (3,009.1 – 3,009.3) |
| Idle: memory of the database and the queue (MB) | 65.8 (64.5 – 66.8) | 68.7 (68.6 – 70.6) | 51.0 (48.6 – 55.4) |
| Idle: processor, application (% of one) | 0.28 (0.27 – 0.31) | 0.33 (0.33 – 0.74) | 0.40 (0.38 – 0.64) |
| Idle: processor, database and queue (% of one) | 0.08 (0.06 – 0.10) | 0.06 (0.04 – 0.11) | 0.35 (0.26 – 0.40) |
| Team: highest memory of the application (MB) | 53.6 (50.0 – 57.3) | 1,772.6 (1,742.4 – 1,838.7) | 3,255.5 (3,254.4 – 3,256.4) |
| Team: highest memory of the database and the queue (MB) | 144.9 (140.3 – 146.1) | 119.9 (119.1 – 121.8) | 80.0 (76.0 – 84.1) |
| Team: processor, application (% of one) | 3.4 (3.1 – 3.6) | 49.7 (47.1 – 52.1) | 164.8 (162.2 – 165.7) |
| Team: processor, database and queue (% of one) | 10.9 (10.9 – 12.3) | 7.9 (7.8 – 8.1) | 32.3 (32.1 – 32.5) |
| Team: a card, median (ms) | 32 (30 – 34) | 57 (57 – 60) | 1,238 (1,221 – 1,485) |
| Team: a card, 95 of 100 are quicker (ms) | 69 (66 – 76) | 117 (110 – 127) | 1,698 (1,568 – 2,364) |
| Team: the whole dashboard, median (ms) | 98 (94 – 103) | 160 (160 – 166) | 2,538 (2,481 – 2,980) |
| Team: a query in the editor, median (ms) | 8 (8 – 9) | 27 (25 – 28) | 1,102 (1,097 – 1,115) |
| Team: queries on the database with the data, for each that was asked | 0.97 (0.97 – 0.98) | 1.00 | 0.65 (0.56 – 0.67) |
| Without pauses: cards and queries (per second) | 146.1 (124.8 – 149.8) | 82.3 (80.5 – 83.8) | 10.0 (10.0 – 10.8) |
| Without pauses: highest memory of the application (MB) | 65.3 (63.8 – 66.4) | 1,780.1 (1,747.8 – 1,850.1) | 3,258.0 (3,257.9 – 3,258.8) |
| Without pauses: processor time of the application for each (ms) | 1.46 (1.45 – 1.83) | 21.53 (21.38 – 22.31) | 191.31 (178.84 – 196.74) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.01) | 0.02 (0.02 – 0.03) | 13.04 (11.87 – 15.08) |
| 500,000 rows as CSV: until the end (s) | 0.36 (0.34 – 0.36) | 3.81 (3.74 – 3.92) | 13.07 (11.90 – 15.10) |
| 500,000 rows as CSV: highest memory of the application (MB) | 70.7 (70.5 – 75.1) | 1,790.9 (1,786.2 – 1,852.2) | 4,579.6 (4,554.7 – 4,691.4) |
| 10 seconds after the work: memory of the application (MB) | 62.7 (61.9 – 63.7) | 1,790.6 (1,772.6 – 1,841.5) | 3,489.5 (3,479.5 – 3,593.3) |
| Requests that failed | 0 | 0 | 0 |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V45 96-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-29T19:11:14.781Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.8 |
| plotgres | plotgres | application | `plotgres:dev` | 40.0 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 68.7 |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | 1671.6 |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 40.8 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 14.6 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 990.3 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 381.0 |
| redash | scheduled-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 519.6 |
| redash | adhoc-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 758.5 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 521.8 |

</details>

### Plotgres, Metabase and Redash, small server

**To know**

- metabase, install: It stopped while it started; metabase exited, code 137, out of memory
- metabase has no complete round
- redash, round 1, the large result: Error: redash: /api/query_results: status 4
- redash, round 1: server: 1 processes ended for want of memory
- redash, round 1: worker: 1 processes ended for want of memory
- redash, round 2, the large result: Error: redash: /api/query_results: status 4
- redash, round 2: server: 1 processes ended for want of memory
- redash, round 2: worker: 1 processes ended for want of memory
- redash, round 3, the large result: Error: redash: /api/query_results: status 4
- redash, round 3: worker: 1 processes ended for want of memory
- redash: 2 requests failed

|  | Plotgres master 79d1dfe | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | – | 537.1 |
| Images, on the disk (MB) | 35.0 | – | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | – | 359.2 |
| First start, with an empty database (s) | 1.26 | – | 13.60 |
| Start, until it says that it is ready (s) | 0.52 (0.50 – 1.06) | – | 14.28 (12.16 – 15.23) |
| Start, until the first query is answered (s) | 0.63 (0.62 – 1.17) | – | 34.99 (18.72 – 59.68) |
| Idle: memory of the application (MB) | 39.8 (39.7 – 41.2) | – | 1,013.3 (1,011.1 – 1,016.2) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.8 (35.6 – 37.1) | – | 992.2 (990.8 – 993.3) |
| Idle: memory of the database and the queue (MB) | 64.4 (63.6 – 65.5) | – | 39.6 (39.5 – 40.3) |
| Idle: processor, application (% of one) | 0.31 (0.31 – 0.32) | – | 0.37 (0.32 – 0.65) |
| Idle: processor, database and queue (% of one) | 0.09 (0.06 – 0.10) | – | 0.46 (0.42 – 0.47) |
| Team: highest memory of the application (MB) | 53.3 (50.4 – 55.8) | – | 1,039.4 (1,038.9 – 1,040.2) |
| Team: highest memory of the database and the queue (MB) | 164.5 (164.2 – 164.5) | – | 45.3 (45.2 – 45.9) |
| Team: processor, application (% of one) | 3.3 (3.3 – 3.4) | – | 28.5 (28.0 – 30.6) |
| Team: processor, database and queue (% of one) | 9.6 (9.5 – 9.9) | – | 12.5 (11.4 – 12.9) |
| Team: a card, median (ms) | 36 (35 – 40) | – | 40,938 (32,079 – 49,338) |
| Team: a card, 95 of 100 are quicker (ms) | 81 (74 – 198) | – | 45,291 (36,712 – 67,751) |
| Team: the whole dashboard, median (ms) | 123 (118 – 131) | – | 56,717 (50,568 – 87,498) |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | – | – |
| Team: queries on the database with the data, for each that was asked | 0.97 (0.94 – 0.97) | – | 0.40 (0.36 – 0.43) |
| Without pauses: cards and queries (per second) | 127.9 (126.6 – 130.0) | – | 0.6 (0.6 – 0.8) |
| Without pauses: highest memory of the application (MB) | 64.6 (63.8 – 65.1) | – | 1,051.1 (1,039.7 – 1,053.4) |
| Without pauses: processor time of the application for each (ms) | 1.58 (1.57 – 1.59) | – | 546.50 (344.42 – 703.22) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.02) | – | – |
| 500,000 rows as CSV: until the end (s) | 0.45 (0.44 – 0.46) | – | – |
| 500,000 rows as CSV: highest memory of the application (MB) | 79.1 (67.0 – 79.5) | – | – |
| 10 seconds after the work: memory of the application (MB) | 61.2 (61.2 – 61.4) | – | 1,015.3 (1,009.5 – 1,022.9) |
| Requests that failed | 0 | – | 1 (0 – 1) |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-29T19:11:15.146Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.4 |
| plotgres | plotgres | application | `plotgres:dev` | 39.7 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | – |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | – |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 31.9 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 8.4 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 262.9 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 244.2 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 509.1 |

</details>

### All runs

Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.

**Server for a team**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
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
