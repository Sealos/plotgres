import { useRef, useState } from "react";
import { flushSync } from "react-dom";

import { describeError, toFormErrors } from "../api/failures";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { type SqlHelpAnswer, sqlHelpPath, type SqlHelpSettings as Settings } from "../sqlhelp/types";
import {
  Button,
  Checkbox,
  ConfirmDialog,
  Fold,
  Form,
  type FormErrors,
  FormFields,
  PasswordField,
  Select,
  TextField,
  textOf,
  useToast,
} from "../ui";
import { fromVariables } from "./byServer";
import styles from "./settings.module.css";

const providerNames: Record<Settings["provider"], string> = {
  anthropic: "Anthropic",
  chat_completions: "Another service, or a server of your own",
};

const fieldsOfErrors: Readonly<Record<string, string>> = {
  invalid_address: "address",
  invalid_model: "model",
  invalid_key: "key",
  key_required: "key",
};

const counted = (count: number, one: string, several: string) =>
  `${count.toLocaleString("en")} ${count === 1 ? one : several}`;

/** Which language model helps people who write SQL. An administrator can change it unless the server sets it. */
export function SqlHelpSettings() {
  const help = useResource<SqlHelpAnswer>(sqlHelpPath);
  /** Starts the forms anew after a change, so that no key stays in a field. */
  const [changes, setChanges] = useState(0);
  const [asking, setAsking] = useState(false);
  const region = useRef<HTMLElement>(null);
  const connections = useConnections();
  const changed = () => {
    // The button that had the focus goes away. Someone who is elsewhere by now stays there.
    if (document.activeElement === document.body || region.current?.contains(document.activeElement) === true) {
      region.current?.focus();
    }
    setChanges((count) => count + 1);
    connections.reload(); // They say whether there is help.
  };
  return (
    <ResourceView
      resource={help}
      loading="Loading the settings of the AI SQL assistant"
      failed="The settings of the AI SQL assistant could not be loaded"
    >
      {(answer) => {
        const { settings } = answer;
        return (
          <div className={styles.group}>
            <PageSection
              id="sql-help"
              ref={region}
              title="AI SQL assistant"
              description="A language model of your choice can propose, explain and correct SQL. It gets the names of tables and columns, never rows."
            >
              {settings === null && <p>It is off. No model is set up, and nothing is sent.</p>}
              {settings?.source === "environment" && <p>It is set on the server, so it cannot be changed here.</p>}
              {settings !== null && <Facts settings={settings} answer={answer} />}
              {settings !== null && <Test key={`test ${String(changes)}`} />}
              {settings?.source !== "environment" && (
                <Setup
                  key={`setup ${String(changes)}`}
                  settings={settings}
                  onChange={(next) => {
                    changed();
                    help.replace(next);
                  }}
                  onTurnOff={() => {
                    setAsking(true);
                  }}
                />
              )}
              {/* It stays when the form goes, because messages are shown inside of an open dialog. */}
              <TurnOffDialog
                open={asking}
                onClose={() => {
                  setAsking(false);
                }}
                onTurnedOff={() => {
                  changed();
                  help.replace({ ...answer, settings: null });
                }}
              />
            </PageSection>
          </div>
        );
      }}
    </ResourceView>
  );
}

function Facts({
  settings: { source, provider, address, model, has_key: hasKey },
  answer: { limits, connections, usage },
}: {
  settings: Settings;
  answer: SqlHelpAnswer;
}) {
  const own: [string, string, string][] = [
    ["Provider", providerNames[provider], "PLOTGRES_SQL_HELP_PROVIDER"],
    ["Address", address, "PLOTGRES_SQL_HELP_URL"],
    ["Model", model, "PLOTGRES_SQL_HELP_MODEL"],
    ["Key", hasKey ? "Set, not shown" : "None", "PLOTGRES_SQL_HELP_KEY"],
  ];
  const facts: [string, string, string | undefined][] = [
    [
      "Limits",
      `${counted(limits.per_user, "request", "requests")} of one person in an hour and ${limits.total.toLocaleString("en")} of all people in a day, each with at most ${String(limits.kilobytes)} kB. An answer can take ${counted(limits.seconds, "second", "seconds")}.`,
      undefined,
    ],
    [
      "Connections",
      connections.length === 0
        ? "None. Allow it in the settings of a connection, under More rules."
        : connections.join(", "),
      undefined,
    ],
    [
      usage.days === 1 ? "Last day" : `Last ${String(usage.days)} days`,
      usage.requests === 0
        ? "No requests"
        : `${counted(usage.requests, "request", "requests")} of ${counted(usage.people, "person", "people")}, with ${usage.input_tokens.toLocaleString("en")} tokens sent and ${usage.output_tokens.toLocaleString("en")} answered, as the model counts them`,
      undefined,
    ],
  ];
  const list = (rows: typeof facts) => (
    <dl className={styles.facts}>
      {rows.map(([name, value, variable]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>
            {value} {variable !== undefined && <code className={styles.variable}>{variable}</code>}
          </dd>
        </div>
      ))}
    </dl>
  );
  return source === "environment" ? (
    <>
      {list(facts)}
      <Fold title={fromVariables}>{list(own)}</Fold>
    </>
  ) : (
    list([...own.map(([name, value]): (typeof facts)[number] => [name, value, undefined]), ...facts])
  );
}

function Test() {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function send() {
    setPending(true);
    try {
      await api.request(`${sqlHelpPath}/test`, { method: "POST", body: {} });
      setErrors(undefined);
      toast("success", "The model answered.");
    } catch (error) {
      setErrors({ form: describeError(error) });
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={() => {
        void send();
      }}
    >
      <div>
        <Button type="submit" pending={pending}>
          Test connection
        </Button>
      </div>
    </Form>
  );
}

function Setup({
  settings,
  onChange,
  onTurnOff,
}: {
  settings: Settings | null;
  onChange: (answer: SqlHelpAnswer) => void;
  onTurnOff: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [provider, setProvider] = useState<Settings["provider"]>(settings?.provider ?? "anthropic");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const isStored = settings?.provider === provider;

  async function save(values: FormData) {
    const key = textOf(values, "key").trim();
    setPending(true);
    try {
      const answer = await api.request<SqlHelpAnswer>(sqlHelpPath, {
        method: "PUT",
        body: {
          provider,
          address: textOf(values, "address"),
          model: textOf(values, "model"),
          key: values.has("noKey") ? "" : key === "" ? null : key,
        },
      });
      setErrors(undefined);
      toast("success", "Saved. Test the connection to see whether it works.");
      onChange(answer);
    } catch (error) {
      setErrors(toFormErrors(error, fieldsOfErrors));
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <FormFields saving={pending}>
        <Select
          name="provider"
          label="Provider"
          value={provider}
          options={Object.entries(providerNames).map(([value, label]) => ({ value, label }))}
          onChange={({ target }) => {
            setProvider(target.value === "anthropic" ? "anthropic" : "chat_completions");
          }}
        />
        <TextField
          key={`address ${provider}`}
          name="address"
          label="Address"
          optional={provider === "anthropic"}
          defaultValue={isStored ? settings.address : ""}
          hint={
            provider === "anthropic"
              ? "Leave it empty for https://api.anthropic.com"
              : "What comes before /chat/completions, such as https://models.example.com/v1. It has to start with https://. Without that, only whoever runs Plotgres can set it."
          }
        />
        <TextField
          key={`model ${provider}`}
          name="model"
          label="Model"
          defaultValue={isStored ? settings.model : ""}
          hint="The name that the provider gives it."
        />
        <PasswordField
          key={`key ${provider}`}
          name="key"
          label="Key"
          optional={provider !== "anthropic"}
          autoComplete="new-password"
          hint={
            isStored && settings.has_key
              ? "Leave it empty to keep the one that is stored."
              : "It is stored encrypted, and never shown."
          }
        />
        {isStored && settings.has_key && provider === "chat_completions" && (
          <Checkbox name="noKey" label="The server wants no key" hint="Removes the one that is stored." />
        )}
      </FormFields>
      <div className={styles.buttons}>
        <Button type="submit" variant="primary" pending={pending}>
          {settings === null ? "Turn on" : "Save"}
        </Button>
        {settings !== null && <Button onClick={onTurnOff}>Turn off</Button>}
      </div>
    </Form>
  );
}

function TurnOffDialog({
  open,
  onClose,
  onTurnedOff,
}: {
  open: boolean;
  onClose: () => void;
  onTurnedOff: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  async function turnOff() {
    setPending(true);
    setError(undefined);
    try {
      await api.request(sqlHelpPath, { method: "DELETE" });
      flushSync(onClose);
      toast("success", "The AI SQL assistant is off.");
      onTurnedOff();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }

  return (
    <ConfirmDialog
      open={open}
      danger
      title="Turn off the AI SQL assistant?"
      confirmLabel="Turn off"
      pending={pending}
      error={error}
      onCancel={() => {
        setError(undefined);
        onClose();
      }}
      onConfirm={() => {
        void turnOff();
      }}
    >
      Nothing is sent any more, and the key is deleted here. It still works until you revoke it at the provider. Which
      connections allow it stays as it is.
    </ConfirmDialog>
  );
}
