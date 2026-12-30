import { useCallback } from "react";
import { useNavigate, useParams } from "react-router";

import type { ApiError } from "../api/errors";
import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Tabs } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { LookButton } from "./LookButton";
import { UserAccess } from "./UserAccess";
import { startPage } from "../shell/navigation";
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
  const { fail, reload } = users;
  /** Someone who may not change the user may not see them any more. Otherwise the page can be old. */
  const onRefused = useCallback(
    (error: ApiError) => {
      if (error.status === 403 || error.status === 404) {
        fail(error);
      } else if (error.status === 409) {
        reload();
      }
    },
    [fail, reload],
  );
  return (
    <ResourceView resource={users} loading="Loading the user" failed="The user could not be loaded" back={startPage}>
      {({ users: all }) =>
        user === undefined ? (
          <NotFoundPage />
        ) : (
          <>
            <PageHeader
              title={user.name}
              description={user.email}
              actions={user.active && user.role !== "administrator" && <LookButton key={id} user={user} />}
            />
            <Tabs
              label="User"
              selected={section}
              onSelect={(next) => {
                void navigate(next === "settings" ? `/users/${id}` : `/users/${id}/${next}`);
              }}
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
                        // Answers to two changes can arrive in the wrong order.
                        reload();
                      }}
                      onOutdated={reload}
                      onRefused={onRefused}
                    />
                  ),
                },
                { id: "access", label: "Access", content: <UserAccess user={user} onRefused={onRefused} /> },
              ]}
            />
          </>
        )
      }
    </ResourceView>
  );
}
