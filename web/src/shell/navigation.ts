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
  { label: "Administration", path: "/administration", icon: "administration", roles: ["administrator"] },
];

/** Only hides what a role cannot use. The server decides what it may do. */
export function navigationFor(role: Role): readonly NavigationItem[] {
  return items.filter((item) => item.roles.includes(role));
}
