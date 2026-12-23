/** The server for the pictures of a map that an administrator chose. */
export interface Tiles {
  url: string;
  makers: readonly { text: string; href?: string }[];
}

/** Turns "© Someone https://example.com" into a link with the text before it. */
export function readMakers(text: string): Tiles["makers"] {
  return [...text.matchAll(/[\s,]*(\S[^]*?)\s+(https:\/\/[^\s,]+)|[\s,]*(\S[^]*)$/g)].map(([, before, href, rest]) =>
    (before !== undefined && href !== undefined ? { text: before, href } : { text: rest ?? "" }));
}

async function load(): Promise<Tiles | null> {
  const response = await fetch("/api/map", { credentials: "omit" });
  if (!response.ok) {
    throw new Error("The settings of maps could not be loaded");
  }
  const { tiles_url: url, attribution } = (await response.json()) as { tiles_url: string; attribution: string };
  return url === "" ? null : { url, makers: readMakers(attribution) };
}

let known: Promise<Tiles | null> | undefined;

/** Null without such a server: then the outlines that come with Plotgres are below the places. */
export function loadBackground(): Promise<Tiles | null> {
  known ??= load().catch(() => {
    known = undefined; // The next map tries again.
    return null;
  });
  return known;
}
