import { useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError, toApiError, toFormErrors } from "../api/failures";
import type { AccessLevel, ConnectionSettings, Named, PasswordLink, UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { useLatest } from "../app/late";
import { accessNames, cappedBy, levelsFor } from "../connections/access";
import { type PeopleGroup, peopleGroupsPath } from "../groups/groups";
import { type Role, roleOptions } from "../shell/navigation";
import { useSession } from "../session/session";
import { useSignInMethods } from "../session/useSignInMethods";
import {
  Button,
  Checkbox,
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
import type { NewPasswordLink } from "./PasswordLinkDialog";
import { userErrorFields } from "./users";
import styles from "./users.module.css";

interface AddUserDialogProps {
  open: boolean;
  /** Whether the server can send email. */
  canEmail: boolean;
  onClose: () => void;
  /**
   * `closed` if that happened meanwhile: the person does something else now. There is no link
   * then, and also not if it was sent or passwords are turned off.
   */
  onAdded: (created: NewPasswordLink | undefined, closed: boolean) => void;
  /** The role does not allow it any more. */
  onRefused: (error: ApiError) => void;
}

export function AddUserDialog({ open, ...props }: AddUserDialogProps) {
  return (
    <Dialog open={open} title="Add a user" onClose={props.onClose}>
      <AddUserForm {...props} />
    </Dialog>
  );
}

function AddUserForm({ canEmail, onClose, onAdded, onRefused }: Omit<AddUserDialogProps, "open">) {
  const { api } = useSession();
  const toast = useToast();
  const attempt = useLatest();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [role, setRole] = useState<Role>("viewer");
  const [levels, setLevels] = useState<Readonly<Record<string, AccessLevel>>>({});
  // Without them, the user can still be added.
  const connections =
    useResource<{ connections: readonly (Named & Pick<ConnectionSettings, "default_access">)[] }>("/api/connections")
      .data?.connections ?? [];
  const loadedGroups = useResource<{ groups: readonly PeopleGroup[] }>(peopleGroupsPath);
  const groups = loadedGroups.data?.groups ?? [];
  const [joined, setJoined] = useState<readonly string[]>([]);
  const passwords = useSignInMethods().methods?.password !== false;

  async function add(values: FormData) {
    const signal = attempt.begin();
    const sends = values.has("send_email");
    setPending(true);
    try {
      const {
        id,
        name,
        email,
        password_link: link,
      } = await api.request<UserAccount & { password_link?: PasswordLink }>("/api/users", {
        method: "POST",
        body: {
          name: textOf(values, "name").trim(),
          email: textOf(values, "email").trim(),
          role: textOf(values, "role"),
          ...(sends ? { send_email: true } : {}),
        },
      });
      const failed: string[] = [];
      for (const connection of role === "administrator" ? [] : connections) {
        const access = levels[connection.id];
        if (access !== undefined && access !== connection.default_access) {
          await api
            .request(`/api/connections/${connection.id}/grants/${id}`, { method: "PUT", body: { access } })
            .catch(() => {
              failed.push(connection.name);
            });
        }
      }
      if (failed.length > 0) {
        toast(
          "error",
          `${name} was added, but the access to ${failed.join(" and ")} was not saved. Choose it again on their page.`,
        );
      }
      const missed: string[] = [];
      for (const group of role === "administrator" ? [] : groups.filter((one) => joined.includes(one.id))) {
        await api
          .request(`${peopleGroupsPath}/${group.id}/members`, { method: "POST", body: { user_ids: [id] } })
          .catch(() => {
            missed.push(`“${group.name}”`);
          });
      }
      if (missed.length > 0) {
        toast("error", `${name} was added, but not to ${missed.join(" and ")}. Do it again on their page.`);
      }
      if (link === undefined) {
        toast(
          "success",
          `${name} was added. ${
            !sends
              ? "They sign in through a provider with this email."
              : passwords
                ? `A link to choose a password is on its way to ${email}.`
                : `An email that says how to sign in is on its way to ${email}.`
          }`,
        );
      } else if (signal.aborted) {
        toast("success", `${name} was added, but the link was not shown. Create a new one on their page.`);
      }
      onAdded(signal.aborted || link === undefined ? undefined : { name, link }, signal.aborted);
    } catch (error) {
      if (signal.aborted) {
        toast("error", `${textOf(values, "name").trim()} was not added. ${describeError(error)}`);
      }
      setErrors(toFormErrors(error, userErrorFields));
      setPending(false);
      const failure = toApiError(error);
      if (failure.status === 403) {
        onRefused(failure);
      }
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter a name.", email: "Enter an email." })}
      onSubmit={(values) => {
        void add(values);
      }}
    >
      <FormFields saving={pending}>
        <TextField name="name" label="Name" autoComplete="off" data-autofocus />
        <TextField
          name="email"
          label="Email"
          type="email"
          autoComplete="off"
          hint={
            (passwords ? "They sign in with it." : "Use the one that they have at the provider, which connects them.") +
            (canEmail
              ? ""
              : passwords
                ? " Plotgres sends nothing there: you get a link to give to them."
                : " Plotgres sends nothing there.")
          }
        />
        <Select
          name="role"
          label="Role"
          value={role}
          options={roleOptions}
          onChange={(event) => {
            setRole(event.target.value as Role);
          }}
        />
        {role !== "administrator" && loadedGroups.error !== undefined && (
          <p role="alert">The groups could not be loaded. You can add the person to them later, on their page.</p>
        )}
        {role !== "administrator" && groups.length > 0 && (
          <fieldset className={styles.data}>
            <legend>Groups</legend>
            {groups.map(({ id, name, access }) => (
              <Checkbox
                key={id}
                name={`group-${id}`}
                label={name}
                hint={
                  access.length === 0
                    ? "Gives nothing yet"
                    : `Gives ${access.map((given) => `${accessNames[cappedBy(role, given.access)]} on ${given.name}`).join(", ")}`
                }
                checked={joined.includes(id)}
                onChange={({ target }) => {
                  setJoined(target.checked ? [...joined, id] : joined.filter((other) => other !== id));
                }}
              />
            ))}
          </fieldset>
        )}
        <DataAccess
          role={role}
          connections={connections}
          levels={levels}
          groups={groups.filter(({ id }) => joined.includes(id))}
          onChange={setLevels}
        />
        {canEmail && (
          <Checkbox
            name="send_email"
            label={passwords ? "Send the link by email" : "Tell them by email"}
            defaultChecked
            hint={
              passwords
                ? "They choose a password with it. Otherwise you get it, to give to them."
                : "The message says how to sign in."
            }
          />
        )}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Add user
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

interface DataAccessProps {
  role: Role;
  connections: readonly (Named & Pick<ConnectionSettings, "default_access">)[];
  /** What was chosen. The others have the default. */
  levels: Readonly<Record<string, AccessLevel>>;
  /** Those that the person will be in. */
  groups: readonly PeopleGroup[];
  onChange: (levels: Readonly<Record<string, AccessLevel>>) => void;
}

/** Which data the new person will see, so that their first dashboard is not a surprise. */
function DataAccess({ role, connections, levels, groups, onChange }: DataAccessProps) {
  if (connections.length === 0) {
    return null;
  }
  if (role === "administrator") {
    return <p>Administrators see the data of every connection.</p>;
  }
  const levelOf = ({ id, default_access: byDefault }: DataAccessProps["connections"][number]) =>
    levels[id] ?? byDefault;
  const given = new Set(groups.flatMap(({ access }) => access.map(({ connection_id: id }) => id)));
  const hidden = connections
    .filter((connection) => levelOf(connection) === "none" && !given.has(connection.id))
    .map(({ name }) => name);
  return (
    <fieldset className={styles.data}>
      <legend>What they can use</legend>
      {connections.map((connection) => (
        <Select
          key={connection.id}
          name={`access-${connection.id}`}
          label={connection.name}
          value={levelOf(connection)}
          options={levelsFor(role, levelOf(connection)).map(({ value, label }) => ({
            value,
            label: value === connection.default_access ? `${label} (default)` : label,
          }))}
          onChange={(event) => {
            onChange({ ...levels, [connection.id]: event.target.value as AccessLevel });
          }}
        />
      ))}
      <p role="status">
        {hidden.length === 0
          ? ""
          : `They will not see the data of ${hidden.join(", ")}. Cards with it say “No access”. Choose ${accessNames.view} to show it to them.`}
      </p>
    </fieldset>
  );
}
