import { useRef, useState } from "react";

import { describeError } from "../api/failures";
import type { IdentitySetup } from "../api/types";
import { CopyField } from "../sharing/CopyField";
import { Button, Checkbox } from "../ui";
import type { ConnectionValues } from "./connection";
import styles from "./ConnectionForm.module.css";

/** `username` is the user of the database, after which the key is called there. */
export type PrepareIdentity = (username: string) => Promise<IdentitySetup>;

const policy = `CREATE POLICY own_rows ON orders TO plotgres_reader
  USING (owner = (SELECT plotgres_identity.email()));`;

/** Whether the database learns who runs a query, and whether it can check that. */
export function IdentityFields({ initial, onPrepare }: { initial: ConnectionValues; onPrepare: PrepareIdentity }) {
  const stored = initial.identityKey === null;
  const [exposes, setExposes] = useState(initial.exposeUserIdentity);
  const [signs, setSigns] = useState(stored);
  const [setup, setSetup] = useState<IdentitySetup>();
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<string>();
  const details = useRef<HTMLDivElement>(null);

  async function prepare(form: HTMLFormElement | null) {
    const username = form === null ? "" : new FormData(form).get("username");
    if (typeof username !== "string" || username.trim() === "") {
      setFailure("Enter the database user first.");
      return;
    }
    setPending(true);
    setFailure(undefined);
    try {
      setSetup(await onPrepare(username.trim()));
      // The form does not notice a new key by itself.
      details.current?.dispatchEvent(new Event("input", { bubbles: true }));
    } catch (error) {
      setFailure(describeError(error));
    }
    setPending(false);
  }

  return (
    <>
      <Checkbox
        name="exposeUserIdentity"
        label="Tell the database who runs a query"
        checked={exposes}
        onChange={(event) => { setExposes(event.target.checked); }}
        hint={
          <>
            For row-level security. Policies can read the user from <code>plotgres.user</code>. That protects saved questions, but people who may write SQL can change it. Questions here cannot be scheduled, and never appear in public links.
          </>
        }
      />
      <div className={styles.identity} hidden={!exposes} ref={details}>
        <Checkbox
          name="signUserIdentity"
          label="Let the database check it"
          checked={signs}
          onChange={(event) => { setSigns(event.target.checked); }}
          hint={
            <>
              Then nobody can act as someone else in the SQL that they write. Policies use <code>plotgres_identity.email()</code> in place of <code>plotgres.user</code>. SQL that somebody else wrote still runs as the person who opens it, and could show their rows to its author.
            </>
          }
        />
        <div className={styles.identity} hidden={!signs}>
          <input type="hidden" name="identityKey" value={setup?.identity_key ?? ""} />
          {stored && setup === undefined && <p>This connection has a key. Write the SQL again only to replace it.</p>}
          <div>
            <Button pending={pending} onClick={(event) => { void prepare(event.currentTarget.form); }}>
              {stored || setup !== undefined ? "Write the SQL with a new key" : "Write the SQL"}
            </Button>
          </div>
          <div role="status" className={styles.identity}>
            {failure !== undefined && <p className={styles.failed}>{failure}</p>}
            {setup !== undefined && (
              <>
                <CopyField
                  name="identitySql"
                  label="For the database"
                  value={setup.sql}
                  rows={12}
                  hint="Its owner runs this there, as another user than the one of this connection. It has a secret key, so send it like a password. Plotgres does not show it again."
                  copy="Copy the SQL"
                  copied="The SQL was copied."
                />
                <p>Then test the connection, save it, and write the policies like this:</p>
                <pre className={styles.example}><code>{policy}</code></pre>
              </>
            )}
          </div>
        </div>
      </div>
    </>
  );
}
