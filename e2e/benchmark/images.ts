// Every image of the benchmark, with the hash of its index, so that each run uses the same. Updating one is a commit of
// its own, and starts a new series of numbers: see docs/benchmarks.md.
export const images = {
  postgres: "postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5",
  redis: "redis:7-alpine@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe",
  metabase: "metabase/metabase:v0.66.3@sha256:cc45c3508f7d15b4cddcb5e23350d696ab58241a43fcecd9f19beb32465fcb2a",
  redash: "redash/redash:26.9.0@sha256:fced015dbdb8bf171cbffe73e7841c9331c088b0fbf9542427cf4e72daa7f3c3",
  /**
   * The database with the data. Not the same image as above: the kernel counts a file that two containers use only for
   * the first of them, and that would be this one.
   */
  data: "postgres:18@sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579",
  /** Reads the counters of the kernel, see groups.ts. No product needs it. */
  node: "node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f",
};
