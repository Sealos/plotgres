import { useState } from "react";

import { fromElsewhere } from "../address";
import { Button, Checkbox, Form } from "../ui";
import styles from "./secondFactor.module.css";

/** The only time that they are shown: the server has just their hashes. */
export function RecoveryCodes({ codes, onDone }: { codes: readonly string[]; onDone: () => void }) {
  const [copied, setCopied] = useState<"yes" | "no">();
  const text = codes.join("\n");

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied("yes");
    } catch {
      setCopied("no"); // Without TLS, browsers do not allow it.
    }
  }

  return (
    <Form
      validate={(values): Record<string, string> =>
        values.has("stored") ? {} : { stored: "Store them first. They are not shown again." }
      }
      onSubmit={onDone}
    >
      <p>
        If you lose your phone, each of these codes signs you in once, together with your password. Keep them where you
        keep passwords, and not only on that phone.
      </p>
      <ul className={styles.codes} aria-label="Recovery codes">
        {codes.map((code) => (
          <li key={code}>
            <code>{code}</code>
          </li>
        ))}
      </ul>
      <div className={styles.actions}>
        <Button
          icon="copy"
          onClick={() => {
            void copy();
          }}
        >
          Copy the codes
        </Button>
        <a
          href={`data:text/plain;charset=utf-8,${encodeURIComponent(`Recovery codes for ${fromElsewhere().replace(/^https?:\/\//, "")}\n\n${text}\n`)}`}
          download="plotgres-recovery-codes.txt"
        >
          Save as a file
        </a>
      </div>
      <p role="status">
        {copied === "yes"
          ? "The codes were copied."
          : copied === "no"
            ? "The browser did not copy them. Select them and copy them yourself."
            : ""}
      </p>
      <Checkbox name="stored" label="I have stored the codes" />
      <div>
        <Button type="submit" variant="primary">
          Continue
        </Button>
      </div>
    </Form>
  );
}
