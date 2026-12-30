// Serves the built website as GitHub Pages does: without headers of
// our own, and with 404.html for what does not exist.
//
// Browsers apply the policy of a page not to its workers, but that of the answer with
// the worker, which GitHub Pages cannot send. Here it is sent, so that a test notices
// if a worker needs more than it should.
//
// With the cookie `encoding=gzip`, it says that .gz files are only encoded with gzip, so
// that the browser unpacks them. A server for files may do either.
//
// With the cookie `build=old`, the website is as it was before an update: the files of the
// demo have other names, which nobody finds without the cookie. As on GitHub Pages, browsers
// keep the page for ten minutes. They keep the scripts too with `build=old-scripts`.
//
// With the cookie `memory=little`, a database worker can start each program only once, as if
// there were no memory for a second PostgreSQL in it.
import { createReadStream, existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize } from "node:path";

const root = join(import.meta.dirname, "../../website/dist");
const base = "/";
const types: Record<string, string> = {
  ".css": "text/css",
  ".gz": "application/gzip",
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript",
  ".json": "application/json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".webp": "image/webp",
};
const workerPolicy = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; worker-src 'self'";

const assets = join(root, "demo/assets");
const names = existsSync(assets) ? readdirSync(assets).map((name) => name.replaceAll(".", "\\.")) : [];
/** What the files are called in each other. */
const anyName = new RegExp(`(?<![\\w.-])(?:${names.join("|")})(?![\\w.-])`, "g");
const old = "old-";

const littleMemory = `{
  const start = WebAssembly.instantiate;
  const known = new Set();
  let opens = false; // Making the files of an empty PostgreSQL needs its program several times.
  addEventListener("message", ({ data }) => { opens ||= data.type === "open"; });
  WebAssembly.instantiate = (program, imports) => {
    if (opens && program instanceof WebAssembly.Module && known.has(program)) {
      return Promise.reject(new RangeError("Out of memory"));
    }
    known.add(program);
    return start(program, imports);
  };
}
`;

createServer((request, response) => {
  const { pathname } = new URL(request.url ?? "/", "http://localhost");
  const build = /\bbuild=(old(?:-scripts)?)\b/.exec(request.headers.cookie ?? "")?.[1];
  const asked = decodeURI(pathname);
  // Each build has only its own files.
  const path =
    build === undefined ? asked : asked.replace("/demo/assets/", "/demo/assets/not-").replace(`/not-${old}`, "/");
  let file = join(root, normalize(path.slice(base.length)) + (path.endsWith("/") ? "/index.html" : ""));
  let status = 200;
  if (!path.startsWith(base) || !existsSync(file) || !statSync(file).isFile()) {
    file = join(root, "404.html");
    status = 404;
  }
  const isOld =
    build !== undefined && status === 200 && path.startsWith(`${base}demo/`) && /\.(?:html|js|css)$/.test(file);
  const isLimited = file.includes("database.worker-") && request.headers.cookie?.includes("memory=little") === true;
  const text =
    isOld || isLimited
      ? Buffer.from(
          (isLimited ? littleMemory : "") +
            (isOld ? readFileSync(file, "utf8").replaceAll(anyName, `${old}$&`) : readFileSync(file, "utf8")),
        )
      : undefined;
  const isKept = file.endsWith(".html") || (build === "old-scripts" && file.endsWith(".js"));
  response.writeHead(status, {
    "Content-Type": types[extname(file)] ?? "application/octet-stream",
    "Content-Length": text?.length ?? statSync(file).size,
    ...(build === undefined ? {} : { "Cache-Control": isKept ? "max-age=600" : "no-store" }),
    ...(file.endsWith(".gz") && request.headers.cookie?.includes("encoding=gzip")
      ? { "Content-Encoding": "gzip" }
      : {}),
    ...(file.includes(".worker-") ? { "Content-Security-Policy": workerPolicy } : {}),
  });
  if (text === undefined) {
    createReadStream(file).pipe(response);
  } else {
    response.end(text);
  }
}).listen(Number(process.env.DEMO_PORT ?? "8091"), "127.0.0.1");
