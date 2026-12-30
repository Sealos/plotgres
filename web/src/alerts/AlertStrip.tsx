import { Button } from "../ui";
import { StateBadge } from "./StateBadge";
import type { Alert } from "./types";
import styles from "./alerts.module.css";

/** The alerts that a person sees on a question, above its answer. */
export function AlertStrip({ alerts, onOpen }: { alerts: readonly Alert[]; onOpen: () => void }) {
  return (
    <div className={styles.strip} role="group" aria-label="Alerts">
      {alerts.map(({ id, name, state, paused }) => (
        <span key={id}>
          {name} <StateBadge state={state} isPaused={paused !== null} />
        </span>
      ))}
      <Button variant="quiet" onClick={onOpen}>
        {alerts.length === 1 ? "Show alert" : "Show alerts"}
      </Button>
    </div>
  );
}
