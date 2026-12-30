import { expect, it, vi } from "vitest";

import { readLines } from "./ndjson";

function bodyOf(chunks: Uint8Array[], onCancel = () => undefined): ReadableStream<Uint8Array> {
  return new ReadableStream({
    pull(controller) {
      const chunk = chunks.shift();
      if (chunk === undefined) {
        controller.close();
      } else {
        controller.enqueue(chunk);
      }
    },
    cancel: onCancel,
  });
}

const encode = (text: string) => new TextEncoder().encode(text);

async function collect(body: ReadableStream<Uint8Array>): Promise<unknown[][]> {
  const batches: unknown[][] = [];
  for await (const batch of readLines(body)) {
    batches.push(batch);
  }
  return batches;
}

const values = [["9007199254740993", null, ""], ["naïve 🐘", "a\nb"], { done: true }];
const text = values.map((value) => `${JSON.stringify(value)}\n`).join("");

it.each([1, 2, 3, 7, 1000])("reads the same values from chunks of %i bytes", async (size) => {
  const bytes = encode(text);
  const chunks = [];
  for (let start = 0; start < bytes.length; start += size) {
    chunks.push(bytes.slice(start, start + size));
  }
  expect((await collect(bodyOf(chunks))).flat()).toEqual(values);
});

it("yields one batch per chunk that completes lines", async () => {
  expect(await collect(bodyOf([encode("1\n2\n3"), encode("0"), encode("\n4\n")]))).toEqual([
    [1, 2],
    [30, 4],
  ]);
});

it("accepts blank lines, CRLF and a last line without a break", async () => {
  expect((await collect(bodyOf([encode("1\r\n\n2")]))).flat()).toEqual([1, 2]);
});

it("fails on a line that was cut off", async () => {
  await expect(collect(bodyOf([encode('1\n["a')]))).rejects.toMatchObject({ code: "invalid_stream" });
});

it("reports a connection lost half way, after the rows that arrived", async () => {
  let pulls = 0;
  const body = new ReadableStream<Uint8Array>({
    pull(controller) {
      pulls += 1;
      if (pulls === 1) {
        controller.enqueue(encode("1\n"));
      } else {
        controller.error(new TypeError("network error"));
      }
    },
  });
  const lines = readLines(body);
  expect((await lines.next()).value).toEqual([1]);
  await expect(lines.next()).rejects.toMatchObject({ code: "connection_lost" });
});

it("cancels the download when the reader stops early", async () => {
  const cancelled = vi.fn();
  for await (const batch of readLines(bodyOf([encode("1\n"), encode("2\n"), encode("3\n")], cancelled))) {
    expect(batch).toEqual([1]);
    break;
  }
  expect(cancelled).toHaveBeenCalledOnce();
});

it("fails on malformed UTF-8 instead of changing the value", async () => {
  const bytes = new Uint8Array([...encode('1\n"'), 0xff, ...encode('"\n')]);
  await expect(collect(bodyOf([bytes.slice(0, 2), bytes.slice(2)]))).rejects.toMatchObject({ code: "invalid_stream" });
  // Cut in the middle of a character.
  await expect(collect(bodyOf([encode("1\n"), new Uint8Array([0xe2, 0x82])]))).rejects.toMatchObject({
    code: "invalid_stream",
  });
});
