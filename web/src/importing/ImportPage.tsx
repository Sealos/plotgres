import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";

import { isAborted } from "../api/errors";
import { describeError, toFormErrors } from "../api/failures";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { personalFolder, placeOptions } from "../app/folders";
import { useLatest } from "../app/late";
import { useFolders } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { accessNames } from "../connections/access";
import { inDemo } from "../demo";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import {
  Button,
  Checkbox,
  EmptyState,
  Form,
  type FormErrors,
  LoadingState,
  PasswordField,
  requireFields,
  Select,
  TextField,
  textOf,
} from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./ImportPage.module.css";
import { Notes } from "./Notes";
import { ReportItems } from "./ReportItems";
import {
  type Choices,
  type ConnectionAction,
  type ImportedConnection,
  type ImportReport,
  type ImportSource,
  isWork,
  type Product,
  productNames,
  summarize,
} from "./report";

/** Brings questions and dashboards from another product, for administrators. */
export function ImportPage() {
  const { user } = useSession();
  return user.role === "administrator" ? <Import /> : <NotFoundPage />;
}

function Import() {
  usePageTitle("Import");
  const sources = useResource<{ sources: readonly ImportSource[] }>("/api/imports/sources");
  return (
    <>
      <PageHeader
        title="Import"
        description="Brings connections, SQL queries and dashboards from Metabase or Redash. Nothing is changed there."
      />
      {inDemo ? (
        <EmptyState title="Not in the demo">
          The demo runs in your browser, so it cannot read another product. Install Plotgres to try it.
        </EmptyState>
      ) : (
        <ResourceView resource={sources} loading="Loading earlier imports" failed="Earlier imports could not be loaded">
          {(data) => <Steps sources={data.sources} />}
        </ResourceView>
      )}
    </>
  );
}

/** Where the other product is. The key is only in the memory of this page. */
interface Origin {
  product: Product;
  address: string;
  key: string;
}

const firstChoices: Choices = { same_as: "", folder_id: personalFolder, connections: [], leave_out: [], overwrite: [] };

/** The fields that the errors of the server are about. */
const errorFields = {
  invalid_address: "address",
  source_unreachable: "address",
  source_redirects: "address",
  source_certificate: "address",
  source_unexpected: "address",
  invalid_key: "key",
  source_refused: "key",
};

function Steps({ sources }: { sources: readonly ImportSource[] }) {
  const { api } = useSession();
  const latest = useLatest();
  const [origin, setOrigin] = useState<Origin>();
  const [choices, setChoices] = useState(firstChoices);
  const [seen, setSeen] = useState<{ report: ImportReport; choices: Choices }>();
  const [pending, setPending] = useState<"look" | "import">();
  const [errors, setErrors] = useState<FormErrors>();
  const [failure, setFailure] = useState<string>();
  const [done, setDone] = useState<ImportReport>();

  async function look(from: Origin, wanted: Choices) {
    const signal = latest.begin();
    setPending("look");
    setErrors(undefined);
    setFailure(undefined);
    try {
      const report = await api.request<ImportReport>("/api/imports/preview", {
        method: "POST",
        body: { ...from, ...wanted, plan: "" },
        signal,
      });
      if (!signal.aborted) {
        setOrigin(from);
        // What the person chose meanwhile stays, and needs another look.
        setSeen({ report, choices: wanted });
        if (seen === undefined) {
          setChoices(wanted);
        }
      }
    } catch (error) {
      if (!isAborted(error, signal)) {
        if (seen === undefined) {
          setErrors(toFormErrors(error, errorFields));
        } else {
          setFailure(describeError(error));
        }
      }
    }
    if (!signal.aborted) {
      setPending(undefined);
    }
  }

  async function run(from: Origin, plan: string) {
    setPending("import");
    setFailure(undefined);
    try {
      // It goes on if the person leaves the page, because the server does it as a whole.
      setDone(await api.request<ImportReport>("/api/imports", { method: "POST", body: { ...from, ...choices, plan } }));
    } catch (error) {
      setFailure(describeError(error));
    }
    setPending(undefined);
  }

  if (done !== undefined) {
    return <Finished report={done} />;
  }
  if (origin === undefined || seen === undefined) {
    return (
      <OriginForm
        sources={sources}
        pending={pending === "look"}
        errors={errors}
        onLook={(from, sameAs) => {
          void look(from, { ...firstChoices, same_as: sameAs });
        }}
      />
    );
  }
  const isCurrent = seen.choices === choices;
  const { report } = seen;
  const work =
    [...report.questions, ...report.dashboards].filter(isWork).length +
    report.connections.filter(({ action, problem }) => action === "create" && problem === undefined).length;
  return (
    <div className={styles.page}>
      <PageSection
        title="What was found"
        description={`${productNames[report.product]} ${report.version} at ${report.address}`}
      >
        <ul className={styles.facts}>
          {summarize(report).map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
        {!report.tested && (
          <p className={styles.warning}>
            Plotgres was not tested with this version. Look at the result with more care.
          </p>
        )}
        {report.other.length > 0 && (
          <div>
            <h3>Never imported</h3>
            <ul className={styles.facts}>
              {report.other.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </div>
        )}
        <div>
          <Button
            onClick={() => {
              latest.stop();
              setPending(undefined);
              setSeen(undefined);
              setOrigin(undefined);
            }}
          >
            Use another address or key
          </Button>
        </div>
      </PageSection>
      <PageSection
        title="Connections"
        description="Passwords are never imported. Enter them in the new connections afterwards."
      >
        {report.connections.length === 0 && <p>There is no PostgreSQL database there.</p>}
        {report.connections.map((connection) => (
          <ConnectionChoice key={connection.id} connection={connection} choices={choices} onChange={setChoices} />
        ))}
      </PageSection>
      <PageSection title="Who sees it" description="Permissions of the other product are not imported.">
        <Destination
          value={choices.folder_id}
          onChange={(folder_id) => {
            setChoices({ ...choices, folder_id });
          }}
        />
      </PageSection>
      <ReportItems report={report} choices={choices} onChange={setChoices} />
      <div className={styles.end}>
        {failure !== undefined && (
          <p role="alert" className={styles.failure}>
            {failure}
          </p>
        )}
        {isCurrent && report.problem !== undefined && (
          <p role="alert" className={styles.failure}>
            This import would fail. {report.problem}
          </p>
        )}
        {!isCurrent && <p>You changed something. Look again to see what the import would do now.</p>}
        <div className={styles.buttons}>
          <Button
            variant={isCurrent ? "secondary" : "primary"}
            pending={pending === "look"}
            disabled={pending === "import"}
            onClick={() => {
              void look(origin, choices);
            }}
          >
            Look again
          </Button>
          <Button
            variant={isCurrent ? "primary" : "secondary"}
            pending={pending === "import"}
            disabled={!isCurrent || work === 0 || report.problem !== undefined || pending !== undefined}
            onClick={() => {
              void run(origin, report.plan);
            }}
          >
            Import
          </Button>
        </div>
        {pending !== undefined && (
          <LoadingState
            visible
          >{`Reading ${productNames[report.product]}. This can take a few minutes if it has much.`}</LoadingState>
        )}
      </div>
    </div>
  );
}

const hints: Record<Product, string> = {
  metabase: "In Metabase: Admin, Settings, Authentication, API keys. Choose the group Administrators for the key.",
  redash: "In Redash: the menu with your name, Edit Profile, API Key. You have to be an administrator there.",
};

function OriginForm({
  sources,
  pending,
  errors,
  onLook,
}: {
  sources: readonly ImportSource[];
  pending: boolean;
  errors: FormErrors | undefined;
  onLook: (from: Origin, sameAs: string) => void;
}) {
  const [earlier, setEarlier] = useState(sources[0]?.id ?? "");
  const source = sources.find(({ id }) => id === earlier);
  const [chosen, setChosen] = useState<Product>("metabase");
  const [address, setAddress] = useState(source?.address ?? "");
  const product = source?.product ?? chosen;
  /** Redash has no name of its own, so only the person knows whether another address is another installation. */
  const [moved, setMoved] = useState(false);
  const isElsewhere = source !== undefined && address.trim() !== source.address;
  return (
    <PageSection
      title="Where from"
      description="Plotgres reads everything and shows what it would do. Nothing is imported until you confirm."
    >
      <Form
        pending={pending}
        errors={errors}
        validate={(values) => requireFields(values, { address: "Enter the address.", key: "Enter the key." })}
        onSubmit={(values) => {
          onLook(
            { product, address: address.trim(), key: textOf(values, "key").trim() },
            isElsewhere && !moved ? "" : earlier,
          );
        }}
      >
        {sources.length > 0 && (
          <Select
            name="earlier"
            label="Installation"
            value={earlier}
            onChange={({ target }) => {
              setEarlier(target.value);
              setAddress(sources.find(({ id }) => id === target.value)?.address ?? "");
            }}
            options={[
              ...sources.map(({ id, product: of, address: at }) => ({
                value: id,
                label: `${productNames[of]} at ${at}`,
              })),
              { value: "", label: "Another one" },
            ]}
            hint="For one that you imported from before, Plotgres knows what is here already. Its address can be a new one."
          />
        )}
        {source === undefined && (
          <Select
            name="product"
            label="Product"
            value={chosen}
            onChange={({ target }) => {
              setChosen(target.value as Product);
            }}
            options={Object.entries(productNames).map(([value, label]) => ({ value, label }))}
          />
        )}
        <TextField
          name="address"
          label="Address"
          type="url"
          value={address}
          onChange={({ target }) => {
            setAddress(target.value);
          }}
          autoComplete="off"
          spellCheck={false}
          hint={
            address.trim().toLowerCase().startsWith("http://")
              ? "Without https://, everyone on the way can read the key."
              : `As the server of Plotgres reaches it, for example https://${product}.example.org`
          }
        />
        {isElsewhere && (
          <Checkbox
            name="moved"
            label="It is the same installation at a new address"
            checked={moved}
            onChange={({ target }) => {
              setMoved(target.checked);
            }}
            hint="Otherwise nothing that you imported before is updated. For another installation, this would mix up both."
          />
        )}
        <PasswordField
          name="key"
          label="Key of an administrator"
          autoComplete="off"
          hint={`${hints[product]} Plotgres never stores it. Delete it there afterwards.`}
        />
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            Preview import
          </Button>
        </div>
        {pending && (
          <LoadingState
            visible
          >{`Reading ${productNames[product]}. This can take a few minutes if it has much.`}</LoadingState>
        )}
      </Form>
    </PageSection>
  );
}

function Destination({ value, onChange }: { value: string; onChange: (folder: string) => void }) {
  const { folders, isLoaded, error, reload } = useFolders();
  if (!isLoaded) {
    return error === undefined ? (
      <LoadingState>Loading the folders</LoadingState>
    ) : (
      <div role="alert">
        <p>{error.message}</p>
        <Button onClick={reload}>Try again</Button>
      </div>
    );
  }
  return (
    <>
      <Select
        name="folder"
        label="Folder"
        value={value}
        onChange={({ target }) => {
          onChange(target.value);
        }}
        options={placeOptions(folders)}
      />
      {value === personalFolder ? (
        <p>
          Only you and administrators see it. Check the result, and then import again into a team folder: what is still
          private moves there.
        </p>
      ) : (
        <ul className={styles.facts}>
          <li>The folders of the other product come into this one.</li>
          <li>Everyone with an account sees the names of what is imported, and the texts on dashboards.</li>
          <li>
            Anyone who can use a connection sees the results of its questions. A new connection is only for
            administrators until you give others access.
          </li>
          <li>Anything that not everyone could see there stays private.</li>
        </ul>
      )}
    </>
  );
}

function ConnectionChoice({
  connection,
  choices,
  onChange,
}: {
  connection: ImportedConnection;
  choices: Choices;
  onChange: (choices: Choices) => void;
}) {
  const { data } = useConnections();
  const chosen = choices.connections.find(({ id }) => id === connection.id) ?? {
    id: connection.id,
    action: connection.action,
    connection_id: connection.connection_id ?? "",
  };
  return (
    <div className={styles.connection}>
      <Select
        name={`connection-${connection.id}`}
        label={connection.name}
        value={chosen.action === "use" ? chosen.connection_id : chosen.action}
        onChange={({ target: { value } }) => {
          const action: ConnectionAction = value === "create" || value === "left_out" ? value : "use";
          const next = { id: connection.id, action, connection_id: action === "use" ? value : "" };
          onChange({
            ...choices,
            connections: [...choices.connections.filter(({ id }) => id !== connection.id), next],
          });
        }}
        options={[
          { value: "create", label: "New connection, without a password" },
          ...(data?.connections ?? []).map(({ id, name }) => ({ value: id, label: `Use ${name}` })),
          { value: "left_out", label: "Leave out, with its questions" },
        ]}
        hint={`${connection.database} at ${connection.address}${chosen.action === "use" && chosen.connection_id === connection.connection_id ? `. Access to this connection for everyone: ${accessNames[connection.default_access]}` : ""}`}
        error={
          connection.problem === undefined || chosen.action !== "create"
            ? undefined
            : `This cannot be created: ${connection.problem} Use another one, or leave it out.`
        }
      />
      <Notes
        notes={
          chosen.action === connection.action && chosen.connection_id === (connection.connection_id ?? "")
            ? connection.notes
            : []
        }
      />
    </div>
  );
}

function Finished({ report }: { report: ImportReport }) {
  // The person was at the end of the report when they pressed Import.
  const top = useRef<HTMLElement>(null);
  useEffect(() => {
    top.current?.focus();
  }, []);
  const without = report.connections.filter(({ action, connection_id: id }) => action === "create" && id !== undefined);
  return (
    <div className={styles.page}>
      <PageSection ref={top} title="Imported" description={`From ${productNames[report.product]} at ${report.address}`}>
        <ul role="status" className={styles.facts}>
          {summarize(report).map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
        <div className={styles.buttons}>
          <LinkButton to="/library" variant="primary">
            Open the library
          </LinkButton>
          <LinkButton to={`/library?folder=${personalFolder}`}>Open the personal folder</LinkButton>
        </div>
      </PageSection>
      {without.length > 0 && (
        <PageSection title="Next: passwords" description="No question runs on these connections before.">
          <ul className={styles.facts}>
            {without.map(({ connection_id: id = "", name }) => (
              <li key={id}>
                <Link to={`/connections/${id}/settings`}>Enter the password of {name}</Link>
              </li>
            ))}
          </ul>
        </PageSection>
      )}
      <PageSection title="Then" description="The key is of no use any more.">
        <ul className={styles.facts}>
          <li>Delete the key in {productNames[report.product]}, or create a new one there.</li>
          <li>Open what is approximated and compare its numbers with those there.</li>
        </ul>
      </PageSection>
      <ReportItems report={report} />
    </div>
  );
}
