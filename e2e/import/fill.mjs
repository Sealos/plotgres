// Waits for one of the products, fills it with examples, and runs a command that finds the key in its environment.
// usage: node fill.mjs metabase|redash ADDRESS NAME-OF-THE-KEY COMMAND...
import { spawnSync } from "node:child_process";
import { fillMetabase } from "./metabase.mjs";
import { fillRedash } from "./redash.mjs";

const [product, address, name, command, ...rest] = process.argv.slice(2);
const shop = { host: "shop", port: 5432 };

/** Both take a while to start, and Metabase says that it is alive before it is ready. */
async function ready(address, isReady) {
    for (let i = 0; i < 900; i++) {
        const text = await fetch(address, { signal: AbortSignal.timeout(2000) }).then((response) => response.text()).catch(() => "");
        if (isReady(text)) return;
        await new Promise((resolve) => setTimeout(resolve, 1000));
    }
    throw new Error(`${address} does not answer.`);
}

const isMetabase = product === "metabase";
await (isMetabase ? ready(`${address}/api/health`, (text) => text.includes('"ok"')) : ready(`${address}/ping`, (text) => text.startsWith("PONG")));
const { key } = await (isMetabase ? fillMetabase : fillRedash)(address, shop);
const { status, error } = spawnSync(command, rest, { stdio: "inherit", env: { ...process.env, [name]: key } });
if (error) throw error;
process.exitCode = status ?? 1;
