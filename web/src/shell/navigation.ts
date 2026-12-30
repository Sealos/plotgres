import type { IconName } from "../ui";

export type Role = "administrator" | "editor" | "viewer";

export interface User {
  /** Tells apart what several people chose in one browser. */
  id?: string;
  name: string;
  email: string;
  role: Role;
  /** There while somebody else sees Plotgres as this user. */
  look?: { role: Role };
}

export const roleNames: Record<Role, string> = {
  administrator: "Administrator",
  editor: "Editor",
  viewer: "Viewer",
};

export const roleOptions: readonly { value: Role; label: string }[] = [
  { value: "viewer", label: "Viewer: open dashboards and questions" },
  { value: "editor", label: "Editor: create and change dashboards and questions" },
  { value: "administrator", label: "Administrator: everything, on every connection" },
];

/** Where someone can go who may not see users any more. */
export const startPage = { to: "/", label: "Go to the start page" };

const ranks: Record<Role, number> = { viewer: 0, editor: 1, administrator: 2 };

/** Whether a role may see less than another one. */
export const isLowerRole = (role: Role, than: Role) => ranks[role] < ranks[than];

export interface NavigationItem {
  label: string;
  path: string;
  icon: IconName;
  /** The key that leads there after G, if another page has the first letter of the name. */
  letter?: string;
  /** Other words that "Go to" finds it by. */
  tags?: readonly string[];
}

const items: readonly (NavigationItem & { roles: readonly Role[] })[] = [
  { label: "Dashboards", path: "/dashboards", icon: "dashboards", roles: ["administrator", "editor", "viewer"] },
  { label: "Questions", path: "/questions", icon: "questions", roles: ["administrator", "editor", "viewer"] },
  { label: "Library", path: "/library", icon: "folder", letter: "B", roles: ["administrator", "editor", "viewer"] },
  { label: "Alerts", path: "/alerts", icon: "bell", letter: "L", roles: ["administrator", "editor", "viewer"] },
  { label: "Reports", path: "/reports", icon: "mail", roles: ["administrator", "editor", "viewer"] },
  {
    label: "Event markers",
    path: "/events",
    icon: "event",
    tags: ["events"],
    roles: ["administrator", "editor", "viewer"],
  },
  // What people pasted, to use it like a table. Whoever only looks at answers needs none.
  {
    label: "Lookup tables",
    path: "/lists",
    icon: "list",
    letter: "I",
    tags: ["pasted lists"],
    roles: ["administrator", "editor"],
  },
  // Editors browse the schema of the connections they may explore.
  { label: "Connections", path: "/connections", icon: "connections", roles: ["administrator", "editor"] },
  { label: "Users", path: "/users", icon: "users", roles: ["administrator"] },
  { label: "Activity", path: "/activity", icon: "history", roles: ["administrator"] },
  { label: "Settings", path: "/settings", icon: "administration", roles: ["administrator"] },
];

/** Only hides what a role cannot use. The server decides what it may do. */
export function navigationFor(role: Role, isLooking = false): readonly NavigationItem[] {
  return items.filter((item) => item.roles.includes(role) && (!isLooking || whileLooking.has(item.path)));
}

/** What there is to see as somebody else. The other pages are about their own work. */
const whileLooking: ReadonlySet<string> = new Set(["/dashboards", "/questions", "/library"]);

/** The key that leads to a page after G, which no other page has: the first letter of its name, if that is free. */
export const letterOf = ({ label, letter }: NavigationItem) => letter ?? label.charAt(0);
