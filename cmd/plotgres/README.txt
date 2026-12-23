Plotgres: simply PostgreSQL analytics

"plotgres" is the whole server, with its web app. It needs a PostgreSQL database,
version 14 or later, where it keeps its own data. It reads its settings from
environment variables and stores nothing on this machine.

How to install, update and remove it, with a service for systemd:
https://sealos.github.io/plotgres/installation/#without-docker

"plotgres version" prints its version. The licence of Plotgres is in
the file LICENSE, and those of the software in it are in THIRD-PARTY-LICENSES.txt.
