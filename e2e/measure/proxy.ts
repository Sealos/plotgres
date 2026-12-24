// Stands between two Plotgres and their databases, and counts how often each one asks and waits for an answer.
// It runs in a container without packages. LISTEN is "port:host:port,...", and the first part names what is counted.
//
// GET / on port 9999 returns the counts, POST /reset clears them, and POST /delay/5 adds 5 ms to each round trip, up to a second.
import { createServer as createWebServer } from "node:http";
import { connect, createServer } from "node:net";

const counts = new Map<string, number>();
let delay = 0;

for (const [port = "", host = "", target = ""] of (process.env.LISTEN ?? "").split(",").map((entry) => entry.split(":"))) {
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
      if (delay === 0) {
        server.write(data);
      } else {
        setTimeout(() => { server.write(data); }, delay);
      }
    });
    server.on("data", (data) => {
      isAnswered = true;
      client.write(data);
    });
    for (const [one, other] of [[client, server], [server, client]] as const) {
      one.on("error", () => { other.destroy(); });
      one.on("close", () => { other.destroy(); });
      one.setNoDelay(true);
    }
  }).listen(Number(port));
}

createWebServer((request, response) => {
  const [, action, value] = (request.url ?? "").split("/");
  if (action === "reset") {
    counts.clear();
  } else if (action === "delay") {
    delay = Math.min(Math.max(Number(value) || 0, 0), 1000);
  }
  response.end(JSON.stringify(Object.fromEntries(counts)));
}).listen(9999);
