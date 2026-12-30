import { type ClipboardEvent, type KeyboardEvent, useId, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { ListField } from "../editor/ListField";
import { PeriodField } from "../editor/PeriodField";
import type { TypeCategory } from "../sql/catalog";
import type { ChoiceSource } from "../sql/choices";
import type { ParameterType } from "../sql/parameters";
import { readList, writeList } from "../sql/several";
import { Checkbox, IconButton, Select, TextField } from "../ui";
import type { OperatorOption } from "./choices";
import styles from "./Operands.module.css";
import { keyName } from "./words";

interface OperandsProps {
  /** Such as "status". */
  name: string;
  category: TypeCategory;
  /** A day is not enough, because a range contains moments. */
  exactTime?: boolean;
  /** All values that there can be, to choose from. None if anything can be typed. */
  values: readonly string[];
  /** Whether a period is asked for, such as the last 7 days. */
  isPeriod?: boolean;
  /** The values that the column has, to choose from. */
  source?: ChoiceSource | undefined;
  count: OperatorOption["operands"];
  operands: readonly string[];
  onChange: (operands: readonly string[]) => void;
}

const examples: Partial<Record<TypeCategory, string>> = { interval: "3 days", network: "10.0.0.0/8", time: "08:30" };

const hasTime = (value: string) => /[T ]\d/.test(value);
/** What a field for a date and a time can show. The server also accepts a time zone and shorter fractions of a second. */
const isLocalTime = (value: string) => /^\d{4}-\d\d-\d\d[T ]\d\d:\d\d(:\d\d(\.\d{1,3})?)?$/.test(value);

/** The same for a field for a time. */
const isClockTime = (value: string) => /^([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,3})?)?$/.test(value);

/** The day it is for the person, and not in UTC. */
function today(): string {
  const now = new Date();
  return [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((part) => String(part).padStart(2, "0")).join("-");
}

interface ValueProps extends Pick<OperandsProps, "category" | "values"> {
  /** Whether a date and a time are asked, while there is no value that says so. */
  asksTime?: boolean;
  label: string;
  value: string;
  onChange: (value: string) => void;
}

/** One value in the form that suits the type of the column. */
function Value({ label, category, asksTime = false, values, value, onChange }: ValueProps) {
  if (category === "boolean" || values.length > 0) {
    const options =
      category === "boolean"
        ? [
            { value: "true", label: "True" },
            { value: "false", label: "False" },
          ]
        : // Nothing chosen is the empty text too. "Is any of" can ask for that one.
          values.filter((each) => each !== "").map((each) => ({ value: each, label: each }));
    // What the type does not have any more stays visible, so that it can be replaced.
    const known = value === "" || options.some((option) => option.value === value);
    return (
      <Select
        name="value"
        label={label}
        value={value}
        options={[
          ...(value === "" ? [{ value: "", label: "Choose" }] : []),
          ...(known ? [] : [{ value, label: value }]),
          ...options,
        ]}
        onChange={(event) => {
          onChange(event.target.value);
        }}
        data-autofocus
      />
    );
  }
  const withTime = category === "timestamp" && (value === "" ? asksTime : hasTime(value));
  // Any other value stays readable as a text.
  const timeType = value === "" || isLocalTime(value) ? "datetime-local" : "text";
  return (
    <TextField
      name="value"
      label={label}
      type={
        category === "date" || (category === "timestamp" && !withTime)
          ? "date"
          : withTime
            ? timeType
            : category === "time" && (value === "" || isClockTime(value))
              ? "time"
              : "text"
      }
      inputMode={category === "number" ? "decimal" : undefined}
      autoComplete="off"
      placeholder={examples[category]}
      value={withTime && timeType === "datetime-local" ? value.replace(" ", "T") : value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      data-autofocus
    />
  );
}

/** What can be typed for a column whose values can also be chosen. */
const listTypes: Partial<Record<TypeCategory, ParameterType>> = { number: "number", uuid: "uuid" };

/** Nothing at all is not a value: an empty field waits for one. */
const present = (values: readonly string[]) => (values.every((value) => value === "") ? [] : values);

/** The values that a filter compares with. */
export function Operands(props: OperandsProps) {
  const { category, exactTime = false, values, count, operands, onChange } = props;
  const [first = "", second = ""] = operands;
  // An empty value does not say what is asked for, so it is remembered.
  const [wantsTime, setWantsTime] = useState(() => operands.some(hasTime));
  const withTime = wantsTime || operands.some(hasTime);
  if (count === "none") {
    return null;
  }
  if (props.isPeriod === true) {
    return (
      <PeriodField
        name="period"
        label="Period"
        value={first}
        onChange={(value) => {
          onChange(present([value]));
        }}
      />
    );
  }
  if (props.source !== undefined && (count === "many" || count === "one")) {
    const multiple = count === "many";
    return (
      <ListField
        name="value"
        label={multiple ? "Values" : "Value"}
        type={listTypes[category] ?? "text"}
        multiple={multiple}
        source={props.source}
        value={multiple ? writeList(operands) : first}
        onChange={(value) => {
          onChange(multiple ? readList(value) : present([value]));
        }}
      />
    );
  }
  if (count === "many") {
    return values.length > 0 ? <Choices {...props} /> : <Several {...props} />;
  }
  const clock = category === "timestamp" && !exactTime && (
    <Checkbox
      name="with-time"
      label="With the time of day"
      checked={withTime}
      onChange={(event) => {
        const { checked } = event.target;
        setWantsTime(checked);
        const all = count === "two" ? [first, second] : [first];
        onChange(
          present(
            all.map((value) => (checked ? `${value === "" ? today() : value.slice(0, 10)}T00:00` : value.slice(0, 10))),
          ),
        );
      }}
    />
  );
  if (count === "two") {
    return (
      <>
        <div className={styles.pair}>
          <Value
            label="From"
            category={category}
            asksTime={withTime}
            values={values}
            value={first}
            onChange={(value) => {
              onChange(present([value, second]));
            }}
          />
          <Value
            label="To"
            category={category}
            asksTime={withTime}
            values={values}
            value={second}
            onChange={(value) => {
              onChange(present([first, value]));
            }}
          />
        </div>
        {clock}
      </>
    );
  }
  return (
    <>
      <Value
        label="Value"
        category={category}
        asksTime={exactTime || withTime}
        values={values}
        value={first}
        onChange={(value) => {
          onChange(present([value]));
        }}
      />
      {clock}
    </>
  );
}

function Choices({ name, values, operands, onChange }: OperandsProps) {
  const gone = operands.filter((value) => !values.includes(value));
  return (
    <fieldset className={styles.choices} aria-label={`Values of ${name}`}>
      {[...gone, ...values].map((value, index) => (
        <Checkbox
          key={value}
          name={`value-${String(index)}`}
          label={keyName(value)}
          checked={operands.includes(value)}
          onChange={(event) => {
            const { checked } = event.target;
            onChange([...gone, ...values].filter((each) => (each === value ? checked : operands.includes(each))));
          }}
          data-autofocus={index === 0 || undefined}
        />
      ))}
    </fieldset>
  );
}

/** A list of values. Enter adds what was typed, and so does leaving the field. */
function Several({ name, category, operands, onChange }: OperandsProps) {
  const id = useId();
  const [typed, setTyped] = useState("");
  const field = useRef<HTMLInputElement>(null);
  const add = (texts: readonly string[]) => {
    const added = [...new Set(texts.map((text) => text.trim()))].filter(
      (text) => text !== "" && !operands.includes(text),
    );
    if (added.length > 0) {
      onChange([...operands, ...added]);
    }
    setTyped("");
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === "Enter" && !event.ctrlKey && !event.metaKey) {
      event.preventDefault();
      add([typed]);
    } else if ((event.ctrlKey || event.metaKey) && (event.key === "Enter" || event.key === "s")) {
      // At once, because the keys run or save what is on the screen.
      flushSync(() => {
        add([typed]);
      });
    } else if (event.key === "Backspace" && typed === "" && operands.length > 0) {
      onChange(operands.slice(0, -1));
    }
  };
  const onPaste = (event: ClipboardEvent) => {
    // A column of a spreadsheet. A comma can be part of a text.
    const lines = event.clipboardData.getData("text").split(category === "number" ? /[\s,;]+/ : /[\n\t]+/);
    if (lines.length > 1) {
      event.preventDefault();
      add(lines);
    }
  };
  return (
    <div className={styles.several}>
      {operands.length > 0 && (
        <ul aria-label={`Values of ${name}`}>
          {operands.map((value) => (
            <li key={value}>
              <span title={value}>{value}</span>
              <IconButton
                icon="close"
                label={`Remove ${value}`}
                onClick={() => {
                  onChange(operands.filter((other) => other !== value));
                  field.current?.focus();
                }}
              />
            </li>
          ))}
        </ul>
      )}
      <label htmlFor={id}>Values</label>
      <input
        ref={field}
        id={id}
        type={category === "date" ? "date" : "text"}
        autoComplete="off"
        placeholder={operands.length === 0 ? "Type one and press Enter" : "Another one"}
        aria-describedby={`${id}-hint`}
        value={typed}
        onChange={(event) => {
          setTyped(event.target.value);
        }}
        onKeyDown={onKeyDown}
        onPaste={onPaste}
        onBlur={() => {
          add([typed]);
        }}
        data-autofocus
      />
      <small id={`${id}-hint`}>Enter adds a value. You can paste a list with one in each line.</small>
    </div>
  );
}
