import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { PagedView } from "../app/PagedView";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { McpConnection } from "../tokens/McpConnection";
import { NewestToken, NewServiceToken } from "../tokens/NewToken";
import { TokenTable } from "../tokens/TokenTable";
import { allTokensPath, type ApiSettings as Settings, apiSettingsPath, type CreatedToken, type Token, type TokenPage } from "../tokens/types";
import { Button, Checkbox, Dialog, EmptyState, Form, type FormErrors, FormFields, TextArea, textOf, TextField, useToast } from "../ui";
import { sitesIn } from "./PublicLinkSettings";
import styles from "./settings.module.css";

/** Whether programs can use Plotgres, and all the tokens with which they do. */
export function ApiSettings() {
  const { data: known } = useConnections();
  const loaded = useResource<Settings>(apiSettingsPath);
  const [changes, setChanges] = useState(0); // to the list
  const [adding, setAdding] = useState(false);
  const [created, setCreated] = useState<CreatedToken>();
  const changed = () => { setChanges((count) => count + 1); };
  const close = () => {
    setAdding(false);
    setCreated(undefined);
  };
  return (
    <ResourceView resource={loaded} loading="Loading the settings for the API" failed="The settings for the API could not be loaded">
      {(settings) => (
        <div className={styles.group}>
          <PageSection
            id="api"
            title="API and MCP server"
            description="With an access token, programs run questions and SQL. Everyone makes tokens with their own access in their account. Service tokens, which belong to nobody, are made here."
          >
            <SettingsForm key={JSON.stringify(settings)} settings={settings} onChange={loaded.replace} />
            {settings.enabled && settings.mcp && <McpConnection titled hosts={settings.can_sign_in ? settings.application_hosts : []} />}
            <PagedView<TokenPage, Token>
              key={changes}
              path={allTokensPath}
              itemsOf={({ tokens }) => tokens}
              loading="Loading the access tokens"
              failed="The access tokens could not be loaded"
              more="Show older ones"
            >
              {(tokens) => tokens.length === 0
                ? <EmptyState title="No access tokens">Those of everybody appear here, and you can revoke them.</EmptyState>
                : <TokenTable isWhole label="Access tokens" tokens={tokens} path={allTokensPath} enabled={settings.enabled} onRevoked={changed} />}
            </PagedView>
            {settings.enabled && <div><Button icon="plus" onClick={() => { setAdding(true); }}>New service token</Button></div>}
            <Dialog open={adding} title={created === undefined ? "New service token" : "The new token"} onClose={close}>
              {created === undefined
                ? <NewServiceToken path={allTokensPath} maxDays={settings.max_days} needsPassword={settings.needs_password} needsCode={settings.needs_code === true} connections={known?.connections ?? []} onCreated={(token) => { setCreated(token); changed(); }} />
                : <NewestToken created={created} mcp={settings.mcp} onDone={close} />}
            </Dialog>
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

const byServer = (variable: string) => <>Set by <code>{variable}</code> of the server, so it cannot be changed here.</>;

function SettingsForm({ settings, onChange }: { settings: Settings; onChange: (settings: Settings) => void }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const isFixed = settings.enabled_source === "environment";
  const isTimeFixed = settings.max_days_source === "environment";
  const isPauseFixed = settings.sign_in_days_source === "environment";
  const isMcpFixed = settings.mcp_source === "environment";
  const areHostsFixed = settings.application_hosts_source === "environment";

  async function save(values: FormData) {
    setPending(true);
    try {
      const saved = await api.request<Settings>(apiSettingsPath, {
        method: "PUT",
        body: {
          ...(isFixed ? {} : { enabled: values.has("enabled") }),
          ...(isTimeFixed ? {} : { max_days: Number(textOf(values, "max_days")) }),
          ...(isPauseFixed ? {} : { sign_in_days: Number(textOf(values, "sign_in_days")) }),
          ...(isMcpFixed ? {} : { mcp: values.has("mcp") }),
          ...(areHostsFixed || !settings.can_sign_in ? {} : { application_hosts: sitesIn(textOf(values, "application_hosts")) }),
        },
      });
      setErrors(undefined);
      toast("success", saved.enabled ? "Saved. Access tokens are allowed." : "Saved. No access token works.");
      onChange(saved);
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_max_days: "max_days", invalid_sign_in_days: "sign_in_days", invalid_application_hosts: "application_hosts" }));
    }
    setPending(false);
  }

  return (
    <Form pending={pending} errors={errors} onSubmit={(values) => { void save(values); }}>
      <FormFields saving={pending}>
        <Checkbox
          name="enabled"
          label="Allow access tokens"
          defaultChecked={settings.enabled}
          disabled={isFixed}
          hint={isFixed ? byServer("PLOTGRES_API_TOKENS") : "Without it, no token works, and what they run stops. They work again when you allow them again."}
        />
        <Checkbox
          name="mcp"
          label="Allow the MCP server"
          defaultChecked={settings.mcp}
          disabled={isMcpFixed}
          hint={isMcpFixed ? byServer("PLOTGRES_MCP") : "Lets AI applications read data with a token, and build questions and dashboards if the token allows it. It needs access tokens too. What they read goes to the company behind the application."}
        />
        <TextArea
          name="application_hosts"
          label="Applications that people connect by signing in"
          optional
          code
          rows={3}
          spellCheck={false}
          defaultValue={settings.application_hosts.join("\n")}
          disabled={areHostsFixed || !settings.can_sign_in}
          placeholder="claude.ai"
          hint={areHostsFixed ? byServer("PLOTGRES_MCP_APPLICATION_HOSTS") : settings.can_sign_in
            ? "Their hosts, one in each line, such as claude.ai. People then need no token: they enter the address of the MCP server in the application, sign in here and choose what it may do. Without any host, nobody can. Applications in the cloud must be able to reach Plotgres from the internet. Those of Claude on the web, on phones and for the desktop are in the cloud."
            : <>This needs the public address of Plotgres. Set <code>PLOTGRES_PUBLIC_URL</code> of the server to it, with https://.</>}
        />
        <TextField
          name="max_days"
          label="Longest time of a token, in days"
          type="number"
          min={1}
          max={3650}
          required
          defaultValue={String(settings.max_days)}
          disabled={isTimeFixed}
          hint={isTimeFixed ? byServer("PLOTGRES_API_TOKEN_MAX_DAYS") : "For new tokens. Those that exist keep their end."}
        />
        <TextField
          name="sign_in_days"
          label="Pause tokens after days without a sign-in"
          type="number"
          min={0}
          max={3650}
          required
          defaultValue={String(settings.sign_in_days)}
          disabled={isPauseFixed}
          hint={isPauseFixed ? byServer("PLOTGRES_API_TOKEN_SIGN_IN_DAYS") : "For people without a password, and those with something from a group, because Plotgres does not hear when they leave. A shorter time under Groups counts too. Signing in makes their tokens work again. 0 turns it off."}
        />
        {settings.sign_in_days === 0 && (
          <p>
            <strong>Tokens never pause,</strong> except when a shorter time under Groups is over. Whoever leaves and is only removed at the provider keeps their access through a token, until you deactivate them in Plotgres too.
          </p>
        )}
      </FormFields>
      {!(isFixed && isTimeFixed && isPauseFixed && isMcpFixed && (areHostsFixed || !settings.can_sign_in)) && <div><Button type="submit" variant="primary" pending={pending}>Save</Button></div>}
    </Form>
  );
}
