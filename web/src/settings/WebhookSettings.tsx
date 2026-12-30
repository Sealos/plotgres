import { type ReactNode, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { describeError, toFormErrors } from "../api/failures";
import { type Resource, useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { CopyField } from "../app/CopyField";
import {
  Button,
  Checkbox,
  ConfirmDialog,
  Dialog,
  Form,
  type FormErrors,
  FormFields,
  ListTable,
  PasswordField,
  requireFields,
  textOf,
  TextField,
  useToast,
} from "../ui";
import { explained } from "./byServer";
import styles from "./settings.module.css";
import {
  fieldsOfErrors,
  type SavedWebhook,
  type Webhook,
  type WebhookChannel,
  type WebhooksAnswer,
  webhooksPath,
} from "./webhooks";

interface Words {
  /** The end of the address of the section. */
  id: string;
  title: string;
  description: string;
  none: string;
  variable: string;
  add: string;
  nameHint: string;
  address: string;
  addressHint: string;
  accepted: (name: string) => string;
  removed: ReactNode;
}

const words: Record<WebhookChannel, Words> = {
  teams: {
    id: "teams",
    title: "Microsoft Teams",
    description: "For messages to channels and chats, through a workflow in Teams. Its address is never shown.",
    none: "No channel of Teams is connected.",
    variable: "PLOTGRES_TEAMS_WEBHOOKS",
    add: "Add a channel of Teams",
    nameHint: "The name that people select, such as the name of the channel.",
    address: "Address of the workflow",
    addressHint:
      "In Teams, open the menu of the channel, choose Workflows and the template “Send webhook alerts to a channel”, and copy its address.",
    // The answer of a workflow comes before it posts anything.
    accepted: (name) => `The workflow took a test message for ${name}. Look for it in Teams.`,
    removed:
      "No more messages are sent to it. Those that are still waiting fail, and a new one with the same name does not get them. Alerts and reports keep the name, so their later messages go to a new one that has it. The workflow in Teams stays until you delete it there.",
  },
  webhook: {
    id: "webhooks",
    title: "Webhooks",
    description: "For messages to other programs, as signed JSON. The addresses are never shown.",
    none: "There is no webhook.",
    variable: "PLOTGRES_WEBHOOKS",
    add: "Add a webhook",
    nameHint: "The name that people select, such as the name of the program.",
    address: "Address",
    addressHint: "Starts with https://. Plotgres sends a POST request to it.",
    accepted: (name) => `${name} accepted a test message.`,
    removed:
      "No more messages are sent to it. Those that are still waiting fail, and a new one with the same name does not get them. Alerts and reports keep the name, so their later messages go to a new one that has it.",
  },
};

/** The addresses for Teams and for other programs. An administrator can change them unless the server sets them. */
export function WebhookSettings() {
  const webhooks = useResource<WebhooksAnswer>(webhooksPath);
  return (
    <ResourceView
      resource={webhooks}
      loading="Loading the settings for webhooks"
      failed="The settings for webhooks could not be loaded"
    >
      {(answer) => (
        <>
          <Channel channel="teams" settings={answer.teams} resource={webhooks} />
          <Channel channel="webhook" settings={answer.webhook} resource={webhooks} />
        </>
      )}
    </ResourceView>
  );
}

interface ChannelProps {
  channel: WebhookChannel;
  settings: WebhooksAnswer[WebhookChannel];
  resource: Resource<WebhooksAnswer>;
}

function Channel({ channel, settings: { source, webhooks }, resource }: ChannelProps) {
  const text = words[channel];
  const region = useRef<HTMLElement>(null);
  const [editing, setEditing] = useState<Webhook | "new">();
  const [asked, setAsked] = useState<Webhook>();
  return (
    <div className={styles.group}>
      <PageSection id={text.id} ref={region} title={text.title} description={text.description}>
        {source === "environment" && <p>{explained("", text.variable)}</p>}
        {webhooks.length === 0 ? (
          <p>{text.none}</p>
        ) : (
          <ListTable
            label={text.title}
            items={webhooks}
            keyOf={({ name }) => name}
            columns={[
              { header: "Name", cell: ({ name }) => name },
              {
                header: "Actions",
                headerHidden: true,
                cell: (webhook) => (
                  <div className={styles.buttons}>
                    <SendTest channel={channel} name={webhook.name} />
                    {webhook.id !== null && (
                      <>
                        <Button
                          onClick={() => {
                            setEditing(webhook);
                          }}
                          aria-label={`Change ${webhook.name}`}
                        >
                          Change
                        </Button>
                        <Button
                          onClick={() => {
                            setAsked(webhook);
                          }}
                          aria-label={`Remove ${webhook.name}`}
                        >
                          Remove
                        </Button>
                      </>
                    )}
                  </div>
                ),
              },
            ]}
          />
        )}
        {source === "app" && (
          <div>
            <Button
              icon="plus"
              onClick={() => {
                setEditing("new");
              }}
            >
              {text.add}
            </Button>
          </div>
        )}
        {editing !== undefined && (
          <Editor
            channel={channel}
            webhook={editing === "new" ? undefined : editing}
            onSaved={resource.reload}
            onClose={() => {
              setEditing(undefined);
            }}
          />
        )}
        <RemoveDialog
          channel={channel}
          webhook={asked}
          onClose={() => {
            setAsked(undefined);
          }}
          onRemoved={() => {
            region.current?.focus();
            resource.reload();
          }}
        />
      </PageSection>
    </div>
  );
}

function SendTest({ channel, name }: { channel: WebhookChannel; name: string }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);

  async function send() {
    setPending(true);
    try {
      await api.request(`${webhooksPath}/test`, { method: "POST", body: { channel, name } });
      toast("success", words[channel].accepted(name));
    } catch (error) {
      toast("error", describeError(error));
    }
    setPending(false);
  }

  return (
    <Button
      pending={pending}
      onClick={() => {
        void send();
      }}
      aria-label={`Send a test to ${name}`}
    >
      Send a test
    </Button>
  );
}

/** The form for a new address, or for another one with the same name. Then what checks the signatures, if it is new. */
function Editor({
  channel,
  webhook,
  onSaved,
  onClose,
}: {
  channel: WebhookChannel;
  webhook: Webhook | undefined;
  onSaved: () => void;
  onClose: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const text = words[channel];
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [saved, setSaved] = useState<SavedWebhook>();

  async function save(values: FormData) {
    const address = textOf(values, "address").trim();
    setPending(true);
    try {
      const answer = await (webhook === undefined
        ? api.request<SavedWebhook>(webhooksPath, {
            method: "POST",
            body: { channel, name: textOf(values, "name"), address },
          })
        : api.request<SavedWebhook>(`${webhooksPath}/${webhook.id ?? ""}`, {
            method: "PUT",
            body: { address: address === "" ? null : address, new_signing_secret: values.has("renew") },
          }));
      onSaved();
      if (answer.signing_secret === null) {
        flushSync(onClose);
        toast("success", `${answer.name} was saved. Send a test to see whether it works.`);
      } else {
        setSaved(answer);
      }
    } catch (error) {
      setErrors(toFormErrors(error, fieldsOfErrors));
    }
    setPending(false);
  }

  const validate = (values: FormData) =>
    requireFields(values, webhook === undefined ? { name: "Enter a name.", address: "Enter the address." } : {});
  return (
    <Dialog
      open
      title={saved !== undefined ? "Signing secret" : webhook === undefined ? text.add : `Change ${webhook.name}`}
      onClose={onClose}
    >
      {saved?.signing_secret != null ? (
        <>
          <CopyField
            name="signing_secret"
            label={`Signing secret of ${saved.name}`}
            value={saved.signing_secret}
            hint="Copy it now. It is not shown again. The program that gets the messages needs it to check that they come from Plotgres."
            copy="Copy secret"
            copied="The secret was copied."
            primary
          />
          <div>
            <Button onClick={onClose}>Done</Button>
          </div>
        </>
      ) : (
        <Form
          pending={pending}
          errors={errors}
          validate={validate}
          onSubmit={(values) => {
            void save(values);
          }}
        >
          <FormFields saving={pending}>
            {webhook === undefined && (
              <TextField name="name" label="Name" maxLength={60} hint={text.nameHint} data-autofocus />
            )}
            <PasswordField
              name="address"
              label={text.address}
              autoComplete="new-password"
              hint={webhook === undefined ? text.addressHint : "Leave it empty to keep the one that is stored."}
            />
            {webhook !== undefined && channel === "webhook" && (
              <Checkbox
                name="renew"
                label="Create a new signing secret"
                hint="The present one ends at once, so the program refuses messages until it has the new one."
              />
            )}
          </FormFields>
          <div className={styles.buttons}>
            <Button type="submit" variant="primary" pending={pending}>
              {webhook === undefined ? "Add" : "Save"}
            </Button>
            <Button variant="quiet" onClick={onClose}>
              Cancel
            </Button>
          </div>
        </Form>
      )}
    </Dialog>
  );
}

function RemoveDialog({
  channel,
  webhook,
  onClose,
  onRemoved,
}: {
  channel: WebhookChannel;
  webhook: Webhook | undefined;
  onClose: () => void;
  onRemoved: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const close = () => {
    setError(undefined);
    onClose();
  };

  async function remove({ id, name }: Webhook) {
    setPending(true);
    try {
      await api.request(`${webhooksPath}/${id ?? ""}`, { method: "DELETE" });
      flushSync(close);
      toast("success", `${name} was removed.`);
      onRemoved();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }

  return (
    <ConfirmDialog
      open={webhook !== undefined}
      danger
      title={`Remove ${webhook?.name ?? ""}?`}
      confirmLabel="Remove"
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => {
        if (webhook !== undefined) {
          void remove(webhook);
        }
      }}
    >
      {words[channel].removed}
    </ConfirmDialog>
  );
}
