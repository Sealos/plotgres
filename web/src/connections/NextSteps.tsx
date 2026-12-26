import { useEffect, useRef } from "react";
import { useLocation, useNavigate } from "react-router";

import { type AccessLevel, type ConnectionSummary, hasDetails } from "../api/types";
import { LinkButton } from "../app/LinkButton";
import { IconButton } from "../ui";
import { newQuestionPath } from "./access";
import styles from "./NextSteps.module.css";

/** What the list is opened with after a connection was made. */
export const justMade = (id: string) => ({ connected: id });

const madeIn = (state: unknown): unknown => (typeof state === "object" && state !== null && "connected" in state ? state.connected : undefined);

const whoCanUseIt: Record<AccessLevel, string> = {
  none: "Only administrators can use it so far, because its default access is None.",
  view: "Everyone can open the questions that are saved on it.",
  explore: "Everyone can use it. Viewers only open what is saved.",
  sql: "Everyone can use it. Viewers only open what is saved.",
};

/** Leads on from a connection that was just made, until somebody closes it or goes to another page. */
export function NextSteps({ connections }: { connections: readonly ConnectionSummary[] }) {
  const location = useLocation();
  const made = madeIn(location.state);
  const connection = connections.find(({ id }) => id === made);
  return connection !== undefined && <Steps key={connection.id} connection={connection} />;
}

function Steps({ connection }: { connection: ConnectionSummary }) {
  const navigate = useNavigate();
  const heading = useRef<HTMLHeadingElement>(null);
  // The button that saved it is gone. Whoever is already somewhere else on the page stays there.
  useEffect(() => {
    if (document.activeElement === document.body || document.activeElement?.id === "content") {
      heading.current?.focus();
    }
  }, []);
  return (
    <section aria-labelledby="next-steps" className={styles.steps}>
      <div>
        <h2 id="next-steps" ref={heading} tabIndex={-1}>{connection.name} is connected</h2>
        {hasDetails(connection) && <p>{whoCanUseIt[connection.default_access]}</p>}
      </div>
      <div className={styles.actions}>
        <LinkButton to={newQuestionPath("builder", connection.id)} variant="primary">Ask a question</LinkButton>
        <LinkButton to={`/connections/${connection.id}/access`}>Give people access</LinkButton>
      </div>
      <IconButton
        icon="close"
        label="Dismiss"
        onClick={() => {
          document.getElementById("content")?.focus({ preventScroll: true });
          void navigate(".", { replace: true, state: null });
        }}
      />
    </section>
  );
}
