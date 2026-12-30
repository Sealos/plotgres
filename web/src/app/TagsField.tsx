import { useId, useRef, useState } from "react";

import { Icon } from "../ui";
import { useFieldError } from "../ui/Form";
import styles from "./TagsField.module.css";
import { useKnownTags } from "./pages";

/** The tags of a form that has this field, also one that was typed and not added yet. */
export const tagsOf = (values: FormData): string[] =>
  [...new Set(values.getAll("tags").flatMap((tag) => (typeof tag === "string" ? clean(tag) : [])))].sort();

/**
 * What nobody changed is not sent, because an administrator can have given a tag another name since. `before` is for
 * a draft that does not know from which tags it began.
 */
export function withoutSameTags<Input extends { tags?: readonly string[]; known_tags?: readonly string[] }>(
  input: Input,
  before: readonly string[] | undefined,
): Input {
  return input.tags?.join("\n") === (input.known_tags ?? before)?.join("\n")
    ? { ...input, tags: undefined, known_tags: undefined }
    : input;
}

/** For the end of a message: which tags the server left out, because nothing has them under this name any more. */
export function noteLostTags(sent: readonly string[] | undefined, saved: readonly string[]): string {
  const lost = (sent ?? []).filter((tag) => !saved.includes(tag));
  return lost.length === 0
    ? ""
    : ` Without ${lost.length === 1 ? "a tag that was" : "tags that were"} renamed or removed in the meantime: ${lost.join(", ")}.`;
}

const clean = (text: string) =>
  text
    .split(",")
    .map((tag) => tag.trim().toLowerCase())
    .filter((tag) => tag !== "");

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
  const remove = (gone: string | undefined) => {
    if (gone !== undefined) {
      setTags(tags.filter((tag) => tag !== gone));
      // A dialog asks before it loses this, and the form takes back an error about the tags.
      input.current?.dispatchEvent(new Event("input", { bubbles: true }));
    }
  };
  return (
    <div className={styles.field}>
      <label htmlFor={id} className={styles.label}>
        Tags<span> (optional)</span>
      </label>
      <div className={styles.tags}>
        {tags.map((tag) => (
          <span key={tag} className={styles.tag}>
            {tag}
            <button
              type="button"
              aria-label={`Remove the tag ${tag}`}
              onClick={() => {
                remove(tag);
                input.current?.focus();
              }}
            >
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
            const isChosen =
              (nativeEvent as InputEvent).inputType === "insertReplacementText" || !("inputType" in nativeEvent);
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
              remove(tags.at(-1));
            }
          }}
        />
        <datalist id={`${id}-known`}>
          {known
            .filter((tag) => !tags.includes(tag))
            .map((tag) => (
              <option key={tag} value={tag} />
            ))}
        </datalist>
      </div>
      <p id={`${id}-hint`} className={styles.hint} data-error={error !== undefined || undefined}>
        {error ?? "Enter or a comma adds a tag."}
      </p>
    </div>
  );
}
