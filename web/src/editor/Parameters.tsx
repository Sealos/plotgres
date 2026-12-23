import { type ReactNode, useEffect, useId, useRef, useState } from "react";

import { type ChoiceSource, dependentsOf, type LoadList, sourceFor, stillOffered } from "../sql/choices";
import {
  canBeSeveral,
  canHaveList,
  labelOf,
  type ParameterDeclaration,
  type ParameterInput,
  type ParameterType,
  problemWith,
} from "../sql/parameters";
import { readList, writeList } from "../sql/several";
import { Checkbox, Select, TextField } from "../ui";
import { ListField } from "./ListField";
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
  /** Asks for the lists of the parameters that have one. */
  loadList?: LoadList | undefined;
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
  multiple?: boolean | undefined;
  /** The list to choose from. */
  source?: ChoiceSource | undefined;
  onChange: (value: string) => void;
}

/** One value in the form that suits its type. */
export function ValueField({ name, label, type, value, fallback = null, optional = false, error, hint, multiple = false, source, onChange }: ValueFieldProps) {
  if (multiple || source !== undefined) {
    return <ListField {...{ name, label, type, value, multiple, source, fallback, optional, error, hint, onChange }} />;
  }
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

/**
 * Changes a value, and then takes away what the lists that depend on it do not offer any more: a
 * city of another country would find nothing. A note below the field says so.
 */
function useDependents(parameters: readonly ParameterDeclaration[], values: ParameterInput, onChange: ParameterInputsProps["onChange"], loadList: LoadList | undefined) {
  const [notes, setNotes] = useState<Readonly<Record<string, string>>>({});
  const latest = useRef({ parameters, values, onChange, loadList });
  useEffect(() => { latest.current = { parameters, values, onChange, loadList }; });
  const checks = useRef(new Map<string, AbortController>());
  useEffect(() => {
    const running = checks.current;
    return () => { running.forEach((check) => { check.abort(); }); };
  }, []);

  const change = (name: string, value: string) => {
    const next = { ...latest.current.values, [name]: value };
    latest.current.values = next;
    checks.current.get(name)?.abort();
    setNotes((before) => Object.fromEntries(Object.entries(before).filter(([other]) => other !== name)));
    latest.current.onChange(next, name);
    for (const dependent of dependentsOf(name, parameters, next)) {
      const source = sourceFor(dependent, parameters, next, loadList);
      const text = next[dependent.name] ?? "";
      if (source === undefined) {
        continue;
      }
      checks.current.get(dependent.name)?.abort();
      const controller = new AbortController();
      checks.current.set(dependent.name, controller);
      stillOffered(source, text, dependent.multiple === true, controller.signal).then(({ kept, gone }) => {
        if (controller.signal.aborted || gone.length === 0) {
          return;
        }
        change(dependent.name, dependent.multiple === true ? writeList(kept) : "");
        const names = gone.slice(0, 3).join(", ") + (gone.length > 3 ? ` and ${String(gone.length - 3)} more` : "");
        // Without a value, the answer can be about much more than before.
        const left = kept.length > 0 ? "" : dependent.defaultValue === null ? " It has no value now." : " It has its default now.";
        setNotes((before) => ({ ...before, [dependent.name]: `Taken away, because the list does not have it any more: ${names}.${left}` }));
      }, () => {
        // Then the values stay, and the answer shows what they find.
      });
    }
  };
  return { notes, change };
}

/** One field for the value of each parameter, in a line. Enter submits. */
export function ParameterInputs({ parameters, values, onChange, problems, hints = {}, loadList, onSubmit, label = "Parameters", actions }: ParameterInputsProps) {
  const { notes, change } = useDependents(parameters, values, onChange, loadList);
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
        const { name, type, multiple, defaultValue, required } = parameter;
        return (
          <ValueField
            // Another type of field starts anew.
            key={`${name} ${type} ${String(multiple)}`}
            name={name}
            label={labelOf(parameter)}
            type={type}
            multiple={multiple}
            source={sourceFor(parameter, parameters, values, loadList)}
            value={Object.hasOwn(values, name) ? (values[name] ?? "") : ""}
            fallback={defaultValue}
            optional={!required && defaultValue === null}
            error={problems !== undefined && Object.hasOwn(problems, name) ? problems[name] : undefined}
            hint={(Object.hasOwn(notes, name) ? notes[name] : undefined) ?? (Object.hasOwn(hints, name) ? hints[name] : undefined)}
            onChange={(value) => { change(name, value); }}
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
  /** Whether it fits where the parameter is used if it has several values. */
  maySeveral?: boolean;
  /** The settings of the list to choose from. */
  list?: ReactNode;
  /** What happens without a value. */
  withoutValue: string;
  onChange: (changed: ParameterDeclaration) => void;
}

/** The label, type, default and necessity of a parameter. The type is not asked if there is only one. */
export function DeclarationFields({ parameter, types, maySeveral = true, list, withoutValue, onChange }: DeclarationFieldsProps) {
  const { name, label, type, multiple = false, defaultValue, required } = parameter;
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
            const several = multiple && canBeSeveral(next);
            const keeps = defaultValue === null || (several === multiple && problemWith({ type: next, multiple }, defaultValue) === undefined);
            change({ type: next, ...(canHaveList(next) || parameter.choices === undefined ? {} : { choices: undefined }), ...(several === multiple ? {} : { multiple: several }), defaultValue: keeps ? defaultValue : null });
          }}
        />
      )}
      <ValueField
        key={`${type} ${String(multiple)}`}
        multiple={multiple}
        name={`${name}-default`}
        label="Default"
        optional
        type={type}
        value={defaultValue ?? ""}
        error={problemWith(parameter, defaultValue ?? "")}
        onChange={(value) => { change({ defaultValue: value === "" ? null : value }); }}
      />
      {canBeSeveral(type) && maySeveral && (
        <Checkbox
          name={`${name}-multiple`}
          label="Several values"
          checked={multiple}
          onChange={(event) => {
            const several = event.target.checked;
            // One value is a list of one, and of a list the first one stays.
            change({ multiple: several, defaultValue: defaultValue === null ? null : several ? writeList([defaultValue]) : (readList(defaultValue)[0] ?? null) });
          }}
        />
      )}
      <Checkbox
        name={`${name}-required`}
        label="Required"
        hint={required ? "Does not run without a value." : withoutValue}
        checked={required}
        onChange={(event) => { change({ required: event.target.checked }); }}
      />
      {canHaveList(type) && list}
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
  /** The settings of the list of a parameter. */
  list?: (parameter: ParameterDeclaration) => ReactNode;
  onChange: (changed: ParameterDeclaration) => void;
}

/** Declares the label, type, default and necessity of each parameter. */
export function ParameterPanel({ parameters, list, onChange }: ParameterPanelProps) {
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
            {parameter.multiple === true && (
              <p>Several values are one list: <code>{`column = ANY({{${name}}})`}</code></p>
            )}
            <DeclarationFields parameter={parameter} list={list?.(parameter)} withoutValue="Without a value it is NULL." onChange={onChange} />
          </section>
        );
      })}
    </div>
  );
}
