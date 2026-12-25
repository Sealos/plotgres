/**
 * Whether this is the demo on the website, where the server runs in the browser and the
 * visitor is signed in from the start. It is the only thing that the web app knows about
 * the demo, and only for what the server cannot answer. Constant at build time, so other
 * builds contain nothing of it.
 */
export const inDemo = import.meta.env.MODE === "demo";

/** As whom a visitor of the demo can look, though they are no administrator. web/demo/src/people.ts lets them. */
export const demoPeople = [
  { name: "Lena Brandt", email: "lena@example.com" },
  { name: "Marco Rossi", email: "marco@example.com" },
] as const;
