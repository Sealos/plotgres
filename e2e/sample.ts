import { Client } from "pg";

import { sample } from "./environment.ts";

/** A direct connection to the sample database, which closes at the end of the block. */
export async function connect(login: { user: string; password: string }) {
  const client = new Client({
    ...sample.local,
    ...login,
    database: sample.database,
    // The certificate was made for this run, so no authority vouches for it.
    ssl: { rejectUnauthorized: false },
  });
  await client.connect();
  return { client, [Symbol.asyncDispose]: () => client.end() };
}
