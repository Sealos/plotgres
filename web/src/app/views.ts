import type { Role } from "../shell/navigation";
import type { IconName } from "../ui";

/** Ways to look at the library that are not folders, in the address: /library?view=mine. */
export type LibraryView = "favourites" | "mine" | "recent" | "archive" | "others";

export const viewNames: Record<LibraryView, string> = {
  favourites: "Favourites",
  mine: "Mine",
  recent: "Recent",
  archive: "Archive",
  others: "Private to others",
};

const icons: Record<LibraryView, IconName> = {
  favourites: "star",
  mine: "user",
  recent: "history",
  archive: "archive",
  others: "users",
};

const roles: Record<LibraryView, readonly Role[]> = {
  favourites: ["viewer", "editor", "administrator"],
  mine: ["editor", "administrator"],
  recent: ["viewer", "editor", "administrator"],
  archive: ["editor", "administrator"],
  others: ["administrator"],
};

export const viewsFor = (role: Role) =>
  (Object.keys(viewNames) as LibraryView[])
    .filter((id) => roles[id].includes(role))
    .map((id) => ({ id, name: viewNames[id], icon: icons[id] }));
