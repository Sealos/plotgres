import { Link } from "react-router";

import type { Folder } from "../api/types";
import { Icon, type IconName } from "../ui";
import styles from "./ActiveFilters.module.css";
import { nameOfFolder } from "./folders";
import { type Facets, withFacet } from "./library";

interface ActiveFiltersProps {
  facets: Facets;
  folders: readonly Folder[];
  /** The part of the address after the path. */
  address: URLSearchParams;
  /** Whether the folder is a filter, and not the page itself. */
  withFolder?: boolean;
}

/** The folder and the tags that a list is narrowed to. Pressing one removes it. Phones have no other place for them. */
export function ActiveFilters({ facets, folders, address, withFolder = true }: ActiveFiltersProps) {
  const folder = withFolder && facets.folder !== undefined ? nameOfFolder(folders, facets.folder) : "";
  const chips: readonly { name: "folder" | "tag"; value: string; label: string; icon: IconName }[] = [
    ...(folder === "" || facets.folder === undefined ? [] : [{ name: "folder" as const, value: facets.folder, label: folder, icon: "folder" as const }]),
    ...(facets.tags ?? []).map((tag) => ({ name: "tag" as const, value: tag, label: tag, icon: "tag" as const })),
  ];
  return chips.length > 0 && (
    <ul aria-label="Filters in use" className={styles.filters}>
      {chips.map(({ name, value, label, icon }) => (
        <li key={`${name} ${value}`}>
          <Link to={{ search: withFacet(address, name, value, true) }} replace aria-label={`Remove the filter ${label}`}>
            <Icon name={icon} size={12} />
            {label}
            <Icon name="close" size={10} />
          </Link>
        </li>
      ))}
    </ul>
  );
}
