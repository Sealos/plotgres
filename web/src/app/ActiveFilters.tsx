import { Link, useLocation, useNavigate } from "react-router";

import type { Folder, LibraryFacets } from "../api/types";
import { Icon, type IconName, Select } from "../ui";
import styles from "./ActiveFilters.module.css";
import { folderOptions, nameOfFolder, topFolder } from "./folders";
import { type Facets, withFacet } from "./library";
import { useListAddress } from "./listAddress";

interface ActiveFiltersProps {
  facets: Facets;
  folders: readonly Folder[];
  /** Whether the folder is a filter, and not the page itself. */
  withFolder?: boolean;
}

/** The folder and the tags that a list is narrowed to. Pressing one removes it. Phones have no other place for them. */
export function ActiveFilters({ facets, folders, withFolder = true }: ActiveFiltersProps) {
  const { pathname } = useLocation();
  const address = useListAddress();
  const folder = withFolder && facets.folder !== undefined ? nameOfFolder(folders, facets.folder) : "";
  const chips: readonly { name: "folder" | "tag"; value: string; label: string; icon: IconName }[] = [
    ...(folder === "" || facets.folder === undefined ? [] : [{ name: "folder" as const, value: facets.folder, label: folder, icon: "folder" as const }]),
    ...(facets.tags ?? []).map((tag) => ({ name: "tag" as const, value: tag, label: tag, icon: "tag" as const })),
  ];
  return chips.length > 0 && (
    <ul aria-label="Filters in use" className={styles.filters}>
      {chips.map(({ name, value, label, icon }) => (
        <li key={`${name} ${value}`}>
          <Link to={{ pathname, search: withFacet(address, name, value, true) }} replace aria-label={`Remove the filter ${label}`}>
            <Icon name={icon} size={12} />
            {label}
            <Icon name="close" size={10} />
          </Link>
        </li>
      ))}
    </ul>
  );
}

/** Chooses a folder and tags where there is no room for the column beside the page. */
export function PhoneFilters({ offered, folders, withFolder = true }: Pick<ActiveFiltersProps, "folders" | "withFolder"> & { offered: LibraryFacets | undefined }) {
  const { pathname } = useLocation();
  const address = useListAddress();
  const navigate = useNavigate();
  const go = (search: string) => { void navigate({ pathname, search }, { replace: true }); };
  const tags = (offered?.tags ?? []).map(({ name }) => name).filter((tag) => !address.getAll("tag").includes(tag)).sort();
  const fields = [
    withFolder && folders.length > 1 && (
      <Select
        key="folder"
        name="in-folder"
        label="Folder"
        value={address.get("folder") ?? topFolder}
        options={folderOptions(folders)}
        onChange={({ target: { value } }) => { go(withFacet(address, "folder", value === topFolder ? undefined : value)); }}
      />
    ),
    tags.length > 0 && (
      <Select
        key="tag"
        name="with-tag"
        label="Tag"
        value=""
        options={[{ value: "", label: "Choose a tag" }, ...tags.map((tag) => ({ value: tag, label: tag }))]}
        onChange={({ target: { value } }) => { go(withFacet(address, "tag", value)); }}
      />
    ),
  ].filter((field) => field !== false);
  return withFolder && fields.length > 0 ? <div className={styles.fields}>{fields}</div> : fields;
}
