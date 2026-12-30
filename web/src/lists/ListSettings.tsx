import { useState } from "react";

import type { Question } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { useFreshQuestions, useSearched } from "../app/pages";
import { Picker } from "../builder/Picker";
import { useSchema } from "../connections/useSchema";
import type { Catalog, CatalogTable } from "../sql/catalog";
import type { Choice, Choices } from "../sql/choices";
import { labelOf, type ParameterDeclaration } from "../sql/parameters";
import { Button, Checkbox, cx, Select, TextArea, TextField } from "../ui";
import styles from "./ListSettings.module.css";

interface ListSettingsProps {
  /** The parameter or filter that gets the list. */
  parameter: Pick<ParameterDeclaration, "name" | "choices">;
  /** Those on whose values the list can depend. */
  others: readonly ParameterDeclaration[];
  /** The connection of the question. A filter has none, so it is chosen here. */
  connectionId?: string;
  onChange: (choices: Choices | undefined) => void;
}

const sources = [
  { value: "", label: "Nothing, it is typed" },
  { value: "values", label: "A list written here" },
  { value: "column", label: "The values of a column" },
  { value: "question", label: "The result of a question" },
];

/** Where people choose the value of a parameter from. */
export function ListSettings({ parameter: { name, choices }, others, connectionId, onChange }: ListSettingsProps) {
  const change = (changes: Partial<Choices>) => {
    onChange({ ...choices, from: choices?.from ?? "values", ...changes });
  };
  if (choices?.hidden === true) {
    return (
      <div className={styles.settings}>
        <p className={styles.note}>
          People choose from a list. You cannot see where it comes from, so you can only keep or remove it.
        </p>
        <Button
          onClick={() => {
            onChange(undefined);
          }}
        >
          Remove the list
        </Button>
      </div>
    );
  }
  return (
    <fieldset className={styles.settings}>
      <legend className="visually-hidden">List of {name}</legend>
      <Select
        name={`${name}-list`}
        label="Choose from"
        options={sources}
        value={choices?.from ?? ""}
        onChange={(event) => {
          const from = event.target.value as Choices["from"];
          onChange(
            from === ""
              ? undefined
              : {
                  from,
                  ...(choices?.only === true ? { only: true } : {}),
                  ...(from === "values" ? { values: [] } : {}),
                },
          );
        }}
      />
      {choices?.from === "values" && (
        <Written
          key={name}
          name={name}
          values={choices.values ?? []}
          onChange={(values) => {
            change({ values });
          }}
        />
      )}
      {choices?.from === "column" && (
        <OfColumn name={name} choices={choices} others={others} connectionId={connectionId} onChange={change} />
      )}
      {choices?.from === "question" && <OfQuestion name={name} choices={choices} others={others} onChange={change} />}
      {choices !== undefined && (
        <div className={styles.wide}>
          <Checkbox
            name={`${name}-only`}
            label="Only values of this list"
            hint={hintFor(choices, connectionId === undefined)}
            checked={choices.only === true}
            onChange={(event) => {
              change({ only: event.target.checked });
            }}
          />
        </div>
      )}
    </fieldset>
  );
}

/** What it means that only the values of the list count, also for people who cannot see where they come from. */
function hintFor({ from }: Choices, isFilter: boolean): string {
  const others =
    from === "question"
      ? ", and people who cannot see that question have only the default"
      : from === "column" && isFilter
        ? ", and people without access to that connection have only the default"
        : "";
  return `Every other value is refused${others}. Without this, people can also type one.`;
}

const separator = " = ";

export const writeValues = (values: readonly Choice[]): string =>
  values.map(({ value, label }) => (label === "" || label === value ? value : value + separator + label)).join("\n");

export const readValues = (text: string): readonly Choice[] =>
  text
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line !== "")
    .map((line) => {
      const at = line.indexOf(separator);
      return at < 0
        ? { value: line, label: "" }
        : { value: line.slice(0, at).trim(), label: line.slice(at + separator.length).trim() };
    });

function Written({
  name,
  values,
  onChange,
}: {
  name: string;
  values: readonly Choice[];
  onChange: (values: readonly Choice[]) => void;
}) {
  // Empty lines and spaces stay while somebody types.
  const [text, setText] = useState(() => writeValues(values));
  return (
    <TextArea
      name={`${name}-values`}
      label="Values"
      className={styles.wide}
      hint="One per line. To show something other than the value, write IT = Italy."
      rows={5}
      spellCheck={false}
      value={text}
      onChange={(event) => {
        setText(event.target.value);
        onChange(readValues(event.target.value));
      }}
    />
  );
}

interface SourceProps {
  name: string;
  choices: Choices;
  others: readonly ParameterDeclaration[];
  onChange: (changes: Partial<Choices>) => void;
}

const findTable = (catalog: Catalog | undefined, { schema, table }: Choices): CatalogTable | undefined =>
  catalog?.schemas.find((each) => each.name === schema)?.tables.find((each) => each.name === table);

/** What is chosen stays an option, also if it is gone or not loaded yet. */
const optionsWith = (names: readonly string[], chosen: string | undefined, first: string) => [
  { value: "", label: first },
  ...[...new Set([...names, ...(chosen === undefined || chosen === "" ? [] : [chosen])])].map((value) => ({
    value,
    label: value,
  })),
];

function OfColumn({
  name,
  choices,
  others,
  connectionId: fixed,
  onChange,
}: SourceProps & { connectionId: string | undefined }) {
  const connectionId = fixed ?? choices.connection_id ?? "";
  const { catalog, error } = useSchema(connectionId === "" ? undefined : connectionId);
  const table = findTable(catalog, choices);
  const columns = table?.columns.map((column) => column.name) ?? [];
  const isChosen = choices.table !== undefined && choices.table !== "";
  return (
    <>
      {fixed === undefined && (
        <ConnectionOf
          name={name}
          value={connectionId}
          onChange={(id) => {
            onChange({ connection_id: id, schema: "", table: "", value_column: "", label_column: "", depends_on: [] });
          }}
        />
      )}
      {connectionId !== "" && (
        <div className={styles.picker}>
          <span aria-hidden="true">Table</span>
          <Picker
            label="Search tables"
            empty={error ?? (catalog === undefined ? "Loading the tables" : "There are no tables.")}
            groups={
              catalog?.schemas.map((schema) => ({
                label: schema.name,
                options: schema.tables.map(({ name: label }) => ({
                  key: JSON.stringify([schema.name, label]),
                  label,
                  icon: "table" as const,
                })),
              })) ?? []
            }
            onChoose={(key) => {
              const [schema = "", chosen = ""] = JSON.parse(key) as string[];
              onChange({ schema, table: chosen, value_column: "", label_column: "", depends_on: [] });
            }}
            trigger={(props) => (
              <Button {...props} aria-label={isChosen ? `Table: ${choices.table ?? ""}` : "Choose a table"}>
                {isChosen ? choices.table : "Choose a table"}
              </Button>
            )}
          />
        </div>
      )}
      {isChosen && (
        <>
          <Select
            name={`${name}-value-column`}
            label="Column with the value"
            options={optionsWith(columns, choices.value_column, "Choose one")}
            value={choices.value_column ?? ""}
            onChange={(event) => {
              onChange({ value_column: event.target.value });
            }}
          />
          <Select
            name={`${name}-label-column`}
            label="Column to show"
            options={optionsWith(columns, choices.label_column, "The value itself")}
            value={choices.label_column ?? ""}
            onChange={(event) => {
              onChange({ label_column: event.target.value });
            }}
          />
          <Dependencies name={name} choices={choices} others={others} targets={columns} onChange={onChange} />
        </>
      )}
    </>
  );
}

/** Only connections whose tables this person may see. */
function ConnectionOf({ name, value, onChange }: { name: string; value: string; onChange: (id: string) => void }) {
  const connections =
    useConnections().data?.connections.filter(({ access }) => access === "explore" || access === "sql") ?? [];
  return (
    <Select
      name={`${name}-connection`}
      label="Connection"
      options={[
        { value: "", label: "Choose one" },
        ...connections.map(({ id, name: label }) => ({ value: id, label })),
      ]}
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}

function OfQuestion({ name, choices, others, onChange }: SourceProps) {
  const [search, setSearch] = useState("");
  const { items: found, loading, onMore } = useSearched("questions", search);
  useFreshQuestions();
  const id = choices.question_id ?? "";
  const question = useResource<Question>(id === "" ? undefined : `/api/questions/${encodeURIComponent(id)}`);
  const label =
    id === ""
      ? "Choose a question"
      : (question.data?.name ?? (question.error === undefined ? "Loading" : "A question that you cannot see"));
  return (
    <>
      <div className={styles.picker}>
        <span aria-hidden="true">Question</span>
        <Picker
          label="Search questions"
          empty={
            found === undefined || loading
              ? "Loading the questions"
              : search === ""
                ? "There are no questions."
                : "No question matches."
          }
          groups={[
            {
              label: "Questions",
              options: found?.map((each) => ({ key: each.id, label: each.name, detail: each.connection.name })) ?? [],
            },
          ]}
          onSearch={setSearch}
          hasMore={onMore !== undefined}
          onChoose={(key) => {
            onChange({ question_id: key, value_column: "", label_column: "", depends_on: [] });
          }}
          trigger={(props) => (
            <Button {...props} aria-label={id === "" ? label : `Question: ${label}`}>
              {label}
            </Button>
          )}
        />
      </div>
      <TextField
        name={`${name}-value-column`}
        label="Column with the value"
        optional
        placeholder="The first one"
        autoComplete="off"
        value={choices.value_column ?? ""}
        onChange={(event) => {
          onChange({ value_column: event.target.value });
        }}
      />
      <TextField
        name={`${name}-label-column`}
        label="Column to show"
        optional
        placeholder={(choices.value_column ?? "") === "" ? "The second one" : "The value itself"}
        autoComplete="off"
        value={choices.label_column ?? ""}
        onChange={(event) => {
          onChange({ label_column: event.target.value });
        }}
      />
      <Dependencies
        name={name}
        choices={choices}
        others={others}
        targets={question.data?.parameters.map((each) => each.name) ?? []}
        onChange={onChange}
      />
      <p className={cx(styles.note, styles.wide)}>
        Only people who can see that question get the list. They see the values that they would get by running it
        themselves.
      </p>
    </>
  );
}

/** Which other values narrow the list, such as the country for a list of cities. */
function Dependencies({ name, choices, others, targets, onChange }: SourceProps & { targets: readonly string[] }) {
  const { depends_on: dependsOn = [] } = choices;
  if (targets.length === 0) {
    return null;
  }
  return others.map((other) => {
    const target = dependsOn.find(({ on }) => on === other.name)?.target ?? "";
    return (
      <Select
        key={other.name}
        name={`${name}-on-${other.name}`}
        label={`Narrowed by ${labelOf(other)}`}
        options={optionsWith(targets, target, "No")}
        value={target}
        onChange={(event) => {
          const rest = dependsOn.filter(({ on }) => on !== other.name);
          onChange({
            depends_on: event.target.value === "" ? rest : [...rest, { on: other.name, target: event.target.value }],
          });
        }}
      />
    );
  });
}

/** What is still missing in a list, or undefined. */
export function problemWithList(choices: Choices | undefined): string | undefined {
  if (choices === undefined || choices.hidden === true) {
    return undefined;
  }
  switch (choices.from) {
    case "values":
      return (choices.values ?? []).length === 0 ? "Write at least one value." : undefined;
    case "column":
      return (choices.value_column ?? "") === "" ? "Choose the table and the column of the list." : undefined;
    case "question":
      return (choices.question_id ?? "") === "" ? "Choose the question that gives the list." : undefined;
    default:
      return undefined;
  }
}
