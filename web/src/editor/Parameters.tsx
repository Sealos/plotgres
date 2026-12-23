import { type ReactNode, useId } from "react";

import {
  labelOf,
  type ParameterDeclaration,
  type ParameterInput,
  type ParameterType,
  problemWithValue,
} from "../sql/parameters";
import { Checkbox, Select, TextField } from "../ui";
import styles from "./Parameters.module.css";
import { PeriodField } from "./PeriodField";

interface ParameterInputsProps {
  parameters: readonly ParameterDeclaration[];
  /** What was entered so far, by name. */
  values: ParameterInput;
  /** Also gets the name of the parameter that changed. */
  onChange: (values: ParameterInput, name: string) => void;
  /** Messages by name, from resolveParameters. */
  problems?: Readonly<Record<string, string>> | undefined;
  /** Notes below the fields, such as the days that a period means, by name. */
  hints?: Readonly<Record<string, string>> | undefined;
  /** Enter in a field. */
  onSubmit: () => void;
  /** What the fields are, for people who cannot see them. */
  label?: string;
  /** Buttons after the fields, one of which submits. The fields then take several lines on a phone. */
  actions?: ReactNode;
}

const inputTypes: Record<Exclude<ParameterType, "boolean" | "period">, string> = {
  text: "text",
  // Not "number", which rounds and changes with the mouse wheel.
  integer: "text",
  number: "text",
  date: "date",
  timestamp: "datetime-local",
  uuid: "text",
};

/** What a date and time field can hold. Others, such as one with an offset from a link, need a text field to be seen. */
const localTime = /^(\d{4}-\d\d-\d\d[T ]\d\d:\d\d(:\d\d(\.\d{1,3})?)?)?$/;

interface ValueFieldProps {
  name: string;
  label: string;
  type: ParameterType;
  value: string;
  /** Used if the field is empty. */
  fallback?: string | null;
  optional?: boolean;
  error?: string | undefined;
  /** Such as the days that a period means. */
  hint?: string | undefined;
  onChange: (value: string) => void;
}

/** One value in the form that suits its type. */
export function ValueField({ name, label, type, value, fallback = null, optional = false, error, hint, onChange }: ValueFieldProps) {
  if (type === "period") {
    return <PeriodField {...{ name, label, value, fallback, optional, error, hint, onChange }} />;
  }
  const common = { name, label, optional, error };
  if (type === "boolean") {
    return (
      <Select
        {...common}
        value={value}
        onChange={(event) => { onChange(event.target.value); }}
        options={[
          { value: "", label: fallback === null ? "No value" : `Default: ${fallback}` },
          { value: "true", label: "True" },
          { value: "false", label: "False" },
        ]}
      />
    );
  }
  return (
    <TextField
      {...common}
      // Date fields cannot show a placeholder.
      label={fallback !== null && (type === "date" || type === "timestamp") ? `${label} (default ${fallback.replace("T", " ")})` : label}
      type={type === "timestamp" && !localTime.test(value) ? "text" : inputTypes[type]}
      inputMode={type === "number" ? "decimal" : type === "integer" ? "numeric" : undefined}
      autoComplete="off"
      value={value}
      placeholder={fallback ?? undefined}
      onChange={(event) => { onChange(event.target.value); }}
    />
  );
}

/** One field for the value of each parameter, in a line. Enter submits. */
export function ParameterInputs({ parameters, values, onChange, problems, hints = {}, onSubmit, label = "Parameters", actions }: ParameterInputsProps) {
  return (
    <form
      noValidate
      aria-label={label}
      className={styles.inputs}
      data-wrap={actions !== undefined || undefined}
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
    >
      {parameters.map((parameter) => {
        const { name, type, defaultValue, required } = parameter;
        return (
          <ValueField
            // Another type of field starts anew.
            key={`${name} ${type}`}
            name={name}
            label={labelOf(parameter)}
            type={type}
            value={Object.hasOwn(values, name) ? (values[name] ?? "") : ""}
            fallback={defaultValue}
            optional={!required && defaultValue === null}
            error={problems !== undefined && Object.hasOwn(problems, name) ? problems[name] : undefined}
            hint={Object.hasOwn(hints, name) ? hints[name] : undefined}
            onChange={(value) => { onChange({ ...values, [name]: value }, name); }}
          />
        );
      })}
      {/* Browsers submit on Enter only if there is a button, or a single field. */}
      {actions === undefined ? <button type="submit" hidden /> : <div className={styles.actions}>{actions}</div>}
    </form>
  );
}

interface DeclarationFieldsProps {
  parameter: ParameterDeclaration;
  /** Those that fit where the parameter is used. All of them if it is absent. */
  types?: readonly ParameterType[] | undefined;
  /** What happens without a value. */
  withoutValue: string;
  onChange: (changed: ParameterDeclaration) => void;
}

/** The label, type, default and necessity of a parameter. The type is not asked if there is only one. */
export function DeclarationFields({ parameter, types, withoutValue, onChange }: DeclarationFieldsProps) {
  const { name, label, type, defaultValue, required } = parameter;
  const change = (changes: Partial<ParameterDeclaration>) => {
    onChange({ ...parameter, ...changes });
  };
  return (
    <>
      <TextField
        name={`${name}-label`}
        label="Label"
        optional
        autoComplete="off"
        placeholder={name}
        value={label}
        onChange={(event) => { change({ label: event.target.value }); }}
      />
      {types?.length !== 1 && (
        <Select
          name={`${name}-type`}
          label="Type"
          options={types === undefined ? typeOptions : typeOptions.filter(({ value }) => types.includes(value))}
          value={type}
          onChange={(event) => {
            const next = event.target.value as ParameterType;
            // A default that another type cannot read would stop every run.
            const keeps = defaultValue === null || problemWithValue(next, defaultValue) === undefined;
            change({ type: next, defaultValue: keeps ? defaultValue : null });
          }}
        />
      )}
      <ValueField
        key={type}
        name={`${name}-default`}
        label="Default"
        optional
        type={type}
        value={defaultValue ?? ""}
        error={problemWithValue(type, defaultValue ?? "")}
        onChange={(value) => { change({ defaultValue: value === "" ? null : value }); }}
      />
      <Checkbox
        name={`${name}-required`}
        label="Required"
        hint={required ? "Does not run without a value." : withoutValue}
        checked={required}
        onChange={(event) => { change({ required: event.target.checked }); }}
      />
    </>
  );
}

export const typeOptions: readonly { value: ParameterType; label: string }[] = [
  { value: "text", label: "Text" },
  { value: "integer", label: "Whole number" },
  { value: "number", label: "Number" },
  { value: "boolean", label: "True or false" },
  { value: "period", label: "Period" },
  { value: "date", label: "Date" },
  { value: "timestamp", label: "Date and time" },
  { value: "uuid", label: "UUID" },
];

interface ParameterPanelProps {
  /** From declarationsFor, so that there is one for each parameter in the SQL. */
  parameters: readonly ParameterDeclaration[];
  onChange: (changed: ParameterDeclaration) => void;
}

/** Declares the label, type, default and necessity of each parameter. */
export function ParameterPanel({ parameters, onChange }: ParameterPanelProps) {
  const id = useId();
  if (parameters.length === 0) {
    return (
      <p>
        Write <code>{"{{name}}"}</code> in the query where a value goes, without quotes. It then appears here.
      </p>
    );
  }
  return (
    <div className={styles.panel}>
      {parameters.map((parameter, index) => {
        const { name } = parameter;
        return (
          <section key={name} aria-labelledby={`${id}-${String(index)}`} className={styles.declaration}>
            <h3 id={`${id}-${String(index)}`}>
              <code>{`{{${name}}}`}</code>
            </h3>
            {parameter.type === "period" && (
              <p>A period has two sides: <code>{`column >= {{${name}.start}} AND column < {{${name}.end}}`}</code></p>
            )}
            <DeclarationFields parameter={parameter} withoutValue="Without a value it is NULL." onChange={onChange} />
          </section>
        );
      })}
    </div>
  );
}
