import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const chrome =
  process.env.CHROME ??
  (process.platform === "darwin" ? "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" : "google-chrome");

export interface Page {
  /** Sends a command of the Chrome DevTools Protocol. */
  send: <T = unknown>(method: string, parameters?: object) => Promise<T>;
  on: (method: string, listener: (parameters: any) => void) => void;
  /** Runs JavaScript in the page and returns its result. */
  evaluate: <T>(expression: string) => Promise<T>;
  /** Opens an address and waits until it has loaded and drawn. */
  open: (url: string) => Promise<void>;
  resize: (width: number, height: number, scale?: number) => Promise<void>;
  setTheme: (theme: "light" | "dark", reducedMotion?: boolean) => Promise<void>;
}

/** Runs a task with a page in headless Chrome that starts without any stored data. */
export async function withPage(task: (page: Page) => Promise<void>): Promise<void> {
  const profile = mkdtempSync(join(tmpdir(), "plotgres-website-"));
  const browser = spawn(
    chrome,
    [
      "--headless=new",
      "--remote-debugging-port=0",
      `--user-data-dir=${profile}`,
      "--no-first-run",
      "--disable-background-networking",
      "--hide-scrollbars",
      "about:blank",
    ],
    { stdio: ["ignore", "ignore", "pipe"] },
  );
  const exited = new Promise((done) => {
    browser.once("exit", done);
    browser.once("error", done); // It could not be started.
  });
  try {
    const port = await new Promise<string>((found, failed) => {
      let output = "";
      browser.stderr.on("data", (chunk) => {
        output += chunk;
        const match = /ws:\/\/[^:]+:(\d+)\//.exec(output);
        if (match?.[1] !== undefined) {
          found(match[1]);
        }
      });
      browser.once("error", failed);
      browser.once("exit", () => failed(new Error(`Chrome did not start: ${output}`)));
    });
    const targets = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()) as {
      type: string;
      webSocketDebuggerUrl: string;
    }[];
    const socket = new WebSocket(targets.find(({ type }) => type === "page")!.webSocketDebuggerUrl);
    await new Promise((opened) => socket.addEventListener("open", opened, { once: true }));

    let id = 0;
    const waiting = new Map<number, { resolve: (value: any) => void; reject: (error: Error) => void }>();
    const listeners = new Map<string, ((parameters: any) => void)[]>();
    socket.addEventListener("message", ({ data }) => {
      const message = JSON.parse(String(data));
      if (message.id === undefined) {
        listeners.get(message.method)?.forEach((listener) => listener(message.params));
        return;
      }
      const request = waiting.get(message.id);
      waiting.delete(message.id);
      if (message.error) {
        request?.reject(new Error(message.error.message));
      } else {
        request?.resolve(message.result);
      }
    });

    // Without this, a crash of Chrome would leave the requests waiting for ever.
    const crashed = new Promise<never>((_, reject) => {
      socket.addEventListener("close", () => reject(new Error("Chrome closed the connection")), { once: true });
    });

    const page: Page = {
      send: (method, parameters = {}) =>
        new Promise((resolve, reject) => {
          waiting.set(++id, { resolve, reject });
          socket.send(JSON.stringify({ id, method, params: parameters }));
        }),
      on: (method, listener) => {
        listeners.set(method, [...(listeners.get(method) ?? []), listener]);
      },
      evaluate: async <T>(expression: string) => {
        const { result, exceptionDetails } = await page.send<any>("Runtime.evaluate", {
          expression,
          awaitPromise: true,
          returnByValue: true,
        });
        if (exceptionDetails) {
          throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
        }
        return result.value as T;
      },
      open: async (url) => {
        const loaded = new Promise<void>((resolve) => {
          const listener = () => {
            listeners.set(
              "Page.loadEventFired",
              listeners.get("Page.loadEventFired")!.filter((other) => other !== listener),
            );
            resolve();
          };
          page.on("Page.loadEventFired", listener);
        });
        const { errorText } = await page.send<{ errorText?: string }>("Page.navigate", { url });
        if (errorText !== undefined) {
          throw new Error(`${url} cannot be opened: ${errorText}`);
        }
        await loaded;
        await page.evaluate("new Promise((done) => setTimeout(done, 700))");
      },
      resize: async (width, height, scale = 1) => {
        await page.send("Emulation.setDeviceMetricsOverride", {
          width,
          height,
          deviceScaleFactor: scale,
          mobile: width < 600,
        });
      },
      setTheme: async (theme, reducedMotion = false) => {
        await page.send("Emulation.setEmulatedMedia", {
          features: [
            { name: "prefers-color-scheme", value: theme },
            { name: "prefers-reduced-motion", value: reducedMotion ? "reduce" : "no-preference" },
          ],
        });
      },
    };
    crashed.catch(() => {});
    await Promise.all(["Page.enable", "Runtime.enable", "Network.enable"].map((method) => page.send(method)));
    await Promise.race([task(page), crashed]);
    socket.close();
  } finally {
    browser.kill();
    await exited;
    rmSync(profile, { recursive: true, force: true, maxRetries: 5 });
  }
}
