import type { IconName } from "../ui";

export type Role = "administrator" | "editor" | "viewer";

export interface User {
  name: string;
  email: string;
  role: Role;
}

export const roleNames: Record<Role, string> = {
  administrator: "Administrator",
  editor: "Editor",
  viewer: "Viewer",
};

const ranks: Record<Role, number> = { viewer: 0, editor: 1, administrator: 2 };

/** Whether a role may see less than another one. */
export const isLowerRole = (role: Role, than: Role) => ranks[role] < ranks[than];

export interface NavigationItem {
  label: string;
  path: string;
  icon: IconName;
  /** Pressed after G, it leads there. */
  letter: string;
}

const items: readonly (NavigationItem & { roles: readonly Role[] })[] = [
  { label: "Dashboards", path: "/dashboards", icon: "dashboards", letter: "D", roles: ["administrator", "editor", "viewer"] },
  { label: "Questions", path: "/questions", icon: "questions", letter: "Q", roles: ["administrator", "editor", "viewer"] },
  // Editors browse the schema of the connections they may explore.
  { label: "Connections", path: "/connections", icon: "connections", letter: "C", roles: ["administrator", "editor"] },
  { label: "Users", path: "/users", icon: "users", letter: "U", roles: ["administrator"] },
  { label: "Activity", path: "/activity", icon: "history", letter: "A", roles: ["administrator"] },
];

/** Only hides what a role cannot use. The server decides what it may do. */
export function navigationFor(role: Role): readonly NavigationItem[] {
  return items.filter((item) => item.roles.includes(role));
}
