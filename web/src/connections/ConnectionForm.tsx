import { type ReactNode, useEffect, useRef, useState } from "react";

import {
  Badge,
  Button,
  Checkbox,
  Fold,
  Form,
  type FormErrors,
  FormFields,
  FormProblems,
  Icon,
  PasswordField,
  requireFields,
  Select,
  TextArea,
  TextField,
  textOf,
} from "../ui";
import type { AccessLevel, FirstWeekday, TlsMode } from "../api/types";
import { TimeZoneField } from "../schedules/TimeZoneField";
import { AddressFields } from "./AddressFields";
import { type DatabaseAddress, looksLikeAddress } from "./address";
import {
  type ConnectionTest,
  type ConnectionValues,
  describeWarning,
  needsClientKey,
  needsPasswordAgain,
  needsSshKey,
  newConnection,
  withoutTunnel,
} from "./connection";
import { IdentityFields, type PrepareIdentity } from "./IdentityFields";
import { type ReadHostKey, TunnelFields } from "./TunnelFields";
import styles from "./ConnectionForm.module.css";

const tlsModes: readonly { value: TlsMode; label: string }[] = [
  { value: "verify-full", label: "Encrypted, server verified (verify-full)" },
  { value: "verify-ca", label: "Encrypted, authority verified (verify-ca)" },
  { value: "require", label: "Encrypted, server not verified (require)" },
  { value: "disable", label: "Not encrypted (disable)" },
];

const tlsHints: Record<TlsMode, string> = {
  "verify-full": "The safest choice. The certificate must be valid and issued for this host.",
  "verify-ca": "The certificate must come from a trusted authority, but may be for another host.",
  require: "Protects against eavesdropping, but not against someone who impersonates your server.",
  disable: "Anyone on the way can read the password and all data. Only for a network you trust.",
};

export const accessLevels: readonly { value: AccessLevel; label: string }[] = [
  { value: "none", label: "None: only users with a grant" },
  { value: "view", label: "View: open and run saved questions" },
  { value: "explore", label: "Explore: also browse tables" },
  { value: "sql", label: "SQL: also write their own queries" },
];

/** Two colons at least, so that "db:5432" is not taken for one. */
const ipv6 = /^[\da-f.]*:[\da-f.]*:[\da-f:.]*$/i;

const usesCertificate = (mode: TlsMode) => mode === "verify-full" || mode === "verify-ca";

// Browsers limit the height of a page, and with it the rows a table can scroll to.
const numbers = {
  port: { label: "Port", min: 1, max: 65_535 },
  sshPort: { label: "SSH port", min: 1, max: 65_535 },
  maxConnections: { label: "Open connections", min: 1, max: 100 },
  statementTimeoutSeconds: { label: "Query timeout (seconds)", min: 1, max: 86_400 },
  rowLimit: { label: "Max rows per result", min: 1, max: 500_000 },
  byteLimitMegabytes: { label: "Max result size (MB)", min: 1, max: 1000 },
} as const;
type NumberField = keyof typeof numbers;

/** Browsers change line endings in a textarea, and people paste blank lines around it. */
const withoutLayout = (certificate: string) => certificate.replace(/\r\n?/g, "\n").trim();

function readValues(values: FormData, initial: ConnectionValues, isNew: boolean): ConnectionValues {
  const text = (name: keyof ConnectionValues) => textOf(values, name).trim();
  const number = (name: NumberField) => Number(text(name));
  // The options of the select elements are the only possible values.
  const tlsMode = text("tlsMode") as TlsMode;
  const certificate = usesCertificate(tlsMode) ? withoutLayout(textOf(values, "caCertificate")) : "";
  const password = textOf(values, "password");
  // The stored text if it is the same: the server compares it with the one that a secret is bound to.
  const asStored = (text: string, stored: string) => (text === withoutLayout(stored) ? stored : text);
  const clientCertificate =
    tlsMode === "disable"
      ? ""
      : asStored(withoutLayout(textOf(values, "clientCertificate")), initial.clientCertificate);
  const clientKey = withoutLayout(textOf(values, "clientKey"));
  const sshKey = withoutLayout(textOf(values, "sshKey"));
  return {
    name: text("name"),
    host: text("host"),
    port: number("port"),
    database: text("database"),
    username: text("username"),
    // An empty text removes the stored one, which must not happen by leaving the field empty.
    // One can also be stored that this page does not know of, because someone else set it since.
    password: values.has("removePassword") ? "" : password === "" && !isNew ? null : password,
    tlsMode,
    caCertificate: asStored(certificate, initial.caCertificate),
    clientCertificate,
    clientKey: clientCertificate === "" || clientKey === "" ? null : `${clientKey}\n`,
    ...(text("sshHost") === ""
      ? withoutTunnel
      : {
          sshHost: text("sshHost"),
          sshPort: number("sshPort"),
          sshUsername: text("sshUsername"),
          sshHostKey: text("sshHostKey"),
          sshKey: sshKey === "" ? null : `${sshKey}\n`,
          sshKeyPassphrase: sshKey === "" ? "" : textOf(values, "sshKeyPassphrase"),
        }),
    defaultAccess: text("defaultAccess") as AccessLevel,
    maxConnections: number("maxConnections"),
    statementTimeoutSeconds: number("statementTimeoutSeconds"),
    rowLimit: number("rowLimit"),
    byteLimitMegabytes: number("byteLimitMegabytes"),
    timeZone: text("timeZone"),
    firstWeekday: text("firstWeekday") as FirstWeekday,
    exposeUserIdentity: values.has("exposeUserIdentity"),
    identityKey: readIdentityKey(values, initial),
    identityKeyId: initial.identityKeyId,
    forbidStoredResults: values.has("forbidStoredResults"),
    forbidPublicLinks: values.has("forbidPublicLinks"),
    forbidValueSuggestions: values.has("forbidValueSuggestions"),
    allowSqlHelp: values.has("sqlHelpOffered") ? values.has("allowSqlHelp") : initial.allowSqlHelp,
    allowServerPrograms: values.has("allowServerPrograms"),
  };
}

function readIdentityKey(values: FormData, initial: ConnectionValues): string | null {
  if (!values.has("exposeUserIdentity") || !values.has("signUserIdentity")) {
    return "";
  }
  const made = textOf(values, "identityKey");
  return made === "" ? initial.identityKey : made;
}

function findProblems(
  form: FormData,
  initial: ConnectionValues,
  editing: ConnectionFormProps["editing"],
): Record<string, string> {
  const problems = requireFields(form, {
    name: "Give the connection a name, for example Shop database.",
    host: "Enter the host name or IP address of the server.",
    database: "Enter the name of the database.",
    username: "Enter the database user.",
  });
  const values = readValues(form, initial, editing === undefined);
  for (const [name, { min, max }] of Object.entries(numbers)) {
    const value = values[name as NumberField];
    if (!Number.isInteger(value) || value < min || value > max) {
      problems[name] = `Enter a whole number from ${min.toLocaleString("en")} to ${max.toLocaleString("en")}.`;
    }
  }
  for (const field of ["name", "host", "database", "username"] as const) {
    if (looksLikeAddress(values[field])) {
      problems[field] =
        "This looks like a connection URL, which can contain a password. Paste it here to fill in all fields.";
    }
  }
  if (problems.host === undefined && /[/:@\s]/.test(values.host) && !ipv6.test(values.host)) {
    problems.host = "Enter only the host, without a port, user or postgres:// in front.";
  }
  if (values.exposeUserIdentity && form.has("signUserIdentity") && values.identityKey === "") {
    problems.signUserIdentity = "Write the SQL first, and let the owner of the database run it.";
  }
  if (editing === "with-password" && values.password === null && needsPasswordAgain(initial, values)) {
    problems.password = "Enter the password again, because you changed where or how it is sent.";
  }
  if (values.clientCertificate === "" && textOf(form, "clientKey").trim() !== "" && values.tlsMode !== "disable") {
    problems.clientCertificate = "Enter the certificate that belongs to the key.";
  }
  if (values.clientKey === null && needsClientKey(initial, values)) {
    problems.clientKey =
      initial.clientCertificate === ""
        ? "Enter the key that belongs to the certificate."
        : "Enter the key again, because you changed the certificate, or where or how Plotgres connects.";
  }
  if (values.sshHost !== "") {
    if (/[/:@\s]/.test(values.sshHost) && !ipv6.test(values.sshHost)) {
      problems.sshHost = "Enter only the host, without a port or user.";
    }
    if (values.sshUsername === "") {
      problems.sshUsername = "Enter the user at the SSH server.";
    }
    if (values.sshHostKey === "") {
      problems.sshHostKey = "Enter the public key of the SSH server, or read it from the server and compare it.";
    } else if (values.sshHostKey === textOf(form, "sshHostKeyRead") && !form.has("sshHostKeyCompared")) {
      problems.sshHostKeyCompared = "Compare the fingerprint first. Otherwise someone could pretend to be the server.";
    }
    if (values.sshKey === null && needsSshKey(initial, values)) {
      problems.sshKey =
        initial.sshHost === ""
          ? "Enter the private key with which Plotgres signs in."
          : "Enter the key again, because you changed where it is used.";
    }
  }
  return problems;
}

interface ConnectionFormProps {
  /** That of the stored public key of the SSH server. */
  hostKeyFingerprint?: string | undefined;
  readHostKey?: ReadHostKey;
  /** Until when the stored client certificate is valid. */
  certificateExpires?: string | null | undefined;
  /** Starting values. Mount the form again to load others. */
  initial: ConnectionValues;
  /**
   * "with-password" if a password is stored, which is never shown, "without-password"
   * if there is none. Leave it out for a new connection.
   */
  editing?: "with-password" | "without-password";
  onTest: (values: ConnectionValues) => void;
  onSave: (values: ConnectionValues) => void;
  onCancel: () => void;
  /** Makes a key and the SQL with which the database checks who runs a query. */
  onPrepareIdentity: PrepareIdentity;
  /** The model that helps with SQL. Without one, nothing is said about it. */
  sqlHelp?: { host: string; model: string } | undefined;
  test?: ConnectionTest | undefined;
  saving?: boolean;
  errors?: FormErrors | undefined;
}

export function ConnectionForm({
  initial,
  sqlHelp,
  editing,
  certificateExpires,
  hostKeyFingerprint,
  readHostKey = () => Promise.reject(new Error("There is no server.")),
  onTest,
  onSave,
  onCancel,
  onPrepareIdentity,
  test,
  saving = false,
  errors,
}: ConnectionFormProps) {
  const [tlsMode, setTlsMode] = useState(initial.tlsMode);
  const [timeZone, setTimeZone] = useState(initial.timeZone);
  const [changedSinceTest, setChangedSinceTest] = useState(false);
  const passwordStored = editing === "with-password";
  const [removesPassword, setRemovesPassword] = useState(false);
  const testing = test?.state === "running";
  const outcome = useRef<HTMLDivElement>(null);
  const fields = useRef<HTMLDivElement>(null);

  // In a low window it does not stay in view, and appears at the end of a long form.
  useEffect(() => {
    if (test !== undefined) {
      outcome.current?.scrollIntoView({ block: "nearest" });
    }
  }, [test]);

  /** Fills in what an address says. The fields keep their own values, so they get it as if it was typed. */
  function fillIn({ host, port, database, username, password, tlsMode: mode }: DatabaseAddress) {
    const fill = (name: keyof ConnectionValues, value: string) => {
      const input = fields.current?.querySelector<HTMLInputElement>(`input[name="${name}"]`);
      if (input != null) {
        input.value = value;
        input.dispatchEvent(new Event("input", { bubbles: true }));
      }
    };
    fill("host", host);
    fill("port", String(port));
    fill("database", database);
    fill("username", username);
    // Also if there is none: one that was typed for another server must not go to this one.
    fill("password", password);
    if (fields.current?.querySelector<HTMLInputElement>('input[name="name"]')?.value.trim() === "") {
      fill("name", database);
    }
    if (mode !== undefined) {
      setTlsMode(mode);
    }
  }

  const numberField = (name: NumberField) => (
    <TextField
      name={name}
      label={numbers[name].label}
      inputMode="numeric"
      autoComplete="off"
      defaultValue={initial[name]}
    />
  );

  return (
    <div
      ref={fields}
      onInput={() => {
        setChangedSinceTest(true);
      }}
    >
      <Form
        className={styles.form}
        pending={saving || testing}
        errors={errors}
        placesProblems
        validate={(values) => findProblems(values, initial, editing)}
        onSubmit={(form) => {
          const values = readValues(form, initial, editing === undefined);
          if (textOf(form, "action") === "test") {
            setChangedSinceTest(false);
            onTest(values);
          } else {
            onSave(values);
          }
        }}
      >
        <FormFields saving={saving}>
          <Section title="Database" description="Use a role that can only read. Plotgres never needs to write.">
            <AddressFields offered={editing === undefined} onRead={fillIn}>
              <TextField
                name="name"
                label="Name"
                autoComplete="off"
                defaultValue={initial.name}
                hint="Shown to everyone who can use the connection."
              />
              <div className={styles.host}>
                <TextField
                  name="host"
                  label="Host"
                  code
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  defaultValue={initial.host}
                />
                {numberField("port")}
              </div>
              <TextField
                name="database"
                label="Database"
                code
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                defaultValue={initial.database}
              />
              <TextField
                name="username"
                label="User"
                code
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                defaultValue={initial.username}
              />
              <PasswordField
                name="password"
                label="Password"
                autoComplete="new-password"
                disabled={removesPassword}
                {...(passwordStored ? { hint: "Leave it empty to keep the current one." } : { optional: true })}
              />
              {passwordStored && (
                <Checkbox
                  name="removePassword"
                  label="Remove the stored password"
                  checked={removesPassword}
                  onChange={(event) => {
                    setRemovesPassword(event.target.checked);
                  }}
                  hint="For databases that do not require a password for this user."
                />
              )}
              <Fold title="SSH tunnel" open={initial.sshHost !== ""}>
                <TunnelFields initial={initial} fingerprint={hostKeyFingerprint} readHostKey={readHostKey} />
              </Fold>
            </AddressFields>
          </Section>

          <Section title="Encryption" description="How the traffic between Plotgres and the database is protected.">
            <Select
              name="tlsMode"
              label="TLS mode"
              options={tlsModes}
              value={tlsMode}
              hint={tlsHints[tlsMode]}
              onChange={(event) => {
                setTlsMode(event.target.value as TlsMode);
              }}
            />
            {/* Hidden, not removed: trying another mode must not lose the text. */}
            <div hidden={!usesCertificate(tlsMode)}>
              <Fold title="CA certificate" open={initial.caCertificate !== ""}>
                <TextArea
                  name="caCertificate"
                  label="CA certificate"
                  optional
                  code
                  rows={4}
                  spellCheck={false}
                  defaultValue={initial.caCertificate}
                  placeholder="-----BEGIN CERTIFICATE-----"
                  hint="Needed if the server's certificate was signed by your own CA or your cloud provider's."
                />
              </Fold>
            </div>
            <div hidden={tlsMode === "disable"}>
              <Fold
                title="Client certificate"
                open={initial.clientCertificate !== ""}
                state={<CertificateState expires={certificateExpires} />}
              >
                <p>For databases that require a client certificate. Most do not.</p>
                <TextArea
                  name="clientCertificate"
                  label="Certificate"
                  optional
                  code
                  rows={4}
                  spellCheck={false}
                  defaultValue={initial.clientCertificate}
                  placeholder="-----BEGIN CERTIFICATE-----"
                  {...(initial.clientCertificate === "" ? {} : { hint: "Empty it to connect without one." })}
                />
                <TextArea
                  name="clientKey"
                  label="Key of the certificate"
                  optional
                  code
                  rows={4}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="-----BEGIN PRIVATE KEY-----"
                  hint={`Without a passphrase. It is stored encrypted and never shown again.${initial.clientCertificate === "" ? "" : " Leave it empty to keep the current one."}`}
                />
              </Fold>
            </div>
          </Section>

          <Section title="Access" description="Administrators can always use every connection.">
            <Select
              name="defaultAccess"
              label="Default access level"
              options={accessLevels}
              defaultValue={initial.defaultAccess}
              hint="For users who have no grant of their own. Viewers never get more than View."
            />
            <Fold title="More rules" open={hasRules(initial)}>
              <IdentityFields initial={initial} onPrepare={onPrepareIdentity} />
              <Checkbox
                name="forbidStoredResults"
                label="Do not store results"
                defaultChecked={initial.forbidStoredResults}
                hint="Questions on this connection can then no longer be scheduled, and stored results are deleted."
              />
              <Checkbox
                name="forbidPublicLinks"
                label="Never show it in public links and other sites"
                defaultChecked={initial.forbidPublicLinks}
                hint="Cards of this connection are left out for people without an account, also in links that exist."
              />
              <Checkbox
                name="forbidValueSuggestions"
                label="Do not suggest values of the data"
                defaultChecked={initial.forbidValueSuggestions}
                hint="Otherwise, people who can write SQL here see suggestions from columns with few distinct values, such as countries. Values defined in the schema are always suggested."
              />
              {sqlHelp !== undefined && (
                <>
                  <input type="hidden" name="sqlHelpOffered" value="yes" />
                  <Checkbox
                    name="allowSqlHelp"
                    label="Let the AI SQL assistant send its schema"
                    defaultChecked={initial.allowSqlHelp}
                    hint={`When someone who can write SQL here asks for help, the names, types, keys and comments of the tables go to the model ${sqlHelp.model} at ${sqlHelp.host}, with their words and the SQL in the editor. Rows and results never do.`}
                  />
                </>
              )}
              <Checkbox
                name="allowServerPrograms"
                label="Allow a user that can control the database server"
                defaultChecked={initial.allowServerPrograms}
                hint="Otherwise Plotgres refuses superusers, and users that can run programs or write files on that server. Everyone who can write SQL here could do the same."
              />
            </Fold>
          </Section>

          <Section title="Time and limits" description="How dates are interpreted, and how much a query can use.">
            <TimeZoneField
              value={timeZone}
              onChange={setTimeZone}
              hint="Used to display times, to group by day, and for periods such as “today”."
            />
            <Select
              name="firstWeekday"
              label="First day of the week"
              defaultValue={initial.firstWeekday}
              options={[
                { value: "monday", label: "Monday" },
                { value: "sunday", label: "Sunday" },
                { value: "saturday", label: "Saturday" },
              ]}
              hint="For periods such as “this week”."
            />
            <Fold title="Limits" open={hasLimits(initial)}>
              <p>They protect the database from heavy queries.</p>
              <div className={styles.pair}>
                {numberField("statementTimeoutSeconds")}
                {numberField("maxConnections")}
                {numberField("rowLimit")}
                {numberField("byteLimitMegabytes")}
              </div>
            </Fold>
          </Section>
        </FormFields>

        <div className={styles.finish}>
          <FormProblems />
          <div
            ref={outcome}
            role="status"
            {...(test === undefined ? {} : { tabIndex: 0, "aria-label": "Result of the test" })}
          >
            {test !== undefined && <TestResult test={test} outdated={changedSinceTest} />}
          </div>
          <div className={styles.actions}>
            <Button type="submit" variant="primary" pending={saving}>
              Save connection
            </Button>
            <Button type="submit" name="action" value="test" pending={testing}>
              Test connection
            </Button>
            <Button variant="quiet" onClick={onCancel}>
              Cancel
            </Button>
          </div>
        </div>
      </Form>
    </div>
  );
}

const differs = (names: readonly (keyof ConnectionValues)[]) => (values: ConnectionValues) =>
  names.some((name) => values[name] !== newConnection[name]);

/** Whether something is set that a new connection does not have, so that it is not hidden. */
const hasRules = differs([
  "exposeUserIdentity",
  "forbidStoredResults",
  "forbidPublicLinks",
  "forbidValueSuggestions",
  "allowSqlHelp",
  "allowServerPrograms",
]);
const hasLimits = differs(["statementTimeoutSeconds", "maxConnections", "rowLimit", "byteLimitMegabytes"]);

function CertificateState({ expires }: { expires: string | null | undefined }) {
  const [now] = useState(() => Date.now());
  if (expires === null || expires === undefined) {
    return null;
  }
  const left = Date.parse(expires) - now;
  const soon = 30 * 24 * 60 * 60 * 1000;
  return (
    <>
      {" "}
      <Badge tone={left < soon ? "warning" : "neutral"}>
        {left < 0 ? "Expired on" : "Valid until"} {new Date(expires).toLocaleDateString("en", { dateStyle: "medium" })}
      </Badge>
    </>
  );
}

function Section({ title, description, children }: { title: string; description: string; children: ReactNode }) {
  return (
    <fieldset className={styles.section}>
      <legend>{title}</legend>
      <p>{description}</p>
      <div className={styles.fields}>{children}</div>
    </fieldset>
  );
}

/** A message of the server, in which an address of the documentation is a link. Others stay text. */
function WithLink({ text }: { text: string }) {
  const [before = "", address, after] = text.split(/(https:\/\/plotgres\.com\/\S*)/);
  if (address === undefined) {
    return text;
  }
  return (
    <>
      {before}
      <a href={address} target="_blank" rel="noreferrer">
        {address}
      </a>
      {after}
    </>
  );
}

function TestResult({ test, outdated }: { test: ConnectionTest; outdated: boolean }) {
  if (test.state === "running") {
    return <p className={styles.running}>Connecting to the database…</p>;
  }
  const note = outdated && <p className={styles.outdated}>You have changed something since this test.</p>;
  if (test.state === "failed") {
    return (
      <div className={styles.result} data-tone="danger">
        <Icon name="error" />
        <div>
          <h3>The connection does not work</h3>
          <p>
            <WithLink text={test.message} />
          </p>
          {note}
        </div>
      </div>
    );
  }
  const { serverVersion, checksIdentity = false, unusedKeys = [], warnings } = test;
  return (
    <>
      <div className={styles.result} data-tone="success">
        <Icon name="check" />
        <div>
          <h3>The connection works</h3>
          <p>
            PostgreSQL {serverVersion} answered.{checksIdentity && " It checks who runs a query."}
          </p>
          {note}
        </div>
      </div>
      {unusedKeys.length > 0 && (
        <div className={styles.result} data-tone="warning">
          <Icon name="warning" />
          <div>
            <h3>This database has keys that no connection here uses</h3>
            <p>
              They come from SQL that was run but never saved, from a deleted connection, or from another Plotgres.
              Anyone who has one of these keys can act as any user. If no other Plotgres uses this database, its owner
              can remove them:
            </p>
            <pre className={styles.example}>
              <code>{`DELETE FROM plotgres_identity.keys\nWHERE id IN (${unusedKeys.map((id) => `'${id}'`).join(", ")});`}</code>
            </pre>
          </div>
        </div>
      )}
      {warnings.length > 0 && (
        <div className={styles.result} data-tone="warning">
          <Icon name="warning" />
          <div>
            <h3>This database user can do more than read</h3>
            <ul>
              {warnings.map((warning) => (
                <li key={`${warning.code} ${warning.role}`}>{describeWarning(warning)}</li>
              ))}
            </ul>
            <p>You can save the connection anyway. A user that can only read is safer.</p>
          </div>
        </div>
      )}
    </>
  );
}
