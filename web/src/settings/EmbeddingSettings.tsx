import { useState } from "react";
import { Link } from "react-router";

import { describeError, toFormErrors } from "../api/failures";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { OwnProof, proofErrorFields, proofOf, proofRequired } from "../secondFactor/OwnProof";
import { useSession } from "../session/session";
import { CopyField } from "../app/CopyField";
import sharingStyles from "../sharing/sharing.module.css";
import {
  type CreatedEmbedKey,
  type EmbedKey,
  embedKeysPath,
  type EmbeddingSettings as Settings,
  embeddingPath,
} from "../sharing/types";
import {
  Badge,
  Button,
  Checkbox,
  ConfirmDialog,
  Dialog,
  EmptyState,
  Form,
  type FormErrors,
  FormFields,
  ListTable,
  requireFields,
  textOf,
  TextField,
  useToast,
} from "../ui";
import { explained } from "./byServer";
import styles from "./settings.module.css";

/** Whether other sites can show dashboards with signed tokens, the keys with which they sign, and which dashboards those are. */
export function EmbeddingSettings() {
  const embedding = useResource<Settings>(embeddingPath);
  const [adding, setAdding] = useState(false);
  const [created, setCreated] = useState<CreatedEmbedKey>();
  const close = () => {
    setAdding(false);
    setCreated(undefined);
  };
  return (
    <ResourceView
      resource={embedding}
      loading="Loading the settings for other sites"
      failed="The settings for other sites could not be loaded"
    >
      {(settings) => (
        <div className={styles.group}>
          <PageSection
            id="embedding"
            title="Embedded dashboards"
            description="Show dashboards in another site, such as one where your customers sign in. Its server signs a token for each visitor, which says whose rows they see. This is not a public link: without a token, nobody sees anything."
          >
            <Switch key={String(settings.enabled)} settings={settings} onChange={embedding.replace} />
            {settings.keys.length === 0 ? (
              <EmptyState title="No keys">The server of the other site needs one to sign its tokens.</EmptyState>
            ) : (
              <Keys keys={settings.keys} onDeleted={embedding.reload} />
            )}
            <div>
              <Button
                icon="plus"
                onClick={() => {
                  setAdding(true);
                }}
              >
                New key
              </Button>
            </div>
            {settings.embeds.length > 0 && <Embeds settings={settings} />}
            <Dialog
              open={adding}
              title={created === undefined ? "New key for another site" : "The new key"}
              {...(created === undefined ? {} : { loses: "The secret is not shown again. You can create a new key." })}
              onClose={close}
            >
              {created === undefined ? (
                <NewKey
                  needsPassword={settings.needs_password}
                  needsCode={settings.needs_code === true}
                  onCreated={(key) => {
                    setCreated(key);
                    embedding.reload();
                  }}
                />
              ) : (
                <NewestKey created={created} onDone={close} />
              )}
            </Dialog>
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

function Switch({ settings, onChange }: { settings: Settings; onChange: (settings: Settings) => void }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const isFixed = settings.enabled_source === "environment";

  async function save(values: FormData) {
    setPending(true);
    try {
      const saved = await api.request<Settings>(embeddingPath, {
        method: "PUT",
        body: { enabled: values.has("enabled") },
      });
      setErrors(undefined);
      toast(
        "success",
        saved.enabled ? "Saved. Other sites can show dashboards with a token." : "Saved. No token works.",
      );
      onChange(saved);
    } catch (error) {
      setErrors(toFormErrors(error));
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
        <Checkbox
          name="enabled"
          label="Allow other sites to show dashboards with signed tokens"
          defaultChecked={settings.enabled}
          disabled={isFixed}
          hint={explained(
            "If you turn this off, all of them stop immediately. They work again when you turn it back on.",
            isFixed && "PLOTGRES_SIGNED_EMBEDDING",
          )}
        />
      </FormFields>
      <p>
        {settings.embed_origins.length === 0 ? (
          <>
            No site may show anything in a frame yet. List the sites under <a href="#public-links">Public links</a>: the
            list is for both.
          </>
        ) : (
          <>
            These sites may show them: {settings.embed_origins.join(", ")}. The list is under{" "}
            <a href="#public-links">Public links</a>, and is for both.
          </>
        )}
      </p>
      {!isFixed && (
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            Save
          </Button>
        </div>
      )}
    </Form>
  );
}

function Keys({ keys, onDeleted }: { keys: readonly EmbedKey[]; onDeleted: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const [asked, setAsked] = useState<EmbedKey>();
  const [pending, setPending] = useState(false);

  async function remove({ id, name }: EmbedKey) {
    setPending(true);
    try {
      await api.request(`${embedKeysPath}/${id}`, { method: "DELETE" });
      toast("success", `${name} was deleted. Its tokens do not work any more.`);
      onDeleted();
    } catch (error) {
      toast("error", `The key was not deleted. ${describeError(error)}`);
    }
    setPending(false);
    setAsked(undefined);
  }

  return (
    <>
      <ListTable
        label="Keys of other sites"
        items={keys}
        keyOf={({ id }) => id}
        columns={[
          {
            header: "Key",
            cell: ({ id, name, created_by: maker, created_at, last_used_at: used, readable }) => (
              <>
                {name} {!readable && <Badge tone="warning">Does not work</Badge>}
                <span className={styles.detail}>
                  <code>{id}</code>
                </span>
                <span className={styles.detail}>
                  {used === null ? (
                    "Never used"
                  ) : (
                    <>
                      Last used <TimeAgo time={used} />
                    </>
                  )}
                  . Made{maker !== null && ` by ${maker.name}`} <TimeAgo time={created_at} />.
                </span>
                {!readable && (
                  <span className={styles.detail}>
                    It was encrypted with a key that this server does not have. Create a new one.
                  </span>
                )}
              </>
            ),
          },
          {
            header: "Actions",
            headerHidden: true,
            cell: (key) => (
              <Button
                aria-label={`Delete the key ${key.name}`}
                onClick={() => {
                  setAsked(key);
                }}
              >
                Delete
              </Button>
            ),
          },
        ]}
      />
      <ConfirmDialog
        open={asked !== undefined}
        title={`Delete the key ${asked?.name ?? ""}?`}
        confirmLabel="Delete key"
        danger
        pending={pending}
        onCancel={() => {
          setAsked(undefined);
        }}
        onConfirm={() => {
          if (asked !== undefined) {
            void remove(asked);
          }
        }}
      >
        Within a second, no page can load anything with it any more. To replace a key without interruption, create a new
        one first, give it to the site, and delete the old one when nothing uses it any more.
      </ConfirmDialog>
    </>
  );
}

function Embeds({ settings: { embeds, enabled } }: { settings: Settings }) {
  return (
    <ListTable
      label="Dashboards that other sites can show"
      items={embeds}
      keyOf={({ id }) => id}
      columns={[
        {
          header: "Dashboard",
          cell: ({ dashboard, saved_by: maker, saved_at, works }) => (
            <>
              <Link to={`/dashboards/${dashboard.id}`}>{dashboard.name}</Link>{" "}
              {!works ? <Badge tone="warning">Does not work</Badge> : !enabled && <Badge>Turned off</Badge>}
              <span className={styles.detail}>
                With the access of {maker.name}, who saved it <TimeAgo time={saved_at} />.
              </span>
            </>
          ),
        },
      ]}
    />
  );
}

function NewKey({
  needsPassword,
  needsCode,
  onCreated,
}: {
  needsPassword: boolean;
  needsCode: boolean;
  onCreated: (created: CreatedEmbedKey) => void;
}) {
  const { api } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function create(values: FormData) {
    setPending(true);
    try {
      onCreated(
        await api.request<CreatedEmbedKey>(embedKeysPath, {
          method: "POST",
          body: { name: textOf(values, "name"), ...proofOf(values) },
        }),
      );
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_name: "name", ...proofErrorFields }));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter a name.", ...proofRequired(values) })}
      onSubmit={(values) => {
        void create(values);
      }}
    >
      <p>
        <strong>Anyone who has this key can see everything that the dashboards for other sites can show</strong>, for
        every customer. Give it only to the server of the site, never to a browser.
      </p>
      <FormFields saving={pending}>
        <TextField
          name="name"
          label="Name"
          hint="Which site uses it, such as Customer portal."
          maxLength={200}
          data-autofocus
        />
        {needsPassword && <OwnProof needsCode={needsCode} />}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Create key
        </Button>
      </div>
    </Form>
  );
}

function NewestKey({ created: { key, secret }, onDone }: { created: CreatedEmbedKey; onDone: () => void }) {
  return (
    <div className={sharingStyles.section}>
      <CopyField
        name="secret"
        label="Secret"
        value={secret}
        hint="Copy it now. It is not shown again."
        copy="Copy secret"
        copied="The secret was copied."
        primary
      />
      <CopyField
        name="key"
        label="Identifier"
        value={key.id}
        hint="It says which key signed a token, as kid. It is no secret."
        copy="Copy identifier"
        copied="The identifier was copied."
      />
      <div>
        <Button onClick={onDone}>Done</Button>
      </div>
    </div>
  );
}
