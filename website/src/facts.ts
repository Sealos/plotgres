/** What people should know before they install Plotgres, for the start page and for llms.txt. */
export const facts = [
  ["Runs as", "One container, for Intel, AMD and ARM. Or one program without Docker, for Linux and for Macs with Apple silicon."],
  ["Stores its data in", "A PostgreSQL database that you give it. It makes a schema there, called plotgres unless you choose another name, and creates and updates its own tables."],
  ["Reads from", "PostgreSQL 14 and later, and no other kind of database. It can have connections to several, and one question can use the tables of several of them."],
  ["Works with programs", "An API with access tokens, for scripts and other tools. AI applications can ask questions and build dashboards through its MCP server, with the access that you give them. Both are off until you allow them."],
  ["Changes your data", "It only wants to read, and runs each query in a read-only transaction. What its database user may do is the real limit, so give it one that can only read."],
  ["Shows each person only their rows", "It can tell your database who is asking, and your row-level security decides. Whoever writes SQL can get around that. It is much harder once your database checks who asks, for which Plotgres writes the SQL."],
  ["How mature it is", "It is new: its first release was in December 2026, and nobody from outside has audited its security. Give it a role that can only read, and make backups."],
] as const;
