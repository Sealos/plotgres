import { type ReactNode, useEffect, useRef } from "react";

import type { ApiError } from "../api/errors";
import { Icon, IconButton } from "../ui";
import styles from "./FullScreen.module.css";
import { screenState } from "./screenState";
import type { FailedCard } from "./useLastGood";
import { useAwake, useNow, useOnline } from "./useFullScreen";

interface FullScreenProps {
  name: string;
  /** What the filters are set to. Nobody can change them here. */
  filters: string;
  updatedAt: number | undefined;
  seconds: number | null;
  error: ApiError | undefined;
  failed: readonly FailedCard[];
  /** Loads everything again. */
  reload: () => void;
  onLeave: () => void;
  children: ReactNode;
}

/** A dashboard for a screen on the wall: without menus, and with how old its numbers are. */
export function FullScreen({
  name,
  filters,
  updatedAt,
  seconds,
  error,
  failed,
  reload,
  onLeave,
  children,
}: FullScreenProps) {
  useAwake();
  const now = useNow(5000);
  const online = useOnline();
  const wasOnline = useRef(online);
  useEffect(() => {
    if (online && !wasOnline.current) {
      reload(); // Without waiting for the next time.
    }
    wasOnline.current = online;
  }, [online, reload]);
  const { isWarning, text } = screenState({ now, updatedAt, seconds, online, error, failed });
  return (
    <div className={styles.screen}>
      <header className={styles.header}>
        <h1>{name}</h1>
        {filters !== "" && <p className={styles.filters}>{filters}</p>}
        {/* A screen reader hears only what is wrong, and not each refresh. */}
        <p className={styles.state} data-warning={isWarning || undefined} role={isWarning ? "alert" : undefined}>
          {isWarning && <Icon name="warning" />}
          {text}
        </p>
        <span className={styles.leave}>
          <IconButton icon="close" label="Leave the full screen" onClick={onLeave} />
        </span>
      </header>
      {children}
    </div>
  );
}
