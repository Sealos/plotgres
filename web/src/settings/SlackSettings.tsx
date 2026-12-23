import { useState } from "react";

import { describeError, toFormErrors } from "../api/failures";
import type { SlackSettings as Settings } from "../api/types";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { Button, ConfirmDialog, Form, type FormErrors, FormFields, PasswordField, Select, TextField, textOf, useToast } from "../ui";
import styles from "./settings.module.css";
import { channelsIn, fieldsOfErrors, methodNames, type SlackAnswer, slackPath } from "./slack";

/** Where messages to Slack go. An administrator can change it unless the server sets it. */
export function SlackSettings() {
  const slack = useResource<SlackAnswer>(slackPath);
  /** Starts the forms anew after a change, so that no secret stays in a field. */
  const [changes, setChanges] = useState(0);
  const change = (answer: SlackAnswer) => {
    setChanges((count) => count + 1);
    slack.replace(answer);
  };
  return (
    <ResourceView resource={slack} loading="Loading the settings for Slack" failed="The settings for Slack could not be loaded">
      {({ settings }) => (
        <div className={styles.group}>
          <PageSection title="Slack" description="For messages to channels. Tokens and addresses of webhooks are never shown.">
            {settings === null && <p>Slack is not connected.</p>}
            {settings?.source === "environment" && <p>Set by the environment variables of the server, so it cannot be changed here.</p>}
            {settings !== null && <Facts settings={settings} />}
            {settings !== null && <TestMessage key={`test ${String(changes)}`} settings={settings} />}
            {settings?.source !== "environment" && <Connect key={`connect ${String(changes)}`} settings={settings} onChange={change} />}
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

function Facts({ settings: { source, method, default_channel: fallback, channels } }: { settings: Settings }) {
  const facts: [string, string, string][] = method === "webhook"
    ? [["Webhook", "Set, not shown", "PLOTGRES_SLACK_WEBHOOK_URL"]]
    : [
      ["Bot token", "Set, not shown", "PLOTGRES_SLACK_BOT_TOKEN"],
      ["Default", fallback, "PLOTGRES_SLACK_DEFAULT_CHANNEL"],
      ["Channels", channels.join(", "), "PLOTGRES_SLACK_CHANNELS"],
    ];
  return (
    <dl className={styles.facts}>
      {facts.map(([name, value, variable]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{value} {source === "environment" && <code className={styles.variable}>{variable}</code>}</dd>
        </div>
      ))}
    </dl>
  );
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
    <Form pending={pending} errors={errors} onSubmit={(values) => { void send(textOf(values, "test_channel")); }}>
      {method === "bot_token" && (
        <Select name="test_channel" label="Channel for the test" defaultValue={fallback} options={channels.map((channel) => ({ value: channel, label: channel }))} />
      )}
      <div><Button type="submit" pending={pending}>Send a test to Slack</Button></div>
    </Form>
  );
}

function Connect({ settings, onChange }: { settings: Settings | null; onChange: (answer: SlackAnswer) => void }) {
  const { api } = useSession();
  const toast = useToast();
  const [method, setMethod] = useState<Settings["method"]>(settings?.method ?? "webhook");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [asking, setAsking] = useState(false);
  const [refusal, setRefusal] = useState<string>();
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

  async function disconnect() {
    setPending(true);
    try {
      await api.request(slackPath, { method: "DELETE" });
      setAsking(false);
      toast("success", "Slack was disconnected.");
      onChange({ settings: null });
    } catch (error) {
      setRefusal(describeError(error));
    }
    setPending(false);
  }

  return (
    <>
      <Form pending={pending} errors={errors} onSubmit={(values) => { void save(values); }}>
        <FormFields saving={pending}>
          <Select
            name="method"
            label="Connect with"
            value={method}
            options={Object.entries(methodNames).map(([value, label]) => ({ value, label }))}
            onChange={({ target }) => { setMethod(target.value === "bot_token" ? "bot_token" : "webhook"); }}
          />
          <PasswordField
            key={method}
            name="secret"
            label={method === "webhook" ? "Webhook address" : "Bot token"}
            autoComplete="new-password"
            hint={isStored ? "Leave it empty to keep the one that is stored." : method === "webhook" ? "Starts with https://hooks.slack.com/services/" : "Starts with xoxb-. The app needs the scope chat:write."}
          />
          {method === "bot_token" && (
            <>
              <TextField name="default_channel" label="Default channel" defaultValue={settings?.default_channel ?? ""} hint="A name such as #alerts, or an ID such as C0123456789. Private channels need the ID, and the app has to be in them." />
              <TextField
                name="channels"
                label="Other channels that may be used"
                optional
                defaultValue={settings?.channels.filter((channel) => channel !== settings.default_channel).join(", ") ?? ""}
                hint="Separated by commas."
              />
            </>
          )}
        </FormFields>
        <div className={styles.buttons}>
          <Button type="submit" variant="primary" pending={pending && !asking}>{settings === null ? "Connect Slack" : "Save"}</Button>
          {settings !== null && <Button onClick={() => { setRefusal(undefined); setAsking(true); }}>Disconnect</Button>}
        </div>
      </Form>
      <ConfirmDialog
        open={asking}
        danger
        title="Disconnect Slack?"
        confirmLabel="Disconnect"
        pending={pending}
        error={refusal}
        onCancel={() => { setAsking(false); }}
        onConfirm={() => { void disconnect(); }}
      >
        Messages to Slack are not sent any more. The token or the address of the webhook is deleted here, but still works until you revoke it in Slack.
      </ConfirmDialog>
    </>
  );
}
