import { Worker } from "node:worker_threads";

import { create, type Plotgres } from "./create.js";
import type { WorkerData } from "./messages.js";
import type { PlotgresOptions } from "./options.js";
import type { Thread } from "./server.js";

export type { Plotgres } from "./create.js";
export type { NodeContext, NodeRequest, NodeResponse } from "./node.js";
export type { LogEntry, PlotgresOptions, Settings } from "./options.js";
export type { SettingName } from "./settings.js";
export type { WebContext } from "./web.js";

function startWorker(workerData: WorkerData): Thread {
  return new Worker(new URL("./worker.js", import.meta.url), {
    name: "plotgres", workerData,
    // Nothing of the application gets there by itself: not its environment, and no module that it loads first.
    env: {}, execArgv: [],
    // Most of it is garbage at once. Without a limit, the thread keeps 40 MB more for it, and is not faster.
    resourceLimits: { maxYoungGenerationSizeMb: 12 },
  });
}

/**
 * Starts Plotgres in a thread of this process, and returns what answers its requests. Without options, everything
 * comes from the environment.
 *
 * There is one for each installation, so for each database and schema: if it runs already with the same settings, for
 * example because a development server loaded a module again, that one is used, and with other settings it is replaced.
 */
export function plotgres(options?: PlotgresOptions): Plotgres {
  return create(options, startWorker);
}
