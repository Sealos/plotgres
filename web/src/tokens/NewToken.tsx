import { useEffect, useRef, useState } from "react";

import { fromElsewhere } from "../address";
import { toFormErrors } from "../api/failures";
import type { AccessLevel, ConnectionSummary } from "../api/types";
import { accessNames } from "../connections/access";
import { OwnProof, proofErrorFields, proofOf, proofRequired } from "../secondFactor/OwnProof";
import { useSession } from "../session/session";
import { type Role } from "../shell/navigation";
import { CopyField } from "../app/CopyField";
import { Button, Checkbox, Form, type FormErrors, FormFields, requireFields, Select, textOf, TextField } from "../ui";
import { McpConnection } from "./McpConnection";
import styles from "./tokens.module.css";
import { type CreatedToken, endsWithin, type Scope, scopes, usualEnd } from "./types";

const fieldOf = {
  invalid_name: "name",
  invalid_scopes: "scopes",
  invalid_expires_in_days: "expires",
  ...proofErrorFields,
};

export const chosenScopes = (values: FormData): Scope[] =>
  scopes.map(({ value }) => value).filter((scope) => values.has(scope));

export function validateToken(values: FormData) {
  const problems = requireFields(values, {
    ...(values.has("name") ? { name: "Enter a name." } : {}),
    ...proofRequired(values),
  });
  return chosenScopes(values).length === 0
    ? { ...problems, scopes: "Choose what the token may be used for." }
    : problems;
}

/** What it may be used for, at most what is offered. Nothing more than reading is chosen at first. Without any choice, Form says so at the top. */
export function ScopeFields({
  role,
  service = false,
  offered,
}: {
  role: Role;
  service?: boolean;
  offered?: readonly string[];
}) {
  return (
    <fieldset className={styles.scopes}>
      <legend>What it may be used for</legend>
      {scopes
        .filter(
          ({ value, forViewers, onlyForPeople, onlyForAdministrators }) =>
            (offered?.includes(value) ?? true) &&
            (role === "administrator" || !onlyForAdministrators) &&
            (forViewers || role !== "viewer") &&
            !(service && onlyForPeople),
        )
        .map(({ value, label, hint }) => (
          <Checkbox key={value} name={value} label={label} hint={hint} defaultChecked={value === "library:read"} />
        ))}
    </fieldset>
  );
}

interface NewTokenProps {
  path: string;
  maxDays: number;
  needsPassword: boolean;
  /** Whether it also needs one of the second factor. */
  needsCode: boolean;
  onCreated: (created: CreatedToken) => void;
}

/** A token with the access of the person. */
export function NewPersonalToken({ path, maxDays, needsPassword, needsCode, onCreated }: NewTokenProps) {
  const { api, user } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function create(values: FormData) {
    setPending(true);
    try {
      onCreated(
        await api.request<CreatedToken>(path, {
          method: "POST",
          body: {
            name: textOf(values, "name"),
            scopes: chosenScopes(values),
            expires_in_days: Number(textOf(values, "expires")),
            ...proofOf(values),
          },
        }),
      );
    } catch (error) {
      setErrors(toFormErrors(error, fieldOf));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={validateToken}
      onSubmit={(values) => {
        void create(values);
      }}
    >
      <p>
        A program with this token can do what you choose here, with your access at that time, and never more than you.
        It does not work for your account or the settings of Plotgres.
      </p>
      <FormFields saving={pending}>
        <TextField
          name="name"
          label="Name"
          hint="Where you use it, such as Nightly export. It is in the history of its queries."
          maxLength={100}
          data-autofocus
        />
        <ScopeFields role={user.role} />
        <Select name="expires" label="It expires" defaultValue={usualEnd(maxDays)} options={endsWithin(maxDays)} />
        {needsPassword && <OwnProof needsCode={needsCode} />}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Create token
        </Button>
      </div>
    </Form>
  );
}

const levels: Record<"editor" | "viewer", readonly AccessLevel[]> = {
  editor: ["none", "view", "explore", "sql"],
  viewer: ["none", "view"],
};

/** A token that belongs to nobody, with a role and access levels of its own. */
export function NewServiceToken({
  path,
  maxDays,
  needsPassword,
  needsCode,
  connections,
  onCreated,
}: NewTokenProps & { connections: readonly ConnectionSummary[] }) {
  const { api } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [role, setRole] = useState<"editor" | "viewer">("viewer");

  async function create(values: FormData) {
    setPending(true);
    try {
      onCreated(
        await api.request<CreatedToken>(path, {
          method: "POST",
          body: {
            name: textOf(values, "name"),
            role,
            scopes: chosenScopes(values),
            expires_in_days: Number(textOf(values, "expires")),
            grants: connections
              .map(({ id }) => ({ connection_id: id, access: textOf(values, `access-${id}`) }))
              .filter(({ access }) => access !== "none"),
            ...proofOf(values),
          },
        }),
      );
    } catch (error) {
      setErrors(toFormErrors(error, fieldOf));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={validateToken}
      onSubmit={(values) => {
        void create(values);
      }}
    >
      <p>
        For a program that does not belong to one person. It keeps working when the person who created it leaves, and
        has no access to private items.
      </p>
      <FormFields saving={pending}>
        <TextField
          name="name"
          label="Name"
          hint="What uses it, such as Data warehouse. It is in the history of its queries."
          maxLength={100}
          data-autofocus
        />
        <div className={styles.choices}>
          <Select
            name="role"
            label="Role"
            value={role}
            onChange={({ target }) => {
              setRole(target.value === "editor" ? "editor" : "viewer");
            }}
            options={[
              { value: "viewer", label: "Viewer" },
              { value: "editor", label: "Editor" },
            ]}
          />
          <Select name="expires" label="It expires" defaultValue={usualEnd(maxDays)} options={endsWithin(maxDays)} />
        </div>
        <ScopeFields key={role} role={role} service />
        <div className={styles.choices}>
          {connections.map(({ id, name }) => (
            <Select
              key={`${id} ${role}`}
              name={`access-${id}`}
              label={`Access to ${name}`}
              defaultValue="none"
              options={levels[role].map((level) => ({ value: level, label: accessNames[level] }))}
            />
          ))}
        </div>
        {connections.length === 0 && (
          <p className={styles.muted}>There are no connections yet, so it cannot read any data.</p>
        )}
        {needsPassword && <OwnProof needsCode={needsCode} />}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Create token
        </Button>
      </div>
    </Form>
  );
}

/** The only time that a token is shown: the server has just its hash. */
export function NewestToken({
  created: { token, secret },
  mcp,
  onDone,
}: {
  created: CreatedToken;
  mcp: boolean;
  onDone: () => void;
}) {
  const top = useRef<HTMLDivElement>(null);
  // The dialog can still be where the form before was scrolled to.
  useEffect(() => {
    top.current?.scrollIntoView({ block: "end" });
  }, []);
  return (
    <>
      <div ref={top} className={styles.connection}>
        <CopyField
          name="secret"
          label={`Token ${token.name}`}
          value={secret}
          hint="Copy it now. It is not shown again. Anyone who has it can use it, so treat it like a password."
          copy="Copy token"
          copied="The token was copied."
          primary
        />
      </div>
      <p>
        Programs send it in the header <code>Authorization: Bearer</code> to addresses below{" "}
        <code>{fromElsewhere("/api/v1")}</code>.
      </p>
      {mcp && <McpConnection titled secret={secret} hosts={[]} />}
      <div>
        <Button onClick={onDone}>Done</Button>
      </div>
    </>
  );
}
