import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import * as tls from "node:tls";

import { type RunAs, waysToRun } from "./choice.js";
import { namesPlotgres } from "./debug.js";
import type { WorkerData } from "./messages.js";
import { ownSettings, secretPrefix, type SettingName, settingNames } from "./settings.js";

/** One line of the log of Plotgres. Which other fields there are depends on the message. */
export interface LogEntry {
  time: string;
  level: "DEBUG" | "INFO" | "WARN" | "ERROR";
  msg: string;
  /** With this, the first administrator is created. It is there once at each start, while nobody uses Plotgres yet. */
  setup_token?: string;
  [field: string]: unknown;
}

/**
 * Everything can be given here or in the environment, by the names in docs/configuration.md. What is here counts, and
 * `undefined` is like nothing.
 */
export interface PlotgresOptions {
  /** The database where Plotgres keeps its own data, or PLOTGRES_DATABASE_URL: `postgres://user:password@host:5432/database`. */
  databaseUrl?: string | undefined;
  /** 32 bytes in base64, which encrypt the passwords of your databases, or PLOTGRES_ENCRYPTION_KEY. Create it once, with `openssl rand -base64 32`. */
  encryptionKey?: string | undefined;
  /** Where people open Plotgres, or PLOTGRES_PUBLIC_URL, with the path below which your application has it: `https://example.com/analytics`. */
  publicUrl?: string | undefined;
  /** Every other setting by its name, such as `PLOTGRES_SMTP_HOST`. */
  settings?: Settings | undefined;
  /** How much memory, in megabytes, the server tries to stay below, or PLOTGRES_MEMORY_LIMIT_MEGABYTES. It is no hard limit: see docs/node.md. */
  memoryLimitMegabytes?: number | undefined;
  /**
   * How Plotgres runs, or PLOTGRES_RUN_AS. `auto`, the default, is a program of its own if there is one for this system and
   * it can be started, and otherwise WebAssembly in a thread. With `program`, it is an error if that is not possible. The
   * log says which one it is, and why.
   */
  runAs?: RunAs | undefined;
  /**
   * Who runs schedules, alerts and reports, or PLOTGRES_DUE_WORK: `background`, the default, for Plotgres itself, `route` for
   * whoever calls the address `/api/due-work` below publicUrl, and `off` for nobody.
   */
  dueWork?: "background" | "route" | "off" | undefined;
  /** What a caller of the route sends as `Authorization: Bearer ...`, or PLOTGRES_CRON_SECRET. */
  cronSecret?: string | undefined;
  /** How long one call of the route can take, from 15 to 3600, or PLOTGRES_CRON_SECONDS. */
  cronSeconds?: number | undefined;
  /**
   * For a host that stops the process between requests: gets a promise for the work that goes on after an answer, such as
   * an email. On Vercel, this is `waitUntil` of `@vercel/functions`.
   */
  waitUntil?: ((work: Promise<unknown>) => unknown) | undefined;
  /** Takes the log. PLOTGRES_LOG_LEVEL says how much there is, and `DEBUG=plotgres` is `debug`. Without it, the log goes to the standard error output, one JSON object in each line. */
  log?: ((entry: LogEntry) => void) | undefined;
  /** Learns that Plotgres could not start, or stopped by itself. It answers 503 from then on, until `plotgres` is called again. */
  onError?: ((error: Error) => void) | undefined;
}

type Value = string | number | boolean | undefined;
export type Settings = Partial<Record<SettingName, Value>> & Record<`PLOTGRES_SECRET_${string}`, Value>;

export interface Read {
  data: WorkerData;
  runAs: RunAs;
  /** Whether the log has the level `debug`. */
  isDebug: boolean;
  publicUrl: string;
  /** The start of the public address, for the log. */
  origin: string;
  /** The path of the public address, without a slash at the end. */
  path: string;
  /** Which installation this is: there is one instance for each of them in a process. */
  installation: string;
  /** For the log. Without a password. */
  place: { host: string; database: string; schema: string };
}

/**
 * The address from which every request reaches the server inside of the program. The server takes the address of the
 * client from the header that `exchange.ts` writes, because this one counts as a proxy. It is reserved for examples (RFC
 * 5737), so nobody can come from it, and a proxy on this machine still has to be named in PLOTGRES_TRUSTED_PROXIES.
 */
export const peer = "192.0.2.1";

type Environment = Record<string, string | undefined>;

/** Checks what can be checked at once. The server checks the values, and `ready` says what is wrong with them. */
export function read(options: PlotgresOptions = {}, environment: Environment = process.env): Read {
  const values = collect(options, environment);
  const missing = required.flatMap(({ option, name, meaning }) =>
    values.get(name) || (name === "PLOTGRES_ENCRYPTION_KEY" && values.get(`${name}_FILE`))
      ? []
      : [`${option} is missing: ${meaning}. Give it at the init, or set ${name}.`],
  );
  if (missing.length > 0) {
    if (!values.get("PLOTGRES_DATABASE_URL") && environment.DATABASE_URL !== undefined) {
      missing.push(
        "There is a DATABASE_URL in the environment. Plotgres does not use it, because it can belong to your application.",
      );
    }
    throw new TypeError(missing.join("\n"));
  }
  const text = (name: string) => values.get(name) ?? "";
  const publicUrl = text("PLOTGRES_PUBLIC_URL");
  if (!URL.canParse(publicUrl) || !/^https?:\/\//i.test(publicUrl)) {
    throw new TypeError(
      "publicUrl, or PLOTGRES_PUBLIC_URL, must start with https:// or http://, such as https://example.com/analytics",
    );
  }
  const { username, password, origin, pathname } = new URL(publicUrl);
  if (username !== "" || password !== "") {
    throw new TypeError("publicUrl, or PLOTGRES_PUBLIC_URL, must not have a user or a password");
  }
  const memory = text(memoryName);
  if (memory !== "" && !(/^\d+$/.test(memory) && Number(memory) >= 50 && Number(memory) <= 4000)) {
    throw new TypeError(`memoryLimitMegabytes, or ${memoryName}, must be a whole number from 50 to 4000`);
  }
  values.delete(memoryName);
  const runAs = (text(runAsName) || "auto") as RunAs;
  if (!waysToRun.includes(runAs)) {
    throw new TypeError(`runAs, or ${runAsName}, must be ${waysToRun.join(" or ")}`);
  }
  values.delete(runAsName);
  // The only variable without PLOTGRES_ in front that counts: people who look for a fault in an application with Node set it,
  // and it names Plotgres itself. The server gets only the level.
  if (!values.get(levelName) && namesPlotgres(environment.DEBUG)) {
    values.set(levelName, "debug");
  }
  values.set(
    "PLOTGRES_TRUSTED_PROXIES",
    [peer, text("PLOTGRES_TRUSTED_PROXIES")].filter((part) => part.trim() !== "").join(", "),
  );
  const place = placeOf(text("PLOTGRES_DATABASE_URL"), text("PLOTGRES_DATABASE_SCHEMA") || "plotgres");
  return {
    data: {
      settings: [...values],
      certificates: authorities(),
      runtime: memory === "" ? {} : { GOMEMLIMIT: `${memory}MiB` },
    },
    runAs,
    isDebug: values.get(levelName) === "debug",
    publicUrl,
    origin,
    path: pathname.replace(/\/+$/, ""),
    installation: createHash("sha256")
      .update(JSON.stringify([placeOfOrAll(text("PLOTGRES_DATABASE_URL")), place.schema]))
      .digest("base64"),
    place,
  };
}

const levelName = "PLOTGRES_LOG_LEVEL";
const runAsName = "PLOTGRES_RUN_AS";
const memoryName = "PLOTGRES_MEMORY_LIMIT_MEGABYTES";

const required = [
  {
    option: "databaseUrl",
    name: "PLOTGRES_DATABASE_URL",
    meaning: "the database for the data of Plotgres, such as postgres://user:password@host:5432/database",
  },
  {
    option: "encryptionKey",
    name: "PLOTGRES_ENCRYPTION_KEY",
    meaning: "32 bytes in base64, which you create once with: openssl rand -base64 32",
  },
  {
    option: "publicUrl",
    name: "PLOTGRES_PUBLIC_URL",
    meaning: "where people open Plotgres, such as https://example.com/analytics",
  },
];

/** The settings by their names. Nothing else of the environment is looked at, because the application has secrets there. */
function collect(options: PlotgresOptions, environment: Environment): Map<string, string> {
  const known = new Set<string>([...settingNames, ...Object.keys(ownSettings)]);
  const given = new Map<string, string>();
  const give = (name: string, value: unknown, label: string) => {
    if (value === undefined) {
      return;
    }
    if (typeof value !== "string" && typeof value !== "number" && typeof value !== "boolean") {
      throw new TypeError(`${label} must be a text, a number, true or false`);
    }
    given.set(name, String(value));
  };
  for (const [name, { option }] of Object.entries(ownSettings)) {
    if (option !== undefined) {
      give(name, options[option], option);
    }
  }
  for (const [name, value] of Object.entries(options.settings ?? {})) {
    const own = ownSettings[name];
    if (own !== undefined) {
      throw new TypeError(`${name} does not belong into settings. ${own.instead}`);
    }
    if (!known.has(name) && !name.startsWith(secretPrefix)) {
      throw new TypeError(`There is no setting ${name}. See https://plotgres.com/configuration/ for their names.`);
    }
    give(name, value, `The setting ${name}`);
  }
  // A value and the file that has it are one setting, so the init replaces both.
  const setting = (name: string) =>
    name.startsWith(secretPrefix) ? name : name.replace(/^(PLOTGRES_SAML_METADATA)_URL$|_FILE$/, "$1");
  const settled = new Set([...given.keys()].map(setting));
  for (const [name, value] of Object.entries(environment)) {
    if (
      value !== undefined &&
      (known.has(name) || name.startsWith(secretPrefix)) &&
      name !== listenAddress &&
      !settled.has(setting(name))
    ) {
      given.set(name, value);
    }
  }
  const file = given.get(databaseFile);
  given.delete(databaseFile);
  if (file) {
    if (given.get("PLOTGRES_DATABASE_URL")) {
      throw new TypeError(`Set either PLOTGRES_DATABASE_URL or ${databaseFile}, not both`);
    }
    given.set("PLOTGRES_DATABASE_URL", contentOf(file));
  }
  return given;
}

const listenAddress = "PLOTGRES_LISTEN_ADDRESS";
const databaseFile = "PLOTGRES_DATABASE_URL_FILE";

function contentOf(file: string): string {
  try {
    return readFileSync(file, "utf8").trim();
  } catch (error) {
    throw new TypeError(
      `The file in ${databaseFile} cannot be read: ${(error as NodeJS.ErrnoException).code ?? "unknown error"}`,
      { cause: error },
    );
  }
}

function placeOf(databaseUrl: string, schema: string): Read["place"] {
  if (!URL.canParse(databaseUrl)) {
    return { host: "", database: "", schema }; // The server says what is wrong with it.
  }
  const { host, pathname, searchParams } = new URL(databaseUrl);
  // With an @, it is a password with a / that nobody encoded.
  return {
    host: host || (searchParams.get("host") ?? ""),
    database: pathname.includes("@") ? "" : pathname.slice(1),
    schema,
  };
}

/** The address without the user, so that a new password is not another installation. There can be several hosts, which URL does not read. */
function placeOfOrAll(databaseUrl: string): string {
  if (!URL.canParse(databaseUrl)) {
    return databaseUrl;
  }
  const { host, pathname, search } = new URL(databaseUrl);
  return host + pathname + search;
}

/**
 * What Node trusts, also with NODE_EXTRA_CA_CERTS, and what the system does. Go gets exactly these, as a program and as
 * WebAssembly, so both trust the same.
 */
function authorities(): string {
  // Since Node 22.15.
  if ("getCACertificates" in tls) {
    // Node complains on the standard error output if it is not there, as in small images.
    const hasSystem = process.platform !== "linux" || existsSync(process.env.SSL_CERT_DIR ?? "/etc/ssl/certs");
    return [
      ...new Set([...tls.getCACertificates("default"), ...(hasSystem ? tls.getCACertificates("system") : [])]),
    ].join("\n");
  }
  const { rootCertificates } = tls as { rootCertificates: readonly string[] };
  const extra = process.env.NODE_EXTRA_CA_CERTS;
  return [...rootCertificates, ...(extra ? [readFileSync(extra, "utf8")] : [])].join("\n");
}
