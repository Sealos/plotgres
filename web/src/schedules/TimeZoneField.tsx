import { type ReactNode, useMemo, useRef } from "react";

import { Picker, type PickerGroup, type PickerOption } from "../builder/Picker";
import periodStyles from "../editor/PeriodField.module.css";
import { cx, Icon } from "../ui";
import { Field } from "../ui/fields";
import { ownTimeZone } from "./words";

/** Cities that people look for by a newer name than the one that browsers list. */
const newerNames: Readonly<Record<string, string>> = {
  "America/Godthab": "Nuuk",
  "Asia/Calcutta": "Kolkata",
  "Asia/Katmandu": "Kathmandu",
  "Asia/Rangoon": "Yangon",
  "Asia/Saigon": "Ho Chi Minh City",
  "Europe/Kiev": "Kyiv",
};

const described = new Map<string, PickerOption>();

/** A time zone with its usual name and how far it is from UTC now, by which it can be found too. */
function optionOf(zone: string): PickerOption {
  const known = described.get(zone);
  if (known !== undefined) {
    return known;
  }
  const part = (style: "longGeneric" | "shortOffset") => {
    try {
      return (
        new Intl.DateTimeFormat("en", { timeZone: zone, timeZoneName: style })
          .formatToParts()
          .find(({ type }) => type === "timeZoneName")?.value ?? ""
      );
    } catch {
      return ""; // PostgreSQL knows some that a browser does not.
    }
  };
  const description = [zone === "UTC" ? "" : part("longGeneric"), newerNames[zone] ?? ""]
    .filter((text) => text !== "")
    .join(", ");
  const option = {
    key: zone,
    label: labelOf(zone),
    detail: part("shortOffset").replace("GMT", "UTC"),
    ...(description !== "" && { description }),
  };
  described.set(zone, option);
  return option;
}

const labelOf = (zone: string) => zone.replaceAll("_", " ");

/** The own one and UTC first, then all that the browser knows, and the chosen one in any case. */
function groupsFor(chosen: string): readonly PickerGroup[] {
  const first = [...new Set([ownTimeZone(), "UTC"])];
  const others = [...new Set([...Intl.supportedValuesOf("timeZone"), ...(chosen === "" ? [] : [chosen])])]
    .filter((zone) => !first.includes(zone))
    .sort();
  return [
    { label: "Often used", options: first.map(optionOf) },
    { label: "All", options: others.map(optionOf) },
  ];
}

/** A time zone, found by its city, its region, its usual name or its distance from UTC. */
export function TimeZoneField({
  value,
  hint,
  onChange,
}: {
  value: string;
  hint?: ReactNode;
  onChange: (zone: string) => void;
}) {
  const field = useRef<HTMLInputElement>(null);
  const groups = useMemo(() => groupsFor(value), [value]);
  return (
    <Field name="timeZone" label="Time zone" hint={hint}>
      {({ className, "aria-invalid": isInvalid, name, ...control }) => (
        <>
          <input ref={field} type="hidden" name={name} value={value} />
          {/* What is searched is no change of the form. */}
          <span
            style={{ display: "contents" }}
            onInput={(event) => {
              event.stopPropagation();
            }}
          >
            <Picker
              label="Search time zones"
              groups={groups}
              empty="Loading the time zones"
              onChoose={(zone) => {
                onChange(zone);
                // The form takes back an error about it, and knows that something changed.
                field.current?.dispatchEvent(new Event("input", { bubbles: true }));
              }}
              trigger={(props) => (
                <button
                  {...control}
                  {...props}
                  type="button"
                  // The label alone would hide the value from screen readers.
                  aria-label={`Time zone: ${labelOf(value)}`}
                  data-invalid={isInvalid}
                  className={cx(className, periodStyles.value)}
                >
                  <span>{labelOf(value)}</span>
                  <Icon name="chevron-down" />
                </button>
              )}
            />
          </span>
        </>
      )}
    </Field>
  );
}
