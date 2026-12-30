import { useState } from "react";

import { describeError } from "../api/failures";
import type { ScheduleState, UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { useLatest } from "../app/late";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { Button, Form, type FormErrors, FormFields, Select, textOf, useToast } from "../ui";

/** Gives a schedule, with whatever it is about, to someone else. */
export function OwnerForm({
  schedule: { id, title, owner },
  onClose,
  onDone,
}: {
  schedule: Pick<ScheduleState, "id" | "title" | "owner">;
  onClose: () => void;
  onDone: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const requests = useLatest();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function give(values: FormData) {
    const signal = requests.begin();
    setPending(true);
    try {
      await api.request(`/api/schedules/${id}/owner`, { method: "PUT", body: { owner_id: textOf(values, "owner") } });
      toast("success", `The schedule of ${title} has a new owner.`);
      if (!signal.aborted) {
        onDone();
      }
    } catch (error) {
      setErrors({ form: describeError(error) });
    }
    setPending(false);
  }

  return (
    <ResourceView resource={users} loading="Loading the users" failed="The users could not be loaded">
      {({ users: everyone }) => (
        <Form
          pending={pending}
          errors={errors}
          onSubmit={(values) => {
            void give(values);
          }}
        >
          <p>{`${title} then runs with the access of the new owner. If they cannot use the connection, it fails.`}</p>
          <FormFields saving={pending}>
            <Select
              name="owner"
              label="New owner"
              data-autofocus
              options={everyone
                .filter(({ id: other, active }) => active && other !== owner.id)
                .map(({ id: value, name, email }) => ({ value, label: `${name} (${email})` }))}
            />
          </FormFields>
          <div>
            <Button type="submit" variant="primary" pending={pending}>
              Give the schedule
            </Button>{" "}
            <Button variant="quiet" onClick={onClose}>
              Cancel
            </Button>
          </div>
        </Form>
      )}
    </ResourceView>
  );
}
