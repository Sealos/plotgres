import { createContext, type ReactNode, use, useEffect, useLayoutEffect, useRef, useState } from "react";

import { cx } from "./cx";
import styles from "./Form.module.css";
import { Icon } from "./Icon";

export interface FormErrors {
  /** A problem with the request as a whole. */
  form?: string;
  /** Problems by the name of the field. */
  fields?: Readonly<Record<string, string>>;
}

const noErrors: Readonly<Record<string, string>> = {};
const FieldErrors = createContext(noErrors);

export function useFieldError(name: string): string | undefined {
  return use(FieldErrors)[name];
}

interface FormProps {
  /** Receives the values, and the button that was pressed as an extra value. */
  onSubmit: (values: FormData) => void;
  /** Returns problems by field name. If there are any, onSubmit is not called. */
  validate?: (values: FormData) => Record<string, string>;
  /** The server's answer. Pass a new object for each attempt. */
  errors?: FormErrors | undefined;
  /** Ignores further submits. */
  pending?: boolean;
  className?: string | undefined;
  children: ReactNode;
}

/**
 * Shows errors at their fields, moves the focus to the first one after a failed
 * attempt, and clears each error once its field is edited.
 */
export function Form({ onSubmit, validate, errors, pending = false, className, children }: FormProps) {
  const form = useRef<HTMLFormElement>(null);
  const [answer, setAnswer] = useState(errors);
  const [fieldErrors, setFieldErrors] = useState(errors?.fields ?? noErrors);
  const [formError, setFormError] = useState(errors?.form);
  const [failures, setFailures] = useState(0);

  if (answer !== errors) {
    setAnswer(errors);
    setFieldErrors(errors?.fields ?? noErrors);
    setFormError(errors?.form);
    if (errors !== undefined) {
      setFailures(failures + 1);
    }
  }

  useEffect(() => {
    if (failures === 0) {
      return;
    }
    const invalid = form.current?.querySelector<HTMLElement>('[aria-invalid="true"]');
    // A closed section cannot receive the focus.
    invalid?.closest("details")?.setAttribute("open", "");
    invalid?.focus();
  }, [failures]);

  return (
    <form
      ref={form}
      noValidate
      className={cx(styles.form, className)}
      onInput={(event) => {
        const { name } = event.target as HTMLInputElement;
        if (name in fieldErrors) {
          setFieldErrors(Object.fromEntries(Object.entries(fieldErrors).filter(([key]) => key !== name)));
        }
      }}
      onSubmit={(event) => {
        event.preventDefault();
        if (pending) {
          return;
        }
        const values = new FormData(event.currentTarget, event.nativeEvent.submitter);
        const problems = validate?.(values) ?? {};
        setFieldErrors(problems);
        setFormError(undefined);
        if (Object.keys(problems).length > 0) {
          setFailures(failures + 1);
        } else {
          onSubmit(values);
        }
      }}
    >
      <div role="alert" className={styles.alert}>
        {formError !== undefined && (
          <div className={styles.formError}>
            <Icon name="error" />
            <p>{formError}</p>
          </div>
        )}
      </div>
      <FieldErrors value={fieldErrors}>{children}</FieldErrors>
    </form>
  );
}

/**
 * The fields of a form that is left once it is saved. They cannot be edited while that runs,
 * because what is typed then would be lost. The focus waits on the button.
 */
export function FormFields({ saving, children }: { saving: boolean; children: ReactNode }) {
  const fields = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (saving && fields.current?.contains(document.activeElement) === true) {
      fields.current.closest("form")?.querySelector<HTMLElement>("button[type=submit]")?.focus();
    }
  }, [saving]);
  return <div ref={fields} inert={saving} style={{ display: "contents" }}>{children}</div>;
}

/** The text of a field, or an empty string if it is missing. */
export function textOf(values: FormData, name: string): string {
  const value = values.get(name);
  return typeof value === "string" ? value : "";
}

/** Reports each named field that is empty, with the given message. */
export function requireFields(values: FormData, messages: Record<string, string>): Record<string, string> {
  return Object.fromEntries(
    Object.entries(messages).filter(([name]) => textOf(values, name).trim() === ""),
  );
}
