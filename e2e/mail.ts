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
}

async function read<T>(path: string): Promise<T> {
  const { stdout } = await promisify(execFile)("docker", ["port", mailContainer, "8025/tcp"]);
  const response = await fetch(`http://${stdout.trim()}/api/v1/${path}`);
  if (!response.ok) {
    throw new Error(`${path}: ${String(response.status)} ${await response.text()}`);
  }
  return (await response.json()) as T;
}

/** The messages to an address, the newest first. */
async function messagesTo(address: string): Promise<readonly Summary[]> {
  return (await read<{ messages: readonly Summary[] }>(`search?query=${encodeURIComponent(`to:"${address}"`)}`)).messages;
}

/** Waits until an address has got this many messages, and returns the newest. */
export async function mailTo(address: string, count = 1): Promise<Mail> {
  await expect.poll(async () => (await messagesTo(address)).length, { message: `email to ${address}`, timeout: 30_000 }).toBe(count);
  const [newest] = await messagesTo(address);
  const { Subject, From, Text, HTML, Attachments } = await read<Content>(`message/${newest?.ID ?? ""}`);
  return { subject: Subject, from: `${From.Name} <${From.Address}>`, text: Text, html: HTML, link: /https?:\S+#\S+/.exec(Text)?.[0] ?? "", files: Attachments.map(({ FileName }) => FileName) };
}

/** Whether an address has got nothing until now. */
export const hasNoMail = async (address: string) => (await messagesTo(address)).length === 0;
