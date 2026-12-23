import { CopyField } from "../sharing/CopyField";
import styles from "./tokens.module.css";

/** What stands for the token where nobody knows it: Plotgres shows one only once. */
const placeholder = "YOUR_TOKEN";

/** How an AI application reaches the MCP server. Right after a token was made, it is in what people copy. */
export function McpConnection({ secret, titled = false }: { secret?: string; titled?: boolean }) {
  const address = `${window.location.origin}/api/mcp`;
  const authorization = `Bearer ${secret ?? placeholder}`;
  const command = `claude mcp add --transport http plotgres ${address} --header "Authorization: ${authorization}"`;
  // The shell waits for the token, and keeps only the name of the variable.
  const asking = `read -rs TOKEN && claude mcp add --transport http plotgres ${address} --header "Authorization: Bearer $TOKEN"`;
  const configuration = JSON.stringify({ mcpServers: { plotgres: { type: "http", url: address, headers: { Authorization: authorization } } } }, null, 2);
  return (
    <div className={styles.connection}>
      {titled && <h3>Connect an AI application</h3>}
      <CopyField name="mcp-address" label="Address of the MCP server" value={address} copy="Copy address" copied="The address was copied." />
      <CopyField name="mcp-command" label="Command for Claude Code" value={command} rows={2} wrap copy="Copy command" copied="The command was copied." />
      <p className={styles.muted}>
        <strong>With this command, the token stays in the history of your shell.</strong> The next one does the same without that, in bash and zsh: run it, paste the token, which stays invisible, and press Enter. In both cases, Claude Code keeps the token in its configuration.
      </p>
      <CopyField name="mcp-command-asking" label="Command that asks for the token" value={asking} rows={2} wrap copy="Copy this command" copied="The command was copied." />
      <CopyField name="mcp-configuration" label="Configuration for other applications" value={configuration} rows={11} copy="Copy configuration" copied="The configuration was copied." />
      <p className={styles.muted}>
        {secret === undefined && <>Put one of your tokens in the place of <code>{placeholder}</code>. </>}
        The form of the configuration is another one in some applications. They need the address, the transport “Streamable HTTP” and the header.
      </p>
      <p className={styles.muted}>
        <strong>Not every application can connect.</strong> Those that only sign in with OAuth cannot yet, and these are mostly those that you use in a browser. An application in the cloud also cannot reach an address inside a company network. One on your computer can, if your browser can.
      </p>
    </div>
  );
}
