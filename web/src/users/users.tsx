import type { UserAccount } from "../api/types";
import { Badge } from "../ui";

/** The fields of a user, by the code of the error about them. */
export const userErrorFields = {
  invalid_name: "name",
  invalid_email: "email",
  email_taken: "email",
  recipient_not_allowed: "email",
  no_provider_for_email: "email",
  invalid_role: "role",
};

export function UserStatus({
  user: { active, has_password, has_identity, group_account: account },
  passwords = true,
}: {
  user: UserAccount;
  passwords?: boolean | undefined;
}) {
  if (!active) {
    return <Badge tone="warning">{account === "ended" ? "In no group" : "Deactivated"}</Badge>;
  }
  return (has_password && passwords) || has_identity ? (
    "Active"
  ) : (
    <Badge tone="accent">{passwords ? "No password yet" : "Not connected yet"}</Badge>
  );
}
