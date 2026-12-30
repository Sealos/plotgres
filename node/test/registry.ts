// A registry for npm with only the packed packages, so that they are installed as people will do it: with the packages of
// other systems left out. The client asks it only for what begins with @plotgres.
//
// usage: node registry.ts FILES PORT
import { createHash } from "node:crypto";
import { once } from "node:events";
import { readdirSync, readFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import { join } from "node:path";
import { gunzipSync } from "node:zlib";

/** The package.json of a packed package, which `npm pack` makes a file of the tar format. */
function manifestOf(packed: Buffer): { name: string; version: string } {
  const archive = gunzipSync(packed);
  for (let at = 0; at + 512 <= archive.length;) {
    const name = archive.toString("utf8", at, at + 100).replace(/\0.*$/s, "");
    const size = Number.parseInt(archive.toString("latin1", at + 124, at + 136), 8);
    if (name === "package/package.json") {
      return JSON.parse(archive.toString("utf8", at + 512, at + 512 + size)) as { name: string; version: string };
    }
    at += 512 + Math.ceil(size / 512) * 512;
  }
  throw new Error("There is no package.json in the package.");
}

export async function startRegistry(
  folder: string,
  port = 0,
  host = "127.0.0.1",
): Promise<{ server: Server; port: number; versions: Map<string, string> }> {
  const files = new Map<string, Buffer>();
  const manifests = new Map<string, { name: string; version: string; file: string; integrity: string }>();
  for (const file of readdirSync(folder).filter((name) => name.endsWith(".tgz"))) {
    const packed = readFileSync(join(folder, file));
    files.set(file, packed);
    const manifest = manifestOf(packed);
    manifests.set(manifest.name, {
      ...manifest,
      file,
      integrity: `sha512-${createHash("sha512").update(packed).digest("base64")}`,
    });
  }
  const server = createServer((request, response) => {
    const path = decodeURIComponent(request.url ?? "").slice(1);
    const file = files.get(path);
    if (file !== undefined) {
      response.end(file);
      return;
    }
    const found = manifests.get(path);
    if (found === undefined) {
      response.writeHead(404, { "Content-Type": "application/json" }).end("{}");
      return;
    }
    const { file: name, integrity, ...manifest } = found;
    response.setHeader("Content-Type", "application/json");
    response.end(
      JSON.stringify({
        name: manifest.name,
        "dist-tags": { latest: manifest.version },
        time: { [manifest.version]: "2020-01-01T00:00:00.000Z" }, // Package managers refuse what is new.
        versions: {
          [manifest.version]: {
            ...manifest,
            dist: { tarball: `http://${request.headers.host ?? ""}/${name}`, integrity },
          },
        },
      }),
    );
  }).listen(port, host);
  await once(server, "listening");
  return {
    server,
    port: (server.address() as { port: number }).port,
    versions: new Map([...manifests].map(([name, { version }]) => [name, version])),
  };
}

if (import.meta.main) {
  const [folder = "", port = ""] = process.argv.slice(2);
  await startRegistry(folder, Number(port), "0.0.0.0");
}
