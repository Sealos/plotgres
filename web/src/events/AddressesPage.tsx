import { useState } from "react";

import { fromElsewhere } from "../address";
import { describeError, toFormErrors } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { FolderField } from "../app/FolderField";
import { nameOfFolder, personalFolder } from "../app/folders";
import { useFolders } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { useSession } from "../session/session";
import { CopyField } from "../app/CopyField";
import { PageHeader } from "../shell/AppShell";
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
  IconButton,
  ListTable,
  Menu,
  MenuItem,
  requireFields,
  textOf,
  TextField,
  useToast,
} from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./events.module.css";

export const addressesPath = "/api/event-addresses";
const incomingPath = "/api/incoming-events";

/** Where a program sends events. See internal/events/addresses.go. */
interface EventAddress {
  id: string;
  name: string;
  /** Null once the folder was deleted. */
  folder_id: string | null;
  owner: Named;
  state: "works" | "folder_deleted" | "person_inactive" | "role_too_low";
  events: number;
  created_at: string;
  last_used_at: string | null;
  may_replace: boolean;
}

interface MadeAddress {
  address: EventAddress;
  secret: string;
}

/** Why an address takes nothing. */
const reasonOf = ({ state, owner }: EventAddress) =>
  ({
    works: undefined,
    folder_deleted: "Its folder was deleted. Create a new address for another one.",
    person_inactive: `${owner.name} is deactivated. It works again if someone activates them.`,
    role_too_low: `${owner.name} may not write events any more.`,
  })[state];

/** The addresses to which programs send events: one's own, and for administrators those of everybody. */
export function AddressesPage() {
  usePageTitle("Events from programs");
  const { user } = useSession();
  const { folders } = useFolders();
  const list = useResource<{ addresses: readonly EventAddress[] }>(addressesPath);
  const [adding, setAdding] = useState(false);
  const [made, setMade] = useState<MadeAddress>();
  const [asked, setAsked] = useState<{ what: "replace" | "revoke"; address: EventAddress }>();
  const create = (
    <Button
      variant="primary"
      icon="plus"
      onClick={() => {
        setAdding(true);
      }}
    >
      New address
    </Button>
  );
  const close = () => {
    setAsked(undefined);
  };
  const show = (next: MadeAddress) => {
    setMade(next);
    setAdding(false);
    close();
    list.reload();
  };
  return (
    <>
      <PageHeader
        title="Events from programs"
        actions={
          <>
            <LinkButton to="/events">All events</LinkButton>
            {(list.data?.addresses.length ?? 0) > 0 && create}
          </>
        }
      />
      <ResourceView resource={list} loading="Loading the addresses" failed="The addresses could not be loaded">
        {({ addresses }) =>
          addresses.length === 0 ? (
            <EmptyState title="No addresses yet" action={create}>
              A deployment script or another program can send events here, such as Release 2.4. Create an address for a
              folder, and give its secret to the program.
            </EmptyState>
          ) : (
            <ListTable
              label="Addresses for events"
              items={addresses}
              keyOf={({ id }) => id}
              columns={[
                {
                  header: "Address",
                  cell: (address) => (
                    <>
                      {address.name}
                      {address.state !== "works" && (
                        <>
                          {" "}
                          <Badge tone="warning">Stopped</Badge>
                        </>
                      )}
                      {reasonOf(address) !== undefined && <span className={styles.detail}>{reasonOf(address)}</span>}
                      {user.role === "administrator" && address.owner.id !== user.id && (
                        <span className={styles.detail}>Of {address.owner.name}</span>
                      )}
                    </>
                  ),
                },
                {
                  header: "Folder",
                  wideOnly: true,
                  cell: ({ folder_id: folder }) => (folder === null ? "" : nameOfFolder(folders, folder)),
                },
                { header: "Events", wideOnly: true, cell: ({ events }) => events.toLocaleString("en") },
                {
                  header: "Last used",
                  cell: ({ last_used_at: time }) => (time === null ? "Never" : <TimeAgo time={time} />),
                },
                {
                  header: "Actions",
                  headerHidden: true,
                  cell: (address) => (
                    <Menu
                      label={address.name}
                      trigger={(props) => <IconButton {...props} icon="more" label={`More for ${address.name}`} />}
                    >
                      {address.may_replace && (
                        <MenuItem
                          onSelect={() => {
                            setAsked({ what: "replace", address });
                          }}
                        >
                          New secret
                        </MenuItem>
                      )}
                      <MenuItem
                        danger
                        onSelect={() => {
                          setAsked({ what: "revoke", address });
                        }}
                      >
                        Revoke
                      </MenuItem>
                    </Menu>
                  ),
                },
              ]}
            />
          )
        }
      </ResourceView>
      <Dialog
        open={adding}
        title="New address for events"
        onClose={() => {
          setAdding(false);
        }}
      >
        <NewAddress
          onMade={show}
          onCancel={() => {
            setAdding(false);
          }}
        />
      </Dialog>
      <Dialog
        open={made !== undefined}
        title={`The secret of ${made?.address.name ?? ""}`}
        loses="The secret is not shown again. If you did not copy it, you need a new one."
        onClose={() => {
          setMade(undefined);
        }}
      >
        {made !== undefined && (
          <NewestSecret
            made={made}
            onDone={() => {
              setMade(undefined);
            }}
          />
        )}
      </Dialog>
      <ReplaceDialog address={asked?.what === "replace" ? asked.address : undefined} onClose={close} onMade={show} />
      <RevokeDialog
        address={asked?.what === "revoke" ? asked.address : undefined}
        onClose={close}
        onDone={() => {
          close();
          list.reload();
        }}
      />
    </>
  );
}

function NewAddress({ onMade, onCancel }: { onMade: (made: MadeAddress) => void; onCancel: () => void }) {
  const { api } = useSession();
  const all = useFolders();
  // Nobody else sees what is personal, so no program sends it.
  const [folder, setFolder] = useState("");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function create(values: FormData) {
    setPending(true);
    try {
      onMade(
        await api.request<MadeAddress>(addressesPath, {
          method: "POST",
          body: { name: textOf(values, "name").trim(), folder_id: folder },
        }),
      );
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_name: "name", unknown_folder: "folder", personal_folder: "folder" }));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter a name.", folder: "Choose a folder." })}
      onSubmit={(values) => {
        void create(values);
      }}
    >
      <p>
        A program with its secret can add events to this folder and change its own, and nothing else. It stops when you
        may not write events any more.
      </p>
      <FormFields saving={pending}>
        <TextField
          name="name"
          label="Name"
          hint="What sends the events, such as Deployments. Everyone sees this name next to them."
          maxLength={100}
          autoComplete="off"
          data-autofocus
        />
        <FolderField
          places={all}
          value={folder}
          onChange={setFolder}
          without={personalFolder}
          hint="Everyone sees the events. Charts show them if their question or dashboard is in the same folder, or in one inside."
        />
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending} disabled={!all.isLoaded}>
          Create address
        </Button>{" "}
        <Button variant="quiet" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

/** The only time that a secret is shown: the server has just its hash. */
function NewestSecret({ made: { secret }, onDone }: { made: MadeAddress; onDone: () => void }) {
  const address = fromElsewhere(incomingPath);
  const example = `curl --fail-with-body --header "Authorization: Bearer $PLOTGRES_EVENTS" \\
  --json '{"name": "Release 2.4", "id": "release-2.4"}' \\
  ${address}`;
  return (
    <>
      <CopyField
        name="secret"
        label="Secret"
        value={secret}
        copy="Copy secret"
        copied="The secret was copied."
        primary
        hint="Copy it now. It is not shown again. Anyone who has it can send events, so treat it like a password."
      />
      <CopyField
        name="example"
        label="Example, with the secret in PLOTGRES_EVENTS"
        value={example}
        copy="Copy example"
        copied="The example was copied."
        rows={3}
      />
      <CopyField
        name="address"
        label="Address with the secret in it"
        value={`${address}/${secret}`}
        copy="Copy address"
        copied="The address was copied."
        hint="Only for programs that cannot send a header. Addresses end up in the logs of proxies."
      />
      <div>
        <Button onClick={onDone}>Done</Button>
      </div>
    </>
  );
}

interface AskProps {
  address: EventAddress | undefined;
  onClose: () => void;
}

/** What both dialogs do: ask the server, and stay open with what went wrong. */
function useAsking(onClose: () => void) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  return {
    pending,
    error,
    close: () => {
      setError(undefined);
      onClose();
    },
    run: async (action: () => Promise<void>) => {
      setPending(true);
      setError(undefined);
      try {
        await action();
      } catch (failure) {
        setError(describeError(failure));
      }
      setPending(false);
    },
  };
}

function ReplaceDialog({ address, onClose, onMade }: AskProps & { onMade: (made: MadeAddress) => void }) {
  const { api } = useSession();
  const { pending, error, close, run } = useAsking(onClose);
  return (
    <ConfirmDialog
      open={address !== undefined}
      title={`Create a new secret for ${address?.name ?? ""}?`}
      confirmLabel="Create new secret"
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => {
        void run(async () => {
          onMade(
            await api.request<MadeAddress>(`${addressesPath}/${address?.id ?? ""}/secret`, {
              method: "POST",
              body: {},
            }),
          );
        });
      }}
    >
      The secret that the program has now stops at once.
    </ConfirmDialog>
  );
}

function RevokeDialog({ address, onClose, onDone }: AskProps & { onDone: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const [deletes, setDeletes] = useState(false);
  const { pending, error, close, run } = useAsking(onClose);
  const reset = () => {
    setDeletes(false);
  };
  return (
    <ConfirmDialog
      open={address !== undefined}
      danger
      title={`Revoke the address ${address?.name ?? ""}?`}
      confirmLabel="Revoke"
      pending={pending}
      error={error}
      onCancel={() => {
        reset();
        close();
      }}
      onConfirm={() => {
        void run(async () => {
          await api.request(`${addressesPath}/${address?.id ?? ""}?events=${deletes ? "delete" : "keep"}`, {
            method: "DELETE",
          });
          toast("success", `The address ${address?.name ?? ""} does not work any more.`);
          reset();
          onDone();
        });
      }}
    >
      <p>Programs cannot send events with its secret any more. This cannot be undone.</p>
      {(address?.events ?? 0) > 0 && (
        <Checkbox
          name="delete"
          checked={deletes}
          onChange={({ target }) => {
            setDeletes(target.checked);
          }}
          label={
            address?.events === 1
              ? "Delete the event that it sent too"
              : `Delete the ${(address?.events ?? 0).toLocaleString("en")} events that it sent too`
          }
          hint="Including those that someone corrected or moved. Otherwise they stay."
        />
      )}
    </ConfirmDialog>
  );
}
