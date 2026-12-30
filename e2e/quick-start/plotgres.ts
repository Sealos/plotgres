import type { Machine } from "./machine.ts";

const administrator = { name: "Ada Admin", email: "admin@example.com", password: "made-up password" };

/** Uses Plotgres at the address of the documents, from the machine on which it runs, as the browser there would. */
export class Plotgres {
  private readonly machine: Machine;
  private cookie = "";

  constructor(machine: Machine) {
    this.machine = machine;
  }

  /** The status of an address. */
  status(path: string): string {
    return this.machine.run(
      "~",
      `curl --silent --max-time 10 --output /dev/null --write-out '%{http_code}' http://localhost:8080${path}`,
    );
  }

  stopped(): boolean {
    return (
      this.machine
        .run("~", "curl --silent --max-time 10 --output /dev/null http://localhost:8080/healthz || echo stopped")
        .trim() === "stopped"
    );
  }

  send(method: string, path: string, body?: object): string {
    const [head = "", ...rest] = this.machine
      .run(
        "~",
        `curl --silent --show-error --max-time 60 --include --request ${method} --header 'Content-Type: application/json' \\
      --header 'Cookie: ${this.cookie}' ${body === undefined ? "" : "--data @-"} http://localhost:8080${path} <<'__BODY__'\n${JSON.stringify(body ?? {})}\n__BODY__`,
      )
      .split("\r\n\r\n");
    const answer = rest.join("\r\n\r\n");
    if (!/^HTTP\/[\d.]+ 2/.test(head)) {
      throw new Error(`${method} ${path}: ${head.split("\r\n")[0] ?? ""} ${answer}`);
    }
    this.cookie = /^set-cookie: ([^;]+)/im.exec(head)?.[1] ?? this.cookie;
    return answer;
  }

  create(path: string, body: object): string {
    return (JSON.parse(this.send("POST", path, body)) as { id: string }).id;
  }

  /** Creates the administrator with the line of the log that the document tells people to print. */
  setUp(line: string) {
    const token = /"setup_token":"([^"]+)"/.exec(line)?.[1];
    if (token === undefined) {
      throw new Error(`There is no setup token in "${line}"`);
    }
    this.send("POST", "/api/setup", { token, ...administrator });
  }

  signIn() {
    this.cookie = "";
    this.send("POST", "/api/session", { email: administrator.email, password: administrator.password });
  }

  addDashboard(name: string, cards: object[] = []) {
    this.create("/api/dashboards", { name, description: "", cards });
  }

  /** The names of all dashboards, in the order of the alphabet. */
  dashboards(): string {
    const { dashboards } = JSON.parse(this.send("GET", "/api/dashboards")) as { dashboards: { name: string }[] };
    return dashboards
      .map(({ name }) => name)
      .sort()
      .join(", ");
  }
}

export function expectEqual(what: string, actual: unknown, expected: unknown) {
  if (actual !== expected) {
    throw new Error(`${what}: ${JSON.stringify(actual)} instead of ${JSON.stringify(expected)}`);
  }
}
