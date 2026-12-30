import { useEffect, useState } from "react";

import { describeError } from "../api/failures";
import type { Look } from "../api/types";
import { useSession } from "../session/session";
import { Button, Icon, useWide } from "../ui";
import styles from "./LookBar.module.css";
import { roleNames } from "./navigation";

const minutesUntil = (end: number) => Math.max(1, Math.ceil((end - performance.now()) / 60_000));
const inMinutes = (minutes: number) => `${String(minutes)} ${minutes === 1 ? "minute" : "minutes"}`;

/** Says all the time that an administrator sees Plotgres as somebody else, and ends it. */
export function LookBar({ look }: { look: Look }) {
  const { user, endLook } = useSession();
  const wide = useWide();
  const [minutes, setMinutes] = useState(() => minutesUntil(look.endsAt));
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState<string>();
  useEffect(() => {
    const timer = window.setInterval(() => {
      setMinutes(minutesUntil(look.endsAt));
    }, 5000);
    return () => {
      window.clearInterval(timer);
    };
  }, [look.endsAt]);
  const end = () => {
    setPending(true);
    endLook().catch((error: unknown) => {
      setFailed(`Could not exit preview. ${describeError(error)}`);
      setPending(false);
    });
  };
  const role = roleNames[look.role].toLowerCase();
  return (
    <section aria-label="Viewing as someone else" className={styles.bar}>
      <Icon name="user" />
      {failed !== undefined ? (
        <p role="alert" className={styles.failed}>
          {failed}
        </p>
      ) : wide ? (
        <p>
          You see Plotgres as <strong>{user.name}</strong>, {role}. You cannot change anything, and their private items
          are hidden. Ends in {inMinutes(minutes)}.
        </p>
      ) : (
        <p>
          As <strong>{user.name}</strong>, {role}
        </p>
      )}
      <Button pending={pending} onClick={end}>
        Exit preview
      </Button>
    </section>
  );
}
