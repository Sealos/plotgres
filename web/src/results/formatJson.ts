const maxLength = 1_000_000;
/** Each level of nesting indents everything inside it, which can grow without end. */
const maxFormattedLength = 4_000_000;

/**
 * Indents JSON without parsing its numbers: JSON.parse and JSON.stringify would
 * round 12345678901234567890 and drop the zeros of 1.50. Returns undefined if the
 * text is not JSON, or too long for indentation to help anyone.
 */
export function formatJson(text: string): string | undefined {
  if (text.length > maxLength) {
    return undefined;
  }
  try {
    JSON.parse(text);
  } catch {
    return undefined;
  }
  let output = "";
  let depth = 0;
  const lineBreak = () => `\n${"  ".repeat(depth)}`;

  // Strings are taken whole, so brackets inside them are not structure.
  for (const [token] of text.matchAll(/"[^"\\]*(?:\\.[^"\\]*)*"|[[{]\s*[\]}]|[[\]{},:]|[^\s"[\]{},:]+/g)) {
    switch (token) {
      case "{":
      case "[":
        depth += 1;
        output += token + lineBreak();
        break;
      case "}":
      case "]":
        depth -= 1;
        output += lineBreak() + token;
        break;
      case ",":
        output += token + lineBreak();
        break;
      case ":":
        output += ": ";
        break;
      default:
        output += /^[[{]/.test(token) ? token.replace(/\s/g, "") : token;
    }
    if (output.length > maxFormattedLength) {
      return undefined;
    }
  }
  return output;
}
