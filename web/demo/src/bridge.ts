/*
 * Lets one PGlite read from another in the same thread, as a file whose content is the answer
 * to a query. Nothing can wait here: PostgreSQL reads the file in the middle of its work, and
 * the thread does nothing else until it has it.
 */
import type { PGlite } from "@electric-sql/pglite";

/** EIO of Emscripten. PostgreSQL then ends the statement with an error of its own. */
const ioError = 29;
/** Any number that Emscripten does not use for its own devices. */
const major = 200;
let minor = 0;

/**
 * As postgres_fdw does it, so that values arrive exactly, whatever somebody set in a session.
 * In one message with COPY, they are gone after it.
 */
const settings =
  "SET LOCAL datestyle = ISO; SET LOCAL intervalstyle = postgres; SET LOCAL extra_float_digits = 3; SET LOCAL timezone = 'UTC'; ";

/** The part of Emscripten that this needs, which PGlite does not describe completely. */
interface Files {
  ErrnoError: new (code: number) => Error;
  makedev: (major: number, minor: number) => number;
  registerDevice: (device: number, operations: object) => void;
  mkdirTree: (path: string) => void;
  mkdev: (path: string, mode: number, device: number) => void;
}

/** A file while it is open. */
interface Reading {
  answer?: Uint8Array;
  at?: number;
}

/** Parts of an error of PostgreSQL by their letters: C is the code, M the message, D the detail and H the hint. */
export type ErrorFields = Record<string, string>;

class RefusedError extends Error {
  readonly fields: ErrorFields;

  constructor(fields: ErrorFields) {
    super(fields.M);
    this.fields = fields;
  }
}

/** The code for a server that cannot be reached. */
const unreachable = "08001";

/** The end of each part of a message, and of the last one. */
const end = "\0";

function writeMessage(kind: string, text: string): Uint8Array<ArrayBuffer> {
  const body = new TextEncoder().encode(text + end);
  const message = new Uint8Array(5 + body.length);
  message[0] = kind.charCodeAt(0);
  new DataView(message.buffer).setUint32(1, 4 + body.length);
  message.set(body, 5);
  return message;
}

function* readMessages(bytes: Uint8Array) {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  for (let at = 0; at < bytes.length;) {
    const next = at + 1 + view.getUint32(at + 1);
    yield { kind: String.fromCharCode(view.getUint8(at)), body: bytes.subarray(at + 5, next) };
    at = next;
  }
}

export function join(parts: readonly Uint8Array[]): Uint8Array<ArrayBuffer> {
  const all = new Uint8Array(parts.reduce((size, { length }) => size + length, 0));
  let at = 0;
  for (const part of parts) {
    all.set(part, at);
    at += part.length;
  }
  return all;
}

/** What the query answers, as the text format of COPY. */
function copy(source: PGlite | undefined, query: string): Uint8Array {
  if (source === undefined) {
    throw new RefusedError({ C: unreachable, M: "could not connect to the other database" });
  }
  const rows: Uint8Array[] = [];
  for (const { kind, body } of readMessages(
    source.execProtocolRawSync(writeMessage("Q", `${settings}COPY (${query}) TO STDOUT`)),
  )) {
    if (kind === "E") {
      const parts = new TextDecoder()
        .decode(body)
        .split(end)
        .filter((part) => part !== "");
      throw new RefusedError(Object.fromEntries(parts.map((part) => [part.charAt(0), part.slice(1)])));
    }
    if (kind === "d") {
      rows.push(body);
    }
  }
  return join(rows);
}

/**
 * Makes a file in `reader`. Each time that it is opened and read, `source` is asked again.
 * Without a source, every attempt to read it fails.
 * If that fails, `onError` learns why, because for PostgreSQL it is only a file that cannot be read.
 */
export function mount(
  reader: PGlite,
  path: string,
  source: PGlite | undefined,
  query: string,
  onError?: (fields: ErrorFields) => void,
) {
  const files = reader.Module.FS as unknown as Files;
  const device = files.makedev(major, minor++);
  files.registerDevice(device, {
    read: (stream: Reading, buffer: Int8Array, offset: number, length: number) => {
      try {
        stream.answer ??= copy(source, query);
      } catch (error) {
        onError?.(error instanceof RefusedError ? error.fields : { C: "XX000", M: String(error) });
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

/**
 * Puts the error of the other database in the place of the one about the file. It looks like
 * one of postgres_fdw, so that Plotgres explains it as in an installation. `answer` is what
 * PostgreSQL sent since the file could not be read, and can begin in the middle of a message.
 */
export function explain(
  answer: Uint8Array<ArrayBuffer>,
  { C = "XX000", M = "", D, H }: ErrorFields,
): Uint8Array<ArrayBuffer> {
  const start = new TextDecoder("latin1").decode(answer).lastIndexOf(`SERROR${end}VERROR${end}C58030${end}`) - 5;
  if (start < 0) {
    return answer; // Something else went wrong afterwards.
  }
  const size = 1 + new DataView(answer.buffer, answer.byteOffset).getUint32(start + 1);
  const fields = [
    "SERROR",
    "VERROR",
    `C${C}`,
    `M${M}`,
    ...(D === undefined ? [] : [`D${D}`]),
    ...(H === undefined ? [] : [`H${H}`]),
    "Fconnection.c",
    C === unreachable ? "Rconnect_pg_server" : "Rpgfdw_report_error",
  ];
  return join([answer.subarray(0, start), writeMessage("E", fields.join(end) + end), answer.subarray(start + size)]);
}
