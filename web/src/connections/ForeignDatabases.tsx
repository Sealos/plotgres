import { type ReactNode, useState } from "react";
import { Link } from "react-router";

import { isAborted } from "../api/errors";
import { describeError, toFormErrors } from "../api/failures";
import { type ConnectionDetails, hasDetails, type TlsMode } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { useLatest } from "../app/late";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { CopyField } from "../app/CopyField";
import {
  Button,
  Form,
  type FormErrors,
  Icon,
  LoadingState,
  requireFields,
  Select,
  TextArea,
  TextField,
  textOf,
} from "../ui";
import {
  chosenSchemas,
  type ForeignReport,
  type ForeignScripts,
  type ForeignServer,
  type ForeignSetup,
  parseTables,
  partlyHidden,
  proposedNames,
  tablesToAdd,
} from "./foreign";
import styles from "./ForeignDatabases.module.css";
import { TableChoice } from "./TableChoice";
import { useSchema } from "./useSchema";

const tlsModes: readonly { value: TlsMode; label: string }[] = [
  { value: "verify-full", label: "Encrypted, server verified (verify-full)" },
  { value: "verify-ca", label: "Encrypted, authority verified (verify-ca)" },
  { value: "require", label: "Encrypted, not verified (require)" },
  { value: "disable", label: "Not encrypted (disable)" },
];

/** The fields that the errors of the server are about. */
const errorFields = {
  invalid_host: "host",
  invalid_port: "port",
  invalid_database: "database",
  invalid_certificate_file: "certificateFile",
  invalid_remote_role: "remoteRole",
  invalid_setup: "setup",
  invalid_server: "server",
  invalid_local_schema: "localSchema",
  invalid_schemas: "tables",
  foreign_metadata: "tables",
};

/** Combines a connection with other databases, by SQL that somebody else runs. */
export function ForeignDatabases({ connection }: { connection: ConnectionDetails }) {
  const servers = useResource<{ available: boolean; servers: readonly ForeignServer[] }>(
    `/api/connections/${connection.id}/foreign-servers`,
  );
  return (
    <div className={styles.page}>
      <div className={styles.intro}>
        <p>
          One question can combine this database with others. PostgreSQL then shows their tables as foreign tables, next
          to its own, with its extension <code>postgres_fdw</code>. Plotgres writes the SQL for that and never runs it.
        </p>
        <div className={styles.note} data-tone="warning">
          <Icon name="warning" />
          <div>
            <h2>What this means for access</h2>
            <ul>
              <li>
                Everyone who may use this connection can read the tables that you add, whatever access they have to the
                other database in Plotgres.
              </li>
              <li>
                The other database sees only one user for everyone. Its row-level security does not know who asks.
              </li>
            </ul>
          </div>
        </div>
      </div>
      <PageSection title="Databases here" description="The foreign servers that this database already has.">
        <ResourceView
          resource={servers}
          loading="Reading the foreign servers"
          failed="The foreign servers could not be read"
        >
          {({ servers: found, available }) => (
            <>
              {!available && (
                <p>
                  This database server does not have the extension postgres_fdw. Its administrator has to install it, or
                  allow it at the provider.
                </p>
              )}
              {available && found.length === 0 && <p>None yet.</p>}
              {found.length > 0 && (
                <ul className={styles.servers}>
                  {found.map((server) => (
                    <li key={server.name}>
                      <strong>{server.name}</strong>
                      <span className={styles.place}>
                        {`${server.database ?? ""} on ${server.host ?? "an unknown host"}, port ${server.port ?? "5432"}. ${String(server.readable_tables)} of ${String(server.tables)} tables can be used.`}
                      </span>
                      <Check connectionId={connection.id} server={server.name} label={`Check ${server.name}`} />
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </ResourceView>
      </PageSection>
      <Assistant connection={connection} onChecked={servers.reload} />
    </div>
  );
}

function Assistant({ connection, onChecked }: { connection: ConnectionDetails; onChecked: () => void }) {
  const { data } = useConnections();
  const others = (data?.connections ?? []).filter(hasDetails).filter(({ id }) => id !== connection.id);
  const [source, setSource] = useState("");
  const other = others.find(({ id }) => id === source);
  return (
    <PageSection
      title="Add a database"
      description="Choose what to add, then give the SQL to the administrators of the two databases."
    >
      <Select
        name="source"
        label="Other database"
        value={source}
        onChange={(event) => {
          setSource(event.target.value);
        }}
        options={[
          { value: "", label: "Another PostgreSQL server" },
          ...others.map(({ id, name }) => ({ value: id, label: name })),
        ]}
        hint={
          other === undefined
            ? undefined
            : "Only its host, port and database go into the SQL, never its user or its password."
        }
      />
      <Setup key={source} connection={connection} other={other} onChecked={onChecked} />
    </PageSection>
  );
}

function Setup({
  connection,
  other,
  onChecked,
}: {
  connection: ConnectionDetails;
  other: ConnectionDetails | undefined;
  onChecked: () => void;
}) {
  const { api } = useSession();
  const names = proposedNames(other?.name ?? "");
  const [tlsMode, setTlsMode] = useState<TlsMode>(other?.tls_mode ?? "verify-full");
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const schema = useSchema(other?.id);
  const available = schema.catalog === undefined ? [] : tablesToAdd(schema.catalog);
  const hidden = schema.catalog === undefined ? [] : partlyHidden(schema.catalog);
  const [errors, setErrors] = useState<FormErrors>();
  const [pending, setPending] = useState(false);
  const [written, setWritten] = useState<{ server: string; scripts: ForeignScripts }>();
  const latest = useLatest();
  const verified = tlsMode === "verify-full" || tlsMode === "verify-ca";

  /** What is on the screen must be what the fields say. */
  const forget = () => {
    latest.stop();
    setPending(false);
    setWritten(undefined);
  };

  async function write(values: FormData) {
    const typed = parseTables(textOf(values, "tables"));
    const schemas = other !== undefined ? chosenSchemas(available, chosen) : "schemas" in typed ? typed.schemas : [];
    const setup: ForeignSetup = {
      host: textOf(values, "host").trim(),
      port: Number(textOf(values, "port")),
      database: textOf(values, "database"),
      tls_mode: tlsMode,
      certificate_file: verified ? textOf(values, "certificateFile").trim() : "",
      // The same fields give the same SQL, as long as nobody changes them.
      setup: textOf(values, "setup").trim() || (written?.scripts.setup ?? ""),
      remote_role: textOf(values, "remoteRole"),
      server: textOf(values, "server"),
      local_schema: textOf(values, "localSchema"),
      schemas,
    };
    const signal = latest.begin();
    setPending(true);
    setErrors(undefined);
    try {
      const scripts = await api.request<ForeignScripts>(`/api/connections/${connection.id}/foreign-servers/sql`, {
        method: "POST",
        body: setup,
        signal,
      });
      if (!signal.aborted) {
        setWritten({ server: setup.server, scripts });
      }
    } catch (error) {
      if (!isAborted(error, signal)) {
        setErrors(toFormErrors(error, errorFields));
      }
    }
    if (!signal.aborted) {
      setPending(false);
    }
  }

  function validate(values: FormData): Record<string, string> {
    const problems = requireFields(values, {
      host: "Enter the host of the other database.",
      database: "Enter the name of the other database.",
      localSchema: "Enter a name for the new schema.",
      server: "Enter a name for the foreign server.",
    });
    const port = Number(textOf(values, "port"));
    if (!Number.isInteger(port) || port < 1 || port > 65_535) {
      problems.port = "Enter a port from 1 to 65535.";
    }
    const typed = parseTables(textOf(values, "tables"));
    if (other !== undefined ? chosen.size === 0 : "schemas" in typed && typed.schemas.length === 0) {
      problems.tables = "Choose at least one table.";
    } else if (other === undefined && "wrong" in typed) {
      problems.tables = `“${typed.wrong}” is not a schema or a table. Put names with dots or quotes in double quotes.`;
    }
    return problems;
  }

  const plain = { autoComplete: "off", autoCapitalize: "none", spellCheck: false, code: true } as const;
  return (
    <>
      <Form
        onSubmit={(values) => {
          void write(values);
        }}
        validate={validate}
        errors={errors}
        pending={pending}
      >
        <div className={styles.form} onInput={forget}>
          <div className={styles.host}>
            <TextField
              {...plain}
              name="host"
              label="Host"
              defaultValue={other === undefined || other.ssh_host ? "" : other.host}
              hint={`As the database server of this connection reaches it, which can differ from how Plotgres does.${other?.ssh_host ? ` Plotgres goes through the SSH server ${other.ssh_host}, where it is ${other.host}. The database server does not use that tunnel.` : ""}`}
            />
            <TextField
              {...plain}
              name="port"
              label="Port"
              inputMode="numeric"
              defaultValue={String(other?.port ?? 5432)}
            />
          </div>
          <TextField {...plain} name="database" label="Database" defaultValue={other?.database ?? ""} />
          <Select
            name="tlsMode"
            label="TLS mode"
            options={tlsModes}
            value={tlsMode}
            onChange={(event) => {
              setTlsMode(event.target.value as TlsMode);
            }}
          />
          <div hidden={!verified}>
            <TextField
              {...plain}
              name="certificateFile"
              label="Certificate file"
              optional
              placeholder="/etc/postgresql/other-ca.crt"
              hint="The authorities to trust, in a file on the database server of this connection that PostgreSQL can read there. From PostgreSQL 16 on, system means those of its operating system. If you leave it empty, the SQL has a place to fill in."
            />
          </div>
          {other === undefined ? (
            <TextArea
              name="tables"
              label="Schemas and tables"
              code
              rows={4}
              spellCheck={false}
              autoCapitalize="none"
              placeholder={"public.orders\npublic.customers"}
              hint="One per line. A schema on its own means all tables that it has when the SQL runs. As in SQL, names with capitals or dots need double quotes."
            />
          ) : schema.catalog === undefined ? (
            schema.error === undefined ? (
              <LoadingState>Reading the tables of the other database</LoadingState>
            ) : (
              <p role="alert" className={styles.failed}>
                {schema.error}
              </p>
            )
          ) : (
            <>
              <TableChoice
                name="tables"
                schemas={available}
                chosen={chosen}
                onChange={(next) => {
                  setChosen(next);
                  forget();
                }}
              />
              {hidden.length > 0 && (
                <p className={styles.place}>
                  {`Not offered, because ${other.name} may read only some of their columns and the SQL would show all: ${hidden.slice(0, 10).join(", ")}${hidden.length > 10 ? ` and ${String(hidden.length - 10)} more` : ""}. Add a view with the columns that everyone can see instead.`}
                </p>
              )}
              {schema.catalog.truncated === true && (
                <p className={styles.place}>
                  The schema of the other database is too large to show all of it, so some tables are missing here.
                </p>
              )}
            </>
          )}
          <TextField {...plain} name="localSchema" label="New schema for them here" defaultValue={names.local_schema} />
          <details className={styles.more}>
            <summary>More names</summary>
            <div className={styles.form}>
              <TextField
                {...plain}
                name="server"
                label="Foreign server"
                defaultValue={names.server}
                hint="How this database calls the other one."
              />
              <TextField
                {...plain}
                name="remoteRole"
                label="New user on the other server"
                optional
                hint="If you leave it empty, each setup gets a new name. The user may read the chosen tables, and what every user there may."
              />
              <TextField
                {...plain}
                name="setup"
                label="Code of an earlier setup"
                optional
                hint="Only to get the SQL that undoes it once more. It is in the comments of its foreign server and of its user on the other server. Enter the names and tables of that time too."
              />
            </div>
          </details>
        </div>
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            Write the SQL
          </Button>
        </div>
      </Form>
      <div role="status" className={styles.result}>
        {written !== undefined && <Scripts connectionId={connection.id} {...written} onChecked={onChecked} />}
      </div>
    </>
  );
}

const linesOf = (text: string) => Math.min(text.split("\n").length + 1, 26);

function Scripts({
  connectionId,
  server,
  scripts,
  onChecked,
}: {
  connectionId: string;
  server: string;
  scripts: ForeignScripts;
  onChecked: () => void;
}) {
  const script = (name: string, label: string, value: string, hint: string) => (
    <CopyField
      name={name}
      label={label}
      value={value}
      hint={hint}
      rows={linesOf(value)}
      copy={`Copy ${label.toLowerCase()}`}
      copied="The SQL was copied."
    />
  );
  return (
    <>
      {scripts.notices.length > 0 && (
        <div className={styles.note} data-tone="warning">
          <Icon name="warning" />
          <ul>
            {scripts.notices.map((notice) => (
              <li key={notice}>{notice}</li>
            ))}
          </ul>
        </div>
      )}
      {script(
        "there",
        "Part 1, for the other database",
        scripts.there,
        "Its administrator runs it there. PostgreSQL refuses it until someone replaces the password in it.",
      )}
      {script(
        "here",
        "Part 2, for this database",
        scripts.here,
        "Its administrator runs it here, with the same password. If anything fails, nothing is changed. The new tables get an owner of their own.",
      )}
      <div className={styles.step}>
        <h3>Then check it</h3>
        <p>Plotgres reads one row of each new table.</p>
        <Check connectionId={connectionId} server={server} label="Check the new tables" onChecked={onChecked} />
      </div>
      <details className={styles.more}>
        <summary>How to undo it</summary>
        <div className={styles.form}>
          <p>{`Keep this SQL. It undoes only this setup, ${scripts.setup}, and changes nothing if one of the names belongs to something else.`}</p>
          {script(
            "undoHere",
            "Undo 1, for this database",
            scripts.undo_here,
            "Questions that use the tables stop working.",
          )}
          {script(
            "undoThere",
            "Undo 2, for the other database",
            scripts.undo_there,
            `It removes the user ${scripts.remote_role}.`,
          )}
        </div>
      </details>
    </>
  );
}

const icons = { ok: "check", warning: "warning", failed: "error" } as const;
const stateNames = { ok: "Good", warning: "Warning", failed: "Problem" } as const;

/** A button that checks a foreign server, and what came of it. */
function Check({
  connectionId,
  server,
  label,
  onChecked,
}: {
  connectionId: string;
  server: string;
  label: string;
  onChecked?: () => void;
}) {
  const { api } = useSession();
  const latest = useLatest();
  const [state, setState] = useState<"running" | { report: ForeignReport } | { failure: string }>();

  async function check() {
    const signal = latest.begin();
    setState("running");
    try {
      const report = await api.request<ForeignReport>(`/api/connections/${connectionId}/foreign-servers/check`, {
        method: "POST",
        body: { server },
        signal,
      });
      if (!signal.aborted) {
        setState({ report });
        onChecked?.();
      }
    } catch (error) {
      if (!isAborted(error, signal)) {
        setState({ failure: describeError(error) });
      }
    }
  }

  let outcome: ReactNode;
  if (state === "running") {
    outcome = <p className={styles.place}>Reading the tables…</p>;
  } else if (state !== undefined && "failure" in state) {
    outcome = <p className={styles.failed}>{state.failure}</p>;
  } else if (state !== undefined) {
    const { works, findings } = state.report;
    outcome = (
      <>
        <p>
          <strong>{works ? "It works." : "It does not work yet."}</strong>{" "}
          {works && <Link to={`/connections/${connectionId}/schema`}>See the tables</Link>}
        </p>
        <ul className={styles.findings}>
          {findings.map(({ state: found, message, advice, detail }) => (
            <li key={message} data-state={found}>
              <Icon name={icons[found]} size={14} />
              <div>
                <p>
                  <span className="visually-hidden">{stateNames[found]}: </span>
                  {message}
                </p>
                {advice !== undefined && <p className={styles.place}>{advice}</p>}
                {detail !== undefined && <pre>{detail}</pre>}
              </div>
            </li>
          ))}
        </ul>
      </>
    );
  }
  return (
    <div className={styles.check}>
      <div>
        <Button
          pending={state === "running"}
          onClick={() => {
            void check();
          }}
        >
          {label}
        </Button>
      </div>
      <div role="status" className={styles.outcome}>
        {outcome}
      </div>
    </div>
  );
}
