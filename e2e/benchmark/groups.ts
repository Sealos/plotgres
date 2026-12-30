// Reads what the kernel counts for each container: memory and processor time. It runs in a container without packages,
// because on a Mac the containers are in a virtual machine, which nothing else can look into.
//
// POST /watch?ids=a,b starts to follow these containers, and /reset forgets the highest values. GET / returns them all.
// POST /resident returns the memory that the processes of each have in use, with the files of the program itself.
// POST /forget drops the files that the kernel keeps in memory, as after a start of the whole server.
// POST /limit?name=x&bytes=n limits the memory of all containers in the group x together, without swap space.
import { globSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";

export interface Usage {
  /** Memory without the part of the page cache that the kernel would drop first, as Docker and Kubernetes show it. */
  memory: number;
  /** Memory that belongs to no file. The kernel cannot take it back. */
  anonymous: number;
  highestMemory: number;
  /** Seconds of processor time since the container started. */
  processor: number;
  /** How many processes the kernel ended for want of memory. */
  killed: number;
}

const paths = new Map<string, string>();
const highest = new Map<string, number>();

const fields = (path: string) =>
  new Map(
    readFileSync(path, "utf8")
      .trim()
      .split("\n")
      .map((line) => {
        const [name = "", value = ""] = line.split(" ");
        return [name, Number(value)];
      }),
  );

function read(id: string): Usage {
  const path = paths.get(id) ?? "";
  const stat = fields(`${path}/memory.stat`);
  const memory = Number(readFileSync(`${path}/memory.current`, "utf8")) - (stat.get("inactive_file") ?? 0);
  highest.set(id, Math.max(highest.get(id) ?? 0, memory));
  return {
    memory,
    anonymous: stat.get("anon") ?? 0,
    highestMemory: highest.get(id) ?? 0,
    processor: (fields(`${path}/cpu.stat`).get("usage_usec") ?? 0) / 1e6,
    killed: fields(`${path}/memory.events`).get("oom_kill") ?? 0,
  };
}

/** In bytes. A page that several processes share counts for each with its part, so the sum is right. */
const resident = () =>
  Object.fromEntries(
    [...paths].map(([id, path]) => {
      const pids = globSync(`${path}/**/cgroup.procs`).flatMap((file) =>
        readFileSync(file, "utf8").split("\n").filter(Boolean),
      );
      return [
        id,
        pids.reduce((sum, pid) => {
          try {
            return (
              sum + 1024 * Number(/^Pss:\s+(\d+) kB/m.exec(readFileSync(`/proc/${pid}/smaps_rollup`, "utf8"))?.[1] ?? 0)
            );
          } catch {
            return sum; // It ended in the meantime.
          }
        }, 0),
      ];
    }),
  );

/** The usage of all that still run. */
const readAll = () =>
  Object.fromEntries(
    [...paths.keys()].flatMap((id) => {
      try {
        return [[id, read(id)]];
      } catch {
        return [];
      }
    }),
  );

setInterval(readAll, 100);

createServer((request, response) => {
  try {
    const { pathname, searchParams } = new URL(request.url ?? "/", "http://localhost");
    if (pathname === "/watch") {
      paths.clear();
      highest.clear();
      for (const id of searchParams.get("ids")?.split(",") ?? []) {
        const [path] = globSync(`/groups/**/*${id}*/memory.current`);
        if (path === undefined) {
          throw new Error(`There is no group for ${id}`);
        }
        paths.set(id, path.replace(/\/memory\.current$/, ""));
      }
    } else if (pathname === "/reset") {
      highest.clear();
    } else if (pathname === "/limit") {
      const path = `/groups/${searchParams.get("name") ?? ""}`;
      writeFileSync(`${path}/memory.max`, searchParams.get("bytes") ?? "");
      try {
        writeFileSync(`${path}/memory.swap.max`, "0");
      } catch {
        /* This kernel has no swap space. */
      }
    } else if (pathname === "/forget") {
      writeFileSync("/proc/sys/vm/drop_caches", "3");
    }
    response.end(JSON.stringify(pathname === "/resident" ? resident() : readAll()));
  } catch (error) {
    response.writeHead(500).end(String(error));
  }
}).listen(9999);
