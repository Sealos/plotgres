// Stands between two Plotgres and their databases, and counts how often each one asks and waits for an answer.
// It runs in a container without packages. LISTEN is "port:host:port,...", and the first part names what is counted.
//
// GET / on port 9999 returns the counts, POST /reset clears them, POST /slow adds 5 ms to each round trip, and POST /fast ends that.
import { createServer as createWebServer } from "node:http";
import { connect, createServer } from "node:net";

const counts = new Map<string, number>();
/** Milliseconds that a round trip takes longer while it is slow. */
const delay = 5;
let isSlow = false;

for (const [port = "", host = "", target = ""] of (process.env.LISTEN ?? "")
  .split(",")
  .map((entry) => entry.split(":"))) {
  createServer((client) => {
    const server = connect(Number(target), host);
    /** Whether the server spoke last. Everything that is sent until it answers is one round trip. */
    let isAnswered = true;
    client.on("data", (data) => {
      const begins = isAnswered;
      isAnswered = false;
      if (begins) {
        counts.set(port, (counts.get(port) ?? 0) + 1);
      }
      if (isSlow) {
        setTimeout(() => {
          server.write(data);
        }, delay);
      } else {
        server.write(data);
      }
    });
    server.on("data", (data) => {
      isAnswered = true;
      client.write(data);
    });
    for (const [one, other] of [
      [client, server],
      [server, client],
    ] as const) {
      one.on("error", () => {
        other.destroy();
      });
      one.on("close", () => {
        other.destroy();
      });
      one.setNoDelay(true);
    }
  }).listen(Number(port));
}

createWebServer((request, response) => {
  const action = request.url;
  if (action === "/reset") {
    counts.clear();
  } else if (action === "/slow" || action === "/fast") {
    isSlow = action === "/slow";
  }
  response.end(JSON.stringify(Object.fromEntries(counts)));
}).listen(9999);
