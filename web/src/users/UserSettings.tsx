import { type ReactNode, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";

import type { ApiError } from "../api/errors";
import { describeError, toApiError, toFormErrors } from "../api/failures";
import type { PasswordLink, UserAccount } from "../api/types";
import { holdFocus, settle, useLatest } from "../app/late";
import { PageSection } from "../app/PageSection";
import { TimeAgo } from "../app/TimeAgo";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { useSession } from "../session/session";
import { useCanEmail } from "../settings/email";
import type { Role } from "../shell/navigation";
import { Button, Checkbox, ConfirmDialog, Form, type FormErrors, requireFields, Select, TextField, useToast } from "../ui";
import { LastMessage } from "../settings/LastMessage";
import { type NewPasswordLink, PasswordLinkDialog } from "./PasswordLinkDialog";
import { roleOptions, UserStatus, userErrorFields } from "./users";
import styles from "./users.module.css";

interface UserSettingsProps {
  user: UserAccount;
  /** With the answer of the server to a change. */
  onChanged: (user: UserAccount) => void;
  /** After a change that has no such answer. */
  onOutdated: () => void;
  /** With why the server did not change it. */
  onRefused: (error: ApiError) => void;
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

const detailFields = ["name", "email", "role"] as const;
type Details = Pick<UserAccount, (typeof detailFields)[number]>;
const detailsOf = ({ name, email, role }: Details): Details => ({ name, email, role });

function DetailsForm({ user, own, onChanged, onRefused }: UserSettingsProps & { own: boolean }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  // What the fields started with. `user` can change under them, for example when a reset
  // of the password loads it again.
  const [shown, setShown] = useState(() => detailsOf(user));
  const [values, setValues] = useState(shown);
  const { dialog } = useUnsavedChanges(detailFields.some((field) => values[field] !== shown[field]));

  async function save() {
    // Only what was changed here, so that an old page does not take back what someone else did,
    // such as removing the role.
    const body = Object.fromEntries(
      detailFields.map((field) => [field, values[field].trim()] as const).filter(([field, value]) => value !== shown[field]),
    );
    setPending(true);
    try {
      const saved = await api.request<UserAccount>(`/api/users/${user.id}`, { method: "PATCH", body });
      setErrors(undefined);
      setShown(detailsOf(saved));
      setValues((current) => settle(current, values, detailsOf(saved)));
      const linkEnded = saved.active && !saved.has_password && (saved.email !== shown.email || saved.role !== shown.role);
      toast("success", `${saved.name} was saved.${linkEnded ? " An earlier link stopped working, so make a new one." : ""}`);
      onChanged(saved);
    } catch (error) {
      setErrors(toFormErrors(error, { ...userErrorFields, last_administrator: "role" }));
      onRefused(toApiError(error));
    }
    setPending(false);
  }

  return (
    <>
      <Form
        pending={pending}
        errors={errors}
        validate={(values) => requireFields(values, { name: "Enter a name.", email: "Enter an email." })}
        onSubmit={() => { void save(); }}
      >
        <TextField name="name" label="Name" autoComplete="off" value={values.name} onChange={({ target }) => { setValues({ ...values, name: target.value }); }} />
        <TextField
          name="email"
          label="Email"
          type="email"
          autoComplete="off"
          value={values.email}
          onChange={({ target }) => { setValues({ ...values, email: target.value }); }}
          hint="They sign in with it. A connection with row-level security can use it to decide which rows they see."
        />
        <Select
          name="role"
          label="Role"
          value={values.role}
          onChange={({ target }) => { setValues({ ...values, role: target.value as Role }); }}
          options={roleOptions}
          hint={own ? "If you give up your role, you cannot come back to this page." : "Applies at once, also where they are signed in."}
        />
        <div><Button type="submit" variant="primary" pending={pending}>Save</Button></div>
      </Form>
      {dialog}
    </>
  );
}

type Action = "link" | "sessions" | "deactivate";

function SignInSection({ user, onChanged, onOutdated, onRefused }: UserSettingsProps) {
  const { api } = useSession();
  const toast = useToast();
  const { id, name, email, role, active, has_password: hasPassword, last_sign_in_at: lastSignIn } = user;
  const canEmail = useCanEmail();
  const [wantsEmail, setWantsEmail] = useState(true);
  const byEmail = canEmail && wantsEmail;
  /** Counts the links that were made here: each one brings a message or cancels one. */
  const [links, setLinks] = useState(0);
  const [asking, setAsking] = useState<Action>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const [created, setCreated] = useState<NewPasswordLink>();
  const region = useRef<HTMLElement>(null);
  /** What the open dialog waits for. Closing it does not stop the server, but the answer is no longer about it. */
  const attempt = useLatest();
  /** From when the dialog was closed too early: the button that opened it can still go away. */
  const moveFocus = useRef<ReturnType<typeof holdFocus>>(undefined);

  const setActive = async (next: boolean) => {
    onChanged(await api.request<UserAccount>(`/api/users/${id}`, { method: "PATCH", body: { active: next } }));
    toast("success", next ? `${name} can sign in again.` : `${name} was deactivated.`);
  };

  const actions: Record<Action, { title: string; confirm: string; failed: string; text: ReactNode; run: (signal: AbortSignal) => Promise<void> }> = {
    link: {
      title: hasPassword ? `Reset the password of ${name}?` : `Make a new link for ${name}?`,
      confirm: hasPassword ? "Reset password" : byEmail ? "Send link" : "Make link",
      failed: hasPassword ? `The password of ${name} was not reset.` : `No new link for ${name} was made.`,
      text: (
        <>
          {hasPassword && "Their password stops working and they are signed out everywhere, both at once. "}
          {byEmail ? "They get a link by email" : "You get a link to give to them"}
          {hasPassword ? ", with which they choose a new password." : ", with which they choose a password. An earlier link stops working."}
        </>
      ),
      run: async (signal) => {
        // The server refuses if this page is old: a person may have chosen a password since.
        const body = { has_password: hasPassword, ...(byEmail ? { send_email: true } : {}) };
        const link = await api.request<PasswordLink | undefined>(`/api/users/${id}/password-link`, { method: "POST", body });
        setLinks((count) => count + 1);
        if (link === undefined) {
          toast("success", `A link to choose a password is on its way to ${name}.`);
        } else if (signal.aborted) {
          const done = hasPassword ? `The password of ${name} was reset` : `The earlier link for ${name} was replaced`;
          toast("success", `${done}, but the new link was not shown. Make another one on their page.`);
        } else {
          setCreated({ name, link });
        }
        onOutdated();
      },
    },
    sessions: {
      title: `Sign ${name} out everywhere?`,
      confirm: "End all sessions",
      failed: `${name} was not signed out.`,
      text: "Every browser where they are signed in asks for their password again. What they have not saved can get lost.",
      run: async () => {
        await api.request(`/api/users/${id}/sessions`, { method: "DELETE" });
        toast("success", `${name} was signed out everywhere.`);
      },
    },
    deactivate: {
      title: `Deactivate ${name}?`,
      confirm: "Deactivate",
      failed: `${name} was not deactivated.`,
      text: "They are signed out everywhere at once and cannot sign in, and a link to choose a password stops working. A query that is already running finishes. Their questions and dashboards stay, and so does their access, for when you activate them again.",
      run: () => setActive(false),
    },
  };
  const asked = asking && actions[asking];

  const close = () => {
    attempt.stop();
    setPending(false);
    setAsking(undefined);
  };

  async function confirm({ run, failed }: (typeof actions)[Action]) {
    const signal = attempt.begin();
    setPending(true);
    try {
      await run(signal);
      if (signal.aborted) {
        moveFocus.current?.(region.current);
      } else {
        // At once, because nothing behind an open dialog can receive the focus. The button
        // that was pressed can be gone.
        flushSync(close);
        region.current?.focus();
      }
    } catch (failure) {
      if (signal.aborted) {
        toast("error", `${failed} ${describeError(failure)}`);
      } else {
        setError(describeError(failure));
        setPending(false);
      }
      onRefused(toApiError(failure));
    }
  }

  async function activate() {
    const moveFocus = holdFocus();
    setPending(true);
    try {
      await setActive(true);
      moveFocus(region.current);
    } catch (failure) {
      toast("error", describeError(failure));
      onRefused(toApiError(failure));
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
            : "This user has not chosen a password yet. A link works for 24 hours, and until you change the email or the role. If it is lost or does not work, make a new one."
          : "This user cannot sign in. What they made is still there."}{" "}
        {lastSignIn === null ? "No sign-in is recorded. Sign-ins from before Plotgres was updated can be missing." : <>Last sign-in: <TimeAgo time={lastSignIn} />.</>}
      </p>
      {canEmail && active && !hasPassword && <LastMessage key={`${String(links)} ${role} ${email}`} userId={id} />}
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
            onClick={() => { void activate(); }}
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
        onCancel={() => {
          flushSync(close);
          moveFocus.current = holdFocus();
        }}
        onConfirm={() => {
          if (asked !== undefined) {
            void confirm(asked);
          }
        }}
      >
        <p>{asked?.text}</p>
        {asking === "link" && canEmail && (
          <Checkbox
            className={styles.choice}
            name="send_email"
            label="Send the link by email"
            checked={wantsEmail}
            onChange={({ target }) => { setWantsEmail(target.checked); }}
          />
        )}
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
