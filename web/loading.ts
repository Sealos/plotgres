// Which files the web app is made of, and how much of it each page loads at first. See docs/adr/0063-files-of-the-web-app.md.
import { statSync } from "node:fs";
import { join } from "node:path";

import type { Plugin, Rolldown } from "vite";

const root = import.meta.dirname;
const app = join(root, "index.html");
const visitors = join(root, "shared.html");
const routes = join(root, "src/routes.tsx");

/** The pages that share so much that it comes in files of their own. */
const large = {
  dashboard: join(root, "src/dashboards/DashboardPage.tsx"),
  question: join(root, "src/questions/QuestionPage.tsx"),
  visitors,
};
/** What a page has if it shows results. The others need little of what the large pages share. */
const results = join(root, "src/charts/Chart.tsx");

type Graph = Pick<Rolldown.PluginContext, "getModuleInfo">;

/** Remembers what is loaded with a page, which does not change while its files are put together. */
function createReach() {
  const known = new Map<string, ReadonlySet<string>>();
  return (graph: Graph, page: string) => {
    let reached = known.get(page);
    if (reached === undefined) {
      const found = new Set([page]);
      for (const id of found) {
        const { importedIds = [], dynamicallyImportedIds = [] } = graph.getModuleInfo(id) ?? {};
        // Also what the page of public links loads later, because nothing of the signed-in app may be in a file with it.
        for (const next of page === visitors ? [...importedIds, ...dynamicallyImportedIds] : importedIds) {
          found.add(next);
        }
      }
      reached = found;
      known.set(page, reached);
    }
    return reached;
  };
}

/**
 * Joins small modules that the same pages need. Without this, each module that two pages share in another combination is a
 * file of its own, and a browser without HTTP/2 asks for only six at once.
 *
 * What a module imports is needed wherever the module is, so these files never import each other in a circle.
 */
export function joinedFiles(): Rolldown.OutputOptions {
  const reach = createReach();
  const name = (id: string, graph: Graph): string | null => {
    if (id === app || id === join(root, "src/main.tsx")) {
      return null; // The entry itself.
    }
    const pages = [...(graph.getModuleInfo(routes)?.dynamicallyImportedIds ?? []), visitors];
    const users = pages.filter((page) => reach(graph, page).has(id));
    const first = users.includes(visitors) ? "base" : "app";
    // What most pages need comes with the first one, and then no other has to load it.
    if (reach(graph, app).has(id) || users.length > pages.length / 2) {
      return first;
    }
    const sharing = Object.entries(large).filter(([, page]) => users.includes(page)).map(([part]) => part);
    if (sharing.length < 2) {
      return null;
    }
    const isBasic = users.some((page) => !reach(graph, page).has(results));
    return [...sharing, ...(isBasic ? ["basics"] : [])].join("-");
  };
  return { codeSplitting: { groups: [{ name, includeDependenciesRecursively: false }] } };
}

interface Limit {
  /** The page, and what it loads until it shows what it is for. */
  parts: readonly string[];
  files: number;
  /** Compressed with Brotli, in units of 1000 bytes. */
  kilobytes: number;
}

const dashboard = ["index.html", "src/dashboards/DashboardPage.tsx"];
const question = ["index.html", "src/questions/QuestionPage.tsx", "src/results/ResultsTable.tsx"];
const canvas = "src/charts/ChartCanvas.tsx";

/**
 * How much a first visit may load, without theme.js, the icon and the answers of the server. It is a little more than now.
 * Raise a number only for something that is worth the wait on a slow phone. Otherwise load the new part later, with `lazy`.
 */
const limits: Record<string, Limit> = {
  "The sign-in and the lists": { parts: ["index.html"], files: 6, kilobytes: 150 },
  "A dashboard with charts": { parts: [...dashboard, canvas], files: 33, kilobytes: 430 },
  "A dashboard with tables": { parts: [...dashboard, "src/results/ResultsTable.tsx"], files: 33, kilobytes: 267 },
  "A question without SQL": { parts: [...question, "src/questions/BuilderQuestion.tsx"], files: 65, kilobytes: 343 },
  "A question in SQL": { parts: [...question, "src/questions/SqlQuestion.tsx", "src/editor/CodeEditor.tsx"], files: 65, kilobytes: 458 },
  "The page of a connection": { parts: ["index.html", "src/connections/ConnectionPage.tsx"], files: 42, kilobytes: 280 },
  "The settings": { parts: ["index.html", "src/settings/SettingsPage.tsx"], files: 29, kilobytes: 185 },
  "A public link with charts": { parts: ["shared.html", canvas], files: 17, kilobytes: 331 },
};

/** Fails the build if a page loads more at first than it may. */
export function firstLoads(): Plugin {
  return {
    name: "first-loads",
    apply: (_, { command, mode }) => command === "build" && mode === "production",
    writeBundle: {
      // After the compressed copies are there.
      order: "post",
      handler({ dir = "" }, bundle) {
        const chunks = Object.values(bundle).filter((file) => file.type === "chunk");
        const fileOf = (module: string) => {
          const id = join(root, module);
          const chunk = chunks.find(({ facadeModuleId }) => facadeModuleId === id) ?? chunks.find(({ moduleIds }) => moduleIds.includes(id));
          return chunk ?? this.error(`${module} is not in the web app. Adapt the limits in web/loading.ts.`);
        };
        const problems: string[] = [];
        for (const [page, { parts, files, kilobytes }] of Object.entries(limits)) {
          const loaded = new Set<string>();
          const load = (chunk: Rolldown.OutputChunk) => {
            if (loaded.has(chunk.fileName)) {
              return;
            }
            loaded.add(chunk.fileName);
            chunk.viteMetadata?.importedCss.forEach((name) => loaded.add(name));
            for (const name of chunk.imports) {
              const next = bundle[name];
              if (next?.type === "chunk") {
                load(next);
              }
            }
          };
          parts.map(fileOf).forEach(load);
          const size = [...loaded].reduce((sum, name) => sum + statSync(join(dir, `${name}.br`)).size, 0) / 1000;
          if (loaded.size > files || size > kilobytes) {
            problems.push(`${page}: ${String(loaded.size)} files with ${size.toFixed(1)} kB. The limit is ${String(files)} files with ${String(kilobytes)} kB.`);
          }
        }
        if (problems.length > 0) {
          this.error(`A first visit loads more than web/loading.ts allows.\n${problems.join("\n")}`);
        }
      },
    },
  };
}
