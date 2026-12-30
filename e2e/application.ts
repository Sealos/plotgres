// An application with an MCP client, which knows nothing of Plotgres but the address of the MCP server. It follows the
// specification of 2026-07-28: https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization
import { createHash, randomBytes } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";

import { url } from "./environment.ts";

const resource = `${url}/api/mcp`;

/** Where the description of an issuer is, by RFC 8414: between the host and the path. */
function describedAt(issuer: string) {
  const { origin, pathname } = new URL(issuer);
  return `${origin}/.well-known/oauth-authorization-server${pathname.replace(/\/$/, "")}`;
}

interface Tokens {
  access_token: string;
  refresh_token: string;
}

async function json<T>(address: string, init?: RequestInit): Promise<T> {
  const response = await fetch(address, init);
  if (!response.ok) {
    throw new Error(`${address} answers ${String(response.status)}: ${await response.text()}`);
  }
  return (await response.json()) as T;
}

/** Starts an application that has a document about itself and waits for the code at the same port. */
export async function startApplication({ state = randomBytes(16).toString("hex") } = {}) {
  const name = `Assistant ${randomBytes(3).toString("hex")}`;
  let answer: URLSearchParams | undefined;
  let host = "";
  const server = createServer((request, response) => {
    const asked = new URL(request.url ?? "/", "http://localhost");
    if (asked.pathname === "/client.json") {
      response.setHeader("Content-Type", "application/json").end(
        JSON.stringify({
          client_id: `http://${host}/client.json`,
          client_name: name,
          redirect_uris: ["http://localhost/callback"],
          token_endpoint_auth_method: "none",
        }),
      );
    } else if (asked.pathname === "/callback") {
      answer = asked.searchParams;
      response
        .setHeader("Content-Type", "text/html")
        .end("<!doctype html><link rel=icon href=data:,><title>Application</title><p>The application is connected.");
    } else {
      response.writeHead(404).end();
    }
  });
  // The server of Plotgres is in a container, so it does not reach an address of only this machine.
  await new Promise<void>((resolve) => {
    server.listen(0, () => {
      resolve();
    });
  });
  const { port } = server.address() as AddressInfo;
  host = `application.localhost:${String(port)}`;
  const clientId = `http://${host}/client.json`;
  const redirect = `http://localhost:${String(port)}/callback`;
  const verifier = randomBytes(32).toString("base64url");
  let issuer = "";
  let tokenEndpoint = "";
  let tokens: Tokens | undefined;

  const ask = (body: object, token?: string) =>
    fetch(resource, {
      method: "POST",
      body: JSON.stringify(body),
      headers: {
        "Content-Type": "application/json",
        ...(token === undefined ? {} : { Authorization: `Bearer ${token}` }),
      },
    });
  const askForTokens = async (values: Record<string, string>) => {
    tokens = await json<Tokens>(tokenEndpoint, {
      method: "POST",
      body: new URLSearchParams({ ...values, client_id: clientId, resource }),
    });
  };

  return {
    name,
    host,
    /** Finds out where people sign in, and returns the address to open. Nothing if that is not possible. */
    async discover(): Promise<string | undefined> {
      const refused = await ask({ jsonrpc: "2.0", id: 1, method: "tools/list" });
      const about = /resource_metadata="([^"]+)"/.exec(refused.headers.get("WWW-Authenticate") ?? "")?.[1];
      if (refused.status !== 401 || about === undefined) {
        return undefined;
      }
      const described = await json<{ resource: string; authorization_servers: string[]; scopes_supported: string[] }>(
        about,
      );
      if (described.resource !== resource) {
        throw new Error(`the description is about ${described.resource}`);
      }
      issuer = described.authorization_servers[0] ?? "";
      const metadata = await json<Record<string, unknown>>(describedAt(issuer));
      if (
        metadata.issuer !== issuer ||
        metadata.client_id_metadata_document_supported !== true ||
        !(metadata.code_challenge_methods_supported as string[]).includes("S256")
      ) {
        throw new Error(`the server cannot do what is needed: ${JSON.stringify(metadata)}`);
      }
      tokenEndpoint = String(metadata.token_endpoint);
      return `${String(metadata.authorization_endpoint)}?${new URLSearchParams({
        response_type: "code",
        client_id: clientId,
        redirect_uri: redirect,
        state,
        scope: described.scopes_supported.join(" "),
        resource,
        code_challenge: createHash("sha256").update(verifier).digest("base64url"),
        code_challenge_method: "S256",
      }).toString()}`;
    },
    async fetchTokens() {
      if (answer?.get("state") !== state || answer.get("iss") !== issuer) {
        throw new Error(`this is no answer to what was asked: ${String(answer)}`);
      }
      await askForTokens({
        grant_type: "authorization_code",
        code: answer.get("code") ?? "",
        redirect_uri: redirect,
        code_verifier: verifier,
      });
    },
    refresh: () => askForTokens({ grant_type: "refresh_token", refresh_token: tokens?.refresh_token ?? "" }),
    /** Uses a tool, and returns its answer, or nothing if the token does not work. */
    async use(tool: string, given: object): Promise<string | undefined> {
      const response = await ask(
        { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: tool, arguments: given } },
        tokens?.access_token,
      );
      if (response.status === 401) {
        return undefined;
      }
      const { result } = (await response.json()) as { result: { content: { text: string }[] } };
      return result.content[0]?.text;
    },
    stop: () =>
      new Promise<void>((resolve) => {
        server.closeAllConnections();
        server.close(() => {
          resolve();
        });
      }),
  };
}
