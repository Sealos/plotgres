import { Button, Dialog, Form, requireFields, TextArea, TextField, textOf } from "../ui";
import type { EditedCard } from "./cards";

interface TextDialogProps {
  /** The card to change, "new" for a new text, or undefined while the dialog is closed. */
  card: EditedCard | "new" | undefined;
  onClose: () => void;
  onSubmit: (card: EditedCard | "new", title: string, body: string) => void;
}

/** The texts of a card: its title and, if it is a text, what it says. */
export function TextDialog({ card, onClose, onSubmit }: TextDialogProps) {
  const known = card === "new" ? undefined : card;
  const isText = known === undefined || known.kind === "text";
  return (
    <Dialog
      open={card !== undefined}
      title={card === "new" ? "Add text" : isText ? "Edit text" : "Change title"}
      onClose={onClose}
    >
      <Form
        validate={(values) => (isText ? requireFields(values, { body: "Write a text." }) : {})}
        onSubmit={(values) => {
          if (card !== undefined) {
            onSubmit(card, textOf(values, "title").trim(), textOf(values, "body").replace(/\r\n/g, "\n"));
          }
        }}
      >
        <TextField
          name="title"
          label="Title"
          optional
          maxLength={200}
          autoComplete="off"
          defaultValue={known?.title}
          placeholder={known?.question?.name}
          {...(isText ? {} : { hint: "Without one, the card has the name of its question.", "data-autofocus": true })}
        />
        {isText && (
          <TextArea name="body" label="Text" rows={6} maxLength={10_000} defaultValue={known?.body} data-autofocus />
        )}
        <div>
          <Button type="submit" variant="primary">{card === "new" ? "Add text" : "Apply"}</Button>{" "}
          <Button variant="quiet" onClick={onClose}>Cancel</Button>
        </div>
      </Form>
    </Dialog>
  );
}
