// Follows docs/installation.md and docs/getting-started.md on a clean machine, literally: every command is taken
// from the documents, and only what they ask to replace is replaced. It uses the released image, as people do who
// read the website. What they do in the browser is done with the API here, because the end-to-end tests do the rest.
//
// usage: make quick-start [PARTS="compose own-server shared-server without-docker"] [PROGRAMS=folder]
//
// With PROGRAMS, a folder that scripts/build-programs.sh made, the part without Docker takes the program from there
// and not from the newest release, so that a change can be tried before it is released.
import { execFileSync, spawn } from "node:child_process";
import { setTimeout } from "node:timers/promises";
import { fileURLToPath } from "node:url";

import { Document, replacing } from "./documents.ts";
import { Machine, prompt, withDocker, withSystemd } from "./machine.ts";
import { expectEqual, Plotgres } from "./plotgres.ts";

const installation = new Document("installation.md");
const gettingStarted = new Document("getting-started.md");
const examples = fileURLToPath(new URL("../../docs/examples", import.meta.url));
/** The command for the example, with the file that belongs to these documents: that of the address can be another one. */
const makeExample = () =>
  replacing(gettingStarted.code("A database to ask > The example", "sh"), {
    "https://raw.githubusercontent.com/Sealos/plotgres/master/docs/examples/": "file:///examples/",
  });
const prefix = process.env.DOCKER_PREFIX ?? "plotgres-dev";

const everyPart = ["compose", "own-server", "shared-server", "without-docker"];
const parts = process.env.PARTS ? process.env.PARTS.split(" ") : everyPart;
const programs = process.env.PROGRAMS;

const started = Date.now();
const step = (text: string) => {
  console.log(`${String(Math.round((Date.now() - started) / 1000)).padStart(4)} s  ${text}`);
};

async function onNewMachine(name: string, follow: (machine: Machine) => void | Promise<void>, kind = withDocker) {
  if (!parts.includes(name)) {
    return;
  }
  step(`A new machine: ${name}`);
  const machine = await Machine.start(`${prefix}-quick-start-${name}`, kind);
  try {
    await follow(machine);
  } catch (error) {
    try {
      console.error(machine.logs());
    } catch {
      /* The first error says more. */
    }
    throw error;
  } finally {
    await machine.remove();
  }
}

/** Makes a machine as this program does, and ends when this one does. */
const maker = `
  process.stdin.on("end", () => { process.exit(); }).resume();
  const { Machine } = await import(process.argv[1]);
  await Machine.start(process.argv[2]);`;

/** A machine has all rights on this computer, so none may stay when somebody stops the run, also not half made. */
async function checkThatNoneStays() {
  const name = `${prefix}-quick-start-stopped-${String(process.pid)}`;
  const docker = (...parts: string[]) => execFileSync("docker", parts, { encoding: "utf8" });
  const machines = () =>
    docker("ps", "--all", "--quiet", "--filter", `name=^/?${name}-`)
      .split("\n")
      .filter((id) => id !== "");
  const until = async (what: string, done: () => boolean) => {
    const deadline = Date.now() + 2 * 60_000;
    while (!done()) {
      if (Date.now() > deadline) {
        throw new Error(what);
      }
      await setTimeout(100);
    }
  };
  for (const signal of ["SIGINT", "SIGHUP"] as const) {
    step(`Stop while a machine is made: ${signal}`);
    const { pid } = spawn(
      process.execPath,
      ["--input-type=module", "--eval", maker, new URL("machine.ts", import.meta.url).href, name],
      { detached: true, stdio: ["pipe", "ignore", "inherit"] },
    );
    if (pid === undefined) {
      throw new Error("Node did not start");
    }
    try {
      try {
        await until("No machine appears", () => machines().length > 0);
      } finally {
        process.kill(-pid, signal); // To its whole group, as a terminal does.
      }
      await until(`The machine stays after ${signal}`, () => machines().length === 0);
    } catch (error) {
      const left = machines();
      if (left.length > 0) {
        docker("rm", "--force", "--volumes", ...left);
      }
      throw error;
    }
  }
}

function checkAddresses(plotgres: Plotgres) {
  for (const path of [...Object.keys(installation.table("Check that it works")), "/status"]) {
    expectEqual(path, plotgres.status(path), "200");
  }
}

const isNamed = /sha256:[0-9a-f]{64}/;

/** The name of the backup in the output of the command that checks it. */
function backupIn(output: string): string {
  const [, file] = /^-- PostgreSQL database dump complete\s+(\S+\.sql)$/m.exec(output.replaceAll("\r", "")) ?? [];
  if (file === undefined) {
    throw new Error(`The backup is not complete:\n${output}`);
  }
  return file;
}

function withCompose(machine: Machine) {
  const folder = "~/plotgres";
  const run = (...blocks: string[]) => machine.run(folder, ...blocks);
  const plotgres = new Plotgres(machine);
  const part = "With a new PostgreSQL";
  const secrets = installation.code(part, "sh");
  const start = installation.code(part, "sh", 1);

  step("Install with Compose");
  run(secrets);
  const env = run("cat .env");
  run(secrets);
  expectEqual("the secrets after the command ran again", run("cat .env"), env);
  expectEqual("who can read them", run("stat -c %a .env").trim(), "600");
  machine.save(folder, "compose.yaml", installation.code(part, "yaml"));
  run(start);
  plotgres.setUp(run(installation.code("Create the administrator", "sh")));
  checkAddresses(plotgres);

  step("Getting started: a database, a question and a dashboard");
  machine.copy(examples, "/examples");
  machine.asRoot("chmod -R a+rX /examples");
  run(makeExample());
  const fields = gettingStarted.table("Connect it");
  const connection = {
    name: fields.Name,
    host: fields.Host,
    port: Number(fields.Port),
    database: fields.Database,
    username: fields.User,
    password: fields.Password,
    tls_mode: /\((.+)\)/.exec(fields["TLS mode"] ?? "")?.[1],
    ca_certificate: "",
    max_connections: 10,
    statement_timeout_seconds: 60,
    row_limit: 10_000,
    byte_limit_megabytes: 50,
    time_zone: "UTC",
    default_access: "none",
    expose_user_identity: false,
  };
  const { warnings = [] } = JSON.parse(plotgres.send("POST", "/api/connections/test", connection)) as {
    warnings?: unknown[];
  };
  expectEqual("the warnings of the test", JSON.stringify(warnings), "[]");
  const connectionId = plotgres.create("/api/connections", connection);
  const since = gettingStarted.says("Ask a first question", /\(`(\d{4}-\d\d-\d\d)`\)/);
  const question = plotgres.create("/api/questions", {
    connection_id: connectionId,
    name: "Orders per month",
    description: "",
    kind: "sql",
    sql: gettingStarted.code("Ask a first question", "sql"),
    parameters: [{ name: "since", label: "Since", type: "date", default_value: since, required: true }],
    visualization: { type: "table" },
  });
  const ask = () =>
    plotgres
      .send("POST", `/api/questions/${question}/run`, {})
      .split("\n")
      .filter((line) => line.startsWith("[")).length;
  const rows = Number(gettingStarted.says("Ask a first question", /The table has (\d+) rows/));
  expectEqual("the rows of the question", ask(), rows);
  plotgres.addDashboard("Sales", [
    { kind: "question", question_id: question, title: "", x: 0, y: 0, width: 6, height: 4 },
  ]);

  step("Back up, and restore on the same machine");
  const file = backupIn(
    run(installation.code("Back up > With Compose", "sh"), installation.code("Back up > With Compose", "sh", 1)),
  );
  expectEqual("who can read the backups", run("stat -c %a ~/plotgres-backups").trim(), "700");
  const restore = () => {
    const how = "Restore a backup > With Compose";
    run(
      replacing(installation.code(how, "sh"), { "~/plotgres-backups/plotgres-2026-01-31-120000.sql": file }),
      installation.code(how, "sh", 1),
    );
    run(installation.inline(how, "docker compose up"));
    plotgres.signIn();
  };
  const check = "Restore a backup > Check it, then clean up";
  const psql = (sql: string) =>
    run(
      `${installation.inline(check, "docker compose exec").replace(" exec ", " exec -T ")} --set ON_ERROR_STOP=1 <<'END'\n${sql}END`,
    );
  plotgres.addDashboard("Later");
  restore();
  expectEqual("the dashboards after the restore", plotgres.dashboards(), "Sales");
  expectEqual("the rows after the restore", ask(), rows);

  step("Go back to the data from before the restore, and restore again");
  run("docker compose stop plotgres");
  psql(installation.code(check, "sql", 1));
  run(start);
  plotgres.signIn();
  expectEqual("the dashboards from before the restore", plotgres.dashboards(), "Later, Sales");
  psql("DROP SCHEMA plotgres_bad_restore CASCADE;\n");
  restore();
  psql(installation.code(check, "sql"));
  expectEqual("the dashboards after the second restore", plotgres.dashboards(), "Sales");

  step("Update");
  if (!isNamed.test(run(installation.code("Update", "sh")))) {
    throw new Error("The command does not name the version that runs");
  }
  run(installation.code("Update", "sh", 2));
  checkAddresses(plotgres);

  step("Lose everything but the secrets and the backup, and restore on a new installation");
  const remove = installation.code("Remove", "sh").trim();
  run(remove);
  run(start);
  plotgres.signIn();
  expectEqual("the dashboards after it was removed and installed again", plotgres.dashboards(), "Sales");
  run(`${remove} ${installation.inline("Remove", "--volumes")}`);
  expectEqual("the volumes that are left", run("docker volume ls --quiet"), "");
  run(start);
  // The example is not in the backup of Plotgres.
  run(makeExample());
  restore();
  expectEqual("the dashboards on the new installation", plotgres.dashboards(), "Sales");
  expectEqual("the rows, with the password that was in the backup", ask(), rows);

  step("Remove the example");
  run(gettingStarted.code("Remove the example", "sh"));
}

interface Server {
  /** Of the server that is there already, and of the tools for the backup, as the document says. */
  version: string;
  tools: string;
  /** Another application has the database, and Plotgres a schema in it. */
  shared: boolean;
}

async function withOwnServer(machine: Machine, { version, tools, shared }: Server) {
  const folder = "~";
  const run = (...blocks: string[]) => machine.run(folder, ...blocks);
  const plotgres = new Plotgres(machine);
  const part = "With a PostgreSQL you already have";
  const password = "0123456789abcdef";
  const database = shared ? "shop" : "plotgres";
  // The document has a server with a certificate of a public authority. Here it is on a private network of Docker,
  // for which the document says to write another sslmode and to add the option --network.
  const network = "--network private";

  step(`There is a PostgreSQL ${version}${shared ? " with the database of another application" : ""}`);
  machine.asRoot(`docker network create private
    docker run --detach --name server ${network} --network-alias db.example.com --env POSTGRES_PASSWORD=made-up \\
      --health-cmd 'pg_isready -h 127.0.0.1 -U postgres' --health-interval 1s postgres:${version}-alpine
    for _ in $(seq 60); do [ "$(docker inspect --format '{{.State.Health.Status}}' server)" = healthy ] && break; sleep 1; done
    docker exec server psql -U postgres -c 'CREATE DATABASE shop'`);
  const asAdministrator = (sql: string, where = "postgres") =>
    machine.asRoot(
      `docker exec -i server psql -h 127.0.0.1 -U postgres --set ON_ERROR_STOP=1 ${where} <<'END'\n${sql}\nEND`,
    );

  step("The example leaves a database alone that has its name");
  machine.copy(examples, "/examples");
  machine.asRoot("docker cp --quiet /examples server:/examples");
  const stops = () => {
    for (const how of ["--file /examples/shop.sql", "< /examples/shop.sql"]) {
      machine.asRoot(`if docker exec server sh -c 'psql -U postgres ${how}'; then echo "It did not stop"; exit 1; fi`);
    }
  };
  stops();
  expectEqual(
    "what the example made",
    asAdministrator(
      "\\pset tuples_only\nSELECT (SELECT count(*) FROM pg_tables WHERE schemaname = 'public') + (SELECT count(*) FROM pg_roles WHERE rolname = 'plotgres_reader')",
      "shop",
    ).replace(/\D/g, ""),
    "0",
  );
  // The same with only its role, which docs/security.md tells people to make.
  asAdministrator("ALTER DATABASE shop RENAME TO other;\nCREATE ROLE plotgres_reader;");
  stops();
  expectEqual(
    "the database for a role that was there",
    asAdministrator("\\pset tuples_only\nSELECT count(*) FROM pg_database WHERE datname = 'shop'").replace(/\D/g, ""),
    "0",
  );
  asAdministrator("DROP ROLE plotgres_reader;\nALTER DATABASE other RENAME TO shop;");

  asAdministrator(
    replacing(installation.code(part, "sql", shared ? 1 : 0), { "change-me": password }),
    shared ? database : "postgres",
  );

  step("Install with docker run");
  const settings = installation.code(part, "sh");
  run(settings);
  const file = run("cat plotgres.env");
  run(settings);
  expectEqual("the settings after the command ran again", run("cat plotgres.env"), file);
  expectEqual("who can read them", run("stat -c %a plotgres.env").trim(), "600");
  machine.save(
    folder,
    "plotgres.env",
    replacing(file, {
      "change-me": password,
      "5432/plotgres": `5432/${database}`,
      "sslmode=verify-full": "sslmode=disable",
    }),
  );
  const install = replacing(installation.code(part, "sh", 1), { "docker run ": `docker run ${network} ` });
  run(install);
  const ready = () => {
    run(
      "for _ in $(seq 60); do curl --silent --fail --output /dev/null http://localhost:8080/readyz && exit; sleep 1; done; exit 1",
    );
  };
  ready();
  plotgres.setUp(run(installation.inline("Create the administrator", "docker logs plotgres")));
  checkAddresses(plotgres);
  plotgres.addDashboard("Sales");

  step(`Back up with the tools of version ${tools}`);
  const how = "Back up > With your own PostgreSQL";
  // The image is downloaded first, so that the terminal shows only the shell.
  run(`docker pull --quiet postgres:${tools}-alpine`);
  const [prepare = "", ...open] = installation.code(how, "sh").split("\n");
  run(prepare);
  const terminal = machine.open(
    replacing(open.join("\n"), {
      "docker run ": `docker run ${network} `,
      "PGSSLMODE=verify-full": "PGSSLMODE=disable",
      "--env PGSSLROOTCERT=system ": "",
      "postgres:18-alpine": `postgres:${tools}-alpine`,
    }),
  );
  await terminal.see(prompt);
  const target = { "--dbname plotgres": `--dbname ${database}` };
  await terminal.run(replacing(installation.code(how, "sh", 1), target), password);
  const backup = backupIn(await terminal.run(installation.code(how, "sh", 2)));
  expectEqual("the backup in the home folder", run(`ls ~/plotgres-backups`).trim(), backup);

  step("Restore");
  const restoring = "Restore a backup > With your own PostgreSQL";
  plotgres.addDashboard("Later");
  if (shared) {
    asAdministrator(installation.inline(restoring, "GRANT CREATE"));
  }
  await terminal.run(replacing(installation.code(restoring, "sh"), { "plotgres-2026-01-31-120000.sql": backup }));
  run(installation.inline(restoring, "docker stop"));
  await terminal.run(replacing(installation.code(restoring, "sh", 1), target), password);
  await terminal.leave();
  run(installation.inline(restoring, "docker start"));
  ready();
  plotgres.signIn();
  expectEqual("the dashboards after the restore", plotgres.dashboards(), "Sales");
  asAdministrator(installation.code("Restore a backup > Check it, then clean up", "sql"), database);

  step("Update");
  if (!isNamed.test(run(installation.code("Update", "sh", 1)))) {
    throw new Error("The command does not name the version that runs");
  }
  run(installation.code("Update", "sh", 3));
  run(install);
  ready();
  plotgres.signIn();
  expectEqual("the dashboards after the update", plotgres.dashboards(), "Sales");

  step("Remove");
  run(installation.code("Remove", "sh", 1));
  asAdministrator(installation.code("Remove", "sql", shared ? 1 : 0), shared ? database : "postgres");
  expectEqual(
    "the roles that are left",
    asAdministrator("\\pset tuples_only\nSELECT count(*) FROM pg_roles WHERE rolname LIKE 'plotgres%'").replace(
      /\D/g,
      "",
    ),
    "0",
  );
}

/** The newest release has no program before version 0.3.0. Delete this when that is released. */
async function hasProgram(): Promise<boolean> {
  const { url } = await fetch("https://github.com/Sealos/plotgres/releases/latest");
  return programs !== undefined || !url.endsWith("/v0.2.0");
}

function withoutDocker(machine: Machine) {
  const run = (folder: string, ...blocks: string[]) => machine.run(folder, ...blocks);
  const plotgres = new Plotgres(machine);
  const asAdministrator = (sql: string, where = "postgres") =>
    machine.asRoot(`runuser -u postgres -- psql --set ON_ERROR_STOP=1 ${where} <<'END'\n${sql}\nEND`);
  const ready = () => {
    run(
      "~",
      "for _ in $(seq 60); do curl --silent --fail --output /dev/null http://localhost:8080/readyz && exit; sleep 1; done; exit 1",
    );
  };
  const password = "0123456789abcdef";
  const service = "Without Docker > Install the service";
  asAdministrator(replacing(installation.code("With a PostgreSQL you already have", "sql"), { "change-me": password }));

  step("Download the program and install the service");
  let download = installation.code("Without Docker > Download", "sh");
  if (programs !== undefined) {
    machine.copy(programs, "/programs");
    machine.asRoot("chmod -R a+rX /programs");
    download = replacing(download, {
      "https://github.com/Sealos/plotgres/releases/latest/download": "file:///programs",
    });
  }
  // CI does this for each release, before it is published. Here it would need an account.
  installation.code("Without Docker > Download", "sh", 1);
  const version = run("~/download", download, installation.code(service, "sh")).trim().split("\n").at(-1) ?? "";
  step(`It is version ${version}`);
  run("~", installation.code(service, "sh", 1));
  const settings = installation.code(service, "sh", 2);
  const file = "/etc/plotgres/plotgres.env";
  run("~", settings);
  const written = machine.asRoot(`cat ${file}`);
  run("~", settings);
  expectEqual("the settings after the command ran again", machine.asRoot(`cat ${file}`), written);
  expectEqual("who can read them", machine.asRoot(`stat -c '%a %U' ${file}`).trim(), "600 root");
  const edited = replacing(written, {
    "change-me": password,
    "db.example.com": "localhost",
    "sslmode=verify-full": "sslmode=disable",
  });
  machine.asRoot(`cat >${file} <<'__END__'\n${edited}__END__`);
  machine.asRoot(`cat >/etc/systemd/system/plotgres.service <<'__END__'\n${installation.code(service, "ini")}__END__`);
  // systemd ignores what it does not know, and only says so here.
  expectEqual("what is wrong with the service", machine.asRoot("systemd-analyze verify plotgres.service 2>&1"), "");
  run("~", installation.code(service, "sh", 3));
  ready();
  plotgres.setUp(run("~", installation.code(service, "sh", 4)));
  checkAddresses(plotgres);
  plotgres.addDashboard("Sales");
  expectEqual("the user of the program", machine.asRoot("ps -o user= -C plotgres").trim(), "plotgres");
  expectEqual(
    "who can reach it",
    machine.asRoot("ss -ltnH 'sport = :8080' | awk '{print $4}'").trim(),
    "127.0.0.1:8080",
  );
  step(machine.asRoot("systemd-analyze security --no-pager plotgres.service | tail -n 1").trim());

  step("Back up, update, and go back");
  // What the document has in place of the container. Here the password is not typed.
  const tools = `export PGPASSWORD=${password}\n${installation.code("Without Docker > Backups without the container", "sh")}`;
  const local = { "db.example.com": "localhost" };
  const how = "Back up > With your own PostgreSQL";
  const backup = backupIn(
    run("~", tools, replacing(installation.code(how, "sh", 1), local), installation.code(how, "sh", 2)),
  );
  expectEqual(
    "who can read the backup",
    run("~", `stat -c %a ~/plotgres-backups ~/plotgres-backups/${backup}`).trim(),
    "700\n600",
  );
  run("~/update", download, installation.code("Without Docker > Update the program", "sh"));
  ready();
  plotgres.signIn();
  expectEqual("the dashboards after the update", plotgres.dashboards(), "Sales");
  plotgres.addDashboard("Later");
  const back = "Without Docker > Go back to the version before";
  const restoring = "Restore a backup > With your own PostgreSQL";
  run("~", installation.code(back, "sh"));
  expectEqual("the program after it was stopped", plotgres.stopped(), true);
  run(
    "~",
    tools,
    replacing(installation.code(restoring, "sh"), { "plotgres-2026-01-31-120000.sql": backup }),
    replacing(installation.code(restoring, "sh", 1), local),
  );
  run("~", replacing(installation.code(back, "sh", 1), { "1.2.3": version }));
  ready();
  plotgres.signIn();
  expectEqual("the dashboards after going back", plotgres.dashboards(), "Sales");

  step("Start again with the machine");
  machine.asRoot("systemctl is-enabled plotgres && systemctl kill --signal SIGKILL plotgres && sleep 6");
  ready();

  // Not before, because the password from before stops working.
  step("Get a link for an administrator who cannot sign in");
  const link = run("~", replacing(installation.code(service, "sh", 5), { "ada@example.com": "admin@example.com" }));
  if (!link.includes("http://localhost:8080/")) {
    throw new Error(`There is no link for the administrator in "${link}"`);
  }

  step("Remove the program");
  run("~", installation.code("Without Docker > Remove the program", "sh"));
  if (version === "development") {
    machine.asRoot("rm /usr/local/bin/plotgres-development"); // No release has this name, so the document does not know it.
  }
  expectEqual(
    "what is left of it",
    machine
      .asRoot(
        "ls /usr/local/bin; getent passwd plotgres || true; systemctl list-unit-files --no-legend 'plotgres*' || true",
      )
      .trim(),
    "",
  );
}

const unknown = parts.filter((part) => !everyPart.includes(part));
if (unknown.length > 0) {
  throw new Error(`There is no part ${unknown.join(", ")}, only ${everyPart.join(", ")}`);
}
await checkThatNoneStays();
await onNewMachine("compose", withCompose);
await onNewMachine("own-server", (machine) => withOwnServer(machine, { version: "18", tools: "18", shared: false }));
await onNewMachine("shared-server", (machine) => withOwnServer(machine, { version: "14", tools: "16", shared: true }));
const released = await hasProgram();
if (released) {
  await onNewMachine("without-docker", withoutDocker, withSystemd);
} else if (process.env.PARTS === "without-docker") {
  throw new Error("The newest release has no program without Docker yet. Build it, and set PROGRAMS to its folder.");
} else {
  step("The newest release has no program without Docker yet, so nothing follows that part");
}
if (parts.length < everyPart.length) {
  step("These parts work as they are written.");
  process.exit();
}

// Nobody follows the part about macOS: this needs a Mac.
installation.code("Without Docker > macOS", "sh");
installation.code("Without Docker > macOS", "sh", 1);
const unused = [...installation.unused(), ...gettingStarted.unused()].filter(
  (example) => released || !example.includes('"Without Docker'),
);
if (unused.length > 0) {
  throw new Error(`Nothing follows these examples. Add them to e2e/quick-start/run.ts:\n${unused.join("\n")}`);
}
step("The documents work as they are written.");
