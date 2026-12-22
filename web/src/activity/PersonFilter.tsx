import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { Select } from "../ui";

/** Chooses one of all users. Without the list, only the filter is missing. */
export function PersonFilter({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  return (
    <Select
      name="person"
      label="Person"
      value={value}
      onChange={(event) => { onChange(event.target.value); }}
      options={[
        { value: "", label: "Everyone" },
        // Until the names are there, what is chosen must not look like something else.
        ...(users.data?.users.map(({ id, name, email }) => ({ value: id, label: `${name} (${email})` })) ?? (value === "" ? [] : [{ value, label: "One person" }])),
      ]}
    />
  );
}
