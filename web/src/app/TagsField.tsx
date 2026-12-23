import { useId, useRef, useState } from "react";

import { Icon } from "../ui";
import { useFieldError } from "../ui/Form";
import styles from "./TagsField.module.css";
import { useKnownTags } from "./library";

/** The tags of a form that has this field, also one that was typed and not added yet. */
export const tagsOf = (values: FormData): string[] => [...new Set(values.getAll("tags").flatMap((tag) => (typeof tag === "string" ? clean(tag) : [])))].sort();

/** What nobody changed is not sent, because an administrator can have given a tag another name since. */
export function withoutSameTags<Input extends { tags?: readonly string[] }>(input: Input, before: readonly string[] | undefined): Input {
  return input.tags?.join("\n") === before?.join("\n") ? { ...input, tags: undefined } : input;
}

const clean = (text: string) => text.split(",").map((tag) => tag.trim().toLowerCase()).filter((tag) => tag !== "");

/** Any number of tags. The browser suggests those that something has already. */
export function TagsField({ defaultValue }: { defaultValue: readonly string[] }) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [tags, setTags] = useState(defaultValue);
  const [text, setText] = useState("");
  const known = useKnownTags();
  const error = useFieldError("tags");
  const add = (more: string) => {
    setTags((current) => [...new Set([...current, ...clean(more)])]);
    setText("");
  };
  return (
    <div className={styles.field}>
      <label htmlFor={id} className={styles.label}>Tags<span> (optional)</span></label>
      <div className={styles.tags}>
        {tags.map((tag) => (
          <span key={tag} className={styles.tag}>
            {tag}
            <button type="button" aria-label={`Remove the tag ${tag}`} onClick={() => { setTags(tags.filter((other) => other !== tag)); input.current?.focus(); }}>
              <Icon name="close" size={10} />
            </button>
            <input type="hidden" name="tags" value={tag} />
          </span>
        ))}
        <input
          ref={input}
          id={id}
          name="tags"
          type="text"
          autoComplete="off"
          list={`${id}-known`}
          aria-describedby={`${id}-hint`}
          aria-invalid={error !== undefined}
          value={text}
          onChange={({ target: { value }, nativeEvent }) => {
            // A suggestion is complete, and so is what a comma ends.
            const isChosen = (nativeEvent as InputEvent).inputType === "insertReplacementText" || !("inputType" in nativeEvent);
            if (value.includes(",") || (isChosen && known.includes(value))) {
              add(value);
            } else {
              setText(value);
            }
          }}
          onKeyDown={(event) => {
            if (event.key === "Enter" && text.trim() !== "") {
              event.preventDefault(); // It would save the form.
              add(text);
            } else if (event.key === "Backspace" && text === "") {
              setTags(tags.slice(0, -1));
            }
          }}
        />
        <datalist id={`${id}-known`}>{known.filter((tag) => !tags.includes(tag)).map((tag) => <option key={tag} value={tag} />)}</datalist>
      </div>
      <p id={`${id}-hint`} className={styles.hint} data-error={error !== undefined || undefined}>{error ?? "Enter or a comma adds a tag."}</p>
    </div>
  );
}
