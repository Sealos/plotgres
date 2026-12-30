import { type ComponentProps, type ReactNode, useId, useState } from "react";

import { IconButton } from "./Button";
import { cx } from "./cx";
import { useFieldError } from "./Form";
import styles from "./Form.module.css";
import { Icon } from "./Icon";

interface FieldTexts {
  name: string;
  label: string;
  hint?: ReactNode;
  /** Says "optional" beside the label. Every other field is required. */
  optional?: boolean;
  /** Overrides the error that the surrounding Form has for this name. */
  error?: string | undefined;
}

type ControlProps<Element extends "input" | "select" | "textarea"> = FieldTexts &
  Omit<ComponentProps<Element>, "id" | "name" | "aria-describedby" | "aria-invalid">;

function useField({ name, hint, error }: Pick<FieldTexts, "name" | "hint" | "error">) {
  const id = useId();
  const formError = useFieldError(name);
  const message = error ?? formError;
  const described = [hint !== undefined && `${id}-hint`, message !== undefined && `${id}-error`]
    .filter(Boolean)
    .join(" ");
  return {
    control: {
      id,
      name,
      "aria-invalid": message !== undefined,
      "aria-describedby": described === "" ? undefined : described,
    },
    notes: (
      <>
        {hint !== undefined && (
          <div id={`${id}-hint`} className={styles.hint}>
            {hint}
          </div>
        )}
        {message !== undefined && (
          <div id={`${id}-error`} className={styles.error}>
            <Icon name="error" size={14} />
            {message}
          </div>
        )}
      </>
    ),
  };
}

function Label({ id, label, optional }: { id: string; label: string; optional: boolean | undefined }) {
  return (
    <label htmlFor={id} className={styles.label}>
      {label}
      {optional === true && <span className={styles.optional}> (optional)</span>}
    </label>
  );
}

/** A field whose control is something else than one of those below. */
export function Field({
  name,
  label,
  hint,
  optional,
  error,
  children,
}: FieldTexts & {
  children: (control: ReturnType<typeof useField>["control"] & { className: string | undefined }) => ReactNode;
}) {
  const { control, notes } = useField({ name, hint, error });
  return (
    <div className={styles.field}>
      <Label id={control.id} label={label} optional={optional} />
      {children({ ...control, className: styles.control })}
      {notes}
    </div>
  );
}

/**
 * `code` uses the monospaced font, for values that must match exactly. The browser offers the
 * `suggestions`, and takes any other text too.
 */
export function TextField({
  name,
  label,
  hint,
  optional,
  error,
  code = false,
  suggestions = [],
  className,
  ...props
}: Omit<ControlProps<"input">, "list"> & { code?: boolean; suggestions?: readonly string[] }) {
  const { control, notes } = useField({ name, hint, error });
  const list = `${control.id}-suggestions`;
  return (
    <div className={cx(styles.field, className)}>
      <Label id={control.id} label={label} optional={optional} />
      <input
        type="text"
        {...props}
        {...control}
        list={suggestions.length > 0 ? list : undefined}
        className={cx(styles.control, code && styles.code)}
      />
      {suggestions.length > 0 && (
        <datalist id={list}>
          {suggestions.map((text) => (
            <option key={text} value={text} />
          ))}
        </datalist>
      )}
      {notes}
    </div>
  );
}

export function PasswordField({
  name,
  label,
  hint,
  optional,
  error,
  className,
  ...props
}: Omit<ControlProps<"input">, "type">) {
  const [visible, setVisible] = useState(false);
  const { control, notes } = useField({ name, hint, error });
  return (
    <div className={cx(styles.field, className)}>
      <Label id={control.id} label={label} optional={optional} />
      <div className={styles.password}>
        <input
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          {...props}
          {...control}
          type={visible ? "text" : "password"}
          className={styles.control}
        />
        <IconButton
          icon={visible ? "eye-off" : "eye"}
          label={visible ? `Hide ${label.toLowerCase()}` : `Show ${label.toLowerCase()}`}
          onClick={() => {
            setVisible(!visible);
          }}
        />
      </div>
      {notes}
    </div>
  );
}

export interface SelectOption {
  value: string;
  label: string;
}

export function Select({
  name,
  label,
  hint,
  optional,
  error,
  options,
  className,
  ...props
}: Omit<ControlProps<"select">, "children"> & { options: readonly SelectOption[] }) {
  const { control, notes } = useField({ name, hint, error });
  return (
    <div className={cx(styles.field, className)}>
      <Label id={control.id} label={label} optional={optional} />
      <div className={styles.select}>
        <select {...props} {...control} className={styles.control}>
          {options.map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
        <Icon name="chevron-down" />
      </div>
      {notes}
    </div>
  );
}

export function TextArea({
  name,
  label,
  hint,
  optional,
  error,
  code = false,
  className,
  ...props
}: ControlProps<"textarea"> & { code?: boolean }) {
  const { control, notes } = useField({ name, hint, error });
  return (
    <div className={cx(styles.field, className)}>
      <Label id={control.id} label={label} optional={optional} />
      <textarea {...props} {...control} className={cx(styles.control, code && styles.code)} />
      {notes}
    </div>
  );
}

export function Checkbox({
  name,
  label,
  hint,
  error,
  className,
  ...props
}: Omit<ControlProps<"input">, "type" | "optional">) {
  const { control, notes } = useField({ name, hint, error });
  return (
    <div className={cx(styles.checkbox, className)}>
      <input {...props} {...control} type="checkbox" />
      <label htmlFor={control.id}>{label}</label>
      {notes}
    </div>
  );
}
