import { useRef, useState } from "react";

import { describeError, toFormErrors } from "../api/failures";
import type { Account, Identity, OwnSession, OwnSignIn } from "../api/types";
import { useResource } from "../api/useResource";
import { holdFocus, settle } from "../app/late";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { exactTime } from "../app/time";
import { TimeAgo } from "../app/TimeAgo";
import { inDemo } from "../demo";
import { minPasswordLength, passwordProblem } from "../screens/passwords";
import { useSession } from "../session/session";
import { TokenSection } from "../tokens/TokenSection";
import { PageHeader } from "../shell/AppShell";
import { roleNames } from "../shell/navigation";
import styles from "./AccountPage.module.css";
import { AppearanceSection } from "./AppearanceSection";
import { identityName } from "./identityName";
import { ProviderSection } from "./ProviderSection";
import { SecondFactorSection } from "./SecondFactorSection";
import {
  Badge,
  Button,
  Form,
  type FormErrors,
  ListTable,
  PasswordField,
  requireFields,
  textOf,
  TextField,
  useToast,
} from "../ui";
import { usePageTitle } from "../ui/usePageTitle";

/** What everyone can change about themselves. */
export function AccountPage() {
  usePageTitle("Your account");
  const { user } = useSession();
  const sessions = useResource<{ sessions: readonly OwnSession[] }>("/api/account/sessions");
  const signIn = useResource<OwnSignIn>("/api/account/identities");
  const [proofs, setProofs] = useState(0); // A new password ends the tokens, and the second factor decides what a new one needs.
  return (
    <>
      <PageHeader title="Your account" description={`${user.email}, ${roleNames[user.role].toLowerCase()}`} />
      <div>
        <GroupsEnded identities={signIn.data?.identities ?? []} />
        <PageSection title="Name" description="Other people see this name on your questions and dashboards.">
          <NameForm />
        </PageSection>
        <AppearanceSection />
        {signIn.data?.password !== false && signIn.data?.has_password !== false && (
          <PageSection
            title="Password"
            description="Changing it signs you out in every other browser, and ends your access tokens."
          >
            <PasswordForm
              connected={signIn.data?.identities ?? []}
              onChanged={() => {
                sessions.reload();
                setProofs((count) => count + 1);
              }}
            />
          </PageSection>
        )}
        {!inDemo &&
          signIn.data?.password === true &&
          signIn.data.has_password &&
          signIn.data.second_factor !== undefined && (
            <SecondFactorSection
              factor={signIn.data.second_factor}
              onChanged={() => {
                signIn.reload();
                sessions.reload();
                setProofs((count) => count + 1);
              }}
            />
          )}
        {signIn.data !== undefined && <ProviderSection signIn={signIn.data} onChanged={signIn.reload} />}
        <TokenSection key={proofs} />
        <Sessions sessions={sessions} />
      </div>
    </>
  );
}

/** Why someone has less than before: their last sign-in was with a password. */
function GroupsEnded({ identities }: { identities: readonly Identity[] }) {
  const names = identities
    .filter((identity) => identity.groups_ended_by_password)
    .map((identity) => identityName(identity, identities))
    .join(" or ");
  return (
    names !== "" && (
      <p className={styles.notice}>
        <strong>You no longer have the access that your groups at {names} gave you,</strong> because you signed in with
        your password. To get back what they still give, sign out and sign in through {names}.
      </p>
    )
  );
}

function NameForm() {
  const { api, user, userChanged } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  const [values, setValues] = useState({ name: user.name });

  async function save() {
    setPending(true);
    try {
      const saved = await api.request<Account>("/api/account", { method: "PATCH", body: { name: values.name.trim() } });
      userChanged(saved);
      setValues((current) => settle(current, values, { name: saved.name }));
      setErrors(undefined);
      toast("success", "Your name was saved.");
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_name: "name" }));
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter your name." })}
      onSubmit={() => {
        void save();
      }}
    >
      <TextField
        name="name"
        label="Your name"
        autoComplete="name"
        value={values.name}
        onChange={({ target }) => {
          setValues({ name: target.value });
        }}
        hint="An administrator can change your email and your role."
      />
      <div>
        <Button type="submit" pending={pending}>
          Save name
        </Button>
      </div>
    </Form>
  );
}

function PasswordForm({ connected, onChanged }: { connected: readonly Identity[]; onChanged: () => void }) {
  const { api, user } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [values, setValues] = useState({ current: "", next: "" });
  const [changed, setChanged] = useState(false);

  async function change() {
    setPending(true);
    try {
      await api.request("/api/account/password", {
        method: "PUT",
        body: { current_password: values.current, new_password: values.next },
      });
      setErrors(undefined);
      // Empty again, except for what was typed meanwhile.
      setValues((current) => settle(current, values, { current: "", next: "" }));
      setChanged(true);
      toast("success", "Password changed. Other browsers were signed out.");
      onChanged();
    } catch (error) {
      setErrors(toFormErrors(error, { wrong_password: "current", invalid_password: "new" }));
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => {
        const problems = requireFields(values, { current: "Enter your current password." });
        const problem = passwordProblem(textOf(values, "new"));
        return problem === undefined ? problems : { ...problems, new: problem };
      }}
      onSubmit={() => {
        void change();
      }}
    >
      {/* Tells password managers which account it is. */}
      <input type="text" autoComplete="username" value={user.email} readOnly hidden />
      <PasswordField
        name="current"
        label="Current password"
        autoComplete="current-password"
        value={values.current}
        onChange={({ target }) => {
          setValues((typed) => ({ ...typed, current: target.value }));
        }}
      />
      <PasswordField
        name="new"
        label="New password"
        autoComplete="new-password"
        value={values.next}
        onChange={({ target }) => {
          setValues((typed) => ({ ...typed, next: target.value }));
        }}
        hint={`At least ${String(minPasswordLength)} characters.`}
      />
      <div>
        <Button type="submit" pending={pending}>
          Change password
        </Button>
      </div>
      {/* Whoever knew the old password can have connected one of their own. */}
      {changed && connected.length > 0 && (
        <p role="status">
          Your account can still be opened through{" "}
          {connected.map((identity) => identityName(identity, connected)).join(", ")}.{" "}
          <a href="#providers">Disconnect what you do not know</a>.
        </p>
      )}
    </Form>
  );
}

function Sessions({ sessions }: { sessions: ReturnType<typeof useResource<{ sessions: readonly OwnSession[] }>> }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const region = useRef<HTMLElement>(null);

  async function end(path: string, success: string) {
    const moveFocus = holdFocus();
    setPending(true);
    try {
      await api.request(path, { method: "DELETE" });
      toast("success", success);
    } catch (error) {
      toast("error", describeError(error));
    }
    setPending(false);
    sessions.reload();
    // The button that was pressed goes away.
    moveFocus(region.current);
  }

  return (
    <PageSection
      ref={region}
      title="Where you are signed in"
      description="If you do not recognize a session, end it and change your password."
    >
      <ResourceView resource={sessions} loading="Loading your sessions" failed="Your sessions could not be loaded">
        {({ sessions: items }) => (
          <>
            <ListTable
              label="Your sessions"
              items={items}
              keyOf={({ id }) => id}
              columns={[
                {
                  header: "Signed in",
                  cell: ({ created_at, current }) => (
                    <>
                      {exactTime(created_at)} {current && <Badge tone="accent">This browser</Badge>}
                    </>
                  ),
                },
                { header: "Last used", cell: ({ last_seen_at }) => <TimeAgo time={last_seen_at} /> },
                {
                  header: "End",
                  cell: ({ id, created_at, current }) =>
                    !current && (
                      <Button
                        variant="quiet"
                        pending={pending}
                        aria-label={`End the session from ${exactTime(created_at)}`}
                        onClick={() => {
                          void end(`/api/account/sessions/${id}`, "The session has ended.");
                        }}
                      >
                        End
                      </Button>
                    ),
                },
              ]}
            />
            {items.length > 1 && (
              <div>
                <Button
                  pending={pending}
                  onClick={() => {
                    void end("/api/account/sessions", "Every other session has ended.");
                  }}
                >
                  End all other sessions
                </Button>
              </div>
            )}
          </>
        )}
      </ResourceView>
    </PageSection>
  );
}
