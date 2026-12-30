import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { FolderField } from "../app/FolderField";
import { noteFolder, personalFolder } from "../app/folders";
import { usePageNavigate } from "../app/late";
import { useFolders } from "../app/library";
import { type Chosen, useReloadLibrary } from "../app/moving";
import { useSession } from "../session/session";
import { Button, Checkbox, Form, type FormErrors, FormFields, requireFields, TextField, textOf, useToast } from "../ui";

interface CopyAnswer {
  id: string;
  name: string;
  cards_left_out: number;
  lists_left_out: number;
  /** Servers before 0.5 do not have it. */
  clicks_left_out?: number;
  questions_shared: number;
}

const counted = (count: number, one: string, more: string) =>
  count === 0 ? [] : [count === 1 ? one : more.replace("#", String(count))];

/** What the copy does not have, for the message about it. */
const describeRest = (copy: CopyAnswer) =>
  [
    "",
    ...counted(
      copy.cards_left_out,
      "A card is missing, because you cannot see its question, or it is gone.",
      "# cards are missing, because you cannot see their questions, or they are gone.",
    ),
    ...counted(
      copy.lists_left_out,
      "A list of values is missing, because you may not use where it comes from.",
      "# lists of values are missing, because you may not use where they come from.",
    ),
    ...counted(
      copy.clicks_left_out ?? 0,
      "A click on a card does what every click does to begin with, because the copy cannot lead where it led.",
      "Clicks on # cards do what every click does to begin with, because the copy cannot lead where they led.",
    ),
    ...counted(
      copy.questions_shared,
      "One question is still the same as in the original, because you may not change it.",
      "# questions are still the same as in the original, because you may not change them.",
    ),
  ].join(" ");

/** Saves a dashboard once more. The copy belongs to the person who makes it. */
export function CopyForm({ item, onClose }: { item: Chosen; onClose: () => void }) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const reload = useReloadLibrary();
  const places = useFolders();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [withQuestions, setWithQuestions] = useState(false);
  async function submit(values: FormData) {
    const folder = textOf(values, "folder");
    setPending(true);
    try {
      const copy = await api.request<CopyAnswer>(`/api/dashboards/${item.id}/copy`, {
        method: "POST",
        body: { name: textOf(values, "name").trim(), folder_id: folder, with_questions: withQuestions },
      });
      noteFolder(user.id, folder);
      toast("success", `${copy.name} is a dashboard of its own.${describeRest(copy)}`);
      reload();
      onClose();
      await navigate(`/dashboards/${copy.id}`);
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_name: "name", unknown_folder: "folder", private_question: "questions" }));
      setPending(false);
    }
  }
  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Give the copy a name." })}
      onSubmit={(values) => {
        void submit(values);
      }}
    >
      <p>
        The copy belongs to you. It has the cards, texts, tabs and filters that you can see. Public links, reports and
        embeds stay with the original.
      </p>
      <FormFields saving={pending}>
        {/* A name that is as long as allowed has no room for more. */}
        <TextField
          name="name"
          label="Name"
          autoComplete="off"
          maxLength={200}
          defaultValue={`${item.name.slice(0, 190)} (copy)`}
          data-autofocus
        />
        <FolderField places={places} defaultValue={personalFolder} />
        <Checkbox
          name="questions"
          checked={withQuestions}
          onChange={({ target }) => {
            setWithQuestions(target.checked);
          }}
          label="Copy its questions too"
          hint="Without it, both dashboards show the same questions, so changing one changes it on both. Copied questions have no schedule and no alerts."
        />
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending} disabled={!places.isLoaded}>
          Make a copy
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
