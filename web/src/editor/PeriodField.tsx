import { type ReactNode, useId, useRef, useState } from "react";

import {
  describePeriod,
  isDate,
  type Period,
  type PeriodUnit,
  periodUnits,
  readPeriod,
  usualPeriods,
  writePeriod,
} from "../sql/periods";
import { Button, Checkbox, cx, Icon, Select, TextField } from "../ui";
import { Field } from "../ui/fields";
import styles from "./PeriodField.module.css";

interface PeriodFieldProps {
  name: string;
  label: string;
  value: string;
  /** Used if the field is empty. */
  fallback?: string | null;
  optional?: boolean;
  error?: string | undefined;
  /** Such as the days that it means. */
  hint?: ReactNode;
  /** What stands there without a value. */
  empty?: string | undefined;
  onChange: (value: string) => void;
}

/** A period: one of the usual ones, any number of the last days or months, or from one day to another. */
export function PeriodField({
  name,
  label,
  value,
  fallback = null,
  optional = false,
  error,
  hint,
  empty = "No value",
  onChange,
}: PeriodFieldProps) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const popover = useRef<HTMLDivElement>(null);
  const text = value !== "" ? describePeriod(value) : fallback !== null ? describePeriod(fallback) : empty;
  return (
    <Field name={name} label={label} optional={optional} error={error} hint={hint}>
      {({ className, "aria-invalid": isInvalid, ...control }) => (
        <>
          <button
            {...control}
            type="button"
            // The label alone would hide the value from screen readers.
            aria-label={`${label}: ${text}`}
            data-invalid={isInvalid}
            data-empty={value === "" || undefined}
            popoverTarget={id}
            aria-haspopup="dialog"
            aria-expanded={open}
            className={cx(className, styles.value)}
            style={{ anchorName: `--period-${id}` }}
          >
            <span>{text}</span>
            <Icon name="chevron-down" />
          </button>
          <div
            ref={popover}
            id={id}
            popover="auto"
            role="dialog"
            aria-label={label}
            className={styles.popover}
            style={{ positionAnchor: `--period-${id}` }}
            onToggle={(event) => {
              setOpen(event.newState === "open");
            }}
          >
            {/* It starts anew each time. */}
            {open && (
              <Choices
                value={value === "" ? (fallback ?? "") : value}
                clear={
                  value === ""
                    ? undefined
                    : fallback === null
                      ? "Clear the value"
                      : `Default: ${describePeriod(fallback)}`
                }
                onChoose={(next) => {
                  popover.current?.togglePopover(false);
                  onChange(next);
                }}
              />
            )}
          </div>
        </>
      )}
    </Field>
  );
}

const unitOptions = periodUnits.map((unit) => ({ value: unit, label: `${unit}s` }));

function Choices({
  value,
  clear,
  onChoose,
}: {
  value: string;
  clear: string | undefined;
  onChoose: (value: string) => void;
}) {
  const chosen = readPeriod(value);
  const [recent, setRecent] = useState<Extract<Period, { kind: "recent" }>>(
    chosen?.kind === "recent" ? chosen : { kind: "recent", count: 14, unit: "day", current: false },
  );
  const [count, setCount] = useState(String(recent.count));
  const [range, setRange] = useState(chosen?.kind === "range" ? chosen : { kind: "range" as const, from: "", to: "" });
  const [problems, setProblems] = useState<{ count?: string; range?: string }>({});

  const useRecent = () => {
    if (/^[1-9]\d{0,3}$/.test(count.trim())) {
      onChoose(writePeriod({ ...recent, count: Number(count) }));
    } else {
      setProblems({ count: "From 1 to 9999." });
    }
  };
  const useRange = () => {
    const { from, to } = range;
    if (from === "" && to === "") {
      setProblems({ range: "Enter at least one day." });
    } else if ([from, to].some((day) => day !== "" && !isDate(day))) {
      setProblems({ range: "Enter a date such as 2026-01-31." });
    } else if (from !== "" && to !== "" && from > to) {
      setProblems({ range: "The last day is before the first." });
    } else {
      onChoose(writePeriod(range));
    }
  };
  /** Enter would otherwise submit the form around it. */
  const onEnter = (use: () => void) => (event: React.KeyboardEvent) => {
    if (event.key === "Enter" && event.target instanceof HTMLInputElement) {
      event.preventDefault();
      use();
    }
  };

  return (
    <>
      <div className={styles.usual} role="group" aria-label="Usual periods">
        {usualPeriods.map((period, index) => (
          <button
            key={period}
            type="button"
            autoFocus={usualPeriods.includes(value) ? period === value : index === 0}
            aria-pressed={period === value}
            onClick={() => {
              onChoose(period);
            }}
          >
            {describePeriod(period)}
          </button>
        ))}
      </div>
      <div
        className={styles.own}
        role="group"
        aria-label="The last days, weeks or months"
        onKeyDown={onEnter(useRecent)}
      >
        <div className={styles.line}>
          <TextField
            name="period-count"
            label="Last"
            inputMode="numeric"
            autoComplete="off"
            className={styles.count}
            value={count}
            error={problems.count}
            onChange={(event) => {
              setCount(event.target.value);
              setProblems({});
            }}
          />
          <Select
            name="period-unit"
            label="Unit"
            options={unitOptions}
            value={recent.unit}
            onChange={(event) => {
              setRecent({ ...recent, unit: event.target.value as PeriodUnit });
            }}
          />
          <Button onClick={useRecent}>Use</Button>
        </div>
        <Checkbox
          name="period-current"
          label={recent.unit === "day" ? "Include today" : `Include this ${recent.unit}`}
          checked={recent.current}
          onChange={(event) => {
            setRecent({ ...recent, current: event.target.checked });
          }}
        />
      </div>
      <div className={styles.own} role="group" aria-label="From one day to another" onKeyDown={onEnter(useRange)}>
        <div className={styles.line}>
          <TextField
            name="period-from"
            type="date"
            label="From"
            value={range.from}
            error={problems.range}
            onChange={(event) => {
              setRange({ ...range, from: event.target.value });
              setProblems({});
            }}
          />
          <TextField
            name="period-to"
            type="date"
            label="To, with that day"
            value={range.to}
            onChange={(event) => {
              setRange({ ...range, to: event.target.value });
              setProblems({});
            }}
          />
          <Button onClick={useRange}>Use</Button>
        </div>
      </div>
      {clear !== undefined && (
        <div className={styles.own}>
          <Button
            variant="quiet"
            onClick={() => {
              onChoose("");
            }}
          >
            {clear}
          </Button>
        </div>
      )}
    </>
  );
}
