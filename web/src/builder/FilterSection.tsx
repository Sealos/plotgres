import { DeclarationFields } from "../editor/Parameters";
import type { TypeCategory } from "../sql/catalog";
import { labelOf, type ParameterDeclaration } from "../sql/parameters";
import { Checkbox, Select } from "../ui";
import styles from "./BuilderPanel.module.css";
import { type OperatorOption, optionsOf, parameterTypes } from "./choices";
import { useBuilding } from "./context";
import { changeFilter, type Field, type Filter, newFilter, type Operator, parameterName } from "./definition";
import { columnGroups, fieldOf } from "./fields";
import { FieldSettings } from "./FieldSettings";
import { Item, Section } from "./Item";
import { Operands } from "./Operands";
import { fieldName, filterName, filterValue, keyName, operatorName } from "./words";

const firstOperators: Partial<Record<TypeCategory, Operator>> = {
  text: "contains",
  enum: "in",
  date: "greater_or_equal",
  timestamp: "greater_or_equal",
};

/** What is asked first about a type, if the server offers it. */
function firstOperator(category: TypeCategory, options: readonly OperatorOption[]): Operator {
  const wanted = firstOperators[category];
  return options.find(({ operator }) => operator === wanted)?.operator ?? options[0]?.operator ?? "is_not_empty";
}

/** The operands that another operator can keep. */
function keepOperands(operands: readonly string[], count: OperatorOption["operands"]): readonly string[] {
  return operands.slice(0, { none: 0, one: 1, two: 2, many: Infinity }[count]);
}

export function FilterSection() {
  const { definition, onChange, tables, choices, setOpen } = useBuilding();
  const { filters } = definition;
  return (
    <Section
      section="filters"
      title="Filter"
      add="Add a filter"
      groups={columnGroups(definition, tables)}
      empty="There is no column."
      onAdd={(key) => {
        const field = fieldOf(key);
        const category = tables.category(field);
        const operator = firstOperator(category, optionsOf(choices, tables, field)?.operators ?? []);
        onChange({ ...definition, filters: [...filters, newFilter({ ...field, operator, operands: category === "boolean" ? ["true"] : [] })] });
        setOpen(`filters[${String(filters.length)}]`, true);
      }}
    >
      {filters.length > 0 && (
        <ul className={styles.items}>
          {filters.map((filter, index) => <FilterItem key={index} filter={filter} index={index} />)}
        </ul>
      )}
    </Section>
  );
}

function FilterItem({ filter, index }: { filter: Filter; index: number }) {
  const { definition, onChange, tables, choices, declarations } = useBuilding();
  const category = tables.category(filter);
  const operators = optionsOf(choices, tables, filter)?.operators ?? [];
  const option = operators.find(({ operator }) => operator === filter.operator);
  const label = (parameter: string) => {
    const declaration = declarations.find(({ name }) => name === parameter);
    return declaration === undefined ? parameter : labelOf(declaration);
  };
  const change = (changes: Partial<Filter>) => { onChange(changeFilter(definition, index, changes)); };
  const changeField = (changes: Partial<Field>) => {
    const next = { ...filter, ...changes };
    const possible = optionsOf(choices, tables, next)?.operators ?? [];
    const same = possible.find(({ operator }) => operator === next.operator);
    // The type of a column that is gone is not known, and its replacement usually has the same.
    const isRepair = tables.table(filter.alias) !== undefined && tables.column(filter) === undefined;
    const type = declarations.find(({ name }) => name === filter.parameter)?.type;
    const takes = type === undefined || same === undefined || parameterTypes(same, tables.column(next)?.type ?? "").includes(type);
    if (same !== undefined && (isRepair ? takes : tables.category(next) === category)) {
      change(changes);
    } else {
      change({ ...changes, operator: firstOperator(tables.category(next), possible), operands: [], parameter: "" });
    }
  };
  const isWaiting = option !== undefined && option.operands !== "none" && filter.parameter === "" && filter.operands.length === 0;
  const isNullable = tables.column(filter)?.nullable === true;
  return (
    <Item
      section="filters"
      part={`filters[${String(index)}]`}
      name={filterName(filter, definition, category, label)}
      text={
        <span className={styles.words}>
          {fieldName(filter, definition)} <span className={styles.muted}>{operatorName(filter.operator, category)}</span>{" "}
          <strong>{filterValue(filter, label)}</strong>
        </span>
      }
      waitsFor={isWaiting ? "Enter a value to apply this filter." : undefined}
      onRemove={() => { onChange({ ...definition, filters: definition.filters.toSpliced(index, 1) }); }}
    >
      <FieldSettings field={filter} onChange={changeField} />
      {operators.length > 0 && (
        <Select
          name="operator"
          label="Condition"
          value={filter.operator}
          options={[
            ...(option === undefined ? [{ value: filter.operator, label: operatorName(filter.operator, category) }] : []),
            ...operators.map(({ operator }) => ({ value: operator, label: operatorName(operator, category) })),
          ]}
          hint={option?.keeps_empty === true && filter.operator !== "is_empty" && isNullable ? "Rows without a value stay too." : undefined}
          onChange={(event) => {
            const next = operators.find(({ operator }) => operator === event.target.value);
            if (next !== undefined) {
              const takesParameter = next.operands === "one";
              change({
                operator: next.operator,
                operands: keepOperands(filter.operands, next.operands),
                parameter: takesParameter ? filter.parameter : "",
              });
            }
          }}
        />
      )}
      {option !== undefined && filter.parameter === "" && (
        <Operands
          name={fieldName(filter, definition)}
          category={tables.element(filter)}
          exactTime={category === "range"}
          values={tables.values(filter)}
          count={option.operands}
          operands={filter.operands}
          onChange={(operands) => { change({ operands }); }}
        />
      )}
      {option?.operands === "one" && <ParameterSettings filter={filter} option={option} change={change} />}
    </Item>
  );
}

const newParameter = "\0new";

/** Lets whoever looks at the question give the value. */
function ParameterSettings({ filter, option, change }: { filter: Filter; option: OperatorOption; change: (changes: Partial<Filter>) => void }) {
  const { declarations, onDeclarationsChange, tables, definition } = useBuilding();
  const types = parameterTypes(option, tables.column(filter)?.type ?? "");
  const [type] = types;
  if (type === undefined) {
    return null;
  }
  const used = new Set(definition.filters.map(({ parameter }) => parameter));
  const others = declarations.filter((declaration) => used.has(declaration.name) && types.includes(declaration.type));
  const declaration = declarations.find(({ name }) => name === filter.parameter);
  const declare = (changed: ParameterDeclaration) => {
    onDeclarationsChange(declarations.map((known) => (known.name === changed.name ? changed : known)));
  };
  const add = () => {
    const name = parameterName(filter.json_path.at(-1) ?? filter.column, new Set(declarations.map((known) => known.name)));
    // The value so far is the default, so the answer stays the same.
    const [value = ""] = filter.operands;
    const fitting = /[T ]\d/.test(value) && types.includes("timestamp") ? "timestamp" : type;
    onDeclarationsChange([
      ...declarations,
      { name, label: keyName(filter.json_path.at(-1) ?? filter.column), type: fitting, defaultValue: value === "" ? null : value, required: false },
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
            change({ parameter: "", operands: value === "" ? [] : [value] });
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
                { value: newParameter, label: "A value of its own" },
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
            <DeclarationFields parameter={declaration} types={types} maySeveral={false} withoutValue="Without a value, this filter is left out." onChange={declare} />
          )}
        </div>
      )}
    </>
  );
}
