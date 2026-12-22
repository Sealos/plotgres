import type { SignInSettings } from "../api/types";
import { useResource } from "../api/useResource";
import { LinkButton } from "../app/LinkButton";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { ListTable } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { startPage } from "./users";
import styles from "./users.module.css";

/** How people can sign in, as the server was started. Nothing can be changed here. */
export function SignInSettingsPage() {
  const { user } = useSession();
  return user.role === "administrator" ? <Settings /> : <NotFoundPage />;
}

function Settings() {
  usePageTitle("Sign-in");
  const settings = useResource<SignInSettings>("/api/sign-in/settings");
  return (
    <>
      <PageHeader
        title="Sign-in"
        description="Set by the server, with environment variables. They cannot be changed here."
        actions={<LinkButton to="/users">Back to the users</LinkButton>}
      />
      <ResourceView resource={settings} loading="Loading the settings" failed="The settings could not be loaded" back={startPage}>
        {({ password, providers }) => (
          <div>
            <PageSection title="Password">
              <p>{password ? "People can sign in with a password." : "Turned off with PLOTGRES_PASSWORD_SIGN_IN. People sign in only through a provider."}</p>
            </PageSection>
            {providers.map(({ id, name, redirect_url: redirectUrl, settings: items }) => (
              <PageSection key={id} title={name} description="Secrets are never shown.">
                <p>Redirect address, as it has to be registered at the provider:<br /><code className={styles.setting}>{redirectUrl}</code></p>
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
            {providers.length === 0 && (
              <PageSection title="Providers">
                <p>None is set up. With PLOTGRES_GOOGLE_CLIENT_ID and other variables, people can sign in with an account that they have elsewhere. The guide “Sign-in providers” in the documentation shows how.</p>
              </PageSection>
            )}
          </div>
        )}
      </ResourceView>
    </>
  );
}
