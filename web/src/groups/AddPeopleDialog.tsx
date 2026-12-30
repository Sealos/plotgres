import { useState } from "react";

import { describeError } from "../api/failures";
import type { UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { useLatest } from "../app/late";
import { ResourceView } from "../app/ResourceView";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { useSession } from "../session/session";
import { roleNames } from "../shell/navigation";
import { Button, Checkbox, Dialog, Form, type FormErrors, useToast } from "../ui";
import { countPeople, type GroupPerson, type PeopleGroup, peopleGroupsPath } from "./groups";
import styles from "./groups.module.css";

interface AddPeopleDialogProps {
  open: boolean;
  group: PeopleGroup;
  /** Who is in it already. */
  people: readonly GroupPerson[];
  onClose: () => void;
  onAdded: () => void;
}

export function AddPeopleDialog({ open, ...props }: AddPeopleDialogProps) {
  return (
    <Dialog open={open} title={`Add people to “${props.group.name}”`} onClose={props.onClose}>
      <Choice {...props} />
    </Dialog>
  );
}

function Choice({ group, people, onClose, onAdded }: Omit<AddPeopleDialogProps, "open">) {
  const { api } = useSession();
  const toast = useToast();
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const [search, setSearch] = useState("");
  const [chosen, setChosen] = useState<readonly string[]>([]);
  const attempt = useLatest();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function add() {
    if (chosen.length === 0) {
      setErrors({ form: "Choose at least one person." });
      return;
    }
    const signal = attempt.begin();
    setPending(true);
    try {
      await api.request(`${peopleGroupsPath}/${group.id}/members`, { method: "POST", body: { user_ids: chosen } });
      toast(
        "success",
        `${countPeople(chosen.length)} ${chosen.length === 1 ? "was" : "were"} added to “${group.name}”.`,
      );
      onAdded();
    } catch (error) {
      if (signal.aborted) {
        toast("error", `Nobody was added to “${group.name}”. ${describeError(error)}`);
      }
      setErrors({ form: describeError(error) });
      setPending(false);
    }
  }

  return (
    <ResourceView resource={users} loading="Loading the users" failed="The users could not be loaded">
      {({ users: all }) => {
        const candidates = all.filter(({ id, active }) => active && !people.some((person) => person.id === id));
        const found = candidates.filter(({ name, email }) => matches(search, name, email));
        return candidates.length === 0 ? (
          <p>Everyone is already in this group.</p>
        ) : (
          <Form
            pending={pending}
            errors={errors}
            onSubmit={() => {
              void add();
            }}
          >
            <SearchField label="Search people" value={search} onChange={setSearch} autoFocus />
            <fieldset className={styles.people} inert={pending}>
              <legend className="visually-hidden">People</legend>
              {found.map(({ id, name, email, role }) => (
                <Checkbox
                  key={id}
                  name={`person-${id}`}
                  label={name}
                  hint={`${email}, ${roleNames[role].toLowerCase()}`}
                  checked={chosen.includes(id)}
                  onChange={({ target }) => {
                    setChosen(target.checked ? [...chosen, id] : chosen.filter((other) => other !== id));
                  }}
                />
              ))}
              {found.length === 0 && <p>No name or email matches.</p>}
            </fieldset>
            <div>
              {/* Those that the search hides count too. */}
              <Button type="submit" variant="primary" pending={pending}>
                {chosen.length === 0 ? "Add people" : `Add ${countPeople(chosen.length)}`}
              </Button>{" "}
              <Button variant="quiet" onClick={onClose}>
                Cancel
              </Button>
            </div>
          </Form>
        );
      }}
    </ResourceView>
  );
}
