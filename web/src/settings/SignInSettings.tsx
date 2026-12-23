import type { SignInSettings as Answer } from "../api/types";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { ListTable } from "../ui";
import styles from "./settings.module.css";

/** How people can sign in, as the server was started. */
export function SignInSettings() {
  const settings = useResource<Answer>("/api/sign-in/settings");
  return (
    <ResourceView resource={settings} loading="Loading the settings for signing in" failed="The settings for signing in could not be loaded">
      {({ password, providers }) => (
        <div className={styles.group}>
          <PageSection title="Sign-in">
            <p>{password ? "People can sign in with a password." : "Passwords are turned off with PLOTGRES_PASSWORD_SIGN_IN. People sign in only through a provider."}</p>
            {providers.length === 0 && (
              <p>No provider is set up. With PLOTGRES_GOOGLE_CLIENT_ID and other variables, people can sign in with an account that they have elsewhere. The guide “Sign-in providers” in the documentation shows how.</p>
            )}
          </PageSection>
          {providers.map(({ id, name, redirect_url: redirectUrl, entity_id: entityId, metadata_url: metadataUrl, problem, settings: items }) => (
            <PageSection key={id} title={`Sign-in with ${name}`} description={entityId === undefined ? "Secrets are never shown." : "None of these settings is secret."}>
              {problem !== undefined && <p role="alert" className={styles.problem}>{problem}</p>}
              {entityId === undefined ? (
                <p>Redirect address, as it has to be registered at the provider:<br /><code className={styles.setting}>{redirectUrl}</code></p>
              ) : (
                <>
                  <p>Address for the answers of the provider (ACS URL):<br /><code className={styles.setting}>{redirectUrl}</code></p>
                  <p>Name of Plotgres at the provider (entity ID):<br /><code className={styles.setting}>{entityId}</code></p>
                  <p>Both, for providers that read metadata:<br /><code className={styles.setting}>{metadataUrl}</code></p>
                </>
              )}
              <ListTable
                label={`Settings of ${name}`}
                items={items}
                keyOf={({ variable }) => variable}
                columns={[
                  { header: "Variable", cell: ({ variable }) => <code className={styles.setting}>{variable}</code> },
                  { header: "Value", cell: ({ value }) => (value === null ? "Set" : <span className={styles.setting}>{value}</span>) },
                ]}
              />
            </PageSection>
          ))}
        </div>
      )}
    </ResourceView>
  );
}
