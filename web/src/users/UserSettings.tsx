import { Fragment, type ReactNode, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";

import { describeError, toFormErrors } from "../api/failures";
import type { PasswordLink, UserAccount } from "../api/types";
import { PageSection } from "../app/PageSection";
import { TimeAgo } from "../app/TimeAgo";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { useSession } from "../session/session";
import { Button, ConfirmDialog, Form, type FormErrors, requireFields, Select, textOf, TextField, useToast } from "../ui";
import { type NewPasswordLink, PasswordLinkDialog } from "./PasswordLinkDialog";
import { roleOptions, UserStatus, userErrorFields } from "./users";
import styles from "./users.module.css";

interface UserSettingsProps {
  user: UserAccount;
  /** With the answer of the server to a change. */
  onChanged: (user: UserAccount) => void;
  /** After a change that has no such answer. */
  onOutdated: () => void;
}

export function UserSettings(props: UserSettingsProps) {
  const own = useSession().user.id === props.user.id;
  return (
    <div>
      <PageSection title="Details">
        <DetailsForm {...props} own={own} />
      </PageSection>
      {own ? (
        <PageSection title="Sign-in">
          <p>This is you. Change your password and end your sessions in <Link to="/account">your account</Link>.</p>
        </PageSection>
      ) : (
        <SignInSection {...props} />
      )}
    </div>
  );
}

function DetailsForm({ user, own, onChanged }: UserSettingsProps & { own: boolean }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [changed, setChanged] = useState(false);
  const { dialog } = useUnsavedChanges(changed);
  // What the fields started with. `user` can change under them, for example when a reset
  // of the password loads it again.
  const [shown, setShown] = useState({ user, saves: 0 });

  async function save(values: FormData) {
    // Only what was changed here, so that an old page does not take back what someone else did,
    // such as removing the role.
    const body = Object.fromEntries(
      (["name", "email", "role"] as const)
        .map((field) => [field, textOf(values, field).trim()] as const)
        .filter(([field, value]) => value !== shown.user[field]),
    );
    setPending(true);
    try {
      const saved = await api.request<UserAccount>(`/api/users/${user.id}`, { method: "PATCH", body });
      setErrors(undefined);
      setChanged(false);
      setShown({ user: saved, saves: shown.saves + 1 });
      toast("success", `${saved.name} was saved.`);
      onChanged(saved);
    } catch (error) {
      setErrors(toFormErrors(error, { ...userErrorFields, last_administrator: "role" }));
    }
    setPending(false);
  }

  return (
    <div onInput={() => { setChanged(true); }}>
      <Form
        pending={pending}
        errors={errors}
        validate={(values) => requireFields(values, { name: "Enter a name.", email: "Enter an email." })}
        onSubmit={(values) => { void save(values); }}
      >
        <Fragment key={shown.saves}>
          <TextField name="name" label="Name" autoComplete="off" defaultValue={shown.user.name} />
          <TextField
            name="email"
            label="Email"
            type="email"
            autoComplete="off"
            defaultValue={shown.user.email}
            hint="They sign in with it. A connection with row-level security can use it to decide which rows they see."
          />
          <Select
            name="role"
            label="Role"
            defaultValue={shown.user.role}
            options={roleOptions}
            hint={own ? "If you give up your role, you cannot come back to this page." : "Applies at once, also where they are signed in."}
          />
        </Fragment>
        <div><Button type="submit" variant="primary" pending={pending}>Save</Button></div>
      </Form>
      {dialog}
    </div>
  );
}

type Action = "link" | "sessions" | "deactivate";

function SignInSection({ user, onChanged, onOutdated }: UserSettingsProps) {
  const { api } = useSession();
  const toast = useToast();
  const { id, name, active, has_password: hasPassword, last_sign_in_at: lastSignIn } = user;
  const [asking, setAsking] = useState<Action>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const [created, setCreated] = useState<NewPasswordLink>();
  const region = useRef<HTMLElement>(null);

  const setActive = async (next: boolean) => {
    onChanged(await api.request<UserAccount>(`/api/users/${id}`, { method: "PATCH", body: { active: next } }));
    toast("success", next ? `${name} can sign in again.` : `${name} was deactivated.`);
  };

  const actions: Record<Action, { title: string; confirm: string; text: ReactNode; run: () => Promise<void> }> = {
    link: {
      title: hasPassword ? `Reset the password of ${name}?` : `Make a new link for ${name}?`,
      confirm: hasPassword ? "Reset password" : "Make link",
      text: hasPassword
        ? "Their password stops working and they are signed out everywhere, both at once. You get a link to give to them, with which they choose a new password."
        : "You get a link to give to them, with which they choose a password. An earlier link stops working.",
      run: async () => {
        setCreated({ name, link: await api.request<PasswordLink>(`/api/users/${id}/password-link`, { method: "POST" }) });
        onOutdated();
      },
    },
    sessions: {
      title: `Sign ${name} out everywhere?`,
      confirm: "End all sessions",
      text: "Every browser where they are signed in asks for their password again. What they have not saved can get lost.",
      run: async () => {
        await api.request(`/api/users/${id}/sessions`, { method: "DELETE" });
        toast("success", `${name} was signed out everywhere.`);
      },
    },
    deactivate: {
      title: `Deactivate ${name}?`,
      confirm: "Deactivate",
      text: "They are signed out everywhere at once and cannot sign in, and a link to choose a password stops working. A query that is already running finishes. Their questions and dashboards stay, and so does their access, for when you activate them again.",
      run: () => setActive(false),
    },
  };
  const asked = asking && actions[asking];

  async function run(action: () => Promise<void>, onFailure: (message: string) => void) {
    setPending(true);
    try {
      await action();
      // At once, because nothing behind an open dialog can receive the focus. The button
      // that was pressed can be gone.
      flushSync(() => { setAsking(undefined); });
      region.current?.focus();
    } catch (failure) {
      onFailure(describeError(failure));
    }
    setPending(false);
  }

  const ask = (action: Action) => () => {
    setError(undefined);
    setAsking(action);
  };

  return (
    <PageSection ref={region} title="Sign-in" description={<UserStatus user={user} />}>
      <p>
        {active
          ? hasPassword
            ? "This user can sign in."
            : "This user has not chosen a password yet. If the link is lost or older than 24 hours, make a new one."
          : "This user cannot sign in. What they made is still there."}{" "}
        {lastSignIn === null ? "They never signed in." : <>Last sign-in: <TimeAgo time={lastSignIn} />.</>}
      </p>
      <div className={styles.actions}>
        {active ? (
          <>
            <Button icon="key" onClick={ask("link")}>{hasPassword ? "Reset password" : "Make a new link"}</Button>
            {hasPassword && <Button onClick={ask("sessions")}>End all sessions</Button>}
            <Button variant="danger" onClick={ask("deactivate")}>Deactivate</Button>
          </>
        ) : (
          <Button
            pending={pending}
            onClick={() => { void run(() => setActive(true), (message) => { toast("error", message); }); }}
          >
            Activate
          </Button>
        )}
      </div>
      <ConfirmDialog
        open={asked !== undefined}
        danger
        title={asked?.title ?? ""}
        confirmLabel={asked?.confirm ?? ""}
        pending={pending}
        error={error}
        onCancel={() => { setAsking(undefined); }}
        onConfirm={() => {
          if (asked !== undefined) {
            void run(asked.run, setError);
          }
        }}
      >
        <p>{asked?.text}</p>
      </ConfirmDialog>
      <PasswordLinkDialog 
        created={created}
        onClose={() => {
          flushSync(() => { setCreated(undefined); });
          region.current?.focus();
        }}
      />
    </PageSection>
  );
}
