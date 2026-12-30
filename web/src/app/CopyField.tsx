import { useRef } from "react";

import { copyText } from "../results/clipboard";
import { Button, TextArea, TextField, useToast } from "../ui";

interface CopyFieldProps {
  name: string;
  label: string;
  value: string;
  hint?: string;
  /** Of the button. */
  copy: string;
  /** Said once it is copied. */
  copied: string;
  /** Lines, for code. */
  rows?: number;
  /** Whether lines that are too long go on in the next one. */
  wrap?: boolean;
  primary?: boolean;
}

/** A text to take elsewhere, with a button that copies it. */
export function CopyField({
  name,
  label,
  value,
  hint,
  copy,
  copied,
  rows,
  wrap = false,
  primary = false,
}: CopyFieldProps) {
  const toast = useToast();
  const line = useRef<HTMLInputElement>(null);
  const lines = useRef<HTMLTextAreaElement>(null);
  const run = async () => {
    try {
      await copyText(value);
      toast("success", copied);
    } catch {
      (line.current ?? lines.current)?.select();
      toast("error", "The browser refused to copy. The text is selected, so copy it with the keyboard.");
    }
  };
  const common = {
    name,
    label,
    value,
    code: true,
    readOnly: true,
    spellCheck: false,
    ...(hint === undefined ? {} : { hint }),
  };
  return (
    <>
      {rows === undefined ? (
        <TextField
          ref={line}
          {...common}
          onFocus={(event) => {
            event.target.select();
          }}
        />
      ) : (
        <TextArea ref={lines} {...common} rows={rows} wrap={wrap ? "soft" : "off"} />
      )}
      <div>
        <Button
          icon="copy"
          variant={primary ? "primary" : "secondary"}
          data-autofocus={primary || undefined}
          onClick={() => {
            void run();
          }}
        >
          {copy}
        </Button>
      </div>
    </>
  );
}
