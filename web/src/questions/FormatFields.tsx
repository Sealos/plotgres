import { useMemo } from "react";

import { createFormat, type DateStyle, type FormatSpec, type NumberStyle } from "../charts/format";
import { Select, TextField } from "../ui";
import styles from "./ChartPane.module.css";
import { withOptional } from "./optional";

/** The examples are written as the browser would. */
function formatChoices() {
  const number = (numbers: NumberStyle, text: string) => createFormat({ numbers }).number(text);
  const date = (dates: DateStyle) => createFormat({ dates }).date("2026-01-31", false);
  const numbers: readonly { value: NumberStyle; label: string }[] = [
    { value: "auto", label: "Automatic" },
    { value: "plain", label: `Digits only: ${number("plain", "1234567")}` },
    { value: "compact", label: `Short: ${number("compact", "1234567")}` },
    { value: "percent", label: `Percent: 0.5 is ${number("percent", "0.5")}` },
  ];
  const dates: readonly { value: DateStyle; label: string }[] = [
    { value: "auto", label: `Automatic: ${date("auto")}` },
    ...(["iso", "short", "long", "month", "year"] as const).map((value) => ({ value, label: date(value) })),
  ];
  return { numbers, dates };
}

const usualLabels = { numbers: "Numbers", decimals: "Decimals", prefix: "Before", suffix: "After" };

interface FormatFieldsProps {
  /** The start of the names of the fields. */
  name: string;
  format: FormatSpec;
  /** For numbers, if a form has these fields twice. */
  labels?: typeof usualLabels;
  hasNumbers: boolean;
  hasDates: boolean;
  /** What dates look like without a style, if that is not a date of a chart. */
  automaticDates?: string;
  onChange: (format: FormatSpec) => void;
}

/** How numbers and dates are written, in a chart or in a column of a table. */
export function FormatFields({
  name,
  format,
  labels = usualLabels,
  hasNumbers,
  hasDates,
  automaticDates,
  onChange,
}: FormatFieldsProps) {
  const choices = useMemo(() => formatChoices(), []);
  const change = (changes: Partial<FormatSpec>) => {
    onChange({ ...format, ...changes });
  };
  return (
    <>
      {hasNumbers && (
        <>
          <Select
            name={`${name}-numbers`}
            label={labels.numbers}
            value={format.numbers ?? "auto"}
            options={choices.numbers}
            onChange={(event) => {
              change({ numbers: event.target.value as NumberStyle });
            }}
          />
          <NumberField
            name={`${name}-decimals`}
            label={labels.decimals}
            placeholder="Automatic"
            min={0}
            max={10}
            step={1}
            value={format.decimals}
            onChange={(decimals) => {
              onChange(
                withOptional(
                  format,
                  "decimals",
                  decimals === undefined ? undefined : Math.min(Math.max(Math.round(decimals), 0), 10),
                ),
              );
            }}
          />
          <div className={styles.pair}>
            <TextField
              name={`${name}-prefix`}
              label={labels.prefix}
              autoComplete="off"
              maxLength={20}
              placeholder="€"
              value={format.prefix ?? ""}
              onChange={(event) => {
                change({ prefix: event.target.value });
              }}
            />
            <TextField
              name={`${name}-suffix`}
              label={labels.suffix}
              autoComplete="off"
              maxLength={20}
              placeholder=" kg"
              value={format.suffix ?? ""}
              onChange={(event) => {
                change({ suffix: event.target.value });
              }}
            />
          </div>
        </>
      )}
      {hasDates && (
        <Select
          name={`${name}-dates`}
          label="Dates"
          value={format.dates ?? "auto"}
          options={
            automaticDates === undefined
              ? choices.dates
              : choices.dates.map((choice) => (choice.value === "auto" ? { ...choice, label: automaticDates } : choice))
          }
          onChange={(event) => {
            change({ dates: event.target.value as DateStyle });
          }}
        />
      )}
    </>
  );
}

type NumberFieldProps = Omit<Parameters<typeof TextField>[0], "value" | "onChange" | "type"> & {
  value: number | undefined;
  /** Called with undefined when the field is empty. */
  onChange: (value: number | undefined) => void;
};

export function NumberField({ value, onChange, ...props }: NumberFieldProps) {
  return (
    <TextField
      step="any"
      placeholder="Auto"
      {...props}
      type="number"
      value={value ?? ""}
      onChange={(event) => {
        const number = event.target.valueAsNumber;
        onChange(Number.isFinite(number) ? number : undefined);
      }}
    />
  );
}
