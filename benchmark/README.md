# Results of the benchmarks

A workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).

<!-- results -->
### This version and the last release, server for a team

Nothing is worse by more than the noise.

|  | last release, 0.7.0 | Plotgres v0.8.0 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 14.6 | +2% |  |
| Images, on the disk (MB) | 35.0 | 35.9 | +3% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.00 | 1.00 | -1% |  |
| Start, until it says that it is ready (s) | 0.43 (0.37 – 0.49) | 0.40 (0.37 – 0.43) | -7% |  |
| Start, until the first query is answered (s) | 0.55 (0.48 – 0.63) | 0.52 (0.49 – 0.54) | -5% |  |
| Idle: memory of the application (MB) | 39.6 (38.8 – 40.0) | 40.3 (39.3 – 40.8) | +2% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.7 (34.7 – 36.1) | 36.0 (34.9 – 36.4) | +1% |  |
| Idle: memory of the database and the queue (MB) | 62.3 (61.4 – 65.8) | 63.3 (60.6 – 65.5) | +2% |  |
| Idle: processor, application (% of one) | 0.29 (0.28 – 0.31) | 0.28 (0.27 – 0.29) | -3% |  |
| Idle: processor, database and queue (% of one) | 0.10 (0.09 – 0.44) | 0.11 (0.07 – 0.43) | +4% |  |
| Team: highest memory of the application (MB) | 53.2 (50.6 – 54.1) | 51.2 (51.1 – 53.9) | -4% |  |
| Team: highest memory of the database and the queue (MB) | 145.0 (141.8 – 152.7) | 145.1 (142.1 – 155.7) | +0% |  |
| Team: processor, application (% of one) | 3.3 (3.0 – 4.0) | 3.5 (2.8 – 3.6) | +5% |  |
| Team: processor, database and queue (% of one) | 12.2 (10.6 – 12.9) | 12.6 (9.6 – 13.8) | +4% |  |
| Team: a card, median (ms) | 33 (32 – 37) | 34 (30 – 36) | +3% |  |
| Team: a card, 95 of 100 are quicker (ms) | 75 (67 – 95) | 78 (61 – 107) | +4% |  |
| Team: the whole dashboard, median (ms) | 103 (101 – 111) | 105 (96 – 112) | +1% |  |
| Team: a query in the editor, median (ms) | 9 (7 – 10) | 9 (7 – 11) | -1% |  |
| Team: queries on the database with the data, for each that was asked | 0.96 (0.94 – 0.98) | 0.97 (0.95 – 0.99) | +2% |  |
| Without pauses: cards and queries (per second) | 135.7 (122.4 – 141.0) | 127.6 (116.3 – 135.4) | -6% |  |
| Without pauses: highest memory of the application (MB) | 65.2 (63.2 – 69.9) | 65.0 (63.8 – 66.0) | -0% |  |
| Without pauses: processor time of the application for each (ms) | 1.57 (1.49 – 1.87) | 1.70 (1.53 – 1.83) | +8% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.02) | 0.01 (0.00 – 0.02) | +1% |  |
| 500,000 rows as CSV: until the end (s) | 0.36 (0.35 – 0.37) | 0.37 (0.35 – 0.39) | +2% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 70.7 (66.4 – 77.0) | 73.4 (68.7 – 76.8) | +4% |  |
| 10 seconds after the work: memory of the application (MB) | 64.0 (60.6 – 64.9) | 62.9 (60.4 – 63.8) | -2% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V45 96-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T11:08:13.850Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.8 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 39.6 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.5 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.8.0` | 39.9 |

</details>

### This version and the last release, small server

Nothing is worse by more than the noise.

|  | last release, 0.7.0 | Plotgres v0.8.0 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 14.6 | +2% |  |
| Images, on the disk (MB) | 35.0 | 35.9 | +3% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.02 | 0.97 | -4% |  |
| Start, until it says that it is ready (s) | 0.53 (0.52 – 0.56) | 0.54 (0.52 – 0.56) | +3% |  |
| Start, until the first query is answered (s) | 0.66 (0.64 – 0.68) | 0.67 (0.64 – 0.69) | +2% |  |
| Idle: memory of the application (MB) | 40.3 (39.8 – 40.8) | 40.1 (38.8 – 41.4) | -1% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.3 (35.7 – 36.9) | 35.8 (34.7 – 36.9) | -1% |  |
| Idle: memory of the database and the queue (MB) | 62.5 (60.1 – 64.6) | 62.2 (60.8 – 64.7) | -0% |  |
| Idle: processor, application (% of one) | 0.32 (0.31 – 0.33) | 0.33 (0.32 – 0.33) | +2% |  |
| Idle: processor, database and queue (% of one) | 0.08 (0.06 – 0.45) | 0.07 (0.06 – 0.46) | -8% |  |
| Team: highest memory of the application (MB) | 52.0 (48.6 – 54.1) | 54.7 (49.0 – 55.4) | +5% |  |
| Team: highest memory of the database and the queue (MB) | 144.5 (141.3 – 153.9) | 145.3 (142.0 – 165.2) | +1% |  |
| Team: processor, application (% of one) | 3.7 (3.5 – 4.0) | 3.8 (3.4 – 4.0) | +3% |  |
| Team: processor, database and queue (% of one) | 9.9 (9.0 – 10.4) | 10.0 (8.4 – 11.2) | +1% |  |
| Team: a card, median (ms) | 41 (41 – 43) | 41 (39 – 44) | +1% |  |
| Team: a card, 95 of 100 are quicker (ms) | 91 (83 – 95) | 90 (87 – 94) | -1% |  |
| Team: the whole dashboard, median (ms) | 138 (134 – 142) | 138 (135 – 147) | +0% |  |
| Team: a query in the editor, median (ms) | 11 (10 – 13) | 11 (10 – 12) | -1% |  |
| Team: queries on the database with the data, for each that was asked | 0.95 (0.93 – 0.96) | 0.94 (0.94 – 0.95) | -0% |  |
| Without pauses: cards and queries (per second) | 128.3 (121.8 – 134.6) | 123.6 (120.0 – 129.6) | -4% |  |
| Without pauses: highest memory of the application (MB) | 64.2 (62.6 – 67.3) | 64.8 (63.5 – 65.4) | +1% |  |
| Without pauses: processor time of the application for each (ms) | 1.77 (1.68 – 1.85) | 1.82 (1.72 – 1.89) | +3% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.02) | 0.01 (0.00 – 0.01) | -5% |  |
| 500,000 rows as CSV: until the end (s) | 0.54 (0.53 – 0.56) | 0.54 (0.53 – 0.56) | -0% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 74.2 (69.3 – 78.7) | 74.0 (65.1 – 85.2) | -0% |  |
| 10 seconds after the work: memory of the application (MB) | 60.4 (59.8 – 61.3) | 61.3 (60.5 – 61.6) | +2% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on INTEL(R) XEON(R) PLATINUM 8573C with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T11:08:11.271Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.6 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 40.4 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.7 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.8.0` | 40.1 |

</details>

### Plotgres, Metabase and Redash, server for a team

All rounds are complete.

|  | Plotgres v0.8.0 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.6 | 859.2 | 537.1 |
| Images, on the disk (MB) | 35.9 | 1,124.3 | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 359.2 |
| First start, with an empty database (s) | 1.14 | 48.56 | 32.59 |
| Start, until it says that it is ready (s) | 0.44 (0.38 – 1.16) | 35.03 (34.77 – 36.87) | 28.25 (27.79 – 29.60) |
| Start, until the first query is answered (s) | 0.55 (0.53 – 1.29) | 35.64 (35.42 – 37.49) | 29.60 (29.19 – 30.98) |
| Idle: memory of the application (MB) | 40.5 (40.3 – 40.8) | 1,615.2 (1,476.5 – 1,942.2) | 3,171.3 (3,169.6 – 3,171.6) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.6 (35.5 – 36.0) | 1,591.7 (1,453.5 – 1,918.5) | 3,009.3 (3,007.3 – 3,009.5) |
| Idle: memory of the database and the queue (MB) | 65.4 (64.0 – 66.9) | 67.9 (65.0 – 70.6) | 46.4 (46.0 – 51.8) |
| Idle: processor, application (% of one) | 0.35 (0.35 – 0.36) | 0.84 (0.71 – 0.92) | 0.57 (0.42 – 0.60) |
| Idle: processor, database and queue (% of one) | 0.09 (0.06 – 0.15) | 0.04 (0.04 – 0.09) | 0.36 |
| Team: highest memory of the application (MB) | 53.1 (51.8 – 57.2) | 1,683.7 (1,548.4 – 2,027.1) | 3,256.2 (3,256.0 – 3,256.2) |
| Team: highest memory of the database and the queue (MB) | 146.8 (145.5 – 167.3) | 121.9 (120.5 – 127.8) | 75.5 (73.9 – 81.4) |
| Team: processor, application (% of one) | 3.9 (3.9 – 4.0) | 62.4 (61.8 – 65.7) | 159.8 (156.6 – 160.1) |
| Team: processor, database and queue (% of one) | 12.4 (12.3 – 13.3) | 9.7 (9.2 – 9.8) | 34.9 (34.5 – 34.9) |
| Team: a card, median (ms) | 41 (39 – 43) | 76 (69 – 77) | 1,376 (1,356 – 1,460) |
| Team: a card, 95 of 100 are quicker (ms) | 99 (86 – 118) | 149 (130 – 179) | 1,917 (1,897 – 2,158) |
| Team: the whole dashboard, median (ms) | 126 (122 – 138) | 211 (202 – 220) | 2,894 (2,785 – 3,011) |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | 35 (33 – 40) | 1,111 (1,084 – 1,119) |
| Team: queries on the database with the data, for each that was asked | 0.96 (0.93 – 0.97) | 1.00 | 0.57 (0.51 – 0.59) |
| Without pauses: cards and queries (per second) | 117.2 (105.6 – 120.0) | 65.6 (64.4 – 66.1) | 9.7 (9.1 – 10.0) |
| Without pauses: highest memory of the application (MB) | 65.2 (64.3 – 65.8) | 1,688.0 (1,556.1 – 2,026.3) | 3,260.0 (3,257.8 – 3,261.2) |
| Without pauses: processor time of the application for each (ms) | 1.81 (1.79 – 1.90) | 27.37 (25.84 – 27.54) | 200.17 (194.86 – 213.88) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 | 0.03 (0.03 – 0.04) | 16.54 (16.50 – 16.76) |
| 500,000 rows as CSV: until the end (s) | 0.47 (0.45 – 0.47) | 5.04 (4.98 – 5.13) | 16.58 (16.54 – 16.80) |
| 500,000 rows as CSV: highest memory of the application (MB) | 72.4 (72.2 – 72.9) | 1,760.3 (1,559.4 – 2,034.6) | 4,565.5 (4,559.8 – 4,579.3) |
| 10 seconds after the work: memory of the application (MB) | 62.0 (61.6 – 62.6) | 1,752.4 (1,549.9 – 2,024.8) | 3,489.1 (3,462.7 – 3,500.0) |
| Requests that failed | 0 | 0 | 0 |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T11:08:11.055Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.4 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.8.0` | 40.8 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 67.9 |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | 1476.5 |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 37.5 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 14.3 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 990.3 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 381.1 |
| redash | scheduled-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 519.6 |
| redash | adhoc-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 758.4 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 522.0 |

</details>

### Plotgres, Metabase and Redash, small server

**To know**

- metabase, install: fetch failed; metabase exited, code 137, out of memory
- metabase has no complete round
- redash, round 1, the large result: Error: redash: /api/query_results: status 4
- redash, round 1: server: 2 processes ended for want of memory
- redash, round 1: worker: 7 processes ended for want of memory
- redash, round 2, the large result: Error: redash: /api/query_results: status 4
- redash, round 2: worker: 1 processes ended for want of memory
- redash, round 3, the large result: Error: redash: /api/query_results: status 4
- redash, round 3: server: 1 processes ended for want of memory
- redash, round 3: worker: 4 processes ended for want of memory
- redash: 165 requests failed

|  | Plotgres v0.8.0 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.6 | – | 537.1 |
| Images, on the disk (MB) | 35.9 | – | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | – | 359.2 |
| First start, with an empty database (s) | 1.06 | – | 15.93 |
| Start, until it says that it is ready (s) | 0.64 (0.59 – 0.85) | – | 13.40 (12.98 – 13.46) |
| Start, until the first query is answered (s) | 0.77 (0.73 – 0.97) | – | 38.08 (19.73 – 39.16) |
| Idle: memory of the application (MB) | 40.2 (40.0 – 40.7) | – | 1,005.3 (1,005.0 – 1,012.4) |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.0 (35.7 – 36.2) | – | 992.3 (990.9 – 992.6) |
| Idle: memory of the database and the queue (MB) | 65.0 (63.8 – 66.1) | – | 40.2 (38.3 – 41.3) |
| Idle: processor, application (% of one) | 0.33 (0.33 – 0.35) | – | 0.45 (0.35 – 0.47) |
| Idle: processor, database and queue (% of one) | 0.09 (0.06 – 0.11) | – | 0.56 (0.54 – 0.56) |
| Team: highest memory of the application (MB) | 53.1 (49.0 – 53.4) | – | 1,050.7 (1,040.4 – 1,058.3) |
| Team: highest memory of the database and the queue (MB) | 145.7 (145.5 – 156.7) | – | 47.3 (46.4 – 48.6) |
| Team: processor, application (% of one) | 3.8 (3.8 – 3.9) | – | 24.2 (20.7 – 28.9) |
| Team: processor, database and queue (% of one) | 9.5 (9.5 – 10.3) | – | 8.6 (7.6 – 10.3) |
| Team: a card, median (ms) | 43 | – | 96,124 (38,727 – 142,658) |
| Team: a card, 95 of 100 are quicker (ms) | 92 (90 – 101) | – | 104,181 (46,111 – 248,920) |
| Team: the whole dashboard, median (ms) | 138 (137 – 147) | – | 67,488 |
| Team: a query in the editor, median (ms) | 11 (11 – 12) | – | – |
| Team: queries on the database with the data, for each that was asked | 0.94 (0.94 – 0.95) | – | 0.49 (0.43 – 1.19) |
| Without pauses: cards and queries (per second) | 126.1 (123.0 – 127.8) | – | 0.1 (0.1 – 0.5) |
| Without pauses: highest memory of the application (MB) | 65.1 (63.9 – 65.5) | – | 1,040.0 (1,039.7 – 1,054.7) |
| Without pauses: processor time of the application for each (ms) | 1.81 (1.77 – 1.82) | – | 2,578.44 (400.32 – 3,106.85) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 | – | – |
| 500,000 rows as CSV: until the end (s) | 0.54 (0.54 – 0.55) | – | – |
| 500,000 rows as CSV: highest memory of the application (MB) | 77.9 (76.9 – 82.9) | – | – |
| 10 seconds after the work: memory of the application (MB) | 61.6 (61.6 – 62.0) | – | 1,018.7 (1,005.4 – 1,021.0) |
| Requests that failed | 0 | – | 63 (0 – 102) |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on INTEL(R) XEON(R) PLATINUM 8573C with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-30T11:08:10.668Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.0 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.8.0` | 40.2 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | – |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | – |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 32.1 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 8.1 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 257.8 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 242.6 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 505.0 |

</details>

### All runs

Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.

**Server for a team**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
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
