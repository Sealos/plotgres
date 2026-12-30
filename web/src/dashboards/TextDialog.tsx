import { useState } from "react";

import type { TextFormat } from "../api/types";
import { FormattedText } from "../richtext/FormattedText";
import { Button, Checkbox, Dialog, Form, requireFields, TextArea, TextField, textOf } from "../ui";
import type { EditedCard } from "./cards";
import styles from "./TextDialog.module.css";

interface TextDialogProps {
  /** The card to change, "new" for a new text, or undefined while the dialog is closed. */
  card: EditedCard | "new" | undefined;
  onClose: () => void;
  onSubmit: (card: EditedCard | "new", title: string, body: string, format: TextFormat) => void;
}

/** The texts of a card: its title and, if it is a text, what it says. */
export function TextDialog({ card, onClose, onSubmit }: TextDialogProps) {
  const [draft, setDraft] = useState<{ card: TextDialogProps["card"]; body: string; formatted: boolean }>();
  const known = card === "new" ? undefined : card;
  const isText = known === undefined || known.kind === "text";
  const { body, formatted } =
    draft !== undefined && draft.card === card
      ? draft
      : { body: known?.body ?? "", formatted: known === undefined || known.format === "markdown" };
  const close = () => {
    setDraft(undefined);
    onClose();
  };
  return (
    <Dialog
      open={card !== undefined}
      title={card === "new" ? "Add text" : isText ? "Edit text" : "Change title"}
      onClose={close}
    >
      <Form
        validate={(values) => (isText ? requireFields(values, { body: "Write a text." }) : {})}
        onSubmit={(values) => {
          if (card !== undefined) {
            onSubmit(
              card,
              textOf(values, "title").trim(),
              textOf(values, "body").replace(/\r\n/g, "\n"),
              formatted ? "markdown" : "plain",
            );
            setDraft(undefined);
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
          <>
            <TextArea
              name="body"
              label="Text"
              rows={6}
              maxLength={10_000}
              value={body}
              onChange={({ target }) => {
                setDraft({ card, body: target.value, formatted });
              }}
              data-autofocus
            />
            <Checkbox
              name="formatted"
              checked={formatted}
              onChange={({ target }) => {
                setDraft({ card, body, formatted: target.checked });
              }}
              label="Format it"
              hint="# Heading, ## smaller, - list, 1. list, **bold**, *italic*, `code`, [name](https://example.com) or [name](/dashboards/…)"
            />
            {formatted && body.trim() !== "" && (
              <section aria-label="Preview" className={styles.preview}>
                <FormattedText text={body} titled />
              </section>
            )}
          </>
        )}
        <div>
          <Button type="submit" variant="primary">
            {card === "new" ? "Add text" : "Apply"}
          </Button>{" "}
          <Button variant="quiet" onClick={close}>
            Cancel
          </Button>
        </div>
      </Form>
    </Dialog>
  );
}
