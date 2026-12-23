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
}

const items: readonly (NavigationItem & { roles: readonly Role[] })[] = [
  { label: "Dashboards", path: "/dashboards", icon: "dashboards", roles: ["administrator", "editor", "viewer"] },
  { label: "Questions", path: "/questions", icon: "questions", roles: ["administrator", "editor", "viewer"] },
  // Editors browse the schema of the connections they may explore.
  { label: "Connections", path: "/connections", icon: "connections", roles: ["administrator", "editor"] },
  { label: "Users", path: "/users", icon: "users", roles: ["administrator"] },
  { label: "Activity", path: "/activity", icon: "history", roles: ["administrator"] },
  { label: "Settings", path: "/settings", icon: "administration", roles: ["administrator"] },
];

/** Only hides what a role cannot use. The server decides what it may do. */
export function navigationFor(role: Role): readonly NavigationItem[] {
  return items.filter((item) => item.roles.includes(role));
}

/** The key that leads to a page after G: the first letter of its name, which no other page has. */
export const letterOf = ({ label }: NavigationItem) => label.charAt(0);
