import { useState } from "react";

import { describeError } from "../api/failures";
import { Button, Checkbox, PasswordField, TextArea, TextField } from "../ui";
import type { ConnectionValues } from "./connection";
import styles from "./ConnectionForm.module.css";

/** The public key that an SSH server showed. Nobody has compared it yet. */
export interface HostKey {
  host_key: string;
  fingerprint: string;
}

export type ReadHostKey = (host: string, port: number) => Promise<HostKey>;

/** The SSH server on the way to the database. Without a host there is none. */
export function TunnelFields({
  initial,
  fingerprint,
  readHostKey,
}: {
  initial: ConnectionValues;
  /** That of the stored key. */
  fingerprint?: string | undefined;
  readHostKey: ReadHostKey;
}) {
  const [host, setHost] = useState(initial.sshHost);
  const [port, setPort] = useState(String(initial.sshPort));
  const [hostKey, setHostKey] = useState(initial.sshHostKey);
  const [read, setRead] = useState<HostKey>();
  const [reading, setReading] = useState(false);
  const [problem, setProblem] = useState<string>();
  const isStored = initial.sshHost !== "";
  const plain = { code: true, autoComplete: "off", autoCapitalize: "none", spellCheck: false } as const;

  async function readKey() {
    setReading(true);
    setProblem(undefined);
    try {
      const found = await readHostKey(host.trim(), Number(port));
      setRead(found);
      setHostKey(found.host_key);
    } catch (error) {
      setRead(undefined);
      setProblem(describeError(error));
    }
    setReading(false);
  }

  const shownFingerprint =
    read?.host_key === hostKey ? read.fingerprint : hostKey === initial.sshHostKey ? fingerprint : undefined;
  return (
    <>
      <p>
        For a database that only another server can reach. The host above is then as the SSH server knows it:{" "}
        <code>localhost</code> is that server itself.
      </p>
      <div className={styles.host}>
        <TextField
          {...plain}
          name="sshHost"
          label="SSH host"
          optional
          value={host}
          onChange={({ target }) => {
            setHost(target.value);
          }}
          {...(isStored ? { hint: "Empty it to connect directly." } : {})}
        />
        <TextField
          name="sshPort"
          label="SSH port"
          inputMode="numeric"
          autoComplete="off"
          value={port}
          onChange={({ target }) => {
            setPort(target.value);
          }}
        />
      </div>
      <TextField
        {...plain}
        name="sshUsername"
        label="SSH user"
        optional={host === ""}
        defaultValue={initial.sshUsername}
      />
      <TextArea
        name="sshHostKey"
        label="Public key of the SSH server"
        optional={host === ""}
        code
        rows={2}
        spellCheck={false}
        value={hostKey}
        onChange={({ target }) => {
          setHostKey(target.value);
        }}
        placeholder="ssh-ed25519 AAAA…"
        hint={
          shownFingerprint === undefined ? (
            "Plotgres connects only to a server with this key."
          ) : (
            <>
              Plotgres connects only to a server with this key. Its fingerprint is <code>{shownFingerprint}</code>
            </>
          )
        }
      />
      <div>
        <Button
          pending={reading}
          disabled={host.trim() === ""}
          onClick={() => {
            void readKey();
          }}
        >
          Read the key from the server
        </Button>
      </div>
      <div role="status">
        {problem !== undefined && <p className={styles.problem}>{problem}</p>}
        {read?.host_key === hostKey && read.host_key !== initial.sshHostKey && (
          <>
            <p className={styles.compare}>
              This could be the wrong server. On the SSH server, run{" "}
              <code>for key in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf $key; done</code> and look for the same
              fingerprint.
            </p>
            <Checkbox key={read.host_key} name="sshHostKeyCompared" label="The fingerprint is the same on the server" />
            <input type="hidden" name="sshHostKeyRead" value={read.host_key} />
          </>
        )}
      </div>
      <TextArea
        name="sshKey"
        label="Private SSH key"
        optional={host === ""}
        code
        rows={4}
        autoComplete="off"
        spellCheck={false}
        placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
        hint={`Make one only for Plotgres. It is stored encrypted and never shown again.${isStored ? " Leave it empty to keep the current one." : ""}`}
      />
      <PasswordField
        name="sshKeyPassphrase"
        label="Passphrase of the key"
        optional
        autoComplete="off"
        hint="Used once to read the key, and not stored."
      />
    </>
  );
}
