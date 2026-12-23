/* Lets one PGlite read from another in the same thread, as a file whose content is the answer to a query. */
import type { PGlite } from "@electric-sql/pglite";

const ioError = 29;
/** Any number that Emscripten does not use for its own devices. */
const major = 200;
let minor = 0;

interface Reading {
  answer?: Uint8Array;
  at?: number;
}

/** The part of Emscripten that this needs, which PGlite does not describe completely. */
interface Files {
  ErrnoError: new (code: number) => Error;
  makedev: (major: number, minor: number) => number;
  registerDevice: (device: number, operations: object) => void;
  mkdirTree: (path: string) => void;
  mkdev: (path: string, mode: number, device: number) => void;
}

/** Runs one statement and returns what COPY sent. It does not wait for anything, because the reader cannot. */
function copy(source: PGlite, sql: string): Uint8Array {
  const text = new TextEncoder().encode(`${sql}\0`);
  const message = new Uint8Array(5 + text.length);
  message[0] = "Q".charCodeAt(0);
  new DataView(message.buffer).setUint32(1, 4 + text.length);
  message.set(text, 5);

  const received = source.execProtocolRawSync(message);
  const view = new DataView(received.buffer, received.byteOffset, received.byteLength);
  const rows: Uint8Array[] = [];
  let size = 0;
  for (let at = 0; at < received.length;) {
    const end = at + 1 + view.getUint32(at + 1);
    const body = received.subarray(at + 5, end);
    const kind = String.fromCharCode(received[at] ?? 0);
    if (kind === "E") {
      throw new Error(new TextDecoder().decode(body).replaceAll("\0", " "));
    }
    if (kind === "d") {
      rows.push(body);
      size += body.length;
    }
    at = end;
  }
  const answer = new Uint8Array(size);
  let filled = 0;
  for (const row of rows) {
    answer.set(row, filled);
    filled += row.length;
  }
  return answer;
}

/** Makes a file in `reader`. Each time that it is opened and read, `source` is asked again. */
export function mount(reader: PGlite, path: string, source: PGlite, query: string) {
  const files = reader.Module.FS as unknown as Files;
  const device = files.makedev(major, minor++);
  files.registerDevice(device, {
    read: (stream: Reading, buffer: Int8Array, offset: number, length: number) => {
      try {
        stream.answer ??= copy(source, `COPY (${query}) TO STDOUT`);
      } catch (error) {
        console.error(`${path} could not be read from the other database.`, error);
        throw new files.ErrnoError(ioError);
      }
      const at = stream.at ?? 0;
      const part = stream.answer.subarray(at, at + length);
      buffer.set(part, offset);
      stream.at = at + part.length;
      return part.length;
    },
  });
  files.mkdirTree(path.slice(0, path.lastIndexOf("/")));
  files.mkdev(path, 0o444, device);
}
