import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { FolderField } from "../app/FolderField";
import { noteFolder } from "../app/folders";
import { useFolders } from "../app/library";
import { ownTimeZone } from "../schedules/words";
import { useSession } from "../session/session";
import {
  Button,
  Dialog,
  Form,
  type FormErrors,
  FormFields,
  requireFields,
  TextArea,
  TextField,
  textOf,
  useToast,
} from "../ui";
import styles from "./events.module.css";
import { eventsPath, type WrittenEvent } from "./types";
import { fromFields, toFields } from "./words";

/** Makes an event, or changes one. */
export function EventDialog({
  event,
  onClose,
  onSaved,
}: {
  event: WrittenEvent | "new" | undefined;
  onClose: () => void;
  onSaved: () => void;
}) {
  return (
    <Dialog open={event !== undefined} title={event === "new" ? "New event" : "Change the event"} onClose={onClose}>
      {event !== undefined && (
        <EventForm event={event === "new" ? undefined : event} onClose={onClose} onSaved={onSaved} />
      )}
    </Dialog>
  );
}

function EventForm({
  event,
  onClose,
  onSaved,
}: {
  event: WrittenEvent | undefined;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { api, user } = useSession();
  const toast = useToast();
  const places = useFolders();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const fields = toFields(event ?? {});

  async function save(values: FormData) {
    setPending(true);
    try {
      const name = textOf(values, "name").trim();
      const folder = textOf(values, "folder");
      await api.request(event === undefined ? eventsPath : `${eventsPath}/${event.id}`, {
        method: event === undefined ? "POST" : "PUT",
        body: {
          name,
          description: textOf(values, "description").trim(),
          ...fromFields(textOf(values, "day"), textOf(values, "time"), event),
          folder_id: folder,
        },
      });
      if (event === undefined) {
        noteFolder(user.id, folder);
      }
      toast("success", `${name} was saved.`);
      onSaved();
      onClose();
    } catch (error) {
      setErrors(
        toFormErrors(error, {
          invalid_name: "name",
          invalid_description: "description",
          invalid_time: "day",
          unknown_folder: "folder",
          not_owner: "folder",
        }),
      );
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) =>
        requireFields(values, { name: "Say what happened, for example Release 2.0.", day: "Say when it happened." })
      }
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <FormFields saving={pending}>
        <TextField name="name" label="Name" autoComplete="off" defaultValue={event?.name ?? ""} data-autofocus />
        <div className={styles.when}>
          <TextField name="day" type="date" label="Day" defaultValue={fields.day} />
          <TextField
            name="time"
            type="time"
            label="Time"
            optional
            defaultValue={fields.time}
            hint={`Your time, ${ownTimeZone()}. Without it, the event is for the whole day.`}
          />
        </div>
        <TextArea name="description" label="Description" optional rows={2} defaultValue={event?.description ?? ""} />
        <FolderField
          places={places}
          defaultValue={event?.folder_id}
          hint="Everyone sees an event in a team folder. Charts show it if their question or dashboard is in the same folder, or in one inside. Those in the first folder are on every chart."
        />
      </FormFields>
      {event?.outside === true && (
        <p>
          <strong>People without an account can see this event</strong>, through a public link or another site. They see
          your change too. In another folder, they see it only where charts still show it, and moving it back does not
          show it again.
        </p>
      )}
      {event?.by_program === true && (
        <p>
          {event.author.name} sent this. If the program sends it again, that replaces what you write here. In another
          folder, it does not change it any more.
        </p>
      )}
      <div>
        <Button type="submit" variant="primary" pending={pending} disabled={!places.isLoaded}>
          Save
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
