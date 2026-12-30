/** What people should know before they install Plotgres, for the start page and for llms.txt. */
export const facts = [
  [
    "Runs as",
    "A container for x64 and ARM64, a single binary for Linux and for Macs with Apple silicon, an npm package inside your Node.js application, or a Go package inside your Go application.",
  ],
  [
    "Stores its data in",
    "A PostgreSQL database that you provide. Plotgres keeps its tables in a schema of its own, plotgres by default, and updates them itself.",
  ],
  ["Reads from", "PostgreSQL 14 to 19. You can connect several databases, and combine their tables in one question."],
  [
    "Works with programs",
    "Scripts can use an API with access tokens, and AI applications can run queries and build dashboards through an MCP server. Both are off until an administrator turns them on.",
  ],
  [
    "Access to your data",
    "Plotgres runs every query in a read-only transaction. Connect it with a read-only database user as well, because that is what actually prevents changes.",
  ],
  [
    "Row-level security",
    "Plotgres can tell your database who runs a query, so that your own policies decide which rows come back. People who can write SQL can get around this, unless you also let the database verify the user.",
  ],
] as const;
