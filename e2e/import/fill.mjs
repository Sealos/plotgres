// Waits for both products, fills them with examples and prints the keys for scripts/import-examples.sh.
// usage: node fill.mjs METABASE-ADDRESS REDASH-ADDRESS
import { fillMetabase } from "./metabase.mjs";
import { fillRedash } from "./redash.mjs";

const [metabase, redash] = process.argv.slice(2);
const shop = { host: "shop", port: 5432 };

/** Both take a while to start, and Metabase says that it is alive before it is ready. */
async function ready(address, isReady) {
    for (let i = 0; i < 300; i++) {
        const text = await fetch(address, { signal: AbortSignal.timeout(2000) }).then((response) => response.text()).catch(() => "");
        if (isReady(text)) return;
        await new Promise((resolve) => setTimeout(resolve, 1000));
    }
    throw new Error(`${address} does not answer.`);
}

await Promise.all([ready(`${metabase}/api/health`, (text) => text.includes('"ok"')), ready(`${redash}/ping`, (text) => text.startsWith("PONG"))]);
const [first, second] = await Promise.all([fillMetabase(metabase, shop), fillRedash(redash, shop)]);
console.log(`METABASE_KEY=${first.key}\nREDASH_KEY=${second.key}`);
