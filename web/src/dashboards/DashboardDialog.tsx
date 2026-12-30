import { useState } from "react";

import { toFormErrors } from "../api/failures";
import type { Dashboard } from "../api/types";
import { FolderField } from "../app/FolderField";
import { noteFolder } from "../app/folders";
import { useLatest, usePageNavigate } from "../app/late";
import { useFolders } from "../app/library";
import { TagsField, tagsOf } from "../app/TagsField";
import { useSession } from "../session/session";
import {
  Button,
  Checkbox,
  Dialog,
  Form,
  type FormErrors,
  FormFields,
  requireFields,
  Select,
  TextArea,
  TextField,
  textOf,
  useToast,
} from "../ui";

export interface DashboardDetails {
  name: string;
  description: string;
  refresh_seconds: number | null;
  /** Absent in a draft from before there were events. */
  hide_events?: boolean;
  /** Absent in a draft from before there were tags. */
  tags?: readonly string[];
  /** The saved ones from which this person began. */
  knownTags?: readonly string[] | undefined;
  /** Only for a new dashboard. */
  folder_id?: string;
}

/** Creates an empty dashboard and opens it for editing. */
export function DashboardDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const toast = useToast();
  const creation = useLatest();
  return (
    <DashboardDetailsDialog
      open={open}
      title="New dashboard"
      confirmLabel="Create dashboard"
      asksForFolder
      details={{ name: "", description: "", refresh_seconds: null, tags: [] }}
      onClose={() => {
        creation.stop();
        onClose();
      }}
      onSubmit={async (details) => {
        const signal = creation.begin();
        const { id, name } = await api.request<Dashboard>("/api/dashboards", {
          method: "POST",
          body: { ...details, cards: [] },
        });
        if (details.folder_id !== undefined) {
          noteFolder(user.id, details.folder_id);
        }
        if (signal.aborted) {
          // The dialog was closed meanwhile, so the person does something else now.
          toast("success", `${name} was created.`);
          return;
        }
        onClose();
        await navigate(`/dashboards/${id}/edit`);
      }}
    />
  );
}

interface DetailsDialogProps {
  open: boolean;
  title: string;
  confirmLabel: string;
  asksForFolder?: boolean;
  details: DashboardDetails;
  onClose: () => void;
  /** Can reject with the answer of the server, which the form then shows. */
  onSubmit: (details: DashboardDetails) => Promise<void> | void;
}

export function DashboardDetailsDialog({ open, title, onClose, ...props }: DetailsDialogProps) {
  return (
    <Dialog open={open} title={title} onClose={onClose}>
      <DetailsForm {...props} onClose={onClose} />
    </Dialog>
  );
}

const intervals: readonly { seconds: number; label: string }[] = [
  { seconds: 10, label: "Every 10 seconds" },
  { seconds: 30, label: "Every 30 seconds" },
  { seconds: 60, label: "Every minute" },
  { seconds: 300, label: "Every 5 minutes" },
  { seconds: 900, label: "Every 15 minutes" },
  { seconds: 3600, label: "Every hour" },
];

function DetailsForm({
  details,
  confirmLabel,
  asksForFolder = false,
  onSubmit,
  onClose,
}: Omit<DetailsDialogProps, "open" | "title">) {
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const places = useFolders();
  const { refresh_seconds: current } = details;
  const options =
    intervals.some(({ seconds }) => seconds === current) || current === null
      ? intervals
      : [...intervals, { seconds: current, label: `Every ${String(current)} seconds` }];

  async function submit(values: FormData) {
    const refresh = Number(textOf(values, "refresh"));
    setPending(true);
    try {
      await onSubmit({
        name: textOf(values, "name").trim(),
        description: textOf(values, "description").trim(),
        refresh_seconds: refresh === 0 ? null : refresh,
        ...(asksForFolder ? {} : { hide_events: !values.has("events") }),
        tags: tagsOf(values),
        ...(asksForFolder ? { folder_id: textOf(values, "folder") } : {}),
      });
    } catch (error) {
      setErrors(
        toFormErrors(error, {
          invalid_name: "name",
          invalid_description: "description",
          invalid_refresh_seconds: "refresh",
          unknown_folder: "folder",
          invalid_tags: "tags",
        }),
      );
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Give the dashboard a name, for example Sales." })}
      onSubmit={(values) => {
        void submit(values);
      }}
    >
      <FormFields saving={pending}>
        <TextField name="name" label="Name" autoComplete="off" defaultValue={details.name} data-autofocus />
        <TextArea name="description" label="Description" optional rows={2} defaultValue={details.description} />
        {asksForFolder && <FolderField places={places} />}
        <TagsField defaultValue={details.tags ?? []} />
        <Select
          name="refresh"
          label="Refresh automatically"
          defaultValue={String(current ?? 0)}
          options={[
            { value: "0", label: "Never" },
            ...options.map(({ seconds, label }) => ({ value: String(seconds), label })),
          ]}
          hint="Only while someone has it open. Each refresh runs every query again, except those of scheduled questions."
        />
        {!asksForFolder && (
          <Checkbox
            name="events"
            label="Event markers"
            hint="Lines on time charts that show what happened when."
            defaultChecked={details.hide_events !== true}
          />
        )}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending} disabled={asksForFolder && !places.isLoaded}>
          {confirmLabel}
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
