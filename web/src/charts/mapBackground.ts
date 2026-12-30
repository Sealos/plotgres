import { createContext } from "react";

import { onServer } from "../address";

/** The server for the pictures of a map that an administrator chose. */
export interface Tiles {
  url: string;
  makers: readonly { text: string; href?: string }[];
}

/** Turns "© Someone https://example.com" into a link with the text before it. */
export function readMakers(text: string): Tiles["makers"] {
  return [...text.matchAll(/[\s,]*(\S[^]*?)\s+(https:\/\/[^\s,]+)|[\s,]*(\S[^]*)$/g)].map(([, before, href, rest]) =>
    before !== undefined && href !== undefined ? { text: before, href } : { text: rest ?? "" },
  );
}

/** Reads what the server says about the pictures. Null means that there are none. */
export async function readTiles(response: Response): Promise<Tiles | null> {
  const { tiles_url: url, attribution } = (await response.json()) as { tiles_url: string; attribution: string };
  return url === "" ? null : { url, makers: readMakers(attribution) };
}

/** Asks once for all maps, and again after a failure. Without an answer, a map has the outlines that come with Plotgres. */
export function askOnce(ask: () => Promise<Tiles | null>): () => Promise<Tiles | null> {
  let known: Promise<Tiles | null> | undefined;
  return () => {
    known ??= ask().catch(() => {
      known = undefined; // The next map tries again.
      return null;
    });
    return known;
  };
}

/** Finds the pictures below a map. Whoever is signed in asks with their session, and the page of a public link with its link. */
export const MapBackgroundContext = createContext(
  askOnce(async () => {
    const response = await fetch(onServer("/api/map"));
    if (!response.ok) {
      throw new Error("The settings of maps could not be loaded");
    }
    return readTiles(response);
  }),
);
