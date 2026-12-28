# Results of the benchmarks

A workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).

<!-- results -->
### This version and the last release, server for a team

Nothing is worse by more than the noise.

|  | last release, 0.7.0 | Plotgres master df68a50 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 14.4 | +0% |  |
| Images, on the disk (MB) | 35.0 | 35.0 | 0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 1.40 | 1.07 | -24% |  |
| Start, until it says that it is ready (s) | 0.73 (0.54 – 1.06) | 0.71 (0.45 – 2.07) | -3% |  |
| Start, until the first query is answered (s) | 0.92 (0.67 – 1.28) | 0.90 (0.59 – 2.53) | -2% |  |
| Idle: memory of the application (MB) | 39.9 (39.0 – 40.4) | 39.6 (39.3 – 40.9) | -1% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.6 (35.0 – 36.4) | 35.5 (34.9 – 36.5) | -0% |  |
| Idle: memory of the database and the queue (MB) | 62.7 (60.6 – 63.6) | 62.5 (59.5 – 67.4) | -0% |  |
| Idle: processor, application (% of one) | 0.36 (0.35 – 0.37) | 0.36 (0.34 – 0.37) | +1% |  |
| Idle: processor, database and queue (% of one) | 0.22 (0.08 – 0.48) | 0.25 (0.11 – 0.54) | +14% |  |
| Team: highest memory of the application (MB) | 54.6 (50.5 – 57.8) | 52.1 (50.4 – 54.6) | -5% |  |
| Team: highest memory of the database and the queue (MB) | 147.2 (141.1 – 170.2) | 162.6 (142.9 – 171.5) | +10% |  |
| Team: processor, application (% of one) | 4.3 (4.0 – 4.4) | 4.3 (4.1 – 4.5) | +1% |  |
| Team: processor, database and queue (% of one) | 13.2 (12.9 – 15.4) | 13.4 (12.6 – 16.2) | +2% |  |
| Team: a card, median (ms) | 46 (41 – 48) | 46 (42 – 50) | -0% |  |
| Team: a card, 95 of 100 are quicker (ms) | 116 (98 – 159) | 133 (102 – 169) | +15% |  |
| Team: the whole dashboard, median (ms) | 155 (131 – 174) | 151 (138 – 169) | -3% |  |
| Team: a query in the editor, median (ms) | 10 (10 – 12) | 10 (9 – 13) | -1% |  |
| Team: queries on the database with the data, for each that was asked | 0.95 (0.93 – 0.96) | 0.96 (0.93 – 0.98) | +1% |  |
| Without pauses: cards and queries (per second) | 101.4 (96.9 – 105.7) | 101.8 (91.0 – 112.7) | +0% |  |
| Without pauses: highest memory of the application (MB) | 63.7 (62.4 – 66.3) | 63.0 (61.5 – 65.4) | -1% |  |
| Without pauses: processor time of the application for each (ms) | 1.98 (1.91 – 2.23) | 2.03 (1.88 – 2.24) | +3% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.01 – 0.02) | 0.02 (0.01 – 0.03) | +78% |  |
| 500,000 rows as CSV: until the end (s) | 0.46 (0.44 – 0.49) | 0.47 (0.45 – 0.49) | +4% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 69.3 (64.7 – 79.3) | 74.9 (64.8 – 76.9) | +8% |  |
| 10 seconds after the work: memory of the application (MB) | 61.8 (60.8 – 63.7) | 61.7 (60.5 – 63.5) | -0% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on AMD EPYC 9V74 80-Core Processor with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-28T11:14:08.005Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 63.6 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 40.0 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 67.4 |
| plotgres | plotgres | application | `plotgres:dev` | 40.4 |

</details>

### This version and the last release, small server

**Worse by more than the noise**

- 500,000 rows as CSV: highest memory of the application: 68.4 before, 79.0 MB now

|  | last release, 0.7.0 | Plotgres master df68a50 | Change |  |
| --- | ---: | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 14.4 | +0% |  |
| Images, on the disk (MB) | 35.0 | 35.0 | 0% |  |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 0% |  |
| First start, with an empty database (s) | 0.62 | 0.61 | -1% |  |
| Start, until it says that it is ready (s) | 0.63 (0.44 – 0.65) | 0.61 (0.41 – 0.64) | -3% |  |
| Start, until the first query is answered (s) | 0.72 (0.53 – 0.73) | 0.70 (0.50 – 0.73) | -2% |  |
| Idle: memory of the application (MB) | 40.6 (40.6 – 41.5) | 40.0 (39.4 – 43.7) | -2% |  |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.8 (36.4 – 37.3) | 35.9 (35.4 – 39.6) | -2% |  |
| Idle: memory of the database and the queue (MB) | 62.3 (60.7 – 68.3) | 62.4 (59.3 – 68.6) | +0% |  |
| Idle: processor, application (% of one) | 0.25 | 0.26 (0.25 – 0.26) | +1% |  |
| Idle: processor, database and queue (% of one) | 0.16 (0.06 – 0.32) | 0.16 (0.06 – 0.33) | -2% |  |
| Team: highest memory of the application (MB) | 48.9 (48.1 – 54.8) | 52.1 (48.6 – 53.5) | +6% |  |
| Team: highest memory of the database and the queue (MB) | 142.9 (141.0 – 163.1) | 144.3 (139.4 – 154.9) | +1% |  |
| Team: processor, application (% of one) | 3.3 (3.0 – 3.4) | 3.3 (3.1 – 3.3) | -0% |  |
| Team: processor, database and queue (% of one) | 8.4 (7.5 – 8.7) | 8.4 (7.5 – 8.6) | -0% |  |
| Team: a card, median (ms) | 24 (23 – 25) | 24 (23 – 25) | -2% |  |
| Team: a card, 95 of 100 are quicker (ms) | 55 (54 – 58) | 53 (51 – 59) | -3% |  |
| Team: the whole dashboard, median (ms) | 89 (87 – 91) | 86 (85 – 90) | -3% |  |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | 9 (9 – 10) | -1% |  |
| Team: queries on the database with the data, for each that was asked | 0.98 (0.96 – 1.00) | 0.97 (0.96 – 0.99) | -1% |  |
| Without pauses: cards and queries (per second) | 152.5 (148.7 – 160.3) | 153.7 (148.7 – 156.3) | +1% |  |
| Without pauses: highest memory of the application (MB) | 65.0 (62.6 – 66.2) | 64.7 (63.4 – 70.0) | -0% |  |
| Without pauses: processor time of the application for each (ms) | 1.59 (1.52 – 1.63) | 1.57 (1.55 – 1.63) | -2% |  |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.01) | 0.01 | -6% |  |
| 500,000 rows as CSV: until the end (s) | 0.48 (0.48 – 0.49) | 0.48 (0.48 – 0.50) | -1% |  |
| 500,000 rows as CSV: highest memory of the application (MB) | 68.4 (63.9 – 87.2) | 79.0 (66.0 – 86.7) | +15% | **worse** |
| 10 seconds after the work: memory of the application (MB) | 61.6 (60.5 – 62.8) | 61.2 (60.2 – 61.9) | -1% |  |
| Requests that failed | 0 | 0 | 0% |  |

Median of 7 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on Intel(R) Xeon(R) 6975P-C with 4 processors and 15 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1018-aws, Docker 28.0.4. Started 2026-12-28T11:14:04.879Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| before | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 68.3 |
| before | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 40.6 |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 68.6 |
| plotgres | plotgres | application | `plotgres:dev` | 43.7 |

</details>

### Plotgres, Metabase and Redash, server for a team

All rounds are complete.

|  | Plotgres v0.7.0 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | 859.2 | 537.1 |
| Images, on the disk (MB) | 35.0 | 1,124.3 | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | 319.0 | 359.2 |
| First start, with an empty database (s) | 0.58 | 32.48 | 20.27 |
| Start, until it says that it is ready (s) | 0.58 (0.43 – 0.61) | 23.06 (22.68 – 23.10) | 17.12 (17.07 – 17.62) |
| Start, until the first query is answered (s) | 0.65 (0.49 – 0.69) | 23.51 (23.16 – 23.54) | 18.34 (17.41 – 18.86) |
| Idle: memory of the application (MB) | 40.4 (39.7 – 40.6) | 1,789.9 (1,659.6 – 1,888.8) | 3,171.9 (3,169.6 – 3,171.9) |
| Idle: memory in use by the processes of the application, with their files (MB) | 36.1 (35.4 – 36.3) | 1,766.2 (1,635.8 – 1,865.0) | 3,009.5 (3,006.5 – 3,009.6) |
| Idle: memory of the database and the queue (MB) | 66.2 (64.0 – 67.7) | 69.4 (67.0 – 70.5) | 49.9 (48.4 – 51.5) |
| Idle: processor, application (% of one) | 0.28 (0.27 – 0.29) | 0.85 (0.76 – 0.86) | 0.49 (0.41 – 0.52) |
| Idle: processor, database and queue (% of one) | 0.06 (0.05 – 0.09) | 0.05 (0.05 – 0.12) | 0.40 (0.36 – 0.43) |
| Team: highest memory of the application (MB) | 54.2 (51.0 – 54.3) | 1,863.5 (1,728.3 – 1,959.1) | 3,256.3 (3,256.1 – 3,256.3) |
| Team: highest memory of the database and the queue (MB) | 143.9 (138.7 – 146.5) | 120.9 (119.6 – 124.2) | 80.8 (80.2 – 82.8) |
| Team: processor, application (% of one) | 3.9 (3.8 – 3.9) | 49.8 (46.7 – 49.9) | 132.0 (129.2 – 133.4) |
| Team: processor, database and queue (% of one) | 7.3 (6.9 – 7.6) | 9.0 (8.9 – 9.3) | 31.7 (31.5 – 32.6) |
| Team: a card, median (ms) | 21 (20 – 21) | 54 (52 – 55) | 1,184 (1,176 – 1,219) |
| Team: a card, 95 of 100 are quicker (ms) | 46 (44 – 51) | 111 (103 – 123) | 1,455 (1,394 – 1,618) |
| Team: the whole dashboard, median (ms) | 76 (75 – 77) | 161 (152 – 164) | 2,419 (2,398 – 2,506) |
| Team: a query in the editor, median (ms) | 8 (8 – 9) | 27 (25 – 28) | 1,062 (1,052 – 1,064) |
| Team: queries on the database with the data, for each that was asked | 0.98 (0.95 – 0.99) | 1.00 | 0.73 (0.70 – 0.81) |
| Without pauses: cards and queries (per second) | 232.3 (218.0 – 233.6) | 82.6 (81.8 – 83.0) | 13.2 (12.2 – 13.6) |
| Without pauses: highest memory of the application (MB) | 67.9 (67.7 – 69.7) | 1,876.9 (1,736.7 – 1,965.1) | 3,257.6 (3,256.3 – 3,259.1) |
| Without pauses: processor time of the application for each (ms) | 1.68 (1.67 – 1.74) | 22.00 (21.85 – 22.22) | 141.75 (134.13 – 153.92) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 (0.00 – 0.02) | 0.03 (0.03 – 0.04) | 14.02 (13.95 – 14.10) |
| 500,000 rows as CSV: until the end (s) | 0.47 (0.45 – 0.48) | 3.86 (3.85 – 3.87) | 14.06 (13.99 – 14.13) |
| 500,000 rows as CSV: highest memory of the application (MB) | 90.0 (69.8 – 91.9) | 1,871.1 (1,739.0 – 1,971.0) | 4,571.0 (4,534.3 – 4,667.0) |
| 10 seconds after the work: memory of the application (MB) | 63.5 (62.2 – 64.6) | 1,865.8 (1,732.8 – 1,960.7) | 3,511.6 (3,480.0 – 3,574.1) |
| Requests that failed | 0 | 0 | 0 |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 2 processors for the application, 5 GB for all its containers, on Intel(R) Xeon(R) 6975P-C with 4 processors and 15 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1018-aws, Docker 28.0.4. Started 2026-12-26T20:37:14.392Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 67.7 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 39.7 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 69.4 |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | 1888.8 |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 35.8 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 15.7 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 988.7 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 379.8 |
| redash | scheduled-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 520.0 |
| redash | adhoc-worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 758.9 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 522.2 |

</details>

### Plotgres, Metabase and Redash, small server

**To know**

- metabase, install: fetch failed; metabase exited, code 137, out of memory; database: 1 processes ended for want of memory
- metabase has no complete round
- redash, round 1, the large result: Error: redash: /api/query_results: status 4
- redash, round 1: worker: 1 processes ended for want of memory
- redash, round 2, the large result: Error: redash: /api/query_results: status 4
- redash, round 2: server: 2 processes ended for want of memory
- redash, round 2: worker: 13 processes ended for want of memory
- redash, round 3, the large result: Error: redash: /api/query_results: status 4
- redash, round 3: server: 1 processes ended for want of memory
- redash, round 3: worker: 1 processes ended for want of memory
- redash: 23 requests failed

|  | Plotgres v0.7.0 | Metabase v0.66.3 | Redash 26.9.0 |
| --- | ---: | ---: | ---: |
| Images, compressed (MB) | 14.4 | – | 537.1 |
| Images, on the disk (MB) | 35.0 | – | 1,700.9 |
| Images of the database and the queue, on the disk (MB) | 319.0 | – | 359.2 |
| First start, with an empty database (s) | 0.80 | – | 11.85 |
| Start, until it says that it is ready (s) | 0.48 (0.45 – 0.53) | – | 9.82 (9.39 – 9.84) |
| Start, until the first query is answered (s) | 0.57 (0.54 – 0.63) | – | 19.02 (18.99 – 58.03) |
| Idle: memory of the application (MB) | 39.0 (38.8 – 40.3) | – | 1,008.7 (1,005.9 – 1,023.2) |
| Idle: memory in use by the processes of the application, with their files (MB) | 35.1 (34.9 – 36.3) | – | 992.5 (992.0 – 992.8) |
| Idle: memory of the database and the queue (MB) | 65.0 (64.0 – 66.3) | – | 39.8 (39.2 – 41.8) |
| Idle: processor, application (% of one) | 0.28 (0.26 – 0.28) | – | 0.37 (0.28 – 0.38) |
| Idle: processor, database and queue (% of one) | 0.07 (0.05 – 0.09) | – | 0.39 (0.37 – 0.41) |
| Team: highest memory of the application (MB) | 48.8 (48.5 – 51.7) | – | 1,039.6 (1,038.3 – 1,039.9) |
| Team: highest memory of the database and the queue (MB) | 144.8 (143.9 – 144.9) | – | 46.9 (46.5 – 47.7) |
| Team: processor, application (% of one) | 3.1 (3.0 – 3.2) | – | 35.7 (25.6 – 35.8) |
| Team: processor, database and queue (% of one) | 7.5 (7.3 – 8.3) | – | 12.9 (10.5 – 13.0) |
| Team: a card, median (ms) | 29 (28 – 30) | – | 26,519 (23,360 – 111,310) |
| Team: a card, 95 of 100 are quicker (ms) | 61 (60 – 66) | – | 30,870 (27,757 – 120,512) |
| Team: the whole dashboard, median (ms) | 99 (97 – 103) | – | 42,498 (40,716 – 127,338) |
| Team: a query in the editor, median (ms) | 9 (9 – 10) | – | – |
| Team: queries on the database with the data, for each that was asked | 0.97 (0.97 – 0.99) | – | 0.43 (0.39 – 0.47) |
| Without pauses: cards and queries (per second) | 172.1 (163.7 – 172.7) | – | 1.1 (0.3 – 1.1) |
| Without pauses: highest memory of the application (MB) | 65.9 (65.5 – 67.2) | – | 1,058.3 (1,036.4 – 1,059.7) |
| Without pauses: processor time of the application for each (ms) | 1.40 (1.40 – 1.47) | – | 327.82 (259.61 – 868.70) |
| 500,000 rows as CSV: until the first byte (s) | 0.01 | – | – |
| 500,000 rows as CSV: until the end (s) | 0.43 (0.38 – 0.44) | – | – |
| 500,000 rows as CSV: highest memory of the application (MB) | 70.8 (69.9 – 79.9) | – | – |
| 10 seconds after the work: memory of the application (MB) | 63.0 (62.5 – 63.2) | – | 1,007.0 (1,006.4 – 1,017.9) |
| Requests that failed | 0 | – | 1 (0 – 22) |

Median of 3 rounds, with the lowest and the highest. MB are 1,000,000 bytes. 1 processor and 1 GB for all containers together, on Intel(R) Xeon(R) 6973P-C with 4 processors and 16 GB, Ubuntu 24.04.5 LTS, Linux 7.0.0-1020-azure, Docker 28.0.4. Started 2026-12-26T20:37:02.976Z, checksum of the data 718097401471.

<details><summary>Containers, and their memory when idle</summary>

| Product | Container | Kind | Image | MB |
| --- | --- | --- | --- | ---: |
| plotgres | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 65.0 |
| plotgres | plotgres | application | `ghcr.io/sealos/plotgres:0.7.0` | 40.3 |
| metabase | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | – |
| metabase | metabase | application | `metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a` | – |
| redash | database | database | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` | 31.8 |
| redash | queue | queue | `redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe` | 7.4 |
| redash | server | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 258.2 |
| redash | scheduler | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 243.3 |
| redash | worker | application | `redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3` | 507.2 |

</details>

### All runs

Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.

**Server for a team**

| Date | Plotgres | Processor | Image, on the disk (MB) | Start (s) | Idle, in use by processes (MB) | Team, highest (MB) | Without pauses, highest (MB) | Team, a card (ms) | Without pauses (per second) |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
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
