import { readFileSync } from "node:fs";

interface Block {
  language: string;
  code: string;
  used: boolean;
}

interface Section {
  /** The headings that lead to it, below the title of the document, such as "Back up > With Compose". */
  path: string;
  text: string;
  blocks: Block[];
}

/** A page of the documentation, from which the commands are taken. */
export class Document {
  private readonly name: string;
  private readonly sections: Section[] = [];

  constructor(name: string) {
    this.name = name;
    const headings: string[] = [];
    let section: Section = { path: "", text: "", blocks: [] };
    let block: Block | undefined;
    for (const line of readFileSync(new URL(`../../docs/${name}`, import.meta.url), "utf8").split("\n")) {
      const heading = /^(#+) (.*)$/.exec(line);
      if (block !== undefined) {
        if (line === "```") {
          block = undefined;
        } else {
          block.code += `${line}\n`;
        }
      } else if (line.startsWith("```")) {
        block = { language: line.slice(3), code: "", used: false };
        section.blocks.push(block);
      } else if (heading !== null) {
        const depth = (heading[1] ?? "").length - 2;
        headings.splice(Math.max(depth, 0), Infinity, heading[2] ?? "");
        section = { path: headings.join(" > "), text: "", blocks: [] };
        this.sections.push(section);
      } else {
        section.text += `${line}\n`;
      }
    }
  }

  /** The code of a section in this language. `which` counts from 0. */
  code(path: string, language: string, which = 0): string {
    const block = this.find(path).blocks.filter((candidate) => candidate.language === language)[which];
    if (block === undefined) {
      throw new Error(`docs/${this.name}: "${path}" has no ${language} example number ${String(which + 1)}`);
    }
    block.used = true;
    return block.code;
  }

  /** A command inside of a sentence. */
  inline(path: string, start: string): string {
    const found = [...this.find(path).text.matchAll(/`([^`]+)`/g)]
      .map(([, code = ""]) => code)
      .find((code) => code.startsWith(start));
    if (found === undefined) {
      throw new Error(`docs/${this.name}: "${path}" has no command that starts with "${start}"`);
    }
    return found;
  }

  /** What a sentence says, such as a number. */
  says(path: string, pattern: RegExp): string {
    const found = pattern.exec(this.find(path).text)?.[1];
    if (found === undefined) {
      throw new Error(`docs/${this.name}: "${path}" does not say ${String(pattern)}`);
    }
    return found;
  }

  /** The table of a section with two columns, by the first one. */
  table(path: string): Record<string, string> {
    const rows = this.find(path)
      .text.split("\n")
      .filter((line) => line.startsWith("| "))
      .slice(1);
    return Object.fromEntries(
      rows.map((row) =>
        row
          .split("|")
          .slice(1, 3)
          .map((cell) => cell.trim().replaceAll("`", "")),
      ) as [string, string][],
    );
  }

  /** The examples that nobody followed. */
  unused(): string[] {
    return this.sections.flatMap(({ path, blocks }) =>
      blocks
        .filter(({ used }) => !used)
        .map(({ code }) => `docs/${this.name}, "${path}": ${code.split("\n")[0] ?? ""}`),
    );
  }

  private find(path: string): Section {
    const section = this.sections.find((candidate) => candidate.path === path);
    if (section === undefined) {
      throw new Error(`docs/${this.name} has no part "${path}"`);
    }
    return section;
  }
}

/** Fills in what the document asks to replace. It fails if the document has nothing like it any more. */
export function replacing(code: string, changes: Record<string, string>): string {
  for (const [from, to] of Object.entries(changes)) {
    if (!code.includes(from)) {
      throw new Error(`"${from}" is not in the example any more:\n${code}`);
    }
    code = code.replaceAll(from, to);
  }
  return code;
}
