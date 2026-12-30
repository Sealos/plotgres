import { Link } from "react-router";

import { RowName } from "../app/RowName";
import { roleNames } from "../shell/navigation";
import { Badge, type ListColumn, ListTable } from "../ui";
import type { GroupPerson } from "./groups";

/** Who is in a group. `last` is what can be done with each of them, if anything. */
export function PeopleTable({ people, last }: { people: readonly GroupPerson[]; last?: ListColumn<GroupPerson> }) {
  return (
    <ListTable
      label="People in this group"
      items={people}
      keyOf={({ id }) => id}
      columns={[
        {
          header: "Person",
          cell: ({ id, name, email, active }) => (
            <RowName icon="user" detail={email}>
              <Link to={`/users/${id}/access`}>{name}</Link>
              {!active && (
                <>
                  {" "}
                  <Badge tone="warning">Deactivated</Badge>
                </>
              )}
            </RowName>
          ),
        },
        { header: "Role", cell: ({ role }) => roleNames[role], wideOnly: true },
        ...(last === undefined ? [] : [last]),
      ]}
    />
  );
}

/** What the role of somebody makes of what the group gives. */
export function RoleNote({ people }: { people: readonly GroupPerson[] }) {
  const notes = [
    people.some(({ role }) => role === "viewer") ? "Viewers never get more than View." : "",
    people.some(({ role }) => role === "administrator") ? "Administrators can do everything without the group." : "",
  ].filter((note) => note !== "");
  return notes.length === 0 ? null : <p>{notes.join(" ")}</p>;
}
