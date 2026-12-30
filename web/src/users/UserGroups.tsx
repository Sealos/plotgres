import { useState } from "react";
import { Link } from "react-router";

import type { AnyGroup, UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { useRowChange } from "../app/useRowChange";
import { pageOf, type PeopleGroup, peopleGroupsPath } from "../groups/groups";
import { Button, ListTable, Select } from "../ui";
import { useProviderName } from "../groups/ofUser";
import styles from "./users.module.css";

/** The groups that a user is in, of both kinds, and a way into those that are made here. */
export function UserGroups({ user, onChanged }: { user: UserAccount; onChanged: () => void }) {
  const own = useResource<{ groups: readonly (AnyGroup & { id: string })[] }>(`/api/users/${user.id}/groups`);
  const all = useResource<{ groups: readonly PeopleGroup[] }>(peopleGroupsPath);
  const providerName = useProviderName();
  const [chosen, setChosen] = useState("");
  const { pending, region, send } = useRowChange(() => {
    own.reload();
    onChanged();
  });
  const groups = own.data?.groups ?? [];
  const others = (own.data === undefined ? [] : (all.data?.groups ?? [])).filter(
    ({ id }) => !groups.some((group) => group.id === id),
  );
  const selected = others.find(({ id }) => id === chosen);
  const error = own.error ?? all.error;

  return (
    <div ref={region} tabIndex={-1} className={styles.access}>
      {error !== undefined && <p role="alert">The groups could not be loaded. {error.message}</p>}
      {groups.length > 0 && (
        <ListTable
          label={`Groups of ${user.name}`}
          items={groups}
          keyOf={({ id }) => id}
          columns={[
            {
              header: "Group",
              cell: (group) => (
                <>
                  <Link to={pageOf(group)}>{group.group}</Link>
                  {group.provider !== null && (
                    <span className={styles.aside}>{providerName(group.provider)} decides who is in it</span>
                  )}
                </>
              ),
            },
            {
              header: "Take out",
              headerHidden: true,
              cell: ({ id, provider, group }) =>
                provider === null && (
                  <Button
                    variant="quiet"
                    pending={pending}
                    aria-label={`Take out of ${group}`}
                    onClick={() => {
                      void send(
                        `${peopleGroupsPath}/${id}/members/${user.id}`,
                        { method: "DELETE" },
                        `${user.name} is not in “${group}” any more.`,
                        `${user.name} is still in the group.`,
                      );
                    }}
                  >
                    Take out
                  </Button>
                ),
            },
          ]}
        />
      )}
      {others.length > 0 && (
        <form
          className={styles.join}
          aria-label={`Put ${user.name} into a group`}
          onSubmit={(event) => {
            event.preventDefault();
            if (selected !== undefined && !pending) {
              void send(
                `${peopleGroupsPath}/${selected.id}/members`,
                { method: "POST", body: { user_ids: [user.id] } },
                `${user.name} is in “${selected.name}” now.`,
                `${user.name} was not added.`,
              );
            }
          }}
        >
          <Select
            name="group"
            label="Add to a group"
            value={selected?.id ?? ""}
            onChange={({ target }) => {
              setChosen(target.value);
            }}
            options={[
              { value: "", label: "Choose a group" },
              ...others.map(({ id, name }) => ({ value: id, label: name })),
            ]}
          />
          <Button type="submit" pending={pending} aria-disabled={selected === undefined}>
            Add
          </Button>
        </form>
      )}
    </div>
  );
}
