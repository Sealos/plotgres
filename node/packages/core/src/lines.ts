/** Returns a function that takes a text in parts, as UTF-8, and passes it on line by line. */
export function byLine(pass: (line: string) => void): (bytes: Uint8Array) => void {
  const decoder = new TextDecoder();
  let pending = "";
  return (bytes) => {
    const lines = (pending + decoder.decode(bytes, { stream: true })).split("\n");
    pending = lines.pop() ?? "";
    lines.forEach(pass);
  };
}
