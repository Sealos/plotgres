import { useNavigate, useParams } from "react-router";

import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Tabs } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { UserAccess } from "./UserAccess";
import { UserSettings } from "./UserSettings";

/** Who a user is, whether they can sign in, and what they may use. */
export function UserPage() {
  const { user } = useSession();
  const { id = "", section } = useParams();
  if (user.role !== "administrator" || (section !== undefined && section !== "access")) {
    return <NotFoundPage />;
  }
  return <User key={id} id={id} section={section ?? "settings"} />;
}

function User({ id, section }: { id: string; section: "settings" | "access" }) {
  const navigate = useNavigate();
  const { userChanged } = useSession();
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const user = users.data?.users.find((candidate) => candidate.id === id);
  usePageTitle(user?.name ?? "User");
  return (
    <ResourceView resource={users} loading="Loading the user" failed="The user could not be loaded">
      {({ users: all }) =>
        user === undefined ? (
          <NotFoundPage />
        ) : (
          <>
            <PageHeader title={user.name} description={user.email} />
            <Tabs
              label="User"
              selected={section}
              onSelect={(next) => { void navigate(next === "settings" ? `/users/${id}` : `/users/${id}/${next}`); }}
              tabs={[
                {
                  id: "settings",
                  label: "Settings",
                  content: (
                    <UserSettings
                      user={user}
                      onChanged={(changed) => {
                        users.replace({ users: all.map((other) => (other.id === id ? changed : other)) });
                        userChanged(changed);
                      }}
                      onOutdated={users.reload}
                    />
                  ),
                },
                { id: "access", label: "Access", content: <UserAccess user={user} /> },
              ]}
            />
          </>
        )
      }
    </ResourceView>
  );
}
