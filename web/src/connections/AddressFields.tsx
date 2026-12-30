import { type ReactNode, type SyntheticEvent, useState } from "react";

import { TextField } from "../ui";
import { type DatabaseAddress, looksLikeAddress, readAddress } from "./address";
import styles from "./ConnectionForm.module.css";

interface AddressFieldsProps {
  /** Whether there is a field for the address. Without it, one can still be pasted into any of the others. */
  offered: boolean;
  onRead: (address: DatabaseAddress) => void;
  /** The fields that an address fills in. */
  children: ReactNode;
}

/**
 * Takes a whole address and hands its parts on. It can have a password, so what is pasted or dropped is never shown, wherever
 * it lands, and what is typed goes away once it is read.
 */
export function AddressFields({ offered, onRead, children }: AddressFieldsProps) {
  const [text, setText] = useState("");
  const [answer, setAnswer] = useState<{ tone: "success" | "danger"; text: string }>();

  function take(given: string) {
    setText("");
    const address = readAddress(given);
    if ("problem" in address) {
      setAnswer({ tone: "danger", text: address.problem });
    } else {
      setAnswer({ tone: "success", text: ["The fields below are filled in.", ...address.notes].join(" ") });
      onRead(address);
    }
  }
  const takeFrom = (event: SyntheticEvent, data: DataTransfer) => {
    const given = data.getData("text");
    const { name, type } = event.target as Partial<HTMLInputElement>;
    // The field for the address shows nothing that is pasted, and that for the password hides what is in it.
    if (name === "address" || (name !== "password" && type !== "password" && looksLikeAddress(given))) {
      event.preventDefault();
      take(given);
    }
  };

  return (
    <div
      className={styles.fields}
      onPasteCapture={(event) => {
        takeFrom(event, event.clipboardData);
      }}
      onDropCapture={(event) => {
        takeFrom(event, event.dataTransfer);
      }}
      onBlurCapture={({ target }) => {
        // It was typed, or inserted by a keyboard, into one of the other fields.
        if (
          target instanceof HTMLInputElement &&
          target.name !== "address" &&
          target.name !== "password" &&
          looksLikeAddress(target.value)
        ) {
          const given = target.value;
          target.value = "";
          take(given);
        }
      }}
    >
      <div>
        {offered && (
          <TextField
            name="address"
            label="Address"
            optional
            code
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="postgres://user:password@host:5432/database"
            hint="If you have one, paste it here. It fills in the fields below."
            value={text}
            onChange={({ target }) => {
              // Some keyboards insert what was copied as if it was typed.
              if (target.value.length > text.length + 1) {
                take(target.value);
              } else {
                setText(target.value);
              }
            }}
            onBlur={() => {
              if (text.trim() !== "") {
                take(text);
              }
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && text.trim() !== "") {
                event.preventDefault();
                take(text);
              }
            }}
          />
        )}
        <div role="status">
          {answer !== undefined && (
            <p className={styles.read} data-tone={answer.tone}>
              {answer.text}
            </p>
          )}
        </div>
      </div>
      {children}
    </div>
  );
}
