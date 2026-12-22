import type { UserAccount } from "../api/types";
import type { Role } from "../shell/navigation";
import { Badge } from "../ui";

export const roleOptions: readonly { value: Role; label: string }[] = [
  { value: "viewer", label: "Viewer: open dashboards and questions" },
  { value: "editor", label: "Editor: create and change dashboards and questions" },
  { value: "administrator", label: "Administrator: everything, on every connection" },
];

/** Where someone can go who may not see users any more. */
export const startPage = { to: "/", label: "Go to the start page" };

/** The fields of a user, by the code of the error about them. */
export const userErrorFields = { invalid_name: "name", invalid_email: "email", email_taken: "email", recipient_not_allowed: "email", invalid_role: "role" };

export function UserStatus({ user: { active, has_password } }: { user: UserAccount }) {
  if (!active) {
    return <Badge tone="warning">Deactivated</Badge>;
  }
  return has_password ? "Active" : <Badge tone="accent">No password yet</Badge>;
}
