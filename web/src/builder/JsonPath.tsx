import { useEffect, useId, useState } from "react";

import { isAborted } from "../api/errors";
import { useSession } from "../session/session";
import { Button, IconButton, Select } from "../ui";
import { useBuilding } from "./context";
import type { Field, JsonType } from "./definition";
import styles from "./JsonPath.module.css";
import { Picker } from "./Picker";
import { keyName } from "./words";

interface Key {
  key: string;
  types: readonly string[];
}

const typeNames: Record<JsonType, string> = {
  text: "Text",
  number: "Number",
  boolean: "True or false",
  date: "Date",
  timestamp: "Date and time",
};

/** The type that fits what was seen. A date in JSON is a text, so only a person knows. */
function guessType({ types }: Pick<Key, "types">): JsonType {
  const seen = types.filter((type) => type !== "null");
  return seen.length === 1 && (seen[0] === "number" || seen[0] === "boolean") ? seen[0] : "text";
}

const isNull = ({ types }: Pick<Key, "types">) => types.every((type) => type === "null");
const isObject = ({ types }: Pick<Key, "types">) => types.includes("object");
const isList = ({ types }: Pick<Key, "types">) => types.includes("array");

/** Chooses a value inside a JSON column, key by key, from what some of the rows have. */
export function JsonPath({ field, onChange }: { field: Field; onChange: (changes: Pick<Field, "json_path" | "json_type">) => void }) {
  const { api } = useSession();
  const { connectionId, definition } = useBuilding();
  const id = useId();
  const [typed, setTyped] = useState("");
  /** The last key, if it was chosen here and some rows have it. Otherwise only the person knows what is inside. */
  const [last, setLast] = useState<Key>();
  const [found, setFound] = useState<{ about: string; keys: readonly Key[] }>();
  const { json_path: path, json_type: type } = field;
  const use = [definition.source, ...definition.joins].find(({ alias }) => alias === field.alias);
  const about = JSON.stringify({ schema: use?.schema, table: use?.table, column: field.column, path });
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    api.request<{ keys: readonly Key[] }>(`/api/connections/${connectionId}/builder/json-keys`, {
      method: "POST",
      body: JSON.parse(about) as unknown,
      signal,
    }).then(
      ({ keys }) => {
        if (!signal.aborted) {
          setFound({ about, keys });
        }
      },
      (error: unknown) => {
        // They only help: a key can be typed without them.
        if (!isAborted(error, signal)) {
          setFound({ about, keys: [] });
        }
      },
    );
    return () => { controller.abort(); };
  }, [api, connectionId, about]);
  const isKnown = found?.about === about;
  const keys = isKnown ? found.keys : [];

  const add = (key: string) => {
    const seen = keys.find((known) => known.key === key);
    setLast(seen);
    onChange({ json_path: [...path, key], json_type: guessType(seen ?? { types: [] }) });
    setTyped("");
  };
  const addTyped = () => {
    if (typed !== "") {
      add(typed);
    }
  };

  // Only some rows were looked at, so there can be keys that are not known. Nothing is inside of a number or a text.
  const canGoOn = keys.length > 0 || last === undefined || isNull(last) || isObject(last) || isList(last);
  const nextLabel = keys.length > 0 ? "Or type its name" : last !== undefined && isList(last) ? "Position in the list, from 0" : "Value inside";

  return (
    <div className={styles.path}>
      {path.length > 0 && (
        <p className={styles.keys}>
          <span>{[field.column, ...path.map(keyName)].join(" › ")}</span>
          <IconButton
            icon="close"
            label={`Remove ${keyName(path.at(-1) ?? "")}`}
            onClick={() => {
              const shorter = path.slice(0, -1);
              setLast(undefined);
              onChange({ json_path: shorter, json_type: shorter.length === 0 ? "" : "text" });
            }}
          />
        </p>
      )}
      {keys.length > 0 && (
        <Picker
          label="Search the values inside"
          groups={[{
            label: path.length === 0 ? field.column : keyName(path.at(-1) ?? ""),
            options: keys.map((key) => ({ key: key.key, label: keyName(key.key), detail: isObject(key) ? "has values inside" : key.types.join(", ") })),
          }]}
          empty=""
          onChoose={add}
          trigger={(props) => (
            <Button {...props} data-autofocus>{path.length === 0 ? "Choose a value inside" : "Choose a value further inside"}</Button>
          )}
        />
      )}
      {isKnown && canGoOn && (
        <div className={styles.next}>
          <label htmlFor={id}>{nextLabel}</label>
          <input
            id={id}
            autoComplete="off"
            spellCheck={false}
            placeholder="Name of the value"
            value={typed}
            onChange={(event) => { setTyped(event.target.value); }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.ctrlKey && !event.metaKey) {
                event.preventDefault();
                addTyped();
              }
            }}
          />
          <Button onClick={addTyped}>Use</Button>
        </div>
      )}
      {type !== "" && (
        <Select
          name="json-type"
          label="Read it as"
          value={type}
          options={Object.entries(typeNames).map(([value, label]) => ({ value, label }))}
          onChange={(event) => { onChange({ json_path: path, json_type: event.target.value as JsonType }); }}
        />
      )}
    </div>
  );
}
