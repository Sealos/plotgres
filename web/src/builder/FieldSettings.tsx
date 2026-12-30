import { useState } from "react";

import { Select } from "../ui";
import { useBuilding } from "./context";
import type { Field } from "./definition";
import { columnOptions } from "./fields";
import { JsonPath } from "./JsonPath";

interface FieldSettingsProps {
  field: Field;
  onChange: (changes: Partial<Field>) => void;
}

/** Repairs a column that is gone, and chooses the value inside of a JSON column. */
export function FieldSettings({ field, onChange }: FieldSettingsProps) {
  const { tables } = useBuilding();
  const table = tables.table(field.alias);
  const isGone = field.column !== "" && table !== undefined && tables.column(field) === undefined;
  // Another try stays possible as long as the settings are open.
  const [isRepaired, setRepaired] = useState(isGone);
  if (isGone && !isRepaired) {
    setRepaired(true);
  }
  const category = tables.category({ ...field, json_type: "", json_path: [] });
  return (
    <>
      {isRepaired && (
        <Select
          name="column"
          label="Use another column"
          value={field.column}
          options={columnOptions(table, field.column)}
          onChange={(event) => {
            onChange({ column: event.target.value });
          }}
        />
      )}
      {(category === "json" || category === "jsonb") && <JsonPath field={field} onChange={onChange} />}
    </>
  );
}
