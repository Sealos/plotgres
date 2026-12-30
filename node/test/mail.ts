import { once } from "node:events";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { createServer as createTLSServer, type Server } from "node:tls";

const { TEST_CERTIFICATES: certificates = "" } = process.env;

/** An email server with TLS that keeps what it gets. `authority` is a file with whoever signed its certificate. */
export async function startMailServer(): Promise<{ server: Server; port: number; mails: string[]; authority: string }> {
  const mails: string[] = [];
  const server = createTLSServer(
    { key: readFileSync(join(certificates, "server.key")), cert: readFileSync(join(certificates, "server.pem")) },
    (socket) => {
      let text = "";
      let isMessage = false;
      socket.on("error", () => undefined);
      socket.write("220 localhost\r\n");
      socket.setEncoding("utf8").on("data", (part: string) => {
        text += part;
        for (let end: number; (end = text.indexOf(isMessage ? "\r\n.\r\n" : "\r\n")) >= 0;) {
          const line = text.slice(0, end);
          text = text.slice(end + (isMessage ? 5 : 2));
          if (isMessage) {
            mails.push(line);
            isMessage = false;
            socket.write("250 taken\r\n");
          } else if (line === "DATA") {
            isMessage = true;
            socket.write("354 go on\r\n");
          } else {
            socket.write(line === "QUIT" ? "221 bye\r\n" : "250 ok\r\n");
          }
        }
      });
    },
  ).listen(0, "127.0.0.1");
  await once(server, "listening");
  return {
    server,
    port: (server.address() as { port: number }).port,
    mails,
    authority: join(certificates, "authority.pem"),
  };
}
