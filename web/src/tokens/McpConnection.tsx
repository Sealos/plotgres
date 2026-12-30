import { fromElsewhere } from "../address";
import { CopyField } from "../app/CopyField";
import styles from "./tokens.module.css";

/** What stands for the token where nobody knows it: Plotgres shows one only once. */
const placeholder = "YOUR_TOKEN";

interface McpConnectionProps {
  /** A token that was just made. It is in what people copy. */
  secret?: string;
  titled?: boolean;
  /** The hosts whose applications can connect by signing in. */
  hosts: readonly string[];
}

/** How an AI application reaches the MCP server: by signing in, if an administrator allowed it, or with a token. */
export function McpConnection({ secret, titled = false, hosts }: McpConnectionProps) {
  const address = fromElsewhere("/api/mcp");
  const authorization = `Bearer ${secret ?? placeholder}`;
  const plain = `claude mcp add --transport http plotgres ${address}`;
  const command = `${plain} --header "Authorization: ${authorization}"`;
  // The shell waits for the token, and keeps only the name of the variable.
  const asking = `read -rs TOKEN && ${plain} --header "Authorization: Bearer $TOKEN"`;
  const configuration = JSON.stringify(
    { mcpServers: { plotgres: { type: "http", url: address, headers: { Authorization: authorization } } } },
    null,
    2,
  );
  const signsIn = hosts.length > 0;
  return (
    <div className={styles.connection}>
      {titled && <h3>Connect an AI application</h3>}
      <CopyField
        name="mcp-address"
        label="Address of the MCP server"
        value={address}
        copy="Copy address"
        copied="The address was copied."
      />
      {signsIn && (
        <>
          <p>
            <strong>Applications of {listOf(hosts)} need only this address.</strong> They send you here to sign in, and
            you choose what they may do.
          </p>
          {hosts.includes("claude.ai") && (
            <CopyField
              name="mcp-command-sign-in"
              label="Command for Claude Code, without a token"
              value={plain}
              rows={2}
              wrap
              copy="Copy the command without a token"
              copied="The command was copied."
              hint="Then enter /mcp in Claude Code, and choose plotgres to sign in."
            />
          )}
          <h4>With a token</h4>
        </>
      )}
      <CopyField
        name="mcp-command"
        label="Command for Claude Code"
        value={command}
        rows={2}
        wrap
        copy="Copy command"
        copied="The command was copied."
      />
      <p className={styles.muted}>
        <strong>With this command, the token stays in the history of your shell.</strong> The next one does the same
        without that, in bash and zsh: run it, paste the token, which stays invisible, and press Enter. In both cases,
        Claude Code keeps the token in its configuration.
      </p>
      <CopyField
        name="mcp-command-asking"
        label="Command that asks for the token"
        value={asking}
        rows={2}
        wrap
        copy="Copy this command"
        copied="The command was copied."
      />
      <CopyField
        name="mcp-configuration"
        label="Configuration for other applications"
        value={configuration}
        rows={11}
        copy="Copy configuration"
        copied="The configuration was copied."
      />
      <p className={styles.muted}>
        {secret === undefined && (
          <>
            Put one of your tokens in the place of <code>{placeholder}</code>.{" "}
          </>
        )}
        The form of the configuration is another one in some applications. They need the address, the transport
        “Streamable HTTP” and the header.
      </p>
      {secret === undefined && (
        <p className={styles.muted}>
          <strong>Not every application can connect.</strong>{" "}
          {signsIn
            ? "Others that only offer to sign in need an administrator who adds their host in the settings."
            : "Those that only offer to sign in cannot, unless an administrator allows their host in the settings."}{" "}
          An application in the cloud, such as Claude on the web, on phones and for the desktop, has to reach this
          address from the internet, and cannot if it is inside a company network. One that runs on your computer can,
          if your browser can.
        </p>
      )}
    </div>
  );
}

const listOf = (hosts: readonly string[]) => new Intl.ListFormat("en", { type: "conjunction" }).format(hosts);
