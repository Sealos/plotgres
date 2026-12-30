/** How the page asks the server: with a public link, or with a token that another site signed. */
export interface Door {
  /** Where the addresses begin. */
  base: string;
  headers: () => Readonly<Record<string, string>>;
  /** Waits for a new token after the old one ended. False if there is none. */
  renew?: (signal: AbortSignal) => Promise<boolean>;
}

export const publicDoor = (token: string): Door => ({
  base: "/api/public",
  headers: () => ({ "Plotgres-Link": token }),
});

/** What the page around this one gets when a new token is needed. docs/embedding.md describes both messages. */
export interface TokenNeededMessage {
  type: "plotgres:token-needed";
}

/** What it answers. */
export interface TokenMessage {
  type: "plotgres:token";
  token: string;
}

/** What the page can read in a token. The server checks it, and this only decides when to ask again and what to throw away. */
interface Content {
  /** The same only if the token shows the same. */
  subject: string;
  /** Milliseconds. */
  life: number;
}

export function readToken(token: string): Content | undefined {
  try {
    const encoded = (token.split(".")[1] ?? "").replaceAll("-", "+").replaceAll("_", "/");
    const text = new TextDecoder().decode(Uint8Array.from(atob(encoded), (character) => character.charCodeAt(0)));
    const { embed, filters, iat, exp } = JSON.parse(text) as Record<string, unknown>;
    return typeof iat === "number" && typeof exp === "number"
      ? { subject: JSON.stringify([embed, filters]), life: (exp - iat) * 1000 }
      : undefined;
  } catch {
    return undefined;
  }
}

/** How long the page around this one can take to answer. */
const answerTime = 10_000;

/**
 * The present token, and how to get the next one. `onOther` is called with a token that shows something else, or that comes
 * after the page gave up: then everything has to be loaded anew.
 */
export class SignedDoor implements Door {
  readonly base = "/api/embed";
  private token: string;
  private readonly ask: () => void;
  private readonly onOther: (token: string) => void;
  private waiting: ((renewed: boolean) => void)[] = [];
  private timer: ReturnType<typeof setTimeout> | undefined;
  private failed = false;

  constructor(token: string, ask: () => void, onOther: (token: string) => void) {
    this.token = token;
    this.ask = ask;
    this.onOther = onOther;
  }

  headers = () => ({ "Plotgres-Embed": this.token });

  current = () => this.token;

  /** Asks for the next token after half of the time. The clock of this device can be wrong, so only the length counts. */
  start = () => {
    clearTimeout(this.timer);
    const life = readToken(this.token)?.life;
    if (life !== undefined && life > 0) {
      this.timer = setTimeout(this.ask, life / 2);
    }
  };

  stop = () => {
    clearTimeout(this.timer);
    this.settle(false);
  };

  accept = (token: string) => {
    if (token === this.token) {
      return;
    }
    const subject = readToken(token)?.subject;
    if (this.failed || subject === undefined || subject !== readToken(this.token)?.subject) {
      this.onOther(token);
      return;
    }
    this.token = token;
    this.start();
    this.settle(true);
  };

  renew = (signal: AbortSignal) => {
    if (this.failed) {
      return Promise.resolve(false);
    }
    return new Promise<boolean>((resolve, reject) => {
      signal.addEventListener(
        "abort",
        () => {
          reject(signal.reason as Error);
        },
        { once: true },
      );
      this.waiting.push(resolve);
      if (this.waiting.length === 1) {
        // The others wait for the same answer.
        this.ask();
        setTimeout(() => {
          if (this.waiting.includes(resolve)) {
            this.failed = true;
            this.settle(false);
          }
        }, answerTime);
      }
    });
  };

  private settle(renewed: boolean) {
    const { waiting } = this;
    this.waiting = [];
    for (const resolve of waiting) {
      resolve(renewed);
    }
  }
}
