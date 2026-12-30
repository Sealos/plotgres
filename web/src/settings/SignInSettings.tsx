import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { SignInSettings as Answer } from "../api/types";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { Button, ConfirmDialog, Fold, ListTable, useToast } from "../ui";
import { explained, fromVariables, nameOfSetting } from "./byServer";
import styles from "./settings.module.css";

/** How people can sign in, as the server was started. */
export function SignInSettings() {
  const settings = useResource<Answer>("/api/sign-in/settings");
  return (
    <ResourceView
      resource={settings}
      loading="Loading the settings for signing in"
      failed="The settings for signing in could not be loaded"
    >
      {({ password, providers, second_factor_required: required, second_factor_set_by_environment: isFixed }) => (
        <div className={styles.group}>
          <PageSection id="sign-in" title="Sign-in">
            <p>
              {password ? (
                "People can sign in with a password."
              ) : (
                <>
                  People sign in only through a provider. Passwords are turned off where Plotgres runs, with{" "}
                  <code>PLOTGRES_PASSWORD_SIGN_IN</code>.
                </>
              )}
            </p>
            {providers.length === 0 && (
              <p>
                People could also sign in with an account that they have elsewhere, such as at Google, Microsoft or your
                own provider. None is set up.{" "}
                <a href="https://plotgres.com/sign-in/" target="_blank" rel="noreferrer">
                  The guide
                </a>{" "}
                says what to register there, and which variables whoever runs Plotgres sets.
              </p>
            )}
          </PageSection>
          {password && required !== undefined && (
            <RequiredFactor required={required} isFixed={isFixed === true} onChanged={settings.replace} />
          )}
          {providers.map(
            ({
              id,
              name,
              redirect_url: redirectUrl,
              entity_id: entityId,
              metadata_url: metadataUrl,
              problem,
              settings: items,
            }) => (
              <PageSection
                key={id}
                id={`sign-in-${id}`}
                title={`Sign-in with ${name}`}
                description={entityId === undefined ? "Secrets are never shown." : "None of these settings is secret."}
              >
                {problem !== undefined && (
                  <p role="alert" className={styles.problem}>
                    {problem}
                  </p>
                )}
                {entityId === undefined ? (
                  <p>
                    Redirect address to register at the provider:
                    <br />
                    <code className={styles.setting}>{redirectUrl}</code>
                  </p>
                ) : (
                  <>
                    <p>
                      Address for the answers of the provider (ACS URL):
                      <br />
                      <code className={styles.setting}>{redirectUrl}</code>
                    </p>
                    <p>
                      Name of Plotgres at the provider (entity ID):
                      <br />
                      <code className={styles.setting}>{entityId}</code>
                    </p>
                    <p>
                      Both, for providers that read metadata:
                      <br />
                      <code className={styles.setting}>{metadataUrl}</code>
                    </p>
                  </>
                )}
                <Fold title={fromVariables}>
                  <ListTable
                    label={`Settings of ${name}`}
                    items={items}
                    keyOf={({ variable }) => variable}
                    columns={[
                      {
                        header: "Setting",
                        cell: ({ variable }) => (
                          <>
                            {nameOfSetting(variable)}
                            <code className={styles.variable}>{variable}</code>
                          </>
                        ),
                      },
                      {
                        header: "Value",
                        cell: ({ value }) => (value === null ? "Set" : <span className={styles.setting}>{value}</span>),
                      },
                    ]}
                  />
                </Fold>
              </PageSection>
            ),
          )}
        </div>
      )}
    </ResourceView>
  );
}

/** Whether everyone with a password also needs a code. */
function RequiredFactor({
  required,
  isFixed,
  onChanged,
}: {
  required: boolean;
  isFixed: boolean;
  onChanged: (settings: Answer) => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [asking, setAsking] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  async function change() {
    setPending(true);
    try {
      onChanged(
        await api.request<Answer>("/api/sign-in/settings", {
          method: "PUT",
          body: { second_factor_required: !required },
        }),
      );
      toast(
        "success",
        required ? "Two-factor authentication is not required any more." : "Two-factor authentication is required now.",
      );
      setAsking(false);
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }

  return (
    <PageSection
      id="second-factor"
      title="Two-factor authentication (2FA)"
      description="A code from an app, asked for after the password. People who sign in through a provider are not asked: the provider decides that."
    >
      <p>
        {required ? (
          "Everyone with a password needs one. Who has none sets it up during the next sign-in."
        ) : (
          <>
            Everyone can set one up in <Link to="/account#second-factor">their account</Link>. Nobody is required to.
          </>
        )}
      </p>
      {isFixed ? (
        <p>{explained("", "PLOTGRES_REQUIRE_SECOND_FACTOR")}</p>
      ) : (
        <div>
          <Button
            onClick={() => {
              setError(undefined);
              setAsking(true);
            }}
          >
            {required ? "Stop requiring it" : "Require it"}
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={asking}
        title={required ? "Stop requiring two-factor authentication?" : "Require two-factor authentication?"}
        confirmLabel={required ? "Stop requiring it" : "Require it"}
        pending={pending}
        error={error}
        onCancel={() => {
          setAsking(false);
        }}
        onConfirm={() => {
          void change();
        }}
      >
        <p>
          {required
            ? "Those who have one are still asked for a code, and can turn it off."
            : "Everyone who signed in with only a password is signed out now, and can lose what they have not saved. They set up an app when they sign in again."}
        </p>
      </ConfirmDialog>
    </PageSection>
  );
}
