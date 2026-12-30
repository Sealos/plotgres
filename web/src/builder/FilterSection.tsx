import { DeclarationFields } from "../editor/Parameters";
import { ListSettings } from "../lists/ListSettings";
import { listsOfDraft } from "../lists/load";
import { useSession } from "../session/session";
import type { TypeCategory } from "../sql/catalog";
import { type Choices, type ChoiceSource, sourceFor } from "../sql/choices";
import { labelOf, type ParameterDeclaration } from "../sql/parameters";
import { readList, writeList } from "../sql/several";
import { Button, Checkbox, Select } from "../ui";
import styles from "./BuilderPanel.module.css";
import { type OperatorOption, optionsOf, parameterTypes } from "./choices";
import { useBuilding } from "./context";
import {
  addFilter,
  changeFilter,
  comparableColumns,
  type Definition,
  type Field,
  type Filter,
  filterUnits,
  isUnfinished,
  joinFilter,
  missingIn,
  newFilter,
  type Operator,
  parameterName,
  removeFilter,
  type Tables,
  usesOf,
} from "./definition";
import { columnGroups, fieldOf } from "./fields";
import { FieldSettings } from "./FieldSettings";
import { Item, Section } from "./Item";
import { Operands } from "./Operands";
import { Picker } from "./Picker";
import { conditionName, fieldName, filterName, filterValue, keyName, operatorName } from "./words";

const firstOperators: Partial<Record<TypeCategory, Operator>> = {
  text: "contains",
  enum: "in",
  date: "in_period",
  timestamp: "in_period",
};

/** What is asked first about a field, if the server offers it. */
function firstOperator(tables: Tables, field: Field, options: readonly OperatorOption[]): Operator {
  const wanted = tables.values(field).length > 0 ? "in" : firstOperators[tables.category(field)];
  return options.find(({ operator }) => operator === wanted)?.operator ?? options[0]?.operator ?? "is_not_empty";
}

/** The operands that another operator can keep. A period is no day, and a day no period. */
function keepOperands(
  { operator, operands }: Filter,
  { operator: next, operands: count }: OperatorOption,
): readonly string[] {
  if ((operator === "in_period") !== (next === "in_period")) {
    return [];
  }
  const kept = operands.slice(0, { none: 0, one: 1, two: 2, many: Infinity }[count]);
  // Only a list can have the empty text as a value. Elsewhere it means that there is none yet.
  return count !== "many" && kept.every((value) => value === "") ? [] : kept;
}

/** Adds a filter on the column of a key, beside another one or on its own, and opens it. */
function useAdding() {
  const { definition, onChange, tables, choices, setOpen } = useBuilding();
  return (key: string, beside?: number) => {
    const field = fieldOf(key);
    const operator = firstOperator(tables, field, optionsOf(choices, tables, field)?.operators ?? []);
    const added = addFilter(
      definition,
      newFilter({ ...field, operator, operands: tables.category(field) === "boolean" ? ["true"] : [] }),
      beside,
    );
    onChange(added.definition);
    setOpen(`filters[${String(added.at)}]`, true);
  };
}

/** What stands between filters that count as one. It is the other word than between the rest. */
const insideWord = ({ match_any: matchAny }: Pick<Definition, "match_any">) => (matchAny ? "and" : "or");

/** A button for a filter that counts together with another one. */
function AddBeside({ index }: { index: number }) {
  const { definition, tables } = useBuilding();
  const add = useAdding();
  const label = definition.match_any ? "And another filter" : "Or another filter";
  return (
    <Picker
      label={label}
      groups={columnGroups(definition, tables)}
      empty="There is no column."
      onChoose={(key) => {
        add(key, index);
      }}
      trigger={(props) => (
        <Button {...props} variant="quiet" icon="plus" className={styles.start}>
          {label}
        </Button>
      )}
    />
  );
}

export function FilterSection() {
  const { definition, onChange, tables } = useBuilding();
  const add = useAdding();
  const { filters, match_any: matchAny } = definition;
  const units = filterUnits(filters);
  return (
    <Section
      section="filters"
      title="Filter"
      add="Add a filter"
      groups={columnGroups(definition, tables)}
      empty="There is no column."
      onAdd={(key) => {
        add(key);
      }}
    >
      {units.length > 1 && (
        <label className={styles.match}>
          Rows have to match
          <select
            className={styles.direction}
            value={matchAny ? "any" : "all"}
            onChange={(event) => {
              onChange({ ...definition, match_any: event.target.value === "any" });
            }}
          >
            <option value="all">all of these</option>
            <option value="any">any of these</option>
          </select>
        </label>
      )}
      {filters.length > 0 && (
        <ul className={styles.items}>
          {units.map((unit) => {
            const items = unit.flatMap((index) => {
              const filter = filters[index];
              return filter === undefined
                ? []
                : [<FilterItem key={index} filter={filter} index={index} isGrouped={unit.length > 1} />];
            });
            const [first = 0] = unit;
            return items.length === 1 ? (
              items
            ) : (
              <li key={`group ${String(first)}`} className={styles.group}>
                <div role="group" aria-label={`Filters joined with ${insideWord(definition)}`}>
                  <ul className={styles.items} data-between={insideWord(definition)}>
                    {items}
                  </ul>
                  <AddBeside index={first} />
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </Section>
  );
}

function FilterItem({ filter, index, isGrouped }: { filter: Filter; index: number; isGrouped: boolean }) {
  const { definition, onChange, tables, choices, declarations, setOpen } = useBuilding();
  const category = tables.category(filter);
  const operators = optionsOf(choices, tables, filter)?.operators ?? [];
  const option = operators.find(({ operator }) => operator === filter.operator);
  const label = (parameter: string) => {
    const declaration = declarations.find(({ name }) => name === parameter);
    return declaration === undefined ? parameter : labelOf(declaration);
  };
  const change = (changes: Partial<Filter>) => {
    onChange(changeFilter(definition, index, changes));
  };
  const changeField = (changes: Partial<Field>) => {
    const next = { ...filter, ...changes };
    const possible = optionsOf(choices, tables, next)?.operators ?? [];
    const same = possible.find(({ operator }) => operator === next.operator);
    // The type of a column that is gone is not known, and its replacement usually has the same.
    const isRepair = tables.table(filter.alias) !== undefined && tables.column(filter) === undefined;
    const type = declarations.find(({ name }) => name === filter.parameter)?.type;
    const takes =
      type === undefined || same === undefined || parameterTypes(same, tables.column(next)?.type ?? "").includes(type);
    const keepsList = filter.list !== "" && (isRepair || tables.category(next) === category);
    if (
      keepsList ||
      (same !== undefined && filter.list === "" && (isRepair ? takes : tables.category(next) === category))
    ) {
      change(changes);
    } else {
      change({
        ...changes,
        operator: firstOperator(tables, next, possible),
        operands: [],
        parameter: "",
        list: "",
        list_column: "",
      });
    }
  };
  /** The lists with a column that this one can be compared with. */
  const fitting = (choices?.lists ?? []).filter((list) => comparableColumns(list, category).length > 0);
  /** Whether another condition takes the same parameter. */
  const keepsParameter = (next: OperatorOption) => {
    const known = declarations.find(({ name }) => name === filter.parameter);
    return (
      known !== undefined &&
      (known.multiple === true) === (next.several === true) &&
      parameterTypes(next, tables.column(filter)?.type ?? "").includes(known.type)
    );
  };
  const values = comparesWhole.has(filter.operator) ? tables.values(filter) : [];
  const source = useColumnValues(filter, category, values.length > 0);
  const isWaiting = isUnfinished(filter);
  /** Those with which it can count together. In a group, the first one stands for the others. */
  const others = filterUnits(definition.filters)
    .map((unit) => unit.filter((at) => at !== index))
    .filter((unit) => unit.length > 0);
  const present = isGrouped
    ? definition.filters.findIndex(({ group }, at) => at !== index && group === filter.group)
    : -1;
  const nameAt = (at: number) => {
    const other = definition.filters[at];
    return other === undefined ? "" : filterName(other, definition, tables.category(other), label);
  };
  const isNullable = tables.column(filter)?.nullable === true;
  return (
    <Item
      section="filters"
      part={`filters[${String(index)}]`}
      name={filterName(filter, definition, category, label)}
      text={
        <span className={styles.words}>
          {fieldName(filter, definition)} <span className={styles.muted}>{conditionName(filter, category)}</span>{" "}
          <strong>{filterValue(filter, label)}</strong>
        </span>
      }
      waitsFor={isWaiting ? `Not applied: enter ${missingIn(filter)}.` : undefined}
      onRemove={() => {
        onChange(removeFilter(definition, index));
      }}
    >
      <FieldSettings field={filter} onChange={changeField} />
      {operators.length > 0 && (
        <Select
          name="operator"
          label="Condition"
          value={filter.list === "" ? filter.operator : `${listPrefix}${filter.operator}`}
          options={[
            ...(filter.list === "" && option === undefined
              ? [{ value: filter.operator, label: operatorName(filter.operator, category) }]
              : []),
            ...operators.map(({ operator }) => ({ value: operator, label: operatorName(operator, category) })),
            ...(filter.list !== "" || fitting.length > 0
              ? listOperators.map(({ operator, label }) => ({ value: `${listPrefix}${operator}`, label }))
              : []),
          ]}
          hint={
            option?.keeps_empty === true && filter.operator !== "is_empty" && isNullable
              ? "Rows without a value stay too."
              : undefined
          }
          onChange={(event) => {
            const inList = listOperators.find(({ operator }) => `${listPrefix}${operator}` === event.target.value);
            if (inList !== undefined) {
              const [first] = fitting;
              change({
                operator: inList.operator,
                operands: [],
                parameter: "",
                ...(filter.list === "" && first !== undefined
                  ? { list: first.name, list_column: comparableColumns(first, category)[0] ?? "" }
                  : {}),
              });
              return;
            }
            const next = operators.find(({ operator }) => operator === event.target.value);
            if (next !== undefined) {
              const keeps = keepsParameter(next);
              // A parameter that does not fit leaves its default behind, so that the filter still does something.
              const { defaultValue, multiple } = declarations.find(({ name }) => name === filter.parameter) ?? {
                defaultValue: null,
              };
              const fixed = defaultValue === null ? [] : multiple === true ? readList(defaultValue) : [defaultValue];
              change({
                operator: next.operator,
                operands: keeps
                  ? []
                  : keepOperands(filter.parameter === "" ? filter : { ...filter, operands: fixed }, next),
                parameter: keeps ? filter.parameter : "",
                list: "",
                list_column: "",
              });
            }
          }}
        />
      )}
      {filter.list !== "" && <ListFields filter={filter} category={category} change={change} />}
      {option !== undefined && filter.list === "" && filter.parameter === "" && (
        <Operands
          name={fieldName(filter, definition)}
          category={tables.element(filter)}
          exactTime={category === "range"}
          values={values}
          isPeriod={filter.operator === "in_period"}
          source={source}
          count={option.operands}
          operands={filter.operands}
          onChange={(operands) => {
            change({ operands });
          }}
        />
      )}
      {(option?.parameter_types ?? []).length > 0 && option !== undefined && filter.list === "" && (
        <ParameterSettings filter={filter} option={option} change={change} />
      )}
      {others.length > 0 && (
        <Select
          name="beside"
          label={`Joined with “${insideWord(definition)}” to`}
          value={String(present)}
          options={[
            { value: "-1", label: "No other filter" },
            ...others.map((unit) => ({
              value: String(unit[0]),
              label: unit.map((at) => nameAt(at)).join(` ${insideWord(definition)} `),
            })),
          ]}
          onChange={(event) => {
            const beside = Number(event.target.value);
            const joined = joinFilter(definition, index, beside < 0 ? undefined : beside);
            onChange(joined.definition);
            setOpen(`filters[${String(joined.at)}]`);
          }}
        />
      )}
      {!isGrouped && <AddBeside index={index} />}
    </Item>
  );
}

/** Conditions that compare with a pasted list are chosen like the others, and are "in" and "not in" with a list. */
const listPrefix = "list ";
const listOperators = [
  { operator: "in", label: "is in a list" },
  { operator: "not_in", label: "is not in a list" },
] as const;

/** Which list, and which of its columns. */
function ListFields({
  filter,
  category,
  change,
}: {
  filter: Filter;
  category: TypeCategory;
  change: (changes: Partial<Filter>) => void;
}) {
  const lists = useBuilding().choices?.lists ?? [];
  const chosen = lists.find(({ name }) => name === filter.list);
  const columns = chosen === undefined ? [] : comparableColumns(chosen, category);
  const isMissing = (name: string, all: readonly string[]) =>
    all.includes(name) ? [] : [{ value: name, label: name === "" ? "Choose" : `${name} (missing)` }];
  return (
    <>
      <Select
        name="list"
        label="List"
        value={filter.list}
        options={[
          ...isMissing(
            filter.list,
            lists.map(({ name }) => name),
          ),
          ...lists.map(({ name }) => ({ value: name, label: name })),
        ]}
        onChange={(event) => {
          const next = lists.find(({ name }) => name === event.target.value);
          if (next !== undefined) {
            const possible = comparableColumns(next, category);
            change({
              list: next.name,
              list_column: possible.includes(filter.list_column) ? filter.list_column : (possible[0] ?? ""),
            });
          }
        }}
      />
      <Select
        name="list-column"
        label="Column of the list"
        value={filter.list_column}
        options={[...isMissing(filter.list_column, columns), ...columns.map((name) => ({ value: name, label: name }))]}
        hint={
          chosen !== undefined && columns.length === 0
            ? "No column of this list has the same type. Replace the list and choose another type for its column."
            : undefined
        }
        onChange={(event) => {
          change({ list_column: event.target.value });
        }}
      />
    </>
  );
}

/** Types with values that people know by their look, so that a list of them helps. */
const listed = new Set<TypeCategory>(["text", "number", "uuid"]);
/** The conditions that need a whole value. The others look for a part of one, or for more and less. */
const comparesWhole = new Set<Operator>(["equals", "not_equals", "in", "not_in", "includes", "not_includes"]);

/** The values that a column has now, for its own filter. Those that the schema allows are known already. */
function useColumnValues(filter: Filter, category: TypeCategory, isKnown: boolean): ChoiceSource | undefined {
  const { api } = useSession();
  const { connectionId, definition } = useBuilding();
  // The values of a question are not asked for.
  const use = usesOf(definition).find(({ alias }) => alias === filter.alias);
  if (
    use === undefined ||
    use.schema === "" ||
    filter.json_type !== "" ||
    isKnown ||
    !listed.has(category) ||
    !comparesWhole.has(filter.operator)
  ) {
    return undefined;
  }
  const choices: Choices = { from: "column", schema: use.schema, table: use.table, value_column: filter.column };
  const parameter = { name: "value", label: "", type: "text" as const, defaultValue: null, required: false, choices };
  return sourceFor(
    parameter,
    [],
    {},
    listsOfDraft(api, connectionId, [
      { name: "value", label: "", type: "text", default_value: null, required: false, choices },
    ]),
  );
}

const newParameter = "\0new";

/** Lets whoever looks at the question give the value. */
function ParameterSettings({
  filter,
  option,
  change,
}: {
  filter: Filter;
  option: OperatorOption;
  change: (changes: Partial<Filter>) => void;
}) {
  const { connectionId, declarations, onDeclarationsChange, tables, definition } = useBuilding();
  const types = parameterTypes(option, tables.column(filter)?.type ?? "");
  const [type] = types;
  if (type === undefined) {
    return null;
  }
  const used = new Set(definition.filters.map(({ parameter }) => parameter));
  const others = declarations.filter(
    (declaration) =>
      used.has(declaration.name) &&
      types.includes(declaration.type) &&
      (declaration.multiple === true) === (option.several === true),
  );
  const declaration = declarations.find(({ name }) => name === filter.parameter);
  const declare = (changed: ParameterDeclaration) => {
    onDeclarationsChange(declarations.map((known) => (known.name === changed.name ? changed : known)));
  };
  const base = filter.json_path.at(-1) ?? (filter.formula === "" ? filter.column : filter.formula);
  const add = () => {
    const name = parameterName(base, new Set(declarations.map((known) => known.name)));
    // The value so far is the default, so the answer stays the same.
    const value = option.several === true ? writeList(filter.operands) : (filter.operands[0] ?? "");
    const fitting = /[T ]\d/.test(value) && types.includes("timestamp") ? "timestamp" : type;
    onDeclarationsChange([
      ...declarations,
      {
        name,
        label: keyName(base),
        type: fitting,
        defaultValue: value === "" ? null : value,
        required: false,
        ...(option.several === true ? { multiple: true } : {}),
      },
    ]);
    change({ parameter: name, operands: [] });
  };
  return (
    <>
      <Checkbox
        name="asks"
        label="Ask for this value each time"
        checked={filter.parameter !== ""}
        onChange={(event) => {
          if (event.target.checked) {
            add();
          } else {
            const value = declaration?.defaultValue ?? "";
            change({
              parameter: "",
              operands: option.several === true ? readList(value) : value === "" ? [] : [value],
            });
          }
        }}
      />
      {filter.parameter !== "" && (
        <div className={styles.parameter}>
          {others.some(({ name }) => name !== filter.parameter) && (
            <Select
              name="parameter"
              label="Together with"
              value={filter.parameter}
              options={[
                ...others.map((each) => ({ value: each.name, label: labelOf(each) })),
                { value: newParameter, label: "Its own value" },
              ]}
              onChange={(event) => {
                if (event.target.value === newParameter) {
                  add();
                } else {
                  change({ parameter: event.target.value });
                }
              }}
            />
          )}
          {declaration !== undefined && (
            <DeclarationFields
              parameter={declaration}
              types={types}
              maySeveral={false}
              withoutValue="Without a value, this filter is left out."
              onChange={declare}
              list={
                <ListSettings
                  parameter={declaration}
                  others={declarations.filter(({ name }) => used.has(name) && name !== declaration.name)}
                  connectionId={connectionId}
                  onChange={(choices) => {
                    declare({ ...declaration, choices });
                  }}
                />
              }
            />
          )}
        </div>
      )}
    </>
  );
}
