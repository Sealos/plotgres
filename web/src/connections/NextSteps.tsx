import { useEffect, useRef } from "react";
import { useLocation, useNavigate } from "react-router";

import { type AccessLevel, type ConnectionSummary, hasDetails } from "../api/types";
import { LinkButton } from "../app/LinkButton";
import { IconButton } from "../ui";
import { newQuestionPath } from "./access";
import type { Tested } from "./useConnectionTest";
import styles from "./NextSteps.module.css";

/** What the list is opened with after a connection was made. */
export const justMade = (id: string, tested: Tested) => ({ made: id, tested });

const isMade = (state: unknown): state is ReturnType<typeof justMade> =>
  typeof state === "object" && state !== null && "made" in state && "tested" in state;

/** Somebody can come back to these after they tested it or gave access, so they only say what stays true. */
const aboutTheTest: Record<Tested, string> = {
  works: "",
  failed: "Its test failed before it was saved.",
  untested: "It was not tested with these settings before it was saved.",
};
const whoCanUseIt: Record<AccessLevel, string> = {
  none: "Its default access is None: only administrators and people you give access to can use it.",
  view: "Its default access is View: everyone can see the results of shared questions on it.",
  explore:
    "Its default access is Explore: everyone can see the results of shared questions on it, and editors can also build their own.",
  sql: "Its default access is SQL: everyone can see the results of shared questions on it, and editors can also build their own and write SQL.",
};

/** Leads on from a connection that was just made, until somebody closes it or goes to another page. */
export function NextSteps({ connections }: { connections: readonly ConnectionSummary[] }) {
  const location = useLocation();
  const made = isMade(location.state) ? location.state : undefined;
  const connection = connections.find(({ id }) => id === made?.made);
  return (
    made !== undefined &&
    connection !== undefined && <Steps key={connection.id} connection={connection} tested={made.tested} />
  );
}

function Steps({ connection, tested }: { connection: ConnectionSummary; tested: Tested }) {
  const navigate = useNavigate();
  const works = tested === "works";
  const heading = useRef<HTMLHeadingElement>(null);
  // The button that saved it is gone. Whoever is already somewhere else on the page stays there.
  useEffect(() => {
    if (document.activeElement === document.body || document.activeElement?.id === "content") {
      heading.current?.focus();
    }
  }, []);
  return (
    <section aria-labelledby="next-steps" data-works={works || undefined} className={styles.steps}>
      <div>
        <h2 id="next-steps" ref={heading} tabIndex={-1}>
          {connection.name} {works ? "is connected" : "was saved"}
        </h2>
        {!works && <p>{aboutTheTest[tested]}</p>}
        {hasDetails(connection) && <p>{whoCanUseIt[connection.default_access]}</p>}
      </div>
      <div className={styles.actions}>
        {!works && (
          <LinkButton to={`/connections/${connection.id}`} variant="primary">
            Go to the test
          </LinkButton>
        )}
        <LinkButton to={newQuestionPath("builder", connection.id)} variant={works ? "primary" : "secondary"}>
          Ask a question
        </LinkButton>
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
