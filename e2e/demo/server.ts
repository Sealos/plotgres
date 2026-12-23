// Serves the built website as GitHub Pages does: below /plotgres/, without headers of
// our own, and with 404.html for what does not exist.
//
// Browsers apply the policy of a page not to its workers, but that of the answer with
// the worker, which GitHub Pages cannot send. Here it is sent, so that a test notices
// if a worker needs more than it should.
//
// With the cookie `encoding=gzip`, it says that .gz files are only encoded with gzip, so
// that the browser unpacks them. A server for files may do either.
import { createReadStream, existsSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize } from "node:path";

const root = join(import.meta.dirname, "../../website/dist");
const base = "/plotgres/";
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
const workerPolicy =
  "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; worker-src 'self'";

createServer((request, response) => {
  const { pathname } = new URL(request.url ?? "/", "http://localhost");
  const path = decodeURI(pathname);
  let file = join(root, normalize(path.slice(base.length)) + (path.endsWith("/") ? "/index.html" : ""));
  let status = 200;
  if (!path.startsWith(base) || !existsSync(file) || !statSync(file).isFile()) {
    file = join(root, "404.html");
    status = 404;
  }
  response.writeHead(status, {
    "Content-Type": types[extname(file)] ?? "application/octet-stream",
    "Content-Length": statSync(file).size,
    ...(file.endsWith(".gz") && request.headers.cookie?.includes("encoding=gzip") ? { "Content-Encoding": "gzip" } : {}),
    ...(file.includes(".worker-") ? { "Content-Security-Policy": workerPolicy } : {}),
  });
  createReadStream(file).pipe(response);
}).listen(Number(process.env.DEMO_PORT ?? "8091"), "127.0.0.1");
