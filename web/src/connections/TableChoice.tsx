import { useId, useState } from "react";

import { Icon } from "../ui";
import { useFieldError } from "../ui/Form";
import { chosenKey, type ForeignSchema } from "./foreign";
import styles from "./ForeignDatabases.module.css";

/** More make the page slow, and nobody reads them. */
const mostShown = 200;

interface TableChoiceProps {
  /** For the error of the form. */
  name: string;
  schemas: readonly ForeignSchema[];
  chosen: ReadonlySet<string>;
  onChange: (chosen: ReadonlySet<string>) => void;
}

/** Chooses tables of several schemas. */
export function TableChoice({ name, schemas, chosen, onChange }: TableChoiceProps) {
  const id = useId();
  const error = useFieldError(name);
  const [search, setSearch] = useState("");
  const wanted = search.trim().toLowerCase();
  const found = schemas
    .map((schema) => ({
      ...schema,
      tables: schema.tables.filter((table) => `${schema.name}.${table}`.toLowerCase().includes(wanted)),
    }))
    .filter(({ tables }) => tables.length > 0);
  const set = (keys: readonly string[], on: boolean) => {
    const next = new Set(chosen);
    for (const key of keys) {
      if (on) {
        next.add(key);
      } else {
        next.delete(key);
      }
    }
    onChange(next);
  };
  return (
    <fieldset className={styles.choice} aria-describedby={error === undefined ? undefined : `${id}-error`}>
      <legend>Tables</legend>
      {/* Not part of what the form says, so the SQL stays while somebody searches. */}
      <input
        type="search"
        aria-label="Search tables"
        placeholder="Search tables"
        aria-invalid={error !== undefined}
        value={search}
        onInput={(event) => {
          event.stopPropagation();
        }}
        onChange={(event) => {
          setSearch(event.target.value);
        }}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
          }
        }}
      />
      <div className={styles.tables}>
        {found.length === 0 && (
          <p>
            {schemas.length === 0 ? "The other connection cannot read any table." : "No table has this in its name."}
          </p>
        )}
        {found.map(({ name: schema, tables }) => {
          const keys = tables.map((table) => chosenKey(schema, table));
          const count = keys.filter((key) => chosen.has(key)).length;
          return (
            <div key={schema} role="group" aria-label={schema}>
              <label className={styles.all}>
                <input
                  type="checkbox"
                  checked={count === keys.length}
                  ref={(box) => {
                    if (box !== null) {
                      box.indeterminate = count > 0 && count < keys.length;
                    }
                  }}
                  onChange={(event) => {
                    set(keys, event.target.checked);
                  }}
                />
                {`${wanted === "" ? "All" : "All found"} in ${schema} (${String(keys.length)})`}
              </label>
              {tables.slice(0, mostShown).map((table) => {
                const key = chosenKey(schema, table);
                return (
                  <label key={key}>
                    <input
                      type="checkbox"
                      checked={chosen.has(key)}
                      onChange={(event) => {
                        set([key], event.target.checked);
                      }}
                    />
                    {table}
                  </label>
                );
              })}
              {tables.length > mostShown && <p>{`${String(tables.length - mostShown)} more. Search to see them.`}</p>}
            </div>
          );
        })}
      </div>
      <p className={styles.place}>{chosen.size === 1 ? "1 table chosen" : `${String(chosen.size)} tables chosen`}</p>
      {error !== undefined && (
        <p id={`${id}-error`} className={styles.failed}>
          <Icon name="error" size={14} />
          {error}
        </p>
      )}
    </fieldset>
  );
}
