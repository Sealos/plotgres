import { useRef, useState } from "react";

import { describeError } from "../api/failures";
import type { IdentitySetup } from "../api/types";
import { CopyField } from "../app/CopyField";
import { Button, Checkbox } from "../ui";
import type { ConnectionValues } from "./connection";
import styles from "./ConnectionForm.module.css";

/** `replaces` names the keys that the SQL takes away. */
export type PrepareIdentity = (replaces: readonly string[]) => Promise<IdentitySetup>;

const policy = `CREATE POLICY own_rows ON orders TO plotgres_reader
  USING (owner = (SELECT plotgres_identity.email()));`;

/** Whether the database learns who runs a query, and whether it can check that. */
export function IdentityFields({ initial, onPrepare }: { initial: ConnectionValues; onPrepare: PrepareIdentity }) {
  const stored = initial.identityKey === null;
  const [exposes, setExposes] = useState(initial.exposeUserIdentity);
  const [signs, setSigns] = useState(stored);
  const [setup, setSetup] = useState<IdentitySetup>();
  // Somebody can have run earlier SQL of this page that was never saved.
  const [replaces, setReplaces] = useState<readonly string[]>(
    initial.identityKeyId === "" ? [] : [initial.identityKeyId],
  );
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<string>();
  const details = useRef<HTMLDivElement>(null);

  async function prepare() {
    setPending(true);
    setFailure(undefined);
    try {
      const made = await onPrepare(replaces);
      setSetup(made);
      setReplaces([...replaces, made.identity_key_id].slice(-20));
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
        onChange={(event) => {
          setExposes(event.target.checked);
        }}
        hint={
          <>
            For row-level security. Policies can read the user from <code>plotgres.user</code>. That protects saved
            questions, but people who may write SQL can change it. Questions here cannot be scheduled, and never appear
            in public links or on other sites.
          </>
        }
      />
      <div className={styles.identity} hidden={!exposes} ref={details}>
        <Checkbox
          name="signUserIdentity"
          label="Let the database check it"
          checked={signs}
          onChange={(event) => {
            setSigns(event.target.checked);
          }}
          hint={
            <>
              Then nobody can act as someone else in the SQL that they write. Policies use{" "}
              <code>plotgres_identity.email()</code> in place of <code>plotgres.user</code>. SQL that someone else wrote
              still runs as the person who opens it, and could show their rows to its author.
            </>
          }
        />
        <div className={styles.identity} hidden={!signs}>
          <input type="hidden" name="identityKey" value={setup?.identity_key ?? ""} />
          {stored && setup === undefined && (
            <p>
              This connection has the key <code>{initial.identityKeyId}</code>. Write the SQL again only to replace it.
            </p>
          )}
          <div>
            <Button
              pending={pending}
              onClick={() => {
                void prepare();
              }}
            >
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
                <p>
                  Then write the policies like this, test the connection, and save it. Nothing in the database may read{" "}
                  <code>plotgres.user</code> any more. If you run this SQL but do not save, its key stays valid in the
                  database. A later test names it.
                </p>
                <pre className={styles.example}>
                  <code>{policy}</code>
                </pre>
              </>
            )}
          </div>
        </div>
      </div>
    </>
  );
}
