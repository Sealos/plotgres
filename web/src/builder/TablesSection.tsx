import type { Catalog } from "../sql/catalog";
import { MaterializedViewWarning } from "../schema/MaterializedView";
import { PublicLookup, PublicMark } from "../schema/PublicMark";
import type { PublicTables } from "../schema/publicTables";
import { Button, Checkbox, Icon, IconButton, Select } from "../ui";
import styles from "./BuilderPanel.module.css";
import { type JoinSuggestion, noticesAt } from "./choices";
import { useBuilding } from "./context";
import { addJoin, changeJoin, freeAlias, guessPair, type Join, removeJoin, usesOf } from "./definition";
import { columnOptions, listGroups, listOf, tableGroups, tableKey, tableOf } from "./fields";
import { Item, Section } from "./Item";
import { Picker, type PickerGroup } from "./Picker";
import { guessWords, matchWords } from "./words";

const suggestionKey = (index: number) => `suggestion ${String(index)}`;

/** The table that is asked, and those that belong to it. */
export function TablesSection({
  catalog,
  publicTables,
}: {
  catalog: Catalog | undefined;
  publicTables: PublicTables | undefined;
}) {
  const {
    connectionId,
    isAnswered,
    definition,
    onChange,
    tables,
    choices,
    joinSuggestions: suggestions,
    problems,
    warnings,
    multiplyingJoins,
    setOpen,
    sources,
    sourceName,
    chooseSource,
  } = useBuilding();
  const { source, joins } = definition;
  const lists = choices?.lists ?? [];
  const isOnLeft = ({ join, foreign_key: name }: JoinSuggestion) =>
    tables
      .table(join.left_alias)
      ?.foreign_keys?.some((key) => key.name === name && String(key.columns) === String(join.left_columns)) === true;
  const groups: PickerGroup[] = [];
  // A guess has no foreign key. See guessWords.
  for (const [label, isGuess] of [
    ["Belongs together", false],
    ["Could belong together", true],
  ] as const) {
    const options = suggestions.flatMap((suggestion, index) =>
      (suggestion.foreign_key === "") !== isGuess
        ? []
        : [
            {
              key: suggestionKey(index),
              label: suggestion.join.table,
              icon: "link" as const,
              publicStatus: publicTables?.statusOf(suggestion.join.schema, suggestion.join.table),
              ...(source.schema === "" || suggestion.join.schema === source.schema
                ? {}
                : { detail: suggestion.join.schema }),
              description: isGuess
                ? guessWords(suggestion.join, suggestion.multiplies_rows === true)
                : matchWords(suggestion.join, suggestion.multiplies_rows === true, isOnLeft(suggestion)),
            },
          ],
    );
    if (options.length > 0) {
      groups.push({ label, options });
    }
  }
  groups.push(
    ...listGroups(lists),
    ...tableGroups(catalog, publicTables).map((group) => ({ ...group, label: `Any table in ${group.label}` })),
  );

  const add = (key: string) => {
    const part = `joins[${String(joins.length)}]`;
    const suggestion = suggestions.find((_, index) => suggestionKey(index) === key);
    if (suggestion !== undefined) {
      const { alias, schema, table, type, left_alias, left_columns, right_columns } = suggestion.join;
      const found = tableOf(catalog, tableKey(schema, table));
      onChange(
        addJoin(definition, { alias, schema, table, type, left_alias, left_columns, right_columns }, found?.table),
      );
      if (suggestion.foreign_key === "") {
        setOpen(part, true); // To confirm or correct it.
      }
      return;
    }
    const list = lists.find(({ name }) => name === listOf(key));
    const found = list === undefined ? tableOf(catalog, key) : { schema: "", table: list.table };
    const left = tables.table(source.alias);
    if (found === undefined || left === undefined) {
      return;
    }
    // A first guess, which the open settings let people correct.
    const [leftColumn, rightColumn] = guessPair(left, found.table);
    const join: Join = {
      alias: freeAlias(definition, found.table.name),
      schema: found.schema,
      table: list === undefined ? found.table.name : "",
      ...(list === undefined ? {} : { list: list.name }),
      type: "left",
      left_alias: source.alias,
      left_columns: [leftColumn],
      right_columns: [rightColumn],
    };
    onChange(addJoin(definition, join, found.table));
    setOpen(part, true);
  };

  const wrong = noticesAt(problems, "source");
  return (
    <Section
      section="joins"
      title="Table"
      add="Add a table"
      groups={groups}
      empty="There is no other table."
      onAdd={add}
    >
      {[source, ...joins].some(({ schema, table }) => publicTables?.statusOf(schema, table) === "unknown") && (
        <PublicLookup />
      )}
      <ul className={styles.items}>
        <li className={styles.item}>
          <div className={styles.line}>
            <span className={styles.text}>
              {source.question_id === "" && source.table !== "" ? (
                <>
                  <Icon name="table" size={14} />
                  <strong>{source.table}</strong>
                </>
              ) : (
                <>
                  <Icon name="questions" size={14} />
                  <strong>{sourceName ?? "A question that is not available"}</strong>
                  <small className={styles.kind}>question</small>
                </>
              )}
              <PublicMark status={publicTables?.statusOf(source.schema, source.table) ?? "no"} />
              {source.alias !== source.table && source.table !== "" && <small>{source.alias}</small>}
            </span>
            <Picker
              label="Search tables"
              {...sources}
              onChoose={chooseSource}
              trigger={(props) => (
                <Button {...props} variant="quiet">
                  Change<span className="visually-hidden"> the table</span>
                </Button>
              )}
            />
          </div>
          {!isAnswered &&
            [source, ...joins].map(
              ({ alias, schema, table }) =>
                tables.table(alias)?.kind === "materialized_view" && (
                  <MaterializedViewWarning
                    key={`${alias} ${catalog?.loaded_at ?? ""}`}
                    connectionId={connectionId}
                    schema={schema}
                    name={table}
                  />
                ),
            )}
          {wrong.map(({ message }) => (
            <p key={message} className={styles.problem}>
              <Icon name="error" size={14} />
              {message}
            </p>
          ))}
          {noticesAt(warnings, "source").map(({ message }) => (
            <p key={message} className={styles.warning}>
              <Icon name="warning" size={14} />
              {message}
            </p>
          ))}
        </li>
        {joins.map((join, index) => (
          <JoinItem
            key={join.alias}
            join={join}
            index={index}
            multiplies={multiplyingJoins?.includes(index)}
            catalog={catalog}
            publicTables={publicTables}
          />
        ))}
      </ul>
    </Section>
  );
}

function JoinItem({
  join,
  index,
  multiplies,
  catalog,
  publicTables,
}: {
  join: Join;
  index: number;
  multiplies: boolean | undefined;
  catalog: Catalog | undefined;
  publicTables: PublicTables | undefined;
}) {
  const { definition, onChange, tables } = useBuilding();
  const { alias, type, left_alias, left_columns, right_columns, list } = join;
  const table = list ?? join.table;
  const change = (changes: Partial<Join>) => {
    onChange(changeJoin(definition, index, changes));
  };
  const changePair = (at: number, side: "left_columns" | "right_columns", value: string) => {
    change({ [side]: join[side].with(at, value) });
  };
  const [left, right] = [tables.table(left_alias), tables.table(alias)];
  const isWaiting = [...left_columns, ...right_columns].includes("");
  const earlier = usesOf(definition).slice(0, index + 1);
  return (
    <Item
      section="joins"
      part={`joins[${String(index)}]`}
      name={alias}
      text={
        <>
          <Icon name={list === undefined ? "link" : "list"} size={14} />
          {alias}
          {alias !== table && <small>{table}</small>}
          {list !== undefined && <small className={styles.kind}>list</small>}
          <PublicMark status={publicTables?.statusOf(join.schema, table) ?? "no"} />
        </>
      }
      waitsFor={isWaiting ? "Choose the columns that connect the two tables." : undefined}
      note={
        isWaiting || right === undefined || multiplies === undefined
          ? undefined
          : multiplies
            ? `Several rows can match each row of ${left_alias}, which is then repeated.`
            : `${type === "inner" ? "Exactly" : "At most"} one for each row of ${left_alias}.`
      }
      onRemove={() => {
        onChange(removeJoin(definition, index, tables));
      }}
    >
      {right === undefined && (
        <Picker
          label="Search tables"
          groups={tableGroups(catalog, publicTables)}
          empty="The connection cannot read any table."
          onChoose={(key) => {
            const found = tableOf(catalog, key);
            if (found !== undefined) {
              const repaired: Join = {
                alias,
                schema: found.schema,
                table: found.table.name,
                type,
                left_alias,
                left_columns,
                right_columns,
              };
              onChange({ ...definition, joins: definition.joins.with(index, repaired) });
            }
          }}
          trigger={(props) => <Button {...props}>Use another table</Button>}
        />
      )}
      {earlier.length > 1 && (
        <Select
          name="left"
          label="Belongs to"
          value={left_alias}
          options={earlier.map((use) => ({ value: use.alias, label: use.alias }))}
          onChange={(event) => {
            const next = event.target.value;
            change({ left_alias: next, left_columns: left_columns.map(() => "") });
          }}
        />
      )}
      {left_columns.map((column, at) => (
        <div key={at} className={styles.pair}>
          <Select
            name={`left-${String(at)}`}
            label={at === 0 ? `Where ${left_alias}` : `and ${left_alias}`}
            value={column}
            options={columnOptions(left, column)}
            onChange={(event) => {
              changePair(at, "left_columns", event.target.value);
            }}
          />
          <Select
            name={`right-${String(at)}`}
            label={`is the same as ${alias}`}
            value={right_columns[at] ?? ""}
            options={columnOptions(right, right_columns[at] ?? "")}
            onChange={(event) => {
              changePair(at, "right_columns", event.target.value);
            }}
          />
          {left_columns.length > 1 && (
            <IconButton
              icon="close"
              label={`Remove ${column}`}
              onClick={() => {
                change({ left_columns: left_columns.toSpliced(at, 1), right_columns: right_columns.toSpliced(at, 1) });
              }}
            />
          )}
        </div>
      ))}
      <Button
        variant="quiet"
        icon="plus"
        className={styles.start}
        onClick={() => {
          change({
            left_columns: [...left_columns, ""],
            right_columns: [...right_columns, ""],
          });
        }}
      >
        Another pair of columns
      </Button>
      <Checkbox
        name="only-matches"
        label={`Leave out rows of ${left_alias} without a match`}
        checked={type === "inner"}
        onChange={(event) => {
          change({ type: event.target.checked ? "inner" : "left" });
        }}
      />
    </Item>
  );
}
