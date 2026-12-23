import type { ReactNode } from "react";

import { Icon, type IconName } from "../ui";
import styles from "./RowName.module.css";

/** The name of something in a list, after the icon of what it is. `detail` stands below it. */
export function RowName({ icon, detail, children }: { icon: IconName; detail?: ReactNode; children: ReactNode }) {
  return (
    <span className={styles.name}>
      <span className={styles.icon}><Icon name={icon} /></span>
      <span>
        {children}
        {detail !== undefined && detail !== "" && <span className={styles.detail}>{detail}</span>}
      </span>
    </span>
  );
}
