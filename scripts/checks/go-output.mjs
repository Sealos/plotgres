// Reads what "go test -json" says, prints what "go test" would, and writes down how long each test took.
//
// usage: go test -json ... | node scripts/checks/go-output.mjs GROUP FILE
//
// Most tests run side by side and wait, so how long one of them runs says little about how much sooner a machine is done without it.
// Every moment therefore counts once, and the tests that run at that moment share it. So the times of all tests together are the time
// of the machine, and a test that lets no other run beside it counts whole.
import { writeFileSync } from "node:fs";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";

const module = "github.com/Sealos/plotgres/";

export class GoOutput {
  /** byPackage is whether the times are those of whole packages. */
  constructor(byPackage, print) {
    this.byPackage = byPackage;
    this.print = print;
    this.held = new Map(); // What a test printed that has not ended.
    this.running = new Set();
    this.last = undefined;
    this.seconds = {};
  }

  line(text) {
    let event;
    try {
      event = JSON.parse(text);
    } catch {
      this.print(`${text}\n`); // Go says some errors without JSON.
      return;
    }
    const { Action: action, Package: name, Test: test, Output: output } = event;
    if (output !== undefined) {
      this.#output(event);
      return;
    }
    if (name === undefined) return; // Such as build-fail, which names only what could not be compiled.
    if (event.Time !== undefined) this.#count(Date.parse(event.Time));
    if (test === undefined ? this.byPackage : !this.byPackage && !test.includes("/")) {
      const unit = test ?? `./${name.replace(module, "")}`;
      if (["start", "run", "cont"].includes(action)) this.running.add(unit);
      if (["pause", "pass", "fail", "skip"].includes(action)) this.running.delete(unit);
    }
    if (test !== undefined && ["pass", "fail", "skip"].includes(action)) {
      const key = `${name} ${test}`;
      // What a part of a test says belongs to the whole, which can still fail.
      const parent = test.includes("/") ? `${name} ${test.slice(0, test.lastIndexOf("/"))}` : undefined;
      if (action === "fail" && parent === undefined) this.print((this.held.get(key) ?? []).join(""));
      if (action === "fail" && parent !== undefined)
        this.held.set(parent, [...(this.held.get(parent) ?? []), ...(this.held.get(key) ?? [])]);
      this.held.delete(key);
    }
  }

  /** What tests said that never ended, after a crash or a time limit. */
  end() {
    for (const lines of this.held.values()) this.print(lines.join(""));
    this.held.clear();
  }

  #output({ Package: name, Test: test, Output: output }) {
    if (test === undefined) {
      if (output !== "PASS\n") this.print(output);
    } else if (!/^=== (RUN|PAUSE|CONT|NAME) /.test(output)) {
      const key = `${name} ${test}`;
      if (!this.held.has(key)) this.held.set(key, []);
      this.held.get(key).push(output);
    }
  }

  #count(now) {
    if (this.last !== undefined && now > this.last) {
      for (const unit of this.running)
        this.seconds[unit] = (this.seconds[unit] ?? 0) + (now - this.last) / 1000 / this.running.size;
    }
    this.last = Math.max(now, this.last ?? now);
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [group, file] = process.argv.slice(2);
  const reader = new GoOutput(group === "packages", (text) => process.stdout.write(text));
  for await (const line of createInterface({ input: process.stdin })) reader.line(line);
  reader.end();
  writeFileSync(file, JSON.stringify({ [group]: reader.seconds }));
}
