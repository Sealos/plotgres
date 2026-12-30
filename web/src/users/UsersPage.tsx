import { useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { useOpened } from "../app/opening";
import { matches } from "../app/search";
import { TimeAgo } from "../app/TimeAgo";
import { GroupList } from "../groups/GroupList";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { useSignInMethods } from "../session/useSignInMethods";
import { useCanEmail } from "../settings/email";
import { PageHeader } from "../shell/AppShell";
import { roleNames, startPage } from "../shell/navigation";
import { Button, EmptyState, ListTable, Tabs } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { AddUserDialog } from "./AddUserDialog";
import { type NewPasswordLink, PasswordLinkDialog } from "./PasswordLinkDialog";
import { UserStatus } from "./users";
import styles from "./users.module.css";

/** The people, and at /users/groups the groups. One component for both, so that the tab that was chosen keeps the focus. */
export function UsersPage() {
  const { user } = useSession();
  const navigate = useNavigate();
  const section = useLocation().pathname.endsWith("/groups") ? "groups" : "users";
  if (user.role !== "administrator") {
    return <NotFoundPage />;
  }
  return (
    <Tabs
      label="Users"
      selected={section}
      onSelect={(next) => {
        void navigate(next === "users" ? "/users" : "/users/groups");
      }}
      tabs={[
        { id: "users", label: "People", content: <Users ownId={user.id} /> },
        { id: "groups", label: "Groups", content: <GroupList /> },
      ]}
    />
  );
}

function Users({ ownId }: { ownId: string }) {
  usePageTitle("Users");
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const passwords = useSignInMethods().methods?.password;
  const canEmail = useCanEmail();
  const [search, setSearch] = useState("");
  const [adding, setAdding] = useState(useOpened("add-user"));
  const [created, setCreated] = useState<NewPasswordLink>();

  return (
    <>
      <PageHeader
        title="Users"
        actions={
          <Button
            icon="plus"
            variant="primary"
            onClick={() => {
              setAdding(true);
            }}
          >
            Add user
          </Button>
        }
      >
        {users.data !== undefined && <SearchField label="Search users" value={search} onChange={setSearch} />}
      </PageHeader>
      <ResourceView
        resource={users}
        loading="Loading the users"
        failed="The users could not be loaded"
        back={startPage}
      >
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
                          <Link to={`/users/${id}`}>{name}</Link>
                          {id === ownId && " (you)"}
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
        onClose={() => {
          setAdding(false);
        }}
        onAdded={(link, closed) => {
          if (!closed) {
            setAdding(false);
            setCreated(link);
          }
          users.reload();
        }}
        onRefused={users.fail}
      />
      <PasswordLinkDialog
        created={created}
        onClose={() => {
          setCreated(undefined);
        }}
      />
    </>
  );
}
