import { type ChangeEvent, useEffect, useId, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError, toFormErrors } from "../api/failures";
import { useConnections } from "../app/connections";
import { useLatest } from "../app/late";
import { mayExplore } from "../connections/access";
import { useSession } from "../session/session";
import {
  Button,
  Checkbox,
  Form,
  type FormErrors,
  FormFields,
  FormProblems,
  Icon,
  LoadingState,
  Select,
  TextArea,
  TextField,
  useToast,
} from "../ui";
import styles from "./pasted.module.css";
import { lostColumns, mostCharacters, nameFrom, problemWithName, textOfFile, typesLike } from "./reading";
import { RowsTable } from "./RowsTable";
import { SeenOutside } from "./Usage";
import { inSql, type ListType, type Pasted, type PastedList, type Reading, type Separator, typeNames } from "./types";

/** Typing goes on for a moment, and only its end is worth asking about. */
const pause = 250;

const separators = [
  { value: "tab", label: "Tabs, as from a spreadsheet" },
  { value: "semicolon", label: "Semicolons" },
  { value: "comma", label: "Commas" },
  { value: "nothing", label: "Nothing, there is one column" },
];
const types = Object.entries(typeNames).map(([value, label]) => ({ value, label }));
const choose = { value: "", label: "Choose" };
const refusals = { invalid_name: "name", name_taken: "name" };

/** What separates the cells, if that is known. */
const separatedBy = ({ separator }: Pick<Reading, "separator">) => (separator === "" ? {} : { separator });

/** Pastes cells for a new list, or for one that is there. */
export function PasteForm({
  list,
  onCancel,
  onSaved,
}: {
  list: PastedList | undefined;
  onCancel: () => void;
  onSaved: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const requests = useLatest();
  const saves = useLatest();
  const connections = (useConnections().data?.connections ?? []).filter(({ access }) => mayExplore(access));
  const [connectionId, setConnectionId] = useState(connections[0]?.id ?? "");
  const [name, setName] = useState("");
  const [isPrivate, setPrivate] = useState(false);
  const [pasted, setPasted] = useState<Pasted>({ text: "", is_file: false });
  const [reading, setReading] = useState<Reading>();
  const [failure, setFailure] = useState<string>();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const file = useRef<HTMLInputElement>(null);
  const previewId = useId();
  const hasText = pasted.text.trim() !== "";

  useEffect(() => {
    if (!hasText) {
      requests.stop();
      return;
    }
    const signal = requests.begin();
    const wrong = (pasted.columns ?? [])
      .map(({ name: column }) => problemWithName(column))
      .find((problem) => problem !== undefined);
    const timer = window.setTimeout(() => {
      if (wrong !== undefined) {
        setFailure(wrong);
        return;
      }
      const ask = (body: Pasted) => api.request<Reading>("/api/lists/read", { method: "POST", body, signal });
      const read = async () => {
        const found = await ask(pasted);
        // A new version of a list keeps the types that it had. A value that does not fit is then named, and not taken for text.
        const columns =
          list === undefined || pasted.columns !== undefined ? found.columns : typesLike(found.columns, list.columns);
        return JSON.stringify(columns) === JSON.stringify(found.columns)
          ? found
          : ask({ ...pasted, header: found.header, ...separatedBy(found), columns });
      };
      read().then(
        (found) => {
          // Whoever empties the field of a name is about to type another one. Saved like this, the column keeps the name it had.
          setReading({
            ...found,
            columns: found.columns.map((column, index) =>
              pasted.columns?.[index]?.name === "" ? { ...column, name: "" } : column,
            ),
          });
          setFailure(undefined);
        },
        (error: unknown) => {
          if (!isAborted(error, signal)) {
            setFailure(describeError(error)); // The preview stays, because what is wrong is often a choice there.
          }
        },
      );
    }, pause);
    return () => {
      window.clearTimeout(timer);
    };
  }, [api, requests, pasted, hasText, list]);

  /** Other text is read anew. What somebody chose about the one before says nothing about it. */
  function take(text: string, isFile: boolean) {
    setReading(undefined);
    setFailure(
      text.length > mostCharacters
        ? "This is too much for a lookup table. Leave out rows or columns that you do not need."
        : undefined,
    );
    setPasted({ text: text.length > mostCharacters ? "" : text, is_file: isFile });
  }
  async function open({ target }: ChangeEvent<HTMLInputElement>) {
    const [chosen] = target.files ?? [];
    if (chosen === undefined) {
      return;
    }
    const text =
      chosen.size > 4 * mostCharacters
        ? " ".repeat(mostCharacters + 1)
        : textOfFile(new Uint8Array(await chosen.arrayBuffer()));
    target.value = ""; // The same file can be opened again.
    take(text, true);
    setName((before) => (before === "" ? nameFrom(chosen.name) : before));
  }
  /** Reads the same text in another way. The columns can be others then, or have other types, so what was chosen for them is gone. */
  const readAs = (changes: Partial<Pasted>) => {
    const { text, is_file, numbers, days } = pasted;
    setPasted({
      text,
      is_file,
      ...(numbers === undefined ? {} : { numbers }),
      ...(days === undefined ? {} : { days }),
      ...changes,
    });
  };
  const changeColumn = (index: number, changes: Partial<Reading["columns"][number]>) => {
    if (reading !== undefined) {
      const columns = reading.columns.map((column, at) => (at === index ? { ...column, ...changes } : column));
      setReading({ ...reading, columns });
      setPasted({ ...pasted, ...separatedBy(reading), header: pasted.header ?? reading.header, columns });
    }
  };

  async function save() {
    if (reading === undefined) {
      return;
    }
    const signal = saves.begin();
    setPending(true);
    // Exactly what the preview shows.
    const body = {
      ...pasted,
      ...separatedBy(reading),
      header: reading.header,
      columns: reading.columns,
      ...(reading.numbers === "" ? {} : { numbers: reading.numbers }),
      ...(reading.days === "" ? {} : { days: reading.days }),
    };
    try {
      await (list === undefined
        ? api.request("/api/lists", {
            method: "POST",
            body: { ...body, connection_id: connectionId, name, private: isPrivate },
          })
        : api.request(`/api/lists/${list.id}`, { method: "PUT", body: { ...body, version: list.version } }));
      toast(
        "success",
        list === undefined
          ? `The lookup table ${name} was saved. In SQL it is ${inSql(name)}.`
          : `The lookup table ${list.name} was replaced.`,
      );
      if (!signal.aborted) {
        onSaved();
      }
    } catch (error) {
      if (signal.aborted) {
        toast("error", `The lookup table was not saved. ${describeError(error)}`);
      } else {
        setErrors(toFormErrors(error, refusals));
      }
    }
    setPending(false);
  }

  const lost = reading === undefined || list === undefined ? [] : lostColumns(reading, list.columns);
  return (
    <Form
      pending={pending}
      errors={errors}
      placesProblems
      validate={() => ({
        ...(list === undefined && name === "" ? { name: "Enter a name." } : {}),
        ...(reading === undefined && failure === undefined ? { text: "Paste some cells, or open a file." } : {}),
      })}
      onSubmit={() => {
        void save();
      }}
    >
      <FormFields saving={pending}>
        {list !== undefined && <SeenOutside id={list.id} />}
        <div className={styles.source}>
          <TextArea
            name="text"
            label="Cells"
            data-autofocus
            code
            rows={4}
            spellCheck={false}
            value={pasted.text}
            hint="Copy cells in a spreadsheet and paste them here. A lookup table can have 2,000 rows and 20 columns."
            onChange={(event) => {
              take(event.target.value, false);
            }}
          />
          <div>
            <input
              ref={file}
              type="file"
              accept=".csv,.tsv,.txt,text/csv,text/plain"
              hidden
              aria-label="CSV file"
              onChange={(event) => {
                void open(event);
              }}
            />
            <Button
              icon="folder"
              onClick={() => {
                file.current?.click();
              }}
            >
              Open a CSV file
            </Button>
          </div>
        </div>

        {failure !== undefined && (
          <p role="alert" className={styles.problems}>
            {failure}
          </p>
        )}
        {hasText && reading === undefined && failure === undefined && <LoadingState>Reading the cells</LoadingState>}
        {hasText && reading !== undefined && (
          <>
            <div className={styles.line}>
              <Checkbox
                name="header"
                label="The first row has the names"
                checked={pasted.header ?? reading.header}
                onChange={(event) => {
                  readAs({ ...separatedBy(reading), header: event.target.checked });
                }}
              />
              {(pasted.is_file || reading.separator !== "tab") && (
                <Select
                  name="separator"
                  label="Cells are separated by"
                  value={pasted.separator ?? reading.separator}
                  options={reading.separator === "" ? [choose, ...separators] : separators}
                  onChange={(event) => {
                    readAs({ separator: event.target.value as Separator });
                  }}
                />
              )}
              {reading.asks_numbers && (
                <Select
                  name="numbers"
                  label="Numbers are written"
                  value={reading.numbers}
                  options={[
                    ...(reading.numbers === "" ? [choose] : []),
                    { value: "comma", label: "1.234,50" },
                    { value: "point", label: "1,234.50" },
                  ]}
                  onChange={(event) => {
                    readAs({ ...separatedBy(reading), header: reading.header, numbers: event.target.value as "comma" });
                  }}
                />
              )}
              {reading.asks_days && (
                <Select
                  name="days"
                  label="Days are written"
                  value={reading.days}
                  options={[
                    ...(reading.days === "" ? [choose] : []),
                    { value: "day", label: "Day first: 24/12/2026" },
                    { value: "month", label: "Month first: 12/24/2026" },
                  ]}
                  onChange={(event) => {
                    readAs({ ...separatedBy(reading), header: reading.header, days: event.target.value as "day" });
                  }}
                />
              )}
            </div>
            {reading.problem_count > 0 && (
              <div role="alert" className={styles.problems}>
                <p>
                  {reading.problem_count === 1
                    ? "One value does not fit its column."
                    : `${reading.problem_count.toLocaleString("en")} values do not fit their columns.`}{" "}
                  Change the type of the column, or correct the cells.
                </p>
                <ul>
                  {reading.problems.slice(0, 5).map(({ row, column, value, message }) => (
                    <li
                      key={`${String(row)} ${column}`}
                    >{`Row ${row.toLocaleString("en")}, ${column}: “${value}” ${message}.`}</li>
                  ))}
                </ul>
              </div>
            )}
            {lost.length > 0 && (
              <p className={styles.warning}>
                <Icon name="warning" size={14} />
                {`${lost.join(", ")} ${lost.length === 1 ? "is" : "are"} not there any more. Questions that use ${lost.length === 1 ? "it" : "them"} will stop.`}
              </p>
            )}
            <div className={styles.source}>
              <p id={previewId} role="status" className={styles.note}>
                {reading.row_count === 1 ? "1 row" : `${reading.row_count.toLocaleString("en")} rows`}
                {reading.row_count > reading.rows.length &&
                  `, of which these are the first ${String(reading.rows.length)}`}
              </p>
              <RowsTable
                label="Preview"
                columns={reading.columns}
                rows={reading.rows}
                header={(column, index) => (
                  <span className={styles.column}>
                    <ColumnFields
                      column={column}
                      index={index}
                      onChange={(changes) => {
                        changeColumn(index, changes);
                      }}
                    />
                  </span>
                )}
              />
            </div>
          </>
        )}

        {list === undefined && (
          <>
            <div className={styles.line}>
              <TextField
                name="name"
                label="Name"
                code
                maxLength={50}
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                value={name}
                hint={`Small letters, digits and underscores. SQL calls it ${inSql(name === "" ? "name" : name)}.`}
                onChange={(event) => {
                  setName(event.target.value.toLowerCase().replace(/[^a-z0-9_]+/g, "_"));
                }}
              />
              <Select
                name="connection"
                label="Connection"
                value={connectionId}
                options={connections.map(({ id, name: label }) => ({ value: id, label }))}
                hint="The lookup table can be used only there."
                onChange={(event) => {
                  setConnectionId(event.target.value);
                }}
              />
            </div>
            <Checkbox
              name="private"
              label="Only for me"
              checked={isPrivate}
              hint={
                isPrivate
                  ? "Nobody else can see it, not even administrators. Only your private questions can use it."
                  : "Everyone who can explore the connection can use it. You, administrators and people with SQL access can change it."
              }
              onChange={(event) => {
                setPrivate(event.target.checked);
              }}
            />
          </>
        )}
      </FormFields>
      <FormProblems />
      <div>
        <Button onClick={onCancel}>Cancel</Button>{" "}
        <Button
          type="submit"
          variant="primary"
          pending={pending}
          disabled={failure !== undefined || (reading?.problem_count ?? 0) > 0}
        >
          {list === undefined ? "Save lookup table" : "Replace lookup table"}
        </Button>
      </div>
    </Form>
  );
}

/** The name and the type of a column, in the head of the preview. */
function ColumnFields({
  column,
  index,
  onChange,
}: {
  column: Reading["columns"][number];
  index: number;
  onChange: (changes: Partial<Reading["columns"][number]>) => void;
}) {
  return (
    <>
      <TextField
        name={`column-${String(index)}`}
        label={`Column ${String(index + 1)}`}
        value={column.name}
        maxLength={63}
        spellCheck={false}
        onChange={(event) => {
          onChange({ name: event.target.value });
        }}
      />
      <Select
        name={`type-${String(index)}`}
        label="Type"
        aria-label={`Type of ${column.name}`}
        value={column.type}
        options={types}
        onChange={(event) => {
          onChange({ type: event.target.value as ListType });
        }}
      />
    </>
  );
}
