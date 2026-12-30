import { useRef, useState } from "react";
import { Link } from "react-router";

import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { exactTime } from "../app/time";
import { inDemo } from "../demo";
import { useSession } from "../session/session";
import { Button, Dialog } from "../ui";
import { McpConnection } from "./McpConnection";
import { NewestToken, NewPersonalToken } from "./NewToken";
import { TokenTable } from "./TokenTable";
import styles from "./tokens.module.css";
import { type CreatedToken, type OwnTokens, ownTokensPath, throughProvider, type Token, willPause } from "./types";

/** One's own access tokens. Nothing if there are none and nobody but an administrator could change that. */
export function TokenSection() {
  const { user } = useSession();
  const own = useResource<OwnTokens>(ownTokensPath);
  const region = useRef<HTMLElement>(null);
  const [adding, setAdding] = useState(false);
  const [created, setCreated] = useState<CreatedToken>();
  const { data } = own;
  // Before it is known, there is nothing to say. If it cannot be loaded, the rest of the page still works.
  if (inDemo || data === undefined || (!data.enabled && data.tokens.length === 0 && user.role !== "administrator")) {
    return null;
  }
  const pausing = data.enabled ? data.tokens.find(willPause) : undefined;
  const close = () => {
    setAdding(false);
    setCreated(undefined);
  };
  return (
    <>
      <PageSection
        ref={region}
        id="tokens"
        title="Access tokens"
        description="With a token, a program uses Plotgres with your access. Applications that you connected are here too. They all end when your password changes."
      >
        {!data.enabled && (
          <p>
            Access tokens are turned off.{" "}
            {user.role === "administrator" ? (
              <>
                You can allow them in the <Link to="/settings#api">settings</Link>.
              </>
            ) : (
              "An administrator can allow them in the settings."
            )}
          </p>
        )}
        {pausing !== undefined && <Pause token={pausing} hasPassword={data.needs_password} />}
        {data.tokens.length > 0 && (
          <TokenTable
            label="Your access tokens"
            tokens={data.tokens}
            path={ownTokensPath}
            enabled={data.enabled}
            onRevoked={() => {
              own.reload();
              region.current?.focus();
            }}
          />
        )}
        {data.enabled && data.tokens.length === 0 && <p className={styles.muted}>You have no tokens.</p>}
        {data.enabled && (
          <div>
            <Button
              icon="plus"
              onClick={() => {
                setAdding(true);
              }}
            >
              New token
            </Button>
          </div>
        )}
        <Dialog open={adding} title={created === undefined ? "New access token" : "Your new token"} onClose={close}>
          {created === undefined ? (
            <NewPersonalToken
              path={ownTokensPath}
              maxDays={data.max_days}
              needsPassword={data.needs_password}
              needsCode={data.needs_code === true}
              onCreated={(token) => {
                setCreated(token);
                own.reload();
              }}
            />
          ) : (
            <NewestToken created={created} mcp={data.mcp} onDone={close} />
          )}
        </Dialog>
      </PageSection>
      {data.mcp && (
        <PageSection
          id="mcp"
          title="Connect an AI application"
          description={`An application such as Claude can find questions${user.role === "viewer" ? " and run them" : ", run them and build dashboards"} for you${data.application_hosts.length > 0 ? "" : ", with one of your tokens"}.`}
        >
          <McpConnection hosts={data.application_hosts} />
        </PageSection>
      )}
    </>
  );
}

/** When the tokens of someone without a password, or with something from groups, stop until they sign in again. It is the same for all of them. */
function Pause({ token: { paused, pauses_at, has_groups }, hasPassword }: { token: Token; hasPassword: boolean }) {
  const time = pauses_at === null ? "" : exactTime(pauses_at);
  const how = has_groups && hasPassword && ` ${throughProvider}`;
  return paused ? (
    <p>
      <strong>Your tokens are paused since {time},</strong> because you have not signed in for a while. Sign out and
      sign in again, and they work again.{how}
    </p>
  ) : (
    <p>
      Your tokens pause on {time}, unless you sign in again before. If they are paused, signing in makes them work
      again.{how}
    </p>
  );
}
