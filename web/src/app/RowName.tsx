import type { ReactNode } from "react";

import { Icon, type IconName } from "../ui";
import styles from "./RowName.module.css";

/** The name of something in a list, after the icon of what it is. */
export function RowName({ icon, children }: { icon: IconName; children: ReactNode }) {
  return (
    <span className={styles.name}>
      <Icon name={icon} />
      <span>{children}</span>
    </span>
  );
}
