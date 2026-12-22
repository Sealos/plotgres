// Completes the first-run setup, creates one user per role and prints what to use.
import { accounts, sample, url } from "./environment.ts";

async function post(path: string, body: unknown, cookie = ""): Promise<string> {
  const response = await fetch(url + path, {
    method: "POST",
    headers: { "Content-Type": "application/json", Cookie: cookie },
    body: JSON.stringify(body),
  });
  if (!response.ok) {
    throw new Error(`POST ${path}: ${String(response.status)} ${await response.text()}`);
  }
  return response.headers.get("Set-Cookie")?.split(";")[0] ?? "";
}

const session = await post("/api/setup", { ...accounts.administrator, token: process.env.SETUP_TOKEN });
for (const role of ["editor", "viewer"] as const) {
  await post("/api/users", { ...accounts[role], role }, session);
}

console.log(`
Plotgres is running at ${url}
${Object.entries(accounts)
  .map(([role, { email, password }]) => `  ${role.padEnd(14)} ${email.padEnd(20)} ${password}`)
  .join("\n")}

Sample database "${sample.database}", host ${sample.host}, port ${String(sample.port)}
  From this machine: host ${sample.local.host}, port ${String(sample.local.port)}
  read-only      ${sample.reader.user.padEnd(20)} ${sample.reader.password}
  can write      ${sample.writer.user.padEnd(20)} ${sample.writer.password}
`);
