/** The sizes of a file in bytes, compressed and not. */
export interface Sizes {
  packed: number;
  whole: number;
}

/**
 * Unpacks a gzip file. If the server says that gzip is only its encoding, the browser has
 * unpacked it already. Only the first bytes tell, because Firefox does not do it for every
 * type. `onLoaded` gets how much more of the compressed file has arrived. The stream fails at
 * the end if the file had another size, because then it is not the file that was asked for.
 */
export async function unpack(
  body: ReadableStream<Uint8Array<ArrayBuffer>>,
  { packed, whole }: Sizes,
  onLoaded: (bytes: number) => void,
): Promise<ReadableStream<Uint8Array<ArrayBuffer>>> {
  const reader = body.getReader();
  let start = new Uint8Array();
  while (start.length < 2) {
    const { done, value } = await reader.read();
    if (done) {
      break;
    }
    const longer = new Uint8Array(start.length + value.length);
    longer.set(start);
    longer.set(value, start.length);
    start = longer;
  }
  const isPacked = start[0] === 0x1f && start[1] === 0x8b;
  let arrived = 0;
  const count = ({ length }: Uint8Array) => {
    arrived += length;
    onLoaded(isPacked ? length : (length * packed) / whole);
  };
  const all = new ReadableStream<Uint8Array<ArrayBuffer>>({
    start: (controller) => {
      count(start);
      controller.enqueue(start);
    },
    pull: async (controller) => {
      const { done, value } = await reader.read();
      if (done && arrived !== (isPacked ? packed : whole)) {
        controller.error(
          new Error(`A file has ${String(arrived)} bytes in place of ${String(isPacked ? packed : whole)}.`),
        );
      } else if (done) {
        controller.close();
      } else {
        count(value);
        controller.enqueue(value);
      }
    },
    cancel: (reason) => reader.cancel(reason),
  });
  return isPacked ? all.pipeThrough(new DecompressionStream("gzip")) : all;
}
