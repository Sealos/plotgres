import { ApiError, isAborted } from "./errors";

function parse(line: string): unknown {
  try {
    return JSON.parse(line) as unknown;
  } catch (cause) {
    throw new ApiError("invalid_stream", "The answer from Plotgres could not be read.", { cause });
  }
}

/**
 * Yields the values of a newline-delimited JSON body, in batches: all lines
 * that one network chunk completes. Rendering once per batch keeps large
 * results fast. Leaving the loop early cancels the download.
 */
export async function* readLines(body: ReadableStream<Uint8Array>): AsyncGenerator<unknown[]> {
  const reader = body.getReader();
  // Not fatal: a character split between chunks is held back, not replaced.
  const decoder = new TextDecoder();
  // The pieces of an unfinished line. Joining them once avoids copying a long
  // line again for each chunk.
  let pieces: string[] = [];
  let finished = false;

  try {
    for (;;) {
      const { done, value } = await reader.read();
      const lines = decoder.decode(value, { stream: !done }).split("\n");
      const batch: unknown[] = [];
      for (const [index, line] of lines.entries()) {
        pieces.push(line);
        // What follows the last line break is not a whole line yet.
        if (index < lines.length - 1 || done) {
          const complete = pieces.join("").trim();
          pieces = [];
          if (complete !== "") {
            batch.push(parse(complete));
          }
        }
      }
      if (batch.length > 0) {
        yield batch;
      }
      if (done) {
        finished = true;
        return;
      }
    }
  } catch (cause) {
    if (cause instanceof ApiError || isAborted(cause)) {
      throw cause;
    }
    throw new ApiError("connection_lost", "The connection to Plotgres was lost.", { cause });
  } finally {
    if (!finished) {
      await reader.cancel().catch(() => undefined);
    }
  }
}
