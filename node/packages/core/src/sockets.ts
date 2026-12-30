/*
 * The connections of the server to everything outside: PostgreSQL, SMTP, sign-in providers and the rest. Go cannot open
 * any itself. internal/sockets/node_js.go is the other half: it decides nothing here, but has checked each address.
 */
import { lookup } from "node:dns";
import { isIP, Socket } from "node:net";

/** What Go adds to `Sockets`. Each is about the connection with this number, or about a question for a name. */
export interface SocketEvents {
  opened: (id: number) => void;
  received: (id: number, bytes: Uint8Array) => void;
  /** After `write` returned false: there is room again. */
  drained: (id: number) => void;
  /** The other side sends nothing more. */
  ended: (id: number) => void;
  /** Nothing follows after this. */
  failed: (id: number, code: string, message: string) => void;
  found: (id: number, code: string | null, addresses: string[]) => void;
}

/** What Go calls. */
export interface Sockets {
  /** Without a port, `host` is the path of a Unix socket. */
  open: (id: number, host: string, port: number) => void;
  /** Returns whether there is room for more. */
  write: (id: number, bytes: Uint8Array) => boolean;
  pause: (id: number) => void;
  resume: (id: number) => void;
  end: (id: number) => void;
  close: (id: number) => void;
  lookup: (id: number, name: string) => void;
}

/** How long a connection that Go closed can take to send what was written before. */
const lingerMilliseconds = 5000;

export function createSockets(): Sockets & { count: () => number } {
  const open = new Map<number, Socket>();
  const sockets: Sockets & Partial<SocketEvents> & { count: () => number } = {
    count: () => open.size,
    open(id, host, port) {
      if (port !== 0 && isIP(host) === 0) {
        throw new Error("Only an address can be dialled."); // Node would look it up, and nobody would check where it leads.
      }
      // Without allowHalfOpen, Node would answer the end of the other side with its own.
      const socket = new Socket({ allowHalfOpen: true });
      open.set(id, socket);
      let ended = false;
      let failure: NodeJS.ErrnoException | undefined;
      socket.setNoDelay(true);
      socket.setKeepAlive(true, 15_000);
      socket
        .on("connect", () => sockets.opened?.(id))
        .on("data", (bytes) => sockets.received?.(id, bytes as Uint8Array))
        .on("drain", () => sockets.drained?.(id))
        .on("end", () => {
          ended = true;
          sockets.ended?.(id);
        })
        .on("error", (error) => {
          failure = error;
        })
        .on("close", () => {
          open.delete(id);
          if (failure !== undefined || !ended) {
            sockets.failed?.(id, failure?.code ?? "ECONNRESET", failure?.message ?? "the connection was closed");
          }
        });
      if (port === 0) {
        socket.connect(host);
      } else {
        socket.connect(port, host);
      }
    },
    write: (id, bytes) => open.get(id)?.write(bytes) ?? true, // If it is gone, `failed` says so.
    pause: (id) => {
      open.get(id)?.pause();
    },
    resume: (id) => {
      open.get(id)?.resume();
    },
    end: (id) => {
      open.get(id)?.end();
    },
    close(id) {
      const socket = open.get(id);
      if (socket === undefined) {
        return;
      }
      socket.removeAllListeners("data");
      if (socket.connecting) {
        socket.destroy();
        return;
      }
      const timer = setTimeout(() => {
        socket.destroy();
      }, lingerMilliseconds);
      socket.once("close", () => {
        clearTimeout(timer);
      });
      socket.end(() => {
        socket.destroy();
      });
    },
    lookup(id, name) {
      lookup(name, { all: true }, (error, addresses) => {
        // Node says null, and not undefined, if there is no error.
        sockets.found?.(
          id,
          error === null ? null : (error.code ?? "EAI_FAIL"),
          error === null ? addresses.map(({ address }) => address) : [],
        );
      });
    },
  };
  return sockets;
}
