import { execFile } from "node:child_process";
import { promisify } from "node:util";

import { mailContainer } from "./environment.ts";
import { expect } from "./fixtures.ts";

export interface Mail {
  subject: string;
  from: string;
  text: string;
  html: string;
  /** Of the link to choose a password. */
  link: string;
  /** The names of the files that came with it. */
  files: readonly string[];
  /** The pictures inside of the message, as addresses with their content, by the identifiers that the HTML has. */
  pictures: ReadonlyMap<string, string>;
}

interface Summary {
  ID: string;
}

interface Content {
  Subject: string;
  From: { Name: string; Address: string };
  Text: string;
  HTML: string;
  Attachments: readonly { FileName: string }[];
  Inline: readonly { PartID: string; ContentID: string; ContentType: string }[];
}

async function ask(path: string): Promise<Response> {
  const { stdout } = await promisify(execFile)("docker", ["port", mailContainer, "8025/tcp"]);
  const response = await fetch(`http://${stdout.trim()}/api/v1/${path}`);
  if (!response.ok) {
    throw new Error(`${path}: ${String(response.status)} ${await response.text()}`);
  }
  return response;
}

const read = async <T>(path: string) => (await (await ask(path)).json()) as T;

/** The messages to an address, the newest first. */
async function messagesTo(address: string): Promise<readonly Summary[]> {
  return (await read<{ messages: readonly Summary[] }>(`search?query=${encodeURIComponent(`to:"${address}"`)}`))
    .messages;
}

/** Waits until an address has got this many messages, and returns the newest. */
export async function mailTo(address: string, count = 1): Promise<Mail> {
  await expect
    .poll(async () => (await messagesTo(address)).length, { message: `email to ${address}`, timeout: 30_000 })
    .toBe(count);
  const [newest] = await messagesTo(address);
  const { Subject, From, Text, HTML, Attachments, Inline } = await read<Content>(`message/${newest?.ID ?? ""}`);
  const pictures = new Map<string, string>();
  for (const { PartID, ContentID, ContentType } of Inline) {
    const content = Buffer.from(await (await ask(`message/${newest?.ID ?? ""}/part/${PartID}`)).arrayBuffer());
    pictures.set(ContentID, `data:${ContentType};base64,${content.toString("base64")}`);
  }
  return {
    subject: Subject,
    from: `${From.Name} <${From.Address}>`,
    text: Text,
    html: HTML,
    link: /https?:\S+#\S+/.exec(Text)?.[0] ?? "",
    files: Attachments.map(({ FileName }) => FileName),
    pictures,
  };
}

/** Whether an address has got nothing until now. */
export const hasNoMail = async (address: string) => (await messagesTo(address)).length === 0;
