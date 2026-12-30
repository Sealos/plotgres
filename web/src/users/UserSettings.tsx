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
import { useSignInMethods } from "../session/useSignInMethods";
import { useCanEmail } from "../settings/email";
import { LastMessage } from "../settings/LastMessage";
import { type Role, roleNames, roleOptions } from "../shell/navigation";
import {
  Button,
  Checkbox,
  ConfirmDialog,
  Form,
  type FormErrors,
  requireFields,
  Select,
  TextField,
  useToast,
} from "../ui";
import { Identities } from "./Identities";
import { describeGroup, useProviderName } from "../groups/ofUser";
import { type NewPasswordLink, PasswordLinkDialog } from "./PasswordLinkDialog";
import { UserStatus, userErrorFields } from "./users";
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
          <p>
            This is you. Change your password and end your sessions in <Link to="/account">your account</Link>.
          </p>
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
  const passwords = useSignInMethods().methods?.password !== false;
  const providerName = useProviderName();
  // A group decides, unless its role is only held: see docs/sign-in.md.
  const fromGroup = (user.role_by_hand ?? null) !== null && (user.role_held ?? null) === null;
  // When no group decides any more, for example after a provider was disconnected, the field starts with the
  // role that is left. Until then nobody could change it.
  const [wasFromGroup, setWasFromGroup] = useState(fromGroup);
  if (wasFromGroup !== fromGroup) {
    setWasFromGroup(fromGroup);
    setShown({ ...shown, role: user.role });
    setValues({ ...values, role: user.role });
  }
  const { dialog } = useUnsavedChanges(detailFields.some((field) => values[field] !== shown[field]));

  async function save() {
    // Only what was changed here, so that an old page does not take back what someone else did,
    // such as removing the role.
    const body = Object.fromEntries(
      detailFields
        .map((field) => [field, values[field].trim()] as const)
        .filter(([field, value]) => value !== shown[field]),
    );
    setPending(true);
    try {
      const saved = await api.request<UserAccount>(`/api/users/${user.id}`, { method: "PATCH", body });
      setErrors(undefined);
      setShown(detailsOf(saved));
      setValues((current) => settle(current, values, detailsOf(saved)));
      const linkEnded =
        passwords && saved.active && !saved.has_password && (saved.email !== shown.email || saved.role !== shown.role);
      toast(
        "success",
        `${saved.name} was saved.${linkEnded ? " An earlier link stopped working, so create a new one." : ""}`,
      );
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
        onSubmit={() => {
          void save();
        }}
      >
        <TextField
          name="name"
          label="Name"
          autoComplete="off"
          value={values.name}
          onChange={({ target }) => {
            setValues({ ...values, name: target.value });
          }}
        />
        <TextField
          name="email"
          label="Email"
          type="email"
          autoComplete="off"
          value={values.email}
          onChange={({ target }) => {
            setValues({ ...values, email: target.value });
          }}
          hint="They sign in with it, or a provider finds them by it. A connection with row-level security can use it to decide which rows they see."
        />
        <Select
          name="role"
          label="Role"
          value={fromGroup ? user.role : values.role}
          disabled={fromGroup}
          onChange={({ target }) => {
            setValues({ ...values, role: target.value as Role });
          }}
          options={roleOptions}
          hint={
            fromGroup || user.role_held ? (
              <WhyRole user={user} providerName={providerName} />
            ) : own ? (
              "If you give up your role, you cannot come back to this page."
            ) : (
              "Applies at once, also where they are signed in."
            )
          }
        />
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            Save
          </Button>
        </div>
      </Form>
      {dialog}
    </>
  );
}

const order: readonly Role[] = ["viewer", "editor", "administrator"];

/** Why the role is another one than was given by hand. */
function WhyRole({ user, providerName }: { user: UserAccount; providerName: (id: string) => string }) {
  const { role_by_hand: byHand, role_held: held, role_held_for_good: forGood, role_groups: groups = [] } = user;
  const before = byHand ? ` The role by hand is ${roleNames[byHand]}.` : "";
  if (held === "last_administrator") {
    return `No group makes them administrator any more. The role stays, because nobody else can sign in as one, and ends when they sign in after someone else can.${before}`;
  }
  if (held) {
    return forGood
      ? `A group at ${providerName(held)} gave this role, but Plotgres cannot read the groups of that account any more. No sign-in ends it. It stays until you give them another role, or remove the group from the list of groups.${before}`
      : `A group at ${providerName(held)} gave this role, and has not been confirmed since. It stays until they sign in there again, or you give them another role, so that nobody gets a higher role by signing in another way.${before}`;
  }
  // A lower role is held after another sign-in: see docs/adr/0024-groups-of-providers.md.
  const isLower = byHand && order.indexOf(user.role) < order.indexOf(byHand);
  const end = isLower
    ? "It lasts until they sign in there without the group. Another way to sign in does not end it, because it is lower than the role by hand."
    : "It lasts until they sign in without the group, or in another way, such as with a password.";
  return `It comes from the group ${groups.map((group) => describeGroup(group, providerName)).join(", ")}, so it cannot be changed here. ${end}${before}`;
}

type Action = "link" | "invite" | "sessions" | "factor" | "deactivate" | "connect";

function SignInSection({ user, onChanged, onOutdated, onRefused }: UserSettingsProps) {
  const { api } = useSession();
  const toast = useToast();
  const {
    id,
    name,
    email,
    role,
    active,
    has_password: hasPassword,
    has_identity: hasIdentity,
    last_sign_in_at: lastSignIn,
  } = user;
  const connected = user.connected_providers;
  const passwords = useSignInMethods().methods?.password !== false;
  const [disconnect, setDisconnect] = useState(true);
  const canEmail = useCanEmail();
  const [wantsEmail, setWantsEmail] = useState(true);
  const byEmail = canEmail && wantsEmail;
  /** Counts the links and invitations that were made here: each one brings a message or cancels one. */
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
    const saved = await api.request<UserAccount>(`/api/users/${id}`, { method: "PATCH", body: { active: next } });
    onChanged(saved);
    const canSignIn = (saved.has_password && passwords) || saved.has_identity;
    toast(
      "success",
      !next
        ? `${name} was deactivated.`
        : canSignIn
          ? `${name} can sign in again.`
          : `${name} was activated, but cannot sign in yet.`,
    );
  };

  const actions: Record<
    Action,
    { title: string; confirm: string; failed: string; text: ReactNode; run: (signal: AbortSignal) => Promise<void> }
  > = {
    link: {
      title: hasPassword
        ? `Reset the password of ${name}?`
        : hasIdentity
          ? `Create a password link for ${name}?`
          : `Create a new link for ${name}?`,
      confirm: hasPassword ? "Reset password" : byEmail ? "Send link" : "Create link",
      failed: hasPassword ? `The password of ${name} was not reset.` : `No new link for ${name} was created.`,
      text: (
        <>
          {hasPassword && "Their password stops working and they are signed out everywhere, both at once. "}
          {byEmail ? "They get a link by email" : "You get a link to give to them"}
          {hasPassword ? ", with which they choose a new password." : ", with which they choose a password."}
          {!hasPassword && hasIdentity && " They are signed out everywhere, and can go on using the provider."}
          {!hasPassword && " An earlier link stops working."}
          {hasPassword &&
            connected.length > 0 &&
            ` They can also sign in through ${connected.join(", ")}. If someone else knew the password, that person can have connected it. They can connect it again with the new password.`}
        </>
      ),
      run: async (signal) => {
        // The server refuses if this page is old: a person may have chosen a password since.
        const body = {
          has_password: hasPassword,
          ...(hasPassword && connected.length > 0 ? { disconnect_providers: disconnect } : {}),
          ...(byEmail ? { send_email: true } : {}),
        };
        const link = await api.request<PasswordLink | undefined>(`/api/users/${id}/password-link`, {
          method: "POST",
          body,
        });
        setLinks((count) => count + 1);
        if (link === undefined) {
          toast("success", `A link to choose a password is on its way to ${name}.`);
        } else if (signal.aborted) {
          const done = hasPassword ? `The password of ${name} was reset` : `The earlier link for ${name} was replaced`;
          toast("success", `${done}, but the new link was not shown. Create another one on their page.`);
        } else {
          setCreated({ name, link });
        }
        onOutdated();
      },
    },
    invite: {
      title: `Send an invitation to ${name}?`,
      confirm: "Send invitation",
      failed: `${name} was not invited.`,
      text: `${email} gets an email that says how to sign in through a provider.`,
      run: async () => {
        await api.request(`/api/users/${id}/invitation`, { method: "POST" });
        setLinks((count) => count + 1);
        toast("success", `An email that says how to sign in is on its way to ${name}.`);
      },
    },
    sessions: {
      title: `Sign ${name} out everywhere?`,
      confirm: "End all sessions",
      failed: `${name} was not signed out.`,
      text: "Every browser where they are signed in asks them to sign in again. They can lose unsaved changes.",
      run: async () => {
        await api.request(`/api/users/${id}/sessions`, { method: "DELETE" });
        toast("success", `${name} was signed out everywhere.`);
      },
    },
    factor: {
      title: `Reset the two-factor authentication of ${name}?`,
      confirm: "Reset two-factor authentication",
      failed: `The two-factor authentication of ${name} was not reset.`,
      text: `They are signed out everywhere, and their password alone opens the account until they set up an app again. Make sure that it is really ${name} who asks, for example by calling them.`,
      run: async () => {
        await api.request(`/api/users/${id}/second-factor`, { method: "DELETE" });
        toast("success", `${name} has no two-factor authentication any more.`);
        onOutdated();
      },
    },
    deactivate: {
      title: `Deactivate ${name}?`,
      confirm: "Deactivate",
      failed: `${name} was not deactivated.`,
      text: "They are signed out everywhere at once and cannot sign in, and a link to choose a password stops working. Queries they are running are stopped. Their questions and dashboards stay, and so does their access, for when you activate them again.",
      run: () => setActive(false),
    },
    connect: {
      title: `Let the email connect ${name}?`,
      confirm: "Allow",
      failed: `${name} was not changed.`,
      text: `The next person who signs in through a provider that confirms ${user.email} gets this account, once. Check that the address still belongs to ${name}, and not to someone who got it later.`,
      run: async () => {
        onChanged(
          await api.request<UserAccount>(`/api/users/${id}`, { method: "PATCH", body: { allow_email: user.email } }),
        );
        toast("success", `${name} is connected when they next sign in through a provider.`);
      },
    },
  };
  // The server decides. Someone who signed in once knows how.
  const canInvite = !passwords && canEmail && lastSignIn === null && connected.length === 0 && user.connect_by_email;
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
    setDisconnect(true);
    setError(undefined);
    setAsking(action);
  };

  return (
    <PageSection ref={region} title="Sign-in" description={<UserStatus user={user} passwords={passwords} />}>
      <p>
        {active
          ? hasIdentity && !(hasPassword && passwords)
            ? "This user signs in through a provider."
            : !passwords
              ? user.connect_by_email
                ? "This user is not connected to a provider yet. That happens when they sign in through one that confirms their email."
                : `This user cannot sign in, because no provider that is set up is connected to them.${user.can_allow_email ? " You can allow that their email connects them." : ""}`
              : hasPassword
                ? `This user can sign in${user.has_second_factor === true ? ", with their password and a code from an app" : ""}.`
                : "This user has not chosen a password yet. A link works for 24 hours, and until you change the email or the role. If it is lost or does not work, create a new one."
          : user.group_account === "ended"
            ? "This user had an account only because of a group at a sign-in provider, and is in none any more. If they come back to one, they can sign in again. To prevent that, choose Deactivate."
            : "This user cannot sign in. What they made is still there."}{" "}
        {lastSignIn === null ? (
          "No sign-in is recorded. Sign-ins from before Plotgres was updated can be missing."
        ) : (
          <>
            Last sign-in: <TimeAgo time={lastSignIn} />.
          </>
        )}
      </p>
      {canEmail && active && (!hasPassword || canInvite) && (
        <LastMessage key={`${String(links)} ${role} ${email}`} userId={id} />
      )}
      <div className={styles.actions}>
        {active ? (
          <>
            {passwords && (
              <Button icon="key" onClick={ask("link")}>
                {hasPassword ? "Reset password" : hasIdentity ? "Create a password link" : "Create a new link"}
              </Button>
            )}
            {canInvite && <Button onClick={ask("invite")}>Send an invitation</Button>}
            {(hasPassword || connected.length > 0) && <Button onClick={ask("sessions")}>End all sessions</Button>}
            {user.has_second_factor === true && (
              <Button onClick={ask("factor")}>Reset two-factor authentication</Button>
            )}
            {user.can_allow_email && (
              <Button icon="link" onClick={ask("connect")}>
                Allow connecting by email
              </Button>
            )}
            <Button variant="danger" onClick={ask("deactivate")}>
              Deactivate
            </Button>
          </>
        ) : (
          <>
            <Button
              pending={pending}
              onClick={() => {
                void activate();
              }}
            >
              Activate
            </Button>
            {user.group_account === "ended" && (
              <Button variant="danger" onClick={ask("deactivate")}>
                Deactivate
              </Button>
            )}
          </>
        )}
      </div>
      {connected.length > 0 && (
        <Identities key={connected.length} user={user} onRemoved={onOutdated} onRefused={onRefused} />
      )}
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
        {asking === "link" && hasPassword && connected.length > 0 && (
          <Checkbox
            className={styles.choice}
            name="disconnect"
            label="Also disconnect them"
            checked={disconnect}
            onChange={({ target }) => {
              setDisconnect(target.checked);
            }}
          />
        )}
        {asking === "link" && canEmail && (
          <Checkbox
            className={styles.choice}
            name="send_email"
            label="Send the link by email"
            checked={wantsEmail}
            onChange={({ target }) => {
              setWantsEmail(target.checked);
            }}
          />
        )}
      </ConfirmDialog>
      <PasswordLinkDialog
        created={created}
        onClose={() => {
          flushSync(() => {
            setCreated(undefined);
          });
          region.current?.focus();
        }}
      />
    </PageSection>
  );
}
