import { useRef, useState } from "react";

import { describeError, toFormErrors } from "../api/failures";
import type { Identity, OwnSignIn, SignInProvider } from "../api/types";
import { holdFocus } from "../app/late";
import { PageSection } from "../app/PageSection";
import { TimeAgo } from "../app/TimeAgo";
import { goTo, rememberStart } from "../session/goTo";
import { OwnProof, proofErrorFields, proofOf, proofRequired } from "../secondFactor/OwnProof";
import { useSession } from "../session/session";
import { Button, Dialog, Form, type FormErrors, ListTable, requireFields, useToast } from "../ui";
import { identityName } from "./identityName";
import styles from "./ProviderSection.module.css";

/** The identity providers that open one's own account. Nothing if there are none. */
export function ProviderSection({ signIn, onChanged }: { signIn: OwnSignIn; onChanged: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const region = useRef<HTMLElement>(null);
  const [pending, setPending] = useState(false);
  const [adding, setAdding] = useState<SignInProvider>();
  const { providers, identities } = signIn;
  // Adding one needs the password, and without a password nothing else would be left.
  const canChange = signIn.password && signIn.has_password;
  const free = canChange ? providers.filter((provider) => provider.can_connect) : [];
  if (identities.length === 0 && free.length === 0) {
    return null;
  }

  const nameOf = (identity: Identity) => identityName(identity, identities);

  async function remove(identity: Identity) {
    const moveFocus = holdFocus();
    setPending(true);
    try {
      await api.request(`/api/account/identities/${identity.id}`, { method: "DELETE" });
      toast("success", `${nameOf(identity)} does not open your account any more.`);
    } catch (error) {
      toast("error", describeError(error));
    }
    setPending(false);
    onChanged();
    moveFocus(region.current);
  }

  return (
    <PageSection
      ref={region}
      id="providers"
      title="Other ways to sign in"
      description={
        canChange
          ? "Connect an account that you have elsewhere, to sign in without your password."
          : "You sign in through these. An administrator can change that."
      }
    >
      {identities.length > 0 && (
        <ListTable
          label="Connected accounts"
          items={identities}
          keyOf={({ id }) => id}
          columns={[
            { header: "Provider", cell: nameOf },
            {
              header: "Last used",
              cell: ({ last_used_at: time }) => (time === null ? "Never" : <TimeAgo time={time} />),
            },
            ...(canChange
              ? [
                  {
                    header: "Disconnect",
                    cell: (identity: Identity) => (
                      <Button
                        variant="quiet"
                        pending={pending}
                        aria-label={`Disconnect ${nameOf(identity)}`}
                        onClick={() => {
                          void remove(identity);
                        }}
                      >
                        Disconnect
                      </Button>
                    ),
                  },
                ]
              : []),
          ]}
        />
      )}
      {free.length > 0 && (
        <div className={styles.providers}>
          {free.map((provider) => (
            <Button
              key={provider.id}
              icon="link"
              onClick={() => {
                setAdding(provider);
              }}
            >
              Connect {provider.name}
            </Button>
          ))}
        </div>
      )}
      <Dialog
        open={adding !== undefined}
        title={`Connect ${adding?.name ?? ""}`}
        onClose={() => {
          setAdding(undefined);
        }}
      >
        {adding !== undefined && (
          <ConnectForm provider={adding} needsCode={(signIn.second_factor?.since ?? null) !== null} />
        )}
      </Dialog>
    </PageSection>
  );
}

/** Asks for the password, so that nobody can add a way in for themselves at an open browser. */
function ConnectForm({ provider: { id, name }, needsCode }: { provider: SignInProvider; needsCode: boolean }) {
  const { api } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function start(values: FormData) {
    setPending(true);
    try {
      const { url } = await api.request<{ url: string }>(`/api/account/identities/${id}`, {
        method: "POST",
        body: proofOf(values),
      });
      rememberStart("/account");
      goTo(url);
    } catch (error) {
      setErrors(toFormErrors(error, proofErrorFields));
    }
    // Also when it worked: Back can show this page again as it was left.
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, proofRequired(values))}
      onSubmit={(values) => {
        void start(values);
      }}
    >
      <p>Sign in to {name} to connect that account. After that, you can use it to sign in here.</p>
      <OwnProof needsCode={needsCode} autoFocus />
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Go to {name}
        </Button>
      </div>
    </Form>
  );
}
