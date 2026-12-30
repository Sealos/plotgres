// Looks at what changes without us: the versions of PostgreSQL, and the websites that our documents link to. The workflow
// "Look outside" runs it once a week and keeps an issue open for each, see scripts/keep-issue.sh.
//
// usage: node scripts/checks/outside.mjs postgresql|links [EARLIER]
//
// EARLIER is a file with what it printed the last time. A link that is there stays on the list until it answers well.
// Prints a list in Markdown, or nothing if all is well. Fails if it cannot tell.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { versions } from "./plan.mjs";

const root = fileURLToPath(new URL("../../", import.meta.url));

/** Versions that Plotgres supports on purpose although the PostgreSQL project does not any more. */
const kept = [14];
/** How long before its end a version is on the list, in days. */
const notice = 60;

/** What to do about the versions of PostgreSQL. known is https://www.postgresql.org/versions.json, and ours are in plan.mjs. */
export function lookAtVersions(known, ours, today, keptOnes = kept) {
  const majors = known
    .filter(({ major }) => /^\d+$/.test(major))
    .map((version) => ({ ...version, major: Number(version.major) }));
  if (majors.length === 0) throw new Error("The list of versions has another form now.");
  const text = [];
  for (const { major, firstRelDate } of majors) {
    if (major > Math.max(...ours)) {
      text.push(
        `- **PostgreSQL ${major}** came out on ${firstRelDate}, and nothing tests it. Add it to \`versions\` in \`scripts/checks/plan.mjs\` and to \`compose.test.yaml\`, and see what fails.`,
      );
    }
  }
  for (const { major, eolDate } of majors) {
    if (!ours.includes(major) || keptOnes.includes(major)) continue;
    const days = Math.ceil((Date.parse(eolDate) - today) / 86_400_000);
    if (Number.isNaN(days)) throw new Error(`The list does not say when PostgreSQL ${major} ends.`);
    if (days <= notice) {
      text.push(
        `- **PostgreSQL ${major}** ${days <= 0 ? "ended" : "ends"} on ${eolDate}, and gets no fixes after that. End its support in Plotgres, or add it to \`kept\` in \`scripts/checks/outside.mjs\`.`,
      );
    }
  }
  return text;
}

/** The addresses that a text links to, without those that are examples. Code has made-up ones, so it does not count. */
export function linksIn(text) {
  const prose = text.replace(/^( *)(```+|~~~+)[\s\S]*?^\1\2/gm, "").replace(/`[^`\n]*`/g, "");
  const found = [
    ...prose.matchAll(/\]\((https?:\/\/(?:[^\s()]|\([^\s()]*\))+)/g),
    ...prose.matchAll(/<(https?:\/\/[^\s<>]+)>/g),
    ...prose.matchAll(/href="(https?:\/\/[^"{}$]+)"/g),
  ].map(([, url]) => url.replace(/#.*$/, ""));
  return [...new Set(found)].filter((url) => {
    const { hostname } = new URL(url);
    return !/(^|\.)(example\.(com|org|net)|localhost|local)$|^[\d.]+$/.test(hostname);
  });
}

/** Whether a link is broken. Many sites refuse programs or are away for a moment, which says nothing about a reader. */
export function judgeAnswer({ status, code }) {
  if (status === 404 || status === 410) return `answers ${status}`;
  if (code === "ENOTFOUND") return "has no address any more";
  if (/^(CERT_|ERR_TLS_CERT|DEPTH_ZERO)/.test(code ?? "")) return "has a wrong certificate";
  return undefined;
}

async function ask(url) {
  try {
    const response = await fetch(url, {
      headers: { "user-agent": "Mozilla/5.0 (compatible; link check)", accept: "text/html,*/*" },
      signal: AbortSignal.timeout(30_000),
    });
    await response.body?.cancel();
    return { status: response.status };
  } catch (error) {
    return { code: error.cause?.code ?? error.name };
  }
}

const pause = (seconds) =>
  new Promise((resolve) => {
    setTimeout(resolve, seconds * 1000);
  });

/** A website that is there if the network is. */
const reference = "https://www.postgresql.org/";

/** Asks for each address, one after the other for each host. A link is only broken if it is three times in a row. */
async function lookAtLinks(places, earlier) {
  const hosts = Map.groupBy(places.keys(), (url) => new URL(url).host);
  const text = [];
  let unclear = 0;
  let unreachable = 0;
  const listed = new Map(
    earlier
      .split(/\r?\n/)
      .filter((line) => line.startsWith("- http"))
      .map((line) => [line.split(" ")[1], line]),
  );
  const isUnclear = (url, why) => {
    unclear++;
    console.error(`unclear: ${url} ${why}`);
    if (listed.has(url)) text.push(listed.get(url));
  };
  await Promise.all(
    [...hosts.values()].map(async (urls) => {
      let silent = 0;
      for (const [i, url] of urls.entries()) {
        let answer;
        let problem;
        for (const wait of [0, 5, 20]) {
          await pause(wait);
          answer = await ask(url);
          problem = judgeAnswer(answer);
          if (problem === undefined) break;
          // Without a network here, no website has an address.
          if (answer.code === "ENOTFOUND" && (await ask(reference)).status === undefined)
            throw new Error("The network is away, so nobody knows which links are broken.");
        }
        silent = answer.status === undefined && problem === undefined ? silent + 1 : 0;
        if (answer.status === undefined) unreachable++;
        if (answer.status === 429 || silent === 3) {
          // The other links would only take time.
          for (const left of urls.slice(i))
            isUnclear(left, "is not asked, because the website wants no more questions or is away");
          return;
        }
        if (problem !== undefined) {
          text.push(
            `- ${url} ${problem}: ${places
              .get(url)
              .map((file) => `\`${file}\``)
              .join(", ")}`,
          );
        } else if (!(answer.status < 400)) {
          isUnclear(url, answer.status ?? answer.code);
        }
        await pause(0.5);
      }
    }),
  );
  console.error(`${places.size} links, ${text.length} broken, ${unclear} unclear`);
  // Without a network, every link looks broken.
  if (unreachable > places.size / 2) throw new Error("Most websites cannot be reached, so the problem is here.");
  return text.sort();
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const what = process.argv[2];
  let text;
  if (what === "postgresql") {
    const response = await fetch("https://www.postgresql.org/versions.json", { signal: AbortSignal.timeout(30_000) });
    if (!response.ok) throw new Error(`postgresql.org answers ${response.status}`);
    text = lookAtVersions(await response.json(), versions, Date.now());
  } else if (what === "links") {
    // The changelog is about the past, and nobody corrects it.
    const files = execFileSync(
      "git",
      ["ls-files", "-z", "*.md", "website/src", ":!CHANGELOG.md", ":!charts/*/templates"],
      { cwd: root, encoding: "utf8" },
    )
      .split("\0")
      .filter((file) => /\.(md|mdx|astro|ts)$/.test(file));
    const places = new Map();
    for (const file of files) {
      for (const url of linksIn(readFileSync(root + file, "utf8"))) places.set(url, [...(places.get(url) ?? []), file]);
    }
    const earlier = process.argv[3];
    text = await lookAtLinks(places, earlier ? readFileSync(earlier, "utf8") : "");
  } else {
    throw new Error("usage: node scripts/checks/outside.mjs postgresql|links");
  }
  if (text.length > 0) console.log(text.join("\n"));
}
