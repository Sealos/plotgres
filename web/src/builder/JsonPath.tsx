import { useEffect, useId, useState } from "react";

import { isAborted } from "../api/errors";
import { useSession } from "../session/session";
import { Button, Checkbox, IconButton, Select } from "../ui";
import { useBuilding } from "./context";
import type { Field, JsonType } from "./definition";
import styles from "./JsonPath.module.css";
import { Picker } from "./Picker";
import { keyName } from "./words";

interface Key {
  key: string;
  types: readonly string[];
  /** How many of the rows that were looked at have it. */
  rows?: number;
  /** The type that (nearly) all of its values can be read as. */
  read_as?: JsonType;
  /** How many of the values are not null, and how many of them would be empty as each type. */
  values?: number;
  unfit?: Readonly<Record<Exclude<JsonType, "text">, number>>;
}

const typeNames: Record<JsonType, string> = {
  text: "Text",
  number: "Number",
  boolean: "True or false",
  date: "Date",
  timestamp: "Date and time",
};

/** What a value that does not fit is not. */
const fittingNames: Record<Exclude<JsonType, "text">, string> = {
  number: "a number",
  boolean: "true or false",
  date: "a date",
  timestamp: "a time",
};

/** How it is read when it is chosen. Nobody knows about a name that was typed. */
const typeOf = (key: Key | undefined): JsonType => key?.read_as ?? "text";

const unfitOf = (key: Key | undefined, type: JsonType | "") =>
  type === "" || type === "text" ? 0 : (key?.unfit?.[type] ?? 0);

/** How it will be read, and in how many of the rows it is. */
function detailOf(key: Key, rows: number | undefined): string {
  const type = typeOf(key);
  const unfit = unfitOf(key, type);
  const what = [
    type === "text" && isObject(key)
      ? "has values inside"
      : type === "text" && isList(key)
        ? "list, read as text"
        : typeNames[type].toLowerCase(),
    ...(unfit > 0 ? [`${unfit.toLocaleString("en")} of ${(key.values ?? 0).toLocaleString("en")} do not fit`] : []),
  ].join(", ");
  if (key.rows === undefined || rows === undefined || rows === 0) {
    return what;
  }
  const share = Math.round((key.rows / rows) * 100);
  return `${what}, in ${share === 0 ? "under 1" : String(share === 100 && key.rows < rows ? 99 : share)} %`;
}

const isNull = ({ types }: Pick<Key, "types">) => types.every((type) => type === "null");
const isObject = ({ types }: Pick<Key, "types">) => types.includes("object");
const isList = ({ types }: Pick<Key, "types">) => types.includes("array");

/** Chooses a value inside a JSON column, key by key, from what some of the rows have. */
export function JsonPath({
  field,
  onChange,
  isNumber = false,
}: {
  field: Field;
  onChange: (changes: Pick<Field, "json_path" | "json_type" | "json_lenient">) => void;
  /** Only a number is wanted, so there is no choice. */ isNumber?: boolean;
}) {
  const { api } = useSession();
  const { connectionId, definition } = useBuilding();
  const id = useId();
  const [typed, setTyped] = useState("");
  /** The last key, if it was chosen here and some rows have it. Otherwise only the person knows what is inside. */
  const [last, setLast] = useState<Key>();
  const [found, setFound] = useState<{ about: string; keys: readonly Key[]; rows?: number | undefined }>();
  const { json_path: path, json_type: type, json_lenient: isLenient } = field;
  const use = [definition.source, ...definition.joins].find(({ alias }) => alias === field.alias);
  const about = JSON.stringify({ schema: use?.schema, table: use?.table, column: field.column, path });
  const isOfQuestion = use?.table === ""; // Its keys are not looked for.
  useEffect(() => {
    if (isOfQuestion) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    api
      .request<{ keys: readonly Key[]; rows?: number }>(`/api/connections/${connectionId}/builder/json-keys`, {
        method: "POST",
        body: JSON.parse(about) as unknown,
        signal,
      })
      .then(
        ({ keys, rows }) => {
          if (!signal.aborted) {
            setFound({ about, keys, rows });
          }
        },
        (error: unknown) => {
          // They only help: a key can be typed without them.
          if (!isAborted(error, signal)) {
            setFound({ about, keys: [] });
          }
        },
      );
    return () => {
      controller.abort();
    };
  }, [api, connectionId, about, isOfQuestion]);
  const isKnown = isOfQuestion || found?.about === about;
  const keys = found?.about === about ? found.keys : [];

  /** One value that does not fit should not stop everything, unless somebody wants that. */
  const readAs = (json_path: readonly string[], json_type: JsonType | "") => {
    onChange({ json_path, json_type, json_lenient: json_type !== "" && json_type !== "text" });
  };
  const add = (key: string) => {
    const seen = keys.find((known) => known.key === key);
    setLast(seen);
    readAs([...path, key], typeOf(seen));
    setTyped("");
  };
  const addTyped = () => {
    if (typed !== "") {
      add(typed);
    }
  };

  const unfit = unfitOf(last, type);

  // Only some rows were looked at, so there can be keys that are not known. Nothing is inside of a number or a text.
  const canGoOn = keys.length > 0 || last === undefined || isNull(last) || isObject(last) || isList(last);
  const nextLabel =
    keys.length > 0
      ? "Or type its name"
      : last !== undefined && isList(last)
        ? "Position in the list, from 0"
        : "Value inside";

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
              readAs(shorter, shorter.length === 0 ? "" : "text");
            }}
          />
        </p>
      )}
      {keys.length > 0 && (
        <Picker
          label="Search the values inside"
          groups={[
            {
              label: path.length === 0 ? field.column : keyName(path.at(-1) ?? ""),
              options: keys.map((key) => ({
                key: key.key,
                label: keyName(key.key),
                detail: detailOf(key, found?.rows),
              })),
            },
          ]}
          empty=""
          onChoose={add}
          trigger={(props) => (
            <Button {...props} data-autofocus>
              {path.length === 0 ? "Choose a value inside" : "Choose a value further inside"}
            </Button>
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
            onChange={(event) => {
              setTyped(event.target.value);
            }}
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
      {type !== "" && !isNumber && (
        <Select
          name="json-type"
          label="Read it as"
          value={type}
          options={Object.entries(typeNames).map(([value, label]) => ({ value, label }))}
          onChange={(event) => {
            readAs(path, event.target.value as JsonType);
          }}
        />
      )}
      {type !== "" && type !== "text" && !isNumber && (
        <Checkbox
          name="json-lenient"
          label={`Leave a value empty if it is not ${fittingNames[type]}`}
          hint={
            [
              ...(unfit > 0
                ? [
                    `${unfit.toLocaleString("en")} of ${(last?.values ?? 0).toLocaleString("en")} values that were looked at ${unfit === 1 ? "is" : "are"} not.`,
                  ]
                : []),
              ...(isLenient ? [] : ["Such a value now stops the query with an error."]),
            ].join(" ") || undefined
          }
          checked={isLenient}
          onChange={(event) => {
            onChange({ json_path: path, json_type: type, json_lenient: event.target.checked });
          }}
        />
      )}
      {keys.length > 0 && path.length === 0 && found?.rows !== undefined && (
        <p className={styles.sample}>{`Found in ${found.rows.toLocaleString("en")} rows. Others can have more.`}</p>
      )}
    </div>
  );
}
