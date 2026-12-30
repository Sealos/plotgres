import { Link, useLocation, useNavigate } from "react-router";

import type { Folder, LibraryFacets } from "../api/types";
import { Icon, type IconName, Select } from "../ui";
import styles from "./ActiveFilters.module.css";
import { folderOptions, nameOfFolder, topFolder } from "./folders";
import { type Facets, offeredFacets, withFacet } from "./library";
import { useListAddress } from "./listAddress";

interface ActiveFiltersProps {
  facets: Facets;
  folders: readonly Folder[];
  /** Has the names of what the address only knows by its identifier. undefined while it is loaded. */
  offered: LibraryFacets | undefined;
  /** Whether the folder is a filter, and not the page itself. */
  withFolder?: boolean;
}

/** What a list is narrowed to. Pressing one removes it. */
export function ActiveFilters({ facets, folders, offered, withFolder = true }: ActiveFiltersProps) {
  const { pathname } = useLocation();
  const address = useListAddress();
  const folder = withFolder && facets.folder !== undefined ? nameOfFolder(folders, facets.folder) : "";
  const chips: readonly { name: Parameters<typeof withFacet>[1]; value: string; label: string; icon: IconName }[] = [
    ...(folder === "" || facets.folder === undefined
      ? []
      : [{ name: "folder" as const, value: facets.folder, label: folder, icon: "folder" as const }]),
    ...(facets.tags ?? []).map((tag) => ({ name: "tag" as const, value: tag, label: tag, icon: "tag" as const })),
    ...(offered === undefined ? [] : offeredFacets(offered)).flatMap(({ name, title, icon, values }) => {
      const value = facets[name];
      const found = values.find(({ id }) => id === value);
      // Nothing may have it any more. It can still be removed.
      return value === undefined ? [] : [{ name, value, label: found?.name ?? title, icon: found?.icon ?? icon }];
    }),
  ];
  return (
    chips.length > 0 && (
      <ul aria-label="Filters in use" className={styles.filters}>
        {chips.map(({ name, value, label, icon }) => (
          <li key={`${name} ${value}`}>
            <Link
              to={{ pathname, search: withFacet(address, name, value, true) }}
              replace
              aria-label={`Remove the filter ${label}`}
            >
              <Icon name={icon} size={12} />
              {label}
              <Icon name="close" size={10} />
            </Link>
          </li>
        ))}
      </ul>
    )
  );
}

/** Chooses filters where there is no room for the column beside the page. */
export function PhoneFilters({
  offered,
  folders,
  withFolder = true,
}: Pick<ActiveFiltersProps, "folders" | "offered" | "withFolder">) {
  const { pathname } = useLocation();
  const address = useListAddress();
  const navigate = useNavigate();
  const go = (search: string) => {
    void navigate({ pathname, search }, { replace: true });
  };
  const tags = (offered?.tags ?? [])
    .map(({ name }) => name)
    .filter((tag) => !address.getAll("tag").includes(tag))
    .sort();
  const fields = [
    withFolder && folders.length > 1 && (
      <Select
        key="folder"
        name="in-folder"
        label="Folder"
        value={address.get("folder") ?? topFolder}
        options={folderOptions(folders)}
        onChange={({ target: { value } }) => {
          go(withFacet(address, "folder", value === topFolder ? undefined : value));
        }}
      />
    ),
    tags.length > 0 && (
      <Select
        key="tag"
        name="with-tag"
        label="Tag"
        value=""
        options={[{ value: "", label: "Choose a tag" }, ...tags.map((tag) => ({ value: tag, label: tag }))]}
        onChange={({ target: { value } }) => {
          go(withFacet(address, "tag", value));
        }}
      />
    ),
  ].filter((field) => field !== false);
  // The same as beside the page: one author of everything is nothing to choose.
  const more = (offered === undefined ? [] : offeredFacets(offered)).filter(
    ({ name, values }) => values.length > 1 || (address.has(name) && values.length > 0),
  );
  return (
    <>
      {withFolder && fields.length > 0 ? <div className={styles.fields}>{fields}</div> : fields}
      {more.length > 0 && (
        <details className={styles.more}>
          <summary>More filters</summary>
          <div className={styles.fields}>
            {more.map(({ name, title, values }) => (
              <Select
                key={name}
                name={`by-${name}`}
                label={title}
                value={address.get(name) ?? ""}
                options={[{ value: "", label: "All" }, ...values.map(({ id, name: label }) => ({ value: id, label }))]}
                onChange={({ target: { value } }) => {
                  go(withFacet(address, name, value === "" ? undefined : value));
                }}
              />
            ))}
          </div>
        </details>
      )}
    </>
  );
}
