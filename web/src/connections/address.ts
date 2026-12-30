import type { TlsMode } from "../api/types";

/** What the address of a database says. */
export interface DatabaseAddress {
  host: string;
  port: number;
  database: string;
  username: string;
  /** Empty if the address has none. */
  password: string;
  /** Absent if the address does not say it, or asks for one that can fall back to no encryption. */
  tlsMode?: TlsMode;
  /** What the person should know about the rest of it. */
  notes: readonly string[];
}

const tlsModes: Readonly<Record<string, TlsMode | undefined>> = {
  disable: "disable",
  require: "require",
  "verify-ca": "verify-ca",
  "verify-full": "verify-full",
};

/** What says who this is, or how to connect, in the address itself or behind the question mark. */
const known = ["host", "port", "dbname", "user", "password", "sslmode"];

/** Whether a text is meant to be an address, right or wrong and of whatever kind. Then it can have a password, and must not be shown. */
export const looksLikeAddress = (text: string) =>
  /postgres(ql)?(\+\w+)?:\/\/|:\/\/[^\s/]*:.*@|\bpassword\s*=|[^\s:@/]:[^\s@][^\s]*@[^\s@]/i.test(text);

/** user:password@host without a scheme, as some programs show it. */
const withoutScheme = /^[^\s:@/]+:(?!\/\/)\S*@\S+$/;

const wrongCharacter =
  "A special character in the user or the password must be written with a percent sign, for example @ as %40, / as %2F and # as %23. Or fill in the fields below.";

/**
 * Reads postgres://user:password@host:5432/database?sslmode=require. The problem never quotes the address, because it can have a
 * password. In doubt there is a problem, so that no part of a password gets into another field.
 */
export function readAddress(copied: string): DatabaseAddress | { problem: string } {
  const given = withoutScheme.test(copied.trim()) ? `postgres://${copied.trim()}` : copied;
  // People copy it with the command or the quotes around it.
  const text = /(jdbc:)?postgres(ql)?(\+\w+)?:\/\/[^\s"'`]*/i.exec(given)?.[0] ?? "";
  if (text === "") {
    return {
      problem:
        "This is no address of a PostgreSQL database. It begins with postgres:// and looks like postgres://user:password@host:5432/database.",
    };
  }
  const [, authority = "", path = "", query = "", rest = ""] =
    /^[^/?#]*\/\/([^/?#]*)(?:\/([^?#]*))?(?:\?([^#]*))?(.*)$/.exec(text) ?? [];
  const after = given.slice(given.indexOf(text) + text.length);
  // Nothing after the host has an @ or a #. If there is one, a character of the password looked like the end of it.
  if (
    [path, query, after].some((part) => part.includes("@")) ||
    rest !== "" ||
    (/password=/i.test(query) && after.replace(/^["'`]/, "").trim() !== "")
  ) {
    return { problem: wrongCharacter };
  }
  const at = authority.lastIndexOf("@");
  const [user = "", ...password] = authority.slice(0, Math.max(at, 0)).split(":");
  const place = authority.slice(at + 1);
  if (place.includes(",")) {
    return { problem: "This address has several hosts. Plotgres connects to one: fill it in below." };
  }
  const [, hostInAddress = "", portInAddress = ""] = /^(\[[\da-f:.]+\]|[^:[\]]*)(?::(\d*))?$/i.exec(place) ?? [
    undefined,
    undefined,
    "wrong",
  ];
  let parts: Record<string, string>;
  try {
    const settings =
      query === ""
        ? []
        : query.split("&").map((setting) => {
            const [name = "", ...value] = setting.split("=");
            return [name, decodeURIComponent(value.join("="))] as const;
          });
    const inAddress = {
      user: decodeURIComponent(user),
      password: decodeURIComponent(password.join(":")),
      host: decodeURIComponent(hostInAddress).replace(/^\[|\]$/g, ""),
      port: portInAddress,
      dbname: decodeURIComponent(path),
    };
    parts = { ...inAddress, ...Object.fromEntries(settings) };
  } catch {
    return { problem: wrongCharacter };
  }
  const { host = "", port = "", dbname = "", user: username = "", password: secret = "", sslmode, ...others } = parts;
  const number = port === "" ? 5432 : Number(port);
  if (!Number.isInteger(number) || number < 1 || number > 65_535) {
    return { problem: wrongCharacter };
  }
  if (host === "" || host.startsWith("/")) {
    return { problem: "This address has no host. Plotgres connects over the network: fill in the host below." };
  }
  const tlsMode = tlsModes[sslmode ?? ""];
  return {
    host,
    port: number,
    // As every program of PostgreSQL does it.
    database: dbname === "" ? username : dbname,
    username,
    password: secret,
    ...(tlsMode !== undefined && { tlsMode }),
    notes: [
      ...(sslmode !== undefined && tlsMode === undefined
        ? [
            "Its sslmode allows a connection without encryption, which Plotgres never chooses by itself. Choose the TLS mode.",
          ]
        : []),
      ...(Object.keys(others).some((name) => !known.includes(name)) ? ["Its other settings are left out."] : []),
    ],
  };
}
