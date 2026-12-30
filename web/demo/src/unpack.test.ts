import { expect, test } from "vitest";

import { unpack } from "./unpack";

const whole = new Uint8Array(100_000).map((_, index) => index % 251);
/** Sends the bytes in pieces, the first of which is too short to tell what it is. */
const inPieces = (bytes: Uint8Array<ArrayBuffer>) =>
  new ReadableStream<Uint8Array<ArrayBuffer>>({
    start: (controller) => {
      controller.enqueue(bytes.slice(0, 1));
      controller.enqueue(bytes.slice(1, 300));
      controller.enqueue(bytes.slice(300));
      controller.close();
    },
  });

const packed = new Uint8Array(
  await new Response(inPieces(whole).pipeThrough(new CompressionStream("gzip"))).arrayBuffer(),
);
const sizes = { packed: packed.length, whole: whole.length };

test.each([
  ["compressed", packed],
  ["already unpacked by the browser", whole],
])("a file that arrives %s", async (_, bytes) => {
  let loaded = 0;
  const parts: number[] = [];
  const reader = (
    await unpack(inPieces(bytes), sizes, (more) => {
      loaded += more;
    })
  ).getReader();
  for (let part = await reader.read(); !part.done; part = await reader.read()) {
    parts.push(...part.value);
  }
  expect(parts).toEqual([...whole]);
  expect(loaded).toBeCloseTo(packed.length);
});

test.each([
  ["compressed file that is too short", packed.slice(0, -400)],
  ["unpacked file that is too short", whole.slice(0, -1)],
  ["page in the place of the file", new TextEncoder().encode("<!doctype html>".repeat(100))],
])("a %s fails", async (_, bytes) => {
  await expect(new Response(await unpack(inPieces(bytes), sizes, () => undefined)).arrayBuffer()).rejects.toThrow();
});
