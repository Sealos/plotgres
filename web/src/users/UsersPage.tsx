import { useState } from "react";
import { Link } from "react-router";

import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { TimeAgo } from "../app/TimeAgo";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { useSignInMethods } from "../session/useSignInMethods";
import { useCanEmail } from "../settings/email";
import { PageHeader } from "../shell/AppShell";
import { roleNames } from "../shell/navigation";
import { Button, EmptyState, ListTable } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { AddUserDialog } from "./AddUserDialog";
import { type NewPasswordLink, PasswordLinkDialog } from "./PasswordLinkDialog";
import { startPage, UserStatus } from "./users";
import styles from "./users.module.css";

export function UsersPage() {
  const { user } = useSession();
  return user.role === "administrator" ? <Users ownId={user.id} /> : <NotFoundPage />;
}

function Users({ ownId }: { ownId: string }) {
  usePageTitle("Users");
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const passwords = useSignInMethods().methods?.password;
  const canEmail = useCanEmail();
  const [search, setSearch] = useState("");
  const [adding, setAdding] = useState(false);
  const [created, setCreated] = useState<NewPasswordLink>();

  return (
    <>
      <PageHeader title="Users" actions={<Button icon="plus" variant="primary" onClick={() => { setAdding(true); }}>Add user</Button>}>
        {users.data !== undefined && <SearchField label="Search users" value={search} onChange={setSearch} />}
      </PageHeader>
      <ResourceView resource={users} loading="Loading the users" failed="The users could not be loaded" back={startPage}>
        {({ users: items }) => {
          const found = items.filter(({ name, email, role }) => matches(search, name, email, roleNames[role]));
          return (
            <>
              {found.length === 0 ? (
                <EmptyState title="Nobody found">No user has these words in their name, email or role.</EmptyState>
              ) : (
                <ListTable
                  label="Users"
                  edge
                  items={found}
                  keyOf={({ id }) => id}
                  columns={[
                    {
                      header: "Name",
                      cell: ({ id, name, email, role }) => (
                        <RowName icon="user" detail={email}>
                          <Link to={`/users/${id}`}>{name}</Link>{id === ownId && " (you)"}
                          <span className={styles.phoneRole}>{roleNames[role]}</span>
                        </RowName>
                      ),
                    },
                    { header: "Role", cell: ({ role }) => roleNames[role], wideOnly: true },
                    { header: "Status", cell: (user) => <UserStatus user={user} passwords={passwords} /> },
                    {
                      header: "Last sign-in",
                      cell: ({ last_sign_in_at: time }) => (time === null ? "Not recorded" : <TimeAgo time={time} />),
                      wideOnly: true,
                    },
                  ]}
                />
              )}
            </>
          );
        }}
      </ResourceView>
      <AddUserDialog
        open={adding}
        canEmail={canEmail}
        onClose={() => { setAdding(false); }}
        onAdded={(link, closed) => {
          if (!closed) {
            setAdding(false);
            setCreated(link);
          }
          users.reload();
        }}
        onRefused={users.fail}
      />
      <PasswordLinkDialog created={created} onClose={() => { setCreated(undefined); }} />
    </>
  );
}
