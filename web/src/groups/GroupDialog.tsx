import { useState } from "react";

import { toFormErrors } from "../api/failures";
import type { AccessLevel, ConnectionSummary, Named } from "../api/types";
import type { Resource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { givenLevels } from "../connections/access";
import { useSession } from "../session/session";
import { type Role, roleOptions } from "../shell/navigation";
import {
  Button,
  Dialog,
  Form,
  type FormErrors,
  FormFields,
  requireFields,
  Select,
  textOf,
  TextField,
  useToast,
} from "../ui";
import { type GroupMapping, type GroupProvider, groupsPath } from "./groups";
import styles from "./groups.module.css";

interface GroupDialogProps {
  open: boolean;
  /** Undefined for a new one. */
  mapping: GroupMapping | undefined;
  providers: readonly GroupProvider[];
  connections: Resource<{ connections: readonly ConnectionSummary[] }>;
  onClose: () => void;
  onSaved: () => void;
}

/** What a group at a sign-in provider gives. */
export function GroupDialog({ open, connections, ...props }: GroupDialogProps) {
  return (
    <Dialog
      open={open}
      title={props.mapping === undefined ? "Add a group of a sign-in provider" : `What “${props.mapping.group}” gives`}
      onClose={props.onClose}
    >
      {/* Saving replaces the whole access, so nobody can do it before all of it is there. */}
      <ResourceView
        resource={connections.error === undefined ? connections : { ...connections, data: undefined }}
        loading="Loading the connections"
        failed="The connections could not be loaded, so the group cannot be changed now"
      >
        {({ connections: items }) => <GroupForm {...props} connections={withMapped(items, props.mapping)} />}
      </ResourceView>
    </Dialog>
  );
}

/** Also those with access that are not in the list, because someone added them since. Otherwise saving would take it away. */
const withMapped = (connections: readonly Named[], mapping: GroupMapping | undefined): readonly Named[] => [
  ...connections,
  ...(mapping?.access ?? [])
    .filter(({ connection_id: id }) => !connections.some((one) => one.id === id))
    .map(({ connection_id: id, name }) => ({ id, name })),
];

const levels = [{ value: "", label: "Nothing" }, ...givenLevels];

const errorFields = {
  invalid_group: "group",
  group_taken: "group",
  invalid_provider: "provider",
  invalid_role: "role",
  administrators_not_allowed: "role",
  last_administrator: "role",
  role_from_environment: "role",
};

function GroupForm({
  mapping,
  providers,
  connections,
  onClose,
  onSaved,
}: Omit<GroupDialogProps, "open" | "connections"> & { connections: readonly Named[] }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [providerId, setProviderId] = useState(mapping?.provider ?? providers[0]?.id ?? "");
  const provider = providers.find(({ id }) => id === providerId);
  const roles = roleOptions.filter(
    ({ value }) => value !== "administrator" || provider?.administrators === true || mapping?.role === "administrator",
  );

  async function save(values: FormData) {
    const role =
      mapping?.role_from_environment === true ? mapping.role : ((textOf(values, "role") || null) as Role | null);
    const access = connections
      .map(({ id }) => ({ connection_id: id, access: textOf(values, `access-${id}`) as AccessLevel | "" }))
      .filter(({ access: level }) => level !== "");
    setPending(true);
    try {
      if (mapping === undefined) {
        const group = textOf(values, "group");
        await api.request(groupsPath, { method: "POST", body: { provider: providerId, group, role, access } });
        toast("success", `“${group}” was added. It applies when people sign in the next time.`);
      } else {
        await api.request(`${groupsPath}/${mapping.id}`, { method: "PUT", body: { role, access } });
        toast("success", `“${mapping.group}” was saved. It applies at once.`);
      }
      onSaved();
    } catch (error) {
      setErrors(toFormErrors(error, errorFields));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => (mapping === undefined ? requireFields(values, { group: "Enter the group." }) : {})}
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <FormFields saving={pending}>
        {mapping === undefined && (
          <>
            {providers.length > 1 && (
              <Select
                name="provider"
                label="Provider"
                value={providerId}
                onChange={({ target }) => {
                  setProviderId(target.value);
                }}
                options={providers.map(({ id, name }) => ({ value: id, label: name }))}
              />
            )}
            <TextField
              name="group"
              label="Group"
              code
              data-autofocus
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              maxLength={500}
              hint={
                provider?.identifiers === true
                  ? "The object ID of the group in Microsoft Entra, such as 0760b6cf-170e-4a14-91b3-4b78e0739963."
                  : `Exactly as ${provider?.name ?? "the provider"} sends it in “${provider?.source ?? ""}”, also in upper and lower case.`
              }
            />
          </>
        )}
        <Select
          name="role"
          label="Role"
          defaultValue={mapping?.role ?? ""}
          disabled={mapping?.role_from_environment === true}
          options={[{ value: "", label: "None: only access to connections" }, ...roles]}
          hint={
            mapping?.role_from_environment === true
              ? "An environment variable on the server sets it, so it cannot be changed here."
              : provider?.administrators === false
                ? "Groups may not make administrators, unless whoever runs Plotgres allows it with the setting that ends in ADMINISTRATORS_FROM_GROUPS."
                : "It replaces the role that you set by hand. If someone is in several groups, the highest role counts."
          }
        />
        {connections.length > 0 && (
          <fieldset className={styles.levels}>
            <legend>Access to connections</legend>
            <p className={styles.detail}>
              At least this much. A group never takes access away. Viewers never get more than View.
            </p>
            {connections.map(({ id, name }) => (
              <Select
                key={id}
                name={`access-${id}`}
                label={name}
                defaultValue={mapping?.access.find((one) => one.connection_id === id)?.access ?? ""}
                options={levels}
              />
            ))}
          </fieldset>
        )}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          {mapping === undefined ? "Add group" : "Save"}
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
