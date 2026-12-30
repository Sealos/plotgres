import { Badge, type ListColumn } from "../ui";
import styles from "./owned.module.css";
import type { Owned } from "./useOwnedActions";
import { describeTime } from "./words";

/** Whose it is, for administrators. */
export const ownerColumn = <Item extends Owned>(): ListColumn<Item> => ({
  header: "Owner",
  cell: ({ owner }) => (
    <>
      {owner.name}
      {!owner.active && (
        <>
          {" "}
          <Badge tone="warning">Deactivated</Badge>
        </>
      )}
    </>
  ),
  wideOnly: true,
});

/** When it runs again, or why it does not. */
export const nextColumn = <Item extends Owned & { next_run_at: string }>(header: string): ListColumn<Item> => ({
  header,
  cell: ({ paused, owner, next_run_at: next }) =>
    paused !== null ? (
      <>
        <Badge tone="warning">Paused</Badge>
        <span className={styles.detail}>{paused.reason}</span>
      </>
    ) : owner.active ? (
      describeTime(next)
    ) : (
      "Paused: owner deactivated"
    ),
  wideOnly: true,
});
