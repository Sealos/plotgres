import { storageName } from "../address";
import type { Folder } from "../api/types";

/** The team folder in which all others are. The server always has it. */
export const topFolder = "00000000-0000-4000-8000-000000000001";

/** The folder of each person that only they and administrators can see. It is not in the list of folders. */
export const personalFolder = "personal";

/** How deep folders can be below the one at the top. */
export const deepest = 4;

/** From the folder at the top down to this one. Empty if it does not exist, or is not loaded yet. */
export function pathTo(folders: readonly Folder[], id: string): readonly Folder[] {
  const folder = folders.find((other) => other.id === id);
  return folder === undefined ? [] : [...(folder.parent_id === null ? [] : pathTo(folders, folder.parent_id)), folder];
}

/** Such as "Sales / Italy". The folder at the top is only named by itself. */
export function nameOfFolder(folders: readonly Folder[], id: string): string {
  if (id === personalFolder) {
    return "Personal";
  }
  const path = pathTo(folders, id);
  return (path.length > 1 ? path.slice(1) : path).map(({ name }) => name).join(" / ");
}

export const isWithin = (folders: readonly Folder[], outer: string, id: string) =>
  outer === id || pathTo(folders, id).some((folder) => folder.id === outer);

export interface TreeEntry {
  folder: Folder;
  /** 0 at the top. */
  level: number;
}

/** All folders in the order of a tree, each one below the one that it is in. */
export function treeOf(folders: readonly Folder[], parent: string | null = null, level = 0): readonly TreeEntry[] {
  return folders
    .filter(({ parent_id }) => parent_id === parent)
    .flatMap((folder) => [{ folder, level }, ...treeOf(folders, folder.id, level + 1)]);
}

/** Where something can be put. */
export const placeOptions = (folders: readonly Folder[]) => [
  { value: personalFolder, label: "Personal, only for you" },
  ...folderOptions(folders),
];

/** For a list of choices, whose lines cannot be moved to the right with styles. */
export const folderOptions = (folders: readonly Folder[]) =>
  treeOf(folders).map(({ folder: { id, name }, level }) => ({ value: id, label: `${"\u2003".repeat(level)}${name}` }));

const lastKey = (userId: string) => storageName(`folder.${userId}`);

/** The folder that a person chose last in this browser, if it still exists. */
export function lastFolder(userId: string, folders: readonly Folder[]): string {
  try {
    const last = localStorage.getItem(lastKey(userId));
    return last === personalFolder || folders.some(({ id }) => id === last) ? (last ?? topFolder) : topFolder;
  } catch {
    return topFolder; // Storage is blocked.
  }
}

export function noteFolder(userId: string, id: string) {
  try {
    localStorage.setItem(lastKey(userId), id);
  } catch {
    // Storage is blocked: the top is suggested.
  }
}
