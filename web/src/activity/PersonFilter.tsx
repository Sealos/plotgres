import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { Select } from "../ui";
import { withChosen } from "./useFilters";

/** Chooses one of all users. Without the list, only the filter is missing. */
export function PersonFilter({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  return (
    <Select
      name="person"
      label="Person"
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      options={[
        { value: "", label: "Everyone" },
        ...withChosen(
          users.data?.users.map(({ id, name, email }) => ({ value: id, label: `${name} (${email})` })),
          value,
          "Unknown person",
        ),
      ]}
    />
  );
}
