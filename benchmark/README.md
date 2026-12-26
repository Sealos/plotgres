# Results of the benchmarks

A workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).

<!-- results -->
### This version and the last release, server for a team

Nothing is worse by more than the noise.

|  | last release, 0.6.0 | Plotgres v0.6.1 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.3 | 14.3 | +0% |  |
| Images, on the disk (MB) | 34.7 | 34.8 | +0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.20 | 1.19 | -1% |  |
| Start, until it says that it is ready (s) | 0.45 (0.43 – 2.70) | 0.43 (0.40 – 0.52) | -4% |  |
| Start, until the first query is answered (s) | 0.59 (0.58 – 2.85) | 0.69 (0.55 – 1.22) | +16% |  |
| Idle: memory of the application (MB) | 39.4 (39.1 – 40.6) | 39.3 (38.8 – 40.1) | -0% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.4 (35.3 – 36.3) | 35.5 (34.9 – 36.0) | +0% |  |
| Idle: memory of the database and the queue (MB) | 61.5 (59.9 – 62.8) | 61.7 (59.1 – 65.1) | +0% |  |
| Idle: processor, application (% of one) | 0.37 (0.35 – 0.39) | 0.38 (0.36 – 0.39) | +2% |  |
| Idle: processor, database and queue (% of one) | 0.21 (0.11 – 0.55) | 0.21 (0.09 – 0.52) | +2% |  |
| Team: highest memory of the application (MB) | 51.2 (50.4 – 53.7) | 52.3 (50.7 – 58.1) | +2% |  |
| Team: highest memory of the database and the queue (MB) | 149.5 (136.6 – 178.6) | 158.4 (140.4 – 187.3) | +6% |  |
| Team: processor, application (% of one) | 4.5 (4.4 – 4.9) | 4.6 (4.4 – 4.8) | +1% |  |
| Team: processor, database and queue (% of one) | 14.8 (13.6 – 16.4) | 14.6 (13.4 – 17.0) | -1% |  |
| Team: a card, median (ms) | 50 (46 – 53) | 51 (45 – 54) | +1% |  |
| Team: a card, 95 of 100 are quicker (ms) | 158 (120 – 186) | 194 (102 – 307) | +23% |  |
| Team: the whole dashboard, median (ms) | 148 (137 – 185) | 165 (141 – 204) | +12% |  |
| Team: a query in the editor, median (ms) | 11 (10 – 13) | 11 (10 – 13) | +7% |  |
| Team: queries on the database with the data, for each that was asked | 1.00 | 1.00 | 0% |  |
| Without pauses: cards and queries (per second) | 63.7 (56.5 – 65.8) | 62.1 (54.2 – 63.9) | -3% |  |
| Without pauses: highest memory of the application (MB) | 60.1 (58.7 – 64.4) | 60.4 (59.2 – 65.5) | +0% |  |
| Without pauses: processor time of the application for each (ms) | 2.61 (2.50 – 2.71) | 2.69 (2.58 – 2.79) | +3% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.01 – 0.02) | 0.01 (0.01 – 0.02) | +5% |  |
| 500,000 rows as CSV: until the end (s) | 0.50 (0.48 – 0.54) | 0.52 (0.49 – 0.54) | +3% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 73.1 (59.9 – 73.4) | 72.7 (69.8 – 75.0) | -0% |  |
| 10 seconds after the work: memory of the application (MB) | 59.7 (58.3 – 62.2) | 60.4 (58.4 – 61.8) | +1% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-26T00:40:20.448Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 62.6 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.6.0` | 39.4 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.1 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.6.1` | 39.7 |

</details>

### This version and the last release, small server

Nothing is worse by more than the noise.

|  | last release, 0.6.0 | Plotgres v0.6.1 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.3 | 14.3 | +0% |  |
| Images, on the disk (MB) | 34.7 | 34.8 | +0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 0.64 | 0.65 | +2% |  |
| Start, until it says that it is ready (s) | 0.57 (0.55 – 0.61) | 0.59 (0.57 – 0.65) | +3% |  |
| Start, until the first query is answered (s) | 0.66 (0.64 – 0.70) | 0.67 (0.65 – 0.74) | +1% |  |
| Idle: memory of the application (MB) | 39.4 (39.2 – 40.4) | 40.5 (39.3 – 40.8) | +3% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.7 (35.2 – 36.4) | 36.7 (35.4 – 36.9) | +3% |  |
| Idle: memory of the database and the queue (MB) | 62.3 (60.4 – 65.3) | 62.4 (60.4 – 65.0) | +0% |  |
| Idle: processor, application (% of one) | 0.25 (0.25 – 0.26) | 0.25 (0.25 – 0.26) | +1% |  |
| Idle: processor, database and queue (% of one) | 0.08 (0.06 – 0.34) | 0.07 (0.05 – 0.35) | -13% |  |
| Team: highest memory of the application (MB) | 48.6 (48.2 – 52.8) | 49.8 (48.2 – 54.7) | +2% |  |
| Team: highest memory of the database and the queue (MB) | 141.0 (138.1 – 157.6) | 138.8 (136.9 – 145.1) | -2% |  |
| Team: processor, application (% of one) | 3.3 (3.2 – 3.6) | 3.3 (3.0 – 3.5) | +1% |  |
| Team: processor, database and queue (% of one) | 8.6 (7.4 – 8.9) | 8.1 (7.8 – 8.8) | -6% |  |
| Team: a card, median (ms) | 25 (24 – 27) | 25 (23 – 27) | -2% |  |
| Team: a card, 95 of 100 are quicker (ms) | 57 (51 – 61) | 58 (53 – 64) | +1% |  |
| Team: the whole dashboard, median (ms) | 90 (87 – 93) | 90 (81 – 92) | +0% |  |
| Team: a query in the editor, median (ms) | 9 (8 – 10) | 9 (7 – 10) | +1% |  |
| Team: queries on the database with the data, for each that was asked | 1.00 | 1.00 | 0% |  |
| Without pauses: cards and queries (per second) | 136.6 (133.0 – 144.6) | 136.4 (132.0 – 149.7) | -0% |  |
| Without pauses: highest memory of the application (MB) | 62.9 (60.8 – 65.2) | 62.7 (61.1 – 63.9) | -0% |  |
| Without pauses: processor time of the application for each (ms) | 1.78 (1.72 – 1.83) | 1.80 (1.63 – 1.86) | +1% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.00 (0.00 – 0.01) | 0.00 (0.00 – 0.01) | -8% |  |
| 500,000 rows as CSV: until the end (s) | 0.48 (0.45 – 0.50) | 0.48 (0.47 – 0.49) | -1% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 77.4 (67.1 – 86.3) | 77.5 (64.0 – 88.7) | +0% |  |
| 10 seconds after the work: memory of the application (MB) | 60.7 (59.0 – 61.6) | 61.0 (60.7 – 61.8) | +0% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on Intel(R) Xeon(R) 6975P-C with 4 processors and 15 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1018-aws, Docker 28.0.4. Started 2026-12-26T00:40:31.467Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.3 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.6.0` | 39.2 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.0 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.6.1` | 40.8 |

</details>

### Plotgres, Metabase and Redash, server for a team

All rounds are complete.

|  | Plotgres v0.6.1 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.3 | 859.2 | 537.1 |
| Images, on the disk (MB) | 34.8 | 1,124.3 | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 359.2 |
| First start, with an empty database (s) | 0.62 | 34.46 | 22.42 |
| Start, until it says that it is ready (s) | 0.54 (0.54 – 0.57) | 24.18 (23.51 – 24.77) | 17.97 (17.76 – 18.74) |
| Start, until the first query is answered (s) | 0.62 (0.60 – 0.65) | 24.69 (23.97 – 25.23) | 19.08 (19.05 – 19.23) |
| Idle: memory of the application (MB) | 39.3 (39.1 – 39.4) | 1,627.1 (1,580.1 – 1,760.6) | 3,168.7 (3,168.7 – 3,171.6) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.2 (35.1 – 35.4) | 1,603.3 (1,556.4 – 1,736.9) | 3,006.6 (3,006.4 – 3,009.9) |
| Idle: memory of the database and the queue (MB) | 66.0 (64.0 – 66.7) | 69.9 (66.3 – 71.1) | 48.3 (48.1 – 51.4) |
| Idle: processor, application (% of one) | 0.29 (0.28 – 0.31) | 1.12 (1.04 – 1.17) | 0.52 (0.49 – 0.57) |
| Idle: processor, database and queue (% of one) | 0.06 (0.05 – 0.09) | 0.12 (0.09 – 0.12) | 0.44 (0.43 – 0.47) |
| Team: highest memory of the application (MB) | 49.9 (49.9 – 53.5) | 1,706.5 (1,649.8 – 1,836.6) | 3,255.5 (3,254.5 – 3,256.2) |
| Team: highest memory of the database and the queue (MB) | 141.6 (139.3 – 142.2) | 120.7 (120.0 – 125.0) | 79.9 (79.5 – 82.3) |
| Team: processor, application (% of one) | 4.2 | 54.4 (49.4 – 56.1) | 137.1 (134.0 – 146.0) |
| Team: processor, database and queue (% of one) | 7.9 (7.8 – 7.9) | 9.6 (9.5 – 9.6) | 33.1 (32.2 – 34.7) |
| Team: a card, median (ms) | 23 (22 – 23) | 57 (56 – 62) | 1,206 (1,199 – 1,239) |
| Team: a card, 95 of 100 are quicker (ms) | 55 (46 – 56) | 123 (107 – 127) | 1,624 (1,454 – 1,751) |
| Team: the whole dashboard, median (ms) | 79 (79 – 80) | 171 (167 – 179) | 2,439 (2,407 – 2,554) |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | 29 (28 – 30) | 1,076 (1,067 – 1,102) |
| Team: queries on the database with the data, for each that was asked | 1.00 | 1.00 | 0.71 (0.67 – 0.74) |
| Without pauses: cards and queries (per second) | 129.3 (129.1 – 129.8) | 78.0 (77.6 – 80.3) | 11.7 (11.3 – 12.3) |
| Without pauses: highest memory of the application (MB) | 62.0 (61.7 – 62.4) | 1,725.0 (1,662.8 – 1,841.5) | 3,256.4 (3,255.2 – 3,258.1) |
| Without pauses: processor time of the application for each (ms) | 2.17 (2.17 – 2.18) | 23.47 (22.43 – 23.88) | 159.84 (159.78 – 168.26) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.01) | 0.03 (0.02 – 0.03) | 14.06 (14.06 – 14.11) |
| 500,000 rows as CSV: until the end (s) | 0.47 (0.47 – 0.48) | 3.92 (3.89 – 3.99) | 14.10 (14.10 – 14.14) |
| 500,000 rows as CSV: highest memory of the application (MB) | 85.0 (81.3 – 85.3) | 1,843.8 (1,715.5 – 1,892.6) | 4,553.3 (4,542.0 – 4,585.1) |
| 10 seconds after the work: memory of the application (MB) | 61.3 (60.6 – 61.5) | 1,836.0 (1,707.1 – 1,891.1) | 3,476.7 (3,467.9 – 3,504.4) |
| Requests that failed | 0 | 0 | 0 |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on Intel(R) Xeon(R) 6975P-C with 4 processors and 15 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1018-aws, Docker 28.0.4. Started 2026-12-26T00:40:35.241Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 66.0 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.6.1` | 39.4 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 69.9 |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | 1580.1 |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 36.0 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 15.4 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 988.7 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 379.8 |
| redash | scheduled-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 519.6 |
| redash | adhoc-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 758.5 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 522.0 |

</details>

### Plotgres, Metabase and Redash, small server

**To know**

- metabase, install: fetch failed; metabase exited, code 137, out of memory
- metabase has no complete round
- redash, round 1, the large result: Error: redash: /api/query_results: status 4
- redash, round 1: server: 2 processes ended for want of memory
- redash, round 1: worker: 6 processes ended for want of memory
- redash, round 2, the large result: Error: redash: /api/query_results: status 4
- redash, round 2: server: 1 processes ended for want of memory
- redash, round 2: worker: 1 processes ended for want of memory
- redash, round 3, the large result: Error: redash: /api/query_results: status 4
- redash, round 3: server: 1 processes ended for want of memory
- redash, round 3: worker: 1 processes ended for want of memory
- redash: 23 requests failed

|  | Plotgres v0.6.1 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.3 | – | 537.1 |
| Images, on the disk (MB) | 34.8 | – | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | – | 359.2 |
| First start, with an empty database (s) | 1.23 | – | 13.49 |
| Start, until it says that it is ready (s) | 0.58 (0.50 – 1.08) | – | 16.12 (12.91 – 16.28) |
| Start, until the first query is answered (s) | 0.84 (0.76 – 1.22) | – | 30.32 (19.27 – 59.58) |
| Idle: memory of the application (MB) | 39.7 (39.0 – 40.0) | – | 1,013.7 (1,010.2 – 1,014.9) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.9 (35.1 – 36.0) | – | 991.4 (990.6 – 992.5) |
| Idle: memory of the database and the queue (MB) | 64.3 (62.9 – 66.3) | – | 39.1 (37.5 – 39.3) |
| Idle: processor, application (% of one) | 0.33 (0.32 – 0.33) | – | 0.48 (0.33 – 0.56) |
| Idle: processor, database and queue (% of one) | 0.07 (0.07 – 0.13) | – | 0.42 (0.39 – 0.45) |
| Team: highest memory of the application (MB) | 53.1 (50.9 – 53.5) | – | 1,041.1 (1,038.8 – 1,067.2) |
| Team: highest memory of the database and the queue (MB) | 169.9 (144.1 – 171.4) | – | 46.2 (45.0 – 47.5) |
| Team: processor, application (% of one) | 3.7 (3.4 – 4.0) | – | 36.0 (31.9 – 41.3) |
| Team: processor, database and queue (% of one) | 10.0 (9.7 – 10.8) | – | 15.2 (13.4 – 16.1) |
| Team: a card, median (ms) | 43 (38 – 45) | – | 41,677 (18,546 – 77,043) |
| Team: a card, 95 of 100 are quicker (ms) | 105 (92 – 158) | – | 48,148 (31,631 – 82,983) |
| Team: the whole dashboard, median (ms) | 152 (126 – 161) | – | 45,713 (29,820 – 61,605) |
| Team: a query in the editor, median (ms) | 11 (10 – 11) | – | 24,817 |
| Team: queries on the database with the data, for each that was asked | 1.00 | – | 0.39 (0.34 – 0.41) |
| Without pauses: cards and queries (per second) | 90.4 (88.4 – 97.3) | – | 0.6 (0.3 – 0.9) |
| Without pauses: highest memory of the application (MB) | 61.7 (61.5 – 63.1) | – | 1,060.0 (1,056.7 – 1,061.9) |
| Without pauses: processor time of the application for each (ms) | 1.96 (1.92 – 2.09) | – | 663.17 (414.87 – 1,210.65) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.02) | – | – |
| 500,000 rows as CSV: until the end (s) | 0.46 (0.45 – 0.48) | – | – |
| 500,000 rows as CSV: highest memory of the application (MB) | 67.7 (66.8 – 69.0) | – | – |
| 10 seconds after the work: memory of the application (MB) | 61.0 (60.8 – 61.2) | – | 1,015.5 (1,006.0 – 1,019.4) |
| Requests that failed | 0 | – | 1 (1 – 21) |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-26T00:40:27.668Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 64.3 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.6.1` | 39.7 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | – |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | – |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 31.9 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 7.3 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 259.3 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 244.6 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 509.8 |

</details>

### All runs

Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.

**Server for a team**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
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
