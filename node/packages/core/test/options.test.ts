import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { type PlotgresOptions, read } from "../lib/options.js";
import { ownSettings, settingNames } from "../lib/settings.js";

const database = "postgres://plotgres:made-up-password@db.example.com:5433/bi";
const environment = {
  PLOTGRES_DATABASE_URL: database,
  PLOTGRES_ENCRYPTION_KEY: "key of the environment",
  PLOTGRES_PUBLIC_URL: "https://example.com/analytics/",
};
const init = { databaseUrl: database, encryptionKey: "key of the init", publicUrl: "https://example.com" };
const settingsOf = (options: PlotgresOptions | undefined, from: Record<string, string | undefined> = {}) =>
  Object.fromEntries(read(options, from).data.settings);

test("everything can come from the environment", () => {
  const { path, data } = read(undefined, { ...environment, PLOTGRES_HISTORY_DAYS: "7", PLOTGRES_SECRET_SHOP: "word" });
  assert.equal(path, "/analytics");
  assert.deepEqual(Object.fromEntries(data.settings), {
    ...environment,
    PLOTGRES_HISTORY_DAYS: "7",
    PLOTGRES_SECRET_SHOP: "word",
    PLOTGRES_TRUSTED_PROXIES: "192.0.2.1",
  });
});

test("everything can come from the init", () => {
  assert.deepEqual(
    settingsOf({
      ...init,
      settings: { PLOTGRES_HISTORY_DAYS: 7, PLOTGRES_PUBLIC_LINKS: true, PLOTGRES_TRUSTED_PROXIES: "10.0.0.5" },
    }),
    {
      PLOTGRES_DATABASE_URL: database,
      PLOTGRES_ENCRYPTION_KEY: "key of the init",
      PLOTGRES_PUBLIC_URL: "https://example.com",
      PLOTGRES_HISTORY_DAYS: "7",
      PLOTGRES_PUBLIC_LINKS: "true",
      PLOTGRES_TRUSTED_PROXIES: "192.0.2.1, 10.0.0.5",
    },
  );
});

test("the init counts, and undefined is like nothing", () => {
  const got = settingsOf(
    {
      encryptionKey: "key of the init",
      publicUrl: undefined,
      settings: { PLOTGRES_HISTORY_DAYS: undefined, PLOTGRES_AUDIT_DAYS: 1 },
    },
    { ...environment, PLOTGRES_HISTORY_DAYS: "7", PLOTGRES_AUDIT_DAYS: "2" },
  );
  assert.equal(got.PLOTGRES_ENCRYPTION_KEY, "key of the init");
  assert.equal(got.PLOTGRES_PUBLIC_URL, environment.PLOTGRES_PUBLIC_URL);
  assert.equal(got.PLOTGRES_HISTORY_DAYS, "7");
  assert.equal(got.PLOTGRES_AUDIT_DAYS, "1");
});

test("a value at the init replaces the file of the environment, and the other way round", () => {
  const files = { PLOTGRES_ENCRYPTION_KEY_FILE: "/run/key", PLOTGRES_SAML_METADATA_FILE: "/run/saml" };
  const withValue = settingsOf(
    { ...init, settings: { PLOTGRES_SAML_METADATA_URL: "https://login.example.com" } },
    files,
  );
  assert.deepEqual(
    [withValue.PLOTGRES_ENCRYPTION_KEY, withValue.PLOTGRES_ENCRYPTION_KEY_FILE, withValue.PLOTGRES_SAML_METADATA_FILE],
    ["key of the init", undefined, undefined],
  );
  const withFile = settingsOf({ settings: { PLOTGRES_ENCRYPTION_KEY_FILE: "/run/other" } }, environment);
  assert.deepEqual(
    [withFile.PLOTGRES_ENCRYPTION_KEY, withFile.PLOTGRES_ENCRYPTION_KEY_FILE],
    [undefined, "/run/other"],
  );
});

test("the address of the database can be in a file", () => {
  const file = join(mkdtempSync(join(tmpdir(), "plotgres-")), "url");
  writeFileSync(file, `${database}\n`);
  const rest = { ...environment, PLOTGRES_DATABASE_URL: undefined };
  const got = settingsOf(undefined, { ...rest, PLOTGRES_DATABASE_URL_FILE: file });
  assert.deepEqual([got.PLOTGRES_DATABASE_URL, got.PLOTGRES_DATABASE_URL_FILE], [database, undefined]);
  assert.throws(() => read(undefined, { ...environment, PLOTGRES_DATABASE_URL_FILE: file }), /not both/);
  assert.throws(
    () => read(undefined, { ...rest, PLOTGRES_DATABASE_URL_FILE: "/missing" }),
    /PLOTGRES_DATABASE_URL_FILE cannot be read: ENOENT/,
  );
});

test("nothing else of the environment is passed on", () => {
  const others = {
    DATABASE_URL: "postgres://app:secret@db/app",
    PGHOST: "db",
    PGPASSWORD: "secret",
    API_KEY: "secret",
    PLOTGRES_UNKNOWN: "secret",
    PLOTGRES_LISTEN_ADDRESS: ":80",
    NODE_OPTIONS: "--inspect",
  };
  assert.deepEqual(settingsOf(undefined, { ...environment, ...others }), settingsOf(undefined, environment));
  assert.doesNotMatch(JSON.stringify(read(undefined, { ...environment, ...others }).data.runtime), /secret|inspect/);
});

test("what is missing has both names, and no value", () => {
  assert.throws(
    () => read({ databaseUrl: "" }, { DATABASE_URL: "postgres://app:secret@db/app" }),
    (error: Error) => {
      assert.match(error.message, /^databaseUrl is missing: .+ Give it at the init, or set PLOTGRES_DATABASE_URL\.$/m);
      assert.match(error.message, /^encryptionKey is missing: .+ or set PLOTGRES_ENCRYPTION_KEY\.$/m);
      assert.match(error.message, /^publicUrl is missing: .+ or set PLOTGRES_PUBLIC_URL\.$/m);
      assert.match(error.message, /^There is a DATABASE_URL in the environment\. Plotgres does not use it/m);
      assert.doesNotMatch(error.message, /secret|@db/);
      return true;
    },
  );
});

test("a mistake at the init is an error at once", () => {
  const wrong = (options: object) => () => read({ ...init, ...options }, {});
  assert.throws(wrong({ settings: { PLOTGRES_SMTP_HSOT: "x" } }), /There is no setting PLOTGRES_SMTP_HSOT/);
  assert.throws(wrong({ settings: { DATABASE_URL: "x" } }), /There is no setting DATABASE_URL/);
  assert.throws(wrong({ settings: { PLOTGRES_DATABASE_URL: "x" } }), /Use the option databaseUrl/);
  assert.throws(wrong({ settings: { PLOTGRES_LISTEN_ADDRESS: ":80" } }), /Your application listens/);
  assert.throws(wrong({ settings: { PLOTGRES_SMTP_HOST: null } }), /PLOTGRES_SMTP_HOST must be a text/);
  assert.throws(wrong({ publicUrl: "example.com" }), /publicUrl, or PLOTGRES_PUBLIC_URL, must start with/);
  assert.throws(
    wrong({ publicUrl: "https://someone:a-secret@example.com/analytics" }),
    /^TypeError: publicUrl, or PLOTGRES_PUBLIC_URL, must not have a user or a password$/,
  );
  assert.throws(wrong({ memoryLimitMegabytes: 1 }), /from 50 to 4000/);
});

test("the memory has a limit if somebody wants one", () => {
  assert.deepEqual(read(init, {}).data.runtime, {});
  assert.deepEqual(read(init, { PLOTGRES_MEMORY_LIMIT_MEGABYTES: "200" }).data.runtime, { GOMEMLIMIT: "200MiB" });
  assert.deepEqual(
    read({ ...init, memoryLimitMegabytes: 100 }, { PLOTGRES_MEMORY_LIMIT_MEGABYTES: "200" }).data.runtime,
    { GOMEMLIMIT: "100MiB" },
  );
});

test("how it runs is no setting of the server", () => {
  assert.equal(read(init, {}).runAs, "auto");
  assert.equal(read(init, { PLOTGRES_RUN_AS: "program" }).runAs, "program");
  const both = read({ ...init, runAs: "webassembly" }, { PLOTGRES_RUN_AS: "program" });
  assert.deepEqual([both.runAs, Object.fromEntries(both.data.settings).PLOTGRES_RUN_AS], ["webassembly", undefined]);
  assert.throws(
    () => read(init, { PLOTGRES_RUN_AS: "wasm" }),
    /runAs, or PLOTGRES_RUN_AS, must be auto or program or webassembly/,
  );
});

test("the log can say where the data is, without the password", () => {
  assert.deepEqual(read({ ...init, settings: { PLOTGRES_DATABASE_SCHEMA: "bi" } }, {}).place, {
    host: "db.example.com:5433",
    database: "bi",
    schema: "bi",
  });
});

test("the server believes the authorities that Node does", () => {
  assert.match(read(init, {}).data.certificates, /-----BEGIN CERTIFICATE-----/);
});

test("the names are those of the guide", () => {
  const guide = readFileSync(new URL("../../../../docs/configuration.md", import.meta.url), "utf8");
  const names = [...guide.matchAll(/^\| `(PLOTGRES_[A-Z0-9_]+)` \|/gm)].map(([, name]) => name);
  const known = [...settingNames, ...Object.keys(ownSettings)];
  // These are only for the packages, and docs/node.md has them.
  assert.deepEqual(
    new Set(known),
    new Set([...names, "PLOTGRES_DATABASE_URL_FILE", "PLOTGRES_MEMORY_LIMIT_MEGABYTES", "PLOTGRES_RUN_AS"]),
  );
});

test("two databases are two installations, also with addresses that URL does not read", () => {
  const of = (databaseUrl: string, schema?: string) =>
    read({ ...init, databaseUrl, settings: { PLOTGRES_DATABASE_SCHEMA: schema } }, {}).installation;
  assert.equal(of("postgres://a:one@db/bi"), of("postgres://a:two@db/bi"));
  assert.notEqual(of("postgres://a@h1:5432,h2:5432/bi"), of("postgres://a@h1:5432,h2:5432/other"));
  assert.notEqual(of("postgres://a@db/?dbname=one"), of("postgres://a@db/?dbname=two"));
  assert.notEqual(of("postgres://a@db/bi"), of("postgres://a@db/bi", "other"));
  assert.equal(read({ ...init, databaseUrl: "postgres://a:12/secret@db/bi" }, {}).place.database, "");
});

test("the secret of cron belongs to Plotgres, and another one turns nothing on", () => {
  const got = settingsOf(
    { dueWork: "route", cronSeconds: 290 },
    { ...environment, CRON_SECRET: "of the application", PLOTGRES_CRON_SECRET: "of Plotgres" },
  );
  assert.deepEqual(
    [got.PLOTGRES_DUE_WORK, got.PLOTGRES_CRON_SECRET, got.PLOTGRES_CRON_SECONDS, got.CRON_SECRET],
    ["route", "of Plotgres", "290", undefined],
  );
  assert.equal(
    settingsOf(undefined, { ...environment, CRON_SECRET: "of the application" }).PLOTGRES_DUE_WORK,
    undefined,
  );
});
