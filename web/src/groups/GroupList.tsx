import { useState } from "react";
import { Link } from "react-router";

import type { ConnectionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { accessNames } from "../connections/access";
import { inDemo } from "../demo";
import { PageHeader } from "../shell/AppShell";
import { roleNames, type Role, startPage } from "../shell/navigation";
import { Button, EmptyState, ListTable, LoadingState, Menu, MenuItem } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { GroupDialog } from "./GroupDialog";
import {
  countPeople,
  type GivenAccess,
  groupsPath,
  type GroupSettings,
  pageOf,
  type PeopleGroup,
  peopleGroupsPath,
} from "./groups";
import styles from "./groups.module.css";
import { NameDialog } from "./NameDialog";

interface Row {
  id: string;
  /** null if it was made here. */
  provider: string | null;
  name: string;
  detail: string;
  role: Role | null;
  access: readonly GivenAccess[];
}

/** Every group that gives something, wherever people are put into it. */
export function GroupList() {
  usePageTitle("Groups");
  const [search, setSearch] = useState("");
  const [adding, setAdding] = useState<"here" | "provider">();
  const here = useResource<{ groups: readonly PeopleGroup[] }>(peopleGroupsPath);
  const providers = useResource<GroupSettings>(inDemo ? undefined : groupsPath);
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>(
    adding === "provider" ? "/api/connections" : undefined,
  );
  const known = providers.data?.providers ?? [];
  const nameOf = (id: string) =>
    known.find((provider) => provider.id === id)?.name ?? `${id}, whose groups are not read any more`;

  return (
    <div className={styles.list}>
      <PageHeader
        title="Users"
        actions={
          known.length === 0 ? (
            <Button
              icon="plus"
              variant="primary"
              onClick={() => {
                setAdding("here");
              }}
            >
              Create a group
            </Button>
          ) : (
            <Menu
              label="Add a group"
              trigger={(props) => (
                <Button icon="plus" variant="primary" {...props}>
                  Add a group
                </Button>
              )}
            >
              <MenuItem
                onSelect={() => {
                  setAdding("here");
                }}
              >
                Create a group here
              </MenuItem>
              <MenuItem
                onSelect={() => {
                  setAdding("provider");
                }}
              >
                Use a group of {known.length === 1 ? known[0]?.name : "a sign-in provider"}
              </MenuItem>
            </Menu>
          )
        }
      >
        {here.data !== undefined && <SearchField label="Search groups" value={search} onChange={setSearch} />}
      </PageHeader>
      <p className={styles.note}>
        A group gives everyone in it access to connections. For each connection the highest level counts: that of a
        group, or what a person has without one. You decide who is in a group that is made here. A group at a sign-in
        provider can also give a role, and the provider says who is in it.
        {!inDemo && (
          <>
            {" "}
            <Link to="/settings#groups">Settings for groups at providers</Link>
          </>
        )}
      </p>
      <ResourceView
        resource={here}
        loading="Loading the groups"
        failed="The groups could not be loaded"
        back={startPage}
      >
        {({ groups }) => {
          const rows: Row[] = [
            ...groups.map(({ id, name, members, access }) => ({
              id,
              provider: null,
              name,
              detail: `Made here, ${countPeople(members)}`,
              role: null,
              access,
            })),
            ...(providers.data?.groups ?? []).map(({ id, provider, group, members, role, access }) => ({
              id,
              provider,
              name: group,
              detail: `${nameOf(provider)}, ${countPeople(members)} at the last sign-in`,
              role,
              access,
            })),
          ];
          const found = rows.filter(({ name, detail, access }) =>
            matches(search, name, detail, ...access.map((given) => given.name)),
          );
          return (
            <>
              {providers.error !== undefined && (
                <p role="alert">The groups at sign-in providers could not be loaded. {providers.error.message}</p>
              )}
              {rows.length === 0 && providers.data === undefined && !inDemo ? (
                providers.error === undefined && <LoadingState>Loading the groups</LoadingState>
              ) : rows.length === 0 ? (
                <EmptyState title="No groups yet">
                  Create a group, add people to it, and choose what they can use. People who join later get the same
                  access.
                </EmptyState>
              ) : found.length === 0 ? (
                <EmptyState title="No group found">No group has these words in its name or its connections.</EmptyState>
              ) : (
                <ListTable
                  label="Groups"
                  edge
                  items={found}
                  keyOf={({ id }) => id}
                  columns={[
                    {
                      header: "Group",
                      cell: (row) => (
                        <RowName icon="users" detail={row.detail}>
                          <Link className={styles.name} to={pageOf(row)}>
                            {row.name}
                          </Link>
                        </RowName>
                      ),
                    },
                    {
                      header: "Gives",
                      long: true,
                      cell: ({ role, access }) =>
                        [
                          ...(role === null ? [] : [roleNames[role]]),
                          ...access.map(({ name, access: level }) => `${accessNames[level]} on ${name}`),
                        ].join(", ") || "Nothing yet",
                    },
                  ]}
                />
              )}
            </>
          );
        }}
      </ResourceView>
      <NameDialog
        open={adding === "here"}
        onClose={() => {
          setAdding(undefined);
        }}
        onMade={here.reload}
      />
      <GroupDialog
        open={adding === "provider"}
        mapping={undefined}
        providers={known}
        connections={connections}
        onClose={() => {
          setAdding(undefined);
        }}
        onSaved={() => {
          setAdding(undefined);
          providers.reload();
        }}
      />
    </div>
  );
}
