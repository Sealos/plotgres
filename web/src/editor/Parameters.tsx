import { type ReactNode, useId } from "react";

import { type ChoiceSource, type LoadList, sourceFor } from "../sql/choices";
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
import { useDependents } from "./useDependents";

interface ParameterInputsProps {
  parameters: readonly ParameterDeclaration[];
  /** What was entered so far, by name. */
  values: ParameterInput;
  /** Gets every letter. */
  onChange: (values: ParameterInput) => void;
  /** Gets the values once one was chosen, or typed and then left. Those that are only half typed are as they were before. */
  onCount?: ((values: ParameterInput) => void) | undefined;
  /** Changes when the values were put back from outside, also if they look the same. */
  round?: number;
  /** Messages by name, from resolveParameters. */
  problems?: Readonly<Record<string, string>> | undefined;
  /** Notes below the fields, such as the days that a period means, by name. */
  hints?: Readonly<Record<string, ReactNode>> | undefined;
  /** What stands in a field without a value, unless that is simply no value. */
  empty?: string | undefined;
  /** Asks for the lists of the parameters that have one. */
  loadList?: LoadList | undefined;
  /** Enter in a field. The values are already those of the last onChange. */
  onSubmit: (values: ParameterInput) => void;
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
  hint?: ReactNode;
  /** What stands there without a value. */
  empty?: string | undefined;
  /** Whether that is a choice of its own. Otherwise it asks for a value. */
  mayBeEmpty?: boolean;
  multiple?: boolean | undefined;
  /** The list to choose from. */
  source?: ChoiceSource | undefined;
  onChange: (value: string) => void;
}

/** One value in the form that suits its type. */
export function ValueField({
  name,
  label,
  type,
  value,
  fallback = null,
  optional = false,
  error,
  hint,
  empty: usual = "No value",
  mayBeEmpty = true,
  multiple = false,
  source,
  onChange,
}: ValueFieldProps) {
  const empty = mayBeEmpty ? usual : "Choose a value";
  if (multiple || source !== undefined) {
    return (
      <ListField
        {...{ name, label, type, value, multiple, source, fallback, optional, error, hint, empty, onChange }}
      />
    );
  }
  if (type === "period") {
    return <PeriodField {...{ name, label, value, fallback, optional, error, hint, empty, onChange }} />;
  }
  const common = { name, label, optional, error, hint };
  if (type === "boolean") {
    return (
      <Select
        {...common}
        value={value}
        onChange={(event) => {
          onChange(event.target.value);
        }}
        options={[
          { value: "", label: fallback === null ? empty : `Default: ${fallback}` },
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
      label={
        fallback !== null && (type === "date" || type === "timestamp")
          ? `${label} (default ${fallback.replace("T", " ")})`
          : label
      }
      type={type === "timestamp" && !localTime.test(value) ? "text" : inputTypes[type]}
      inputMode={type === "number" ? "decimal" : type === "integer" ? "numeric" : undefined}
      autoComplete="off"
      value={value}
      placeholder={fallback ?? undefined}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}

/** What just happened to a value, before what always stands there. */
const both = (note: string | undefined, hint: ReactNode): ReactNode =>
  note === undefined || hint === undefined ? (
    (note ?? hint)
  ) : (
    <>
      {note} {hint}
    </>
  );

/** One field for the value of each parameter, in a line. Enter submits. */
export function ParameterInputs({
  parameters,
  values,
  onChange,
  onCount,
  round,
  problems,
  hints = {},
  empty,
  loadList,
  onSubmit,
  label = "Parameters",
  actions,
}: ParameterInputsProps) {
  const { notes, counting, change, leave, submit } = useDependents({
    parameters,
    values,
    onChange,
    onCount,
    onSubmit,
    loadList,
    round,
  });
  return (
    <form
      noValidate
      aria-label={label}
      className={styles.inputs}
      data-wrap={actions !== undefined || undefined}
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
      onBlur={({ target }) => {
        if (target instanceof HTMLInputElement) {
          leave();
        }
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
            source={sourceFor(parameter, parameters, counting, loadList)}
            value={Object.hasOwn(values, name) ? (values[name] ?? "") : ""}
            fallback={defaultValue}
            optional={!required && defaultValue === null}
            error={problems !== undefined && Object.hasOwn(problems, name) ? problems[name] : undefined}
            hint={both(
              Object.hasOwn(notes, name) ? notes[name] : undefined,
              Object.hasOwn(hints, name) ? hints[name] : undefined,
            )}
            empty={empty}
            mayBeEmpty={empty === undefined || !required || defaultValue !== null}
            onChange={(value) => {
              change(parameter, value);
            }}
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
  /** Whether it can be required. */
  mayRequire?: boolean;
  onChange: (changed: ParameterDeclaration) => void;
}

/** The label, type, default and necessity of a parameter. The type is not asked if there is only one. */
export function DeclarationFields({
  parameter,
  types,
  maySeveral = true,
  list,
  withoutValue,
  mayRequire = true,
  onChange,
}: DeclarationFieldsProps) {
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
        onChange={(event) => {
          change({ label: event.target.value });
        }}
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
            const keeps =
              defaultValue === null ||
              (several === multiple && problemWith({ type: next, multiple }, defaultValue) === undefined);
            change({
              type: next,
              ...(canHaveList(next) || parameter.choices === undefined ? {} : { choices: undefined }),
              ...(several === multiple ? {} : { multiple: several }),
              defaultValue: keeps ? defaultValue : null,
            });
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
        onChange={(value) => {
          change({ defaultValue: value === "" ? null : value });
        }}
      />
      {canBeSeveral(type) && maySeveral && (
        <Checkbox
          name={`${name}-multiple`}
          label="Several values"
          checked={multiple}
          onChange={(event) => {
            const several = event.target.checked;
            // One value is a list of one, and of a list the first one stays.
            change({
              multiple: several,
              defaultValue:
                defaultValue === null
                  ? null
                  : several
                    ? writeList([defaultValue])
                    : (readList(defaultValue)[0] ?? null),
            });
          }}
        />
      )}
      <Checkbox
        name={`${name}-required`}
        label="Required"
        hint={required ? "Does not run without a value." : withoutValue}
        checked={required}
        disabled={!mayRequire}
        onChange={(event) => {
          change({ required: event.target.checked });
        }}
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
  /** Those that are only in optional parts, see onlyOptionalIn. */
  optional?: ReadonlySet<string>;
  onChange: (changed: ParameterDeclaration) => void;
}

/** Declares the label, type, default and necessity of each parameter. */
export function ParameterPanel({ parameters, list, optional, onChange }: ParameterPanelProps) {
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
              <p>
                A period has two sides: <code>{`column >= {{${name}.start}} AND column < {{${name}.end}}`}</code>
              </p>
            )}
            {parameter.multiple === true && (
              <p>
                Several values are one list: <code>{`column = ANY({{${name}}})`}</code>
              </p>
            )}
            <DeclarationFields
              parameter={parameter}
              list={list?.(parameter)}
              {...(optional?.has(name) === true
                ? { withoutValue: "Without a value, the parts in [[ ]] are left out.", mayRequire: false }
                : { withoutValue: "Without a value it is NULL." })}
              onChange={onChange}
            />
          </section>
        );
      })}
    </div>
  );
}
