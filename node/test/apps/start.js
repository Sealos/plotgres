// For scripts/test-node-systems.sh: starts Plotgres, asks it something, ends it, and says how it ran. With WAIT, it goes on.
import { plotgres } from "@plotgres/core";

const entries = [];
const analytics = plotgres({ log: (entry) => entries.push(entry) });
try {
  await analytics.ready();
} catch (error) {
  console.log(`error ${error.message}`);
  process.exit(1);
}
const { status } = await analytics.fetch(new Request(`${process.env.PLOTGRES_PUBLIC_URL}/`), {
  clientAddress: "127.0.0.1",
});
const ways = entries.filter((entry) => entry.runs_as !== undefined);
console.log(ways.map(({ runs_as: runsAs, reason, pid }) => `${runsAs} ${status} ${reason ?? pid}`).join("\n"));
if (process.env.WAIT === undefined) {
  await analytics.close();
}
