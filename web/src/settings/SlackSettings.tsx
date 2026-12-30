import { useRef, useState } from "react";
import { flushSync } from "react-dom";

import { describeError, toFormErrors } from "../api/failures";
import type { SlackSettings as Settings } from "../api/types";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import {
  Button,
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
import styles from "./settings.module.css";
import { fromVariables } from "./byServer";
import { channelsIn, fieldsOfErrors, methodNames, type SlackAnswer, slackPath } from "./slack";

/** Where messages to Slack go. An administrator can change it unless the server sets it. */
export function SlackSettings() {
  const slack = useResource<SlackAnswer>(slackPath);
  /** Starts the forms anew after a change, so that no secret stays in a field. */
  const [changes, setChanges] = useState(0);
  const region = useRef<HTMLElement>(null);
  const change = (answer: SlackAnswer) => {
    // The button that had the focus goes away. Someone who is elsewhere by now stays there.
    if (document.activeElement === document.body || region.current?.contains(document.activeElement) === true) {
      region.current?.focus();
    }
    setChanges((count) => count + 1);
    slack.replace(answer);
  };
  const [asking, setAsking] = useState(false);
  return (
    <ResourceView
      resource={slack}
      loading="Loading the settings for Slack"
      failed="The settings for Slack could not be loaded"
    >
      {({ settings }) => (
        <div className={styles.group}>
          <PageSection
            id="slack"
            ref={region}
            title="Slack"
            description="For messages to channels. Tokens and addresses of webhooks are never shown."
          >
            {settings === null && <p>Slack is not connected.</p>}
            {settings?.source === "environment" && <p>It is set on the server, so it cannot be changed here.</p>}
            {settings !== null && <Facts settings={settings} />}
            {settings !== null && <TestMessage key={`test ${String(changes)}`} settings={settings} />}
            {settings?.source !== "environment" && (
              <Connect
                key={`connect ${String(changes)}`}
                settings={settings}
                onChange={change}
                onDisconnect={() => {
                  setAsking(true);
                }}
              />
            )}
            {/* It stays when the form goes, because messages are shown inside of an open dialog. */}
            <DisconnectDialog
              open={asking}
              onClose={() => {
                setAsking(false);
              }}
              onDisconnected={() => {
                change({ settings: null });
              }}
            />
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

function Facts({ settings: { source, method, default_channel: fallback, channels } }: { settings: Settings }) {
  const facts: [string, string, string][] =
    method === "webhook"
      ? [["Webhook", "Set, not shown", "PLOTGRES_SLACK_WEBHOOK_URL"]]
      : [
          ["Bot token", "Set, not shown", "PLOTGRES_SLACK_BOT_TOKEN"],
          ["Default", fallback, "PLOTGRES_SLACK_DEFAULT_CHANNEL"],
          ["Channels", channels.join(", "), "PLOTGRES_SLACK_CHANNELS"],
        ];
  const list = (
    <dl className={styles.facts}>
      {facts.map(([name, value, variable]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>
            {value} {source === "environment" && <code className={styles.variable}>{variable}</code>}
          </dd>
        </div>
      ))}
    </dl>
  );
  return source === "environment" ? <Fold title={fromVariables}>{list}</Fold> : list;
}

function TestMessage({ settings: { method, default_channel: fallback, channels } }: { settings: Settings }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function send(channel: string) {
    setPending(true);
    try {
      await api.request("/api/slack/test", { method: "POST", body: { channel } });
      setErrors(undefined);
      toast("success", `Slack accepted a test message${channel === "" ? "" : ` to ${channel}`}. Look for it there.`);
    } catch (error) {
      setErrors({ form: describeError(error) });
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={(values) => {
        void send(textOf(values, "test_channel"));
      }}
    >
      {method === "bot_token" && (
        <Select
          name="test_channel"
          label="Channel for the test"
          defaultValue={fallback}
          options={channels.map((channel) => ({ value: channel, label: channel }))}
        />
      )}
      <div>
        <Button type="submit" pending={pending}>
          Send a test to Slack
        </Button>
      </div>
    </Form>
  );
}

function Connect({
  settings,
  onChange,
  onDisconnect,
}: {
  settings: Settings | null;
  onChange: (answer: SlackAnswer) => void;
  onDisconnect: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [method, setMethod] = useState<Settings["method"]>(settings?.method ?? "webhook");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const isStored = settings?.method === method;

  async function save(values: FormData) {
    const secret = textOf(values, "secret").trim();
    setPending(true);
    try {
      const answer = await api.request<SlackAnswer>(slackPath, {
        method: "PUT",
        body: {
          method,
          secret: secret === "" ? null : secret,
          default_channel: textOf(values, "default_channel"),
          channels: channelsIn(textOf(values, "channels")),
        },
      });
      setErrors(undefined);
      toast("success", "Slack is connected. Send a test to see whether it works.");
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
          name="method"
          label="Connect with"
          value={method}
          options={Object.entries(methodNames).map(([value, label]) => ({ value, label }))}
          onChange={({ target }) => {
            setMethod(target.value === "bot_token" ? "bot_token" : "webhook");
          }}
        />
        <PasswordField
          key={method}
          name="secret"
          label={method === "webhook" ? "Webhook address" : "Bot token"}
          autoComplete="new-password"
          hint={
            isStored
              ? "Leave it empty to keep the one that is stored."
              : method === "webhook"
                ? "Starts with https://hooks.slack.com/services/"
                : "Starts with xoxb-. The app needs the scope chat:write."
          }
        />
        {method === "bot_token" && (
          <>
            <TextField
              name="default_channel"
              label="Default channel"
              defaultValue={settings?.default_channel ?? ""}
              hint="A name such as #alerts, or an ID such as C0123456789. Private channels need the ID, and the app has to be in them."
            />
            <TextField
              name="channels"
              label="Other channels that may be used"
              optional
              defaultValue={
                settings?.channels.filter((channel) => channel !== settings.default_channel).join(", ") ?? ""
              }
              hint="Separated by commas."
            />
          </>
        )}
      </FormFields>
      <div className={styles.buttons}>
        <Button type="submit" variant="primary" pending={pending}>
          {settings === null ? "Connect Slack" : "Save"}
        </Button>
        {settings !== null && <Button onClick={onDisconnect}>Disconnect</Button>}
      </div>
    </Form>
  );
}

function DisconnectDialog({
  open,
  onClose,
  onDisconnected,
}: {
  open: boolean;
  onClose: () => void;
  onDisconnected: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  async function disconnect() {
    setPending(true);
    setError(undefined);
    try {
      await api.request(slackPath, { method: "DELETE" });
      flushSync(onClose);
      toast("success", "Slack was disconnected.");
      onDisconnected();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }

  return (
    <ConfirmDialog
      open={open}
      danger
      title="Disconnect Slack?"
      confirmLabel="Disconnect"
      pending={pending}
      error={error}
      onCancel={() => {
        setError(undefined);
        onClose();
      }}
      onConfirm={() => {
        void disconnect();
      }}
    >
      Messages to Slack are not sent any more. The token or the address of the webhook is deleted here, but still works
      until you revoke it in Slack.
    </ConfirmDialog>
  );
}
