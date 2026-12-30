import { useState } from "react";

import { useLatest } from "../app/late";
import { DocumentError, maxDocumentSize, readDocument } from "../theme/document";
import type { Theme } from "../theme/themes";
import { Button, Dialog, Form, type FormErrors, TextArea, textOf, TextField } from "../ui";
import styles from "./Appearance.module.css";

const tooLarge = "This is too large for a theme. One has at most 4 KB.";

/** Reads a theme from a file or a text. It is only shown then: whoever wants it saves it in the editor. */
export function ImportTheme({ onClose, onRead }: { onClose: () => void; onRead: (theme: Theme) => void }) {
  const [text, setText] = useState("");
  const [errors, setErrors] = useState<FormErrors>();
  const reads = useLatest();

  const load = async (file: File | undefined) => {
    const signal = reads.begin();
    if (file === undefined) {
      return;
    }
    // Whatever is wrong with this one, the text of an earlier one must not be taken for it.
    setText("");
    if (file.size > maxDocumentSize) {
      setErrors({ fields: { file: tooLarge } });
      return;
    }
    try {
      const content = await file.text();
      if (!signal.aborted) {
        setText(content);
        setErrors(undefined);
      }
    } catch {
      if (!signal.aborted) {
        setErrors({ fields: { file: "The file could not be read." } });
      }
    }
  };

  return (
    <Dialog open title="Import a theme" onClose={onClose}>
      <Form
        errors={errors}
        validate={(values): Record<string, string> =>
          textOf(values, "document").trim() === "" ? { document: "Choose a file, or paste the text of a theme." } : {}
        }
        onSubmit={() => {
          try {
            onRead(readDocument(text));
          } catch (error) {
            if (!(error instanceof DocumentError)) {
              throw error;
            }
            setErrors({ fields: { document: error.message } });
          }
        }}
      >
        <TextField
          name="file"
          label="File"
          optional
          type="file"
          data-autofocus
          accept=".json,application/json"
          onChange={({ target }) => {
            void load(target.files?.[0]);
          }}
        />
        <TextArea
          name="document"
          label="Theme as JSON"
          code
          rows={9}
          spellCheck={false}
          value={text}
          onChange={({ target }) => {
            setText(target.value);
          }}
          hint="You get a preview before it is saved."
        />
        <div className={styles.actions}>
          <Button type="submit" variant="primary">
            Preview
          </Button>
          <Button onClick={onClose}>Cancel</Button>
        </div>
      </Form>
    </Dialog>
  );
}
