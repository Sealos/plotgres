import type { ReactNode } from "react";

import { Badge, Icon, type IconName } from "../ui";
import { personalFolder } from "./folders";
import type { LibraryItem } from "./library";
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

/** Beside the name of something that only its owner and administrators can see. */
export const PrivateMark = ({ item }: { item: Pick<LibraryItem, "folder_id"> }) => item.folder_id === personalFolder && <> <Badge>Private</Badge></>;
