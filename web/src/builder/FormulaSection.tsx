import { useState } from "react";

import { Button, Checkbox, IconButton, TextField } from "../ui";
import styles from "./BuilderPanel.module.css";
import { noticesAt } from "./choices";
import { useBuilding } from "./context";
import {
  addFormula,
  type Arithmetic,
  changeFormula,
  cutName,
  type Formula,
  type FormulaOperand,
  maxFormulas,
  maxOperands,
  newOperand,
  removeFormula,
} from "./definition";
import { fieldKey, fieldOf, formulaGroups, tableColumns } from "./fields";
import own from "./FormulaSection.module.css";
import { Item } from "./Item";
import { JsonPath } from "./JsonPath";
import { arithmeticSymbols, fieldName, formulaWords } from "./words";

/** The numbers that are made of others. It is there only once somebody wants one, so that a first question stays simple. */
export function FormulaSection() {
  const { definition, onChange, tables, setOpen, sectionId } = useBuilding();
  const { formulas } = definition;
  const id = sectionId("formulas");
  if (formulas.length === 0) {
    return null;
  }
  return (
    <section aria-labelledby={`${id}-title`} className={styles.section}>
      <header>
        <h2 id={`${id}-title`}>Formulas</h2>
        <Button
          id={id}
          variant="quiet"
          icon="plus"
          aria-disabled={formulas.length >= maxFormulas}
          onClick={() => {
            if (formulas.length < maxFormulas) {
              onChange(addFormula(definition, tables).definition);
              setOpen(`formulas[${String(formulas.length)}]`, true);
            }
          }}
        >
          Add a formula
        </Button>
      </header>
      <ul className={styles.items}>
        {formulas.map((formula, index) => (
          <FormulaItem key={index} formula={formula} index={index} />
        ))}
      </ul>
    </section>
  );
}

function FormulaItem({ formula, index }: { formula: Formula; index: number }) {
  const { definition, onChange, tables, problems } = useBuilding();
  const { name, operands } = formula;
  const part = `formulas[${String(index)}]`;
  const change = (changes: Partial<Formula>) => {
    onChange(changeFormula(definition, index, changes));
  };
  // What uses the formula knows it by its name. So one that is empty or taken stays in the field until it is another one.
  const [typed, setTyped] = useState<string>();
  const isFree = (text: string) =>
    text.trim() !== "" &&
    cutName(text) === text &&
    !definition.formulas.some((each, at) => at !== index && each.name === text);
  const words = formulaWords(formula, definition);
  const uses = [
    ...definition.columns,
    ...definition.filters,
    ...definition.formulas.flatMap((each) => each.operands),
  ].filter((field) => field.formula === name).length;
  return (
    <Item
      section="formulas"
      part={part}
      name={`the formula ${name}`}
      text={
        <span className={styles.words}>
          {name} <span className={styles.muted}>= {words}</span>
        </span>
      }
      note={uses === 0 ? "Not used yet. Choose it where you add a column, a filter or a calculation." : undefined}
      onRemove={() => {
        onChange(removeFormula(definition, index, tables));
      }}
    >
      <ol className={own.operands}>
        {operands.map((operand, at) => (
          <OperandItem
            key={at}
            operand={operand}
            at={at}
            earlier={definition.formulas.slice(0, index)}
            onChange={(changes) => {
              change({ operands: operands.with(at, { ...operand, ...changes }) });
            }}
            onRemove={
              operands.length <= 2
                ? undefined
                : () => {
                    change({
                      operands: operands
                        .toSpliced(at, 1)
                        .map((each, position) => (position === 0 ? { ...each, operator: "" } : each)),
                    });
                  }
            }
          />
        ))}
      </ol>
      <Button
        variant="quiet"
        icon="plus"
        className={styles.start}
        aria-disabled={operands.length >= maxOperands}
        onClick={() => {
          if (operands.length < maxOperands) {
            change({ operands: [...operands, newOperand({ operator: "times", number: "1" })] });
          }
        }}
      >
        Another value
      </Button>
      {operands.length > 2 && (
        <p
          className={own.order}
        >{`Calculated from top to bottom: ${words}. For a different order, create a formula for a part and use it here.`}</p>
      )}
      <TextField
        name="formula-name"
        label="Name"
        autoComplete="off"
        value={typed ?? name}
        error={
          typed === undefined
            ? noticesAt(problems, `${part}.name`)[0]?.message
            : `Enter a name that no other formula has. Until then it is ${name}.`
        }
        onChange={(event) => {
          const text = event.target.value;
          if (isFree(text)) {
            setTyped(undefined);
            change({ name: text });
          } else {
            setTyped(text);
          }
        }}
        onBlur={() => {
          setTyped(undefined);
        }}
      />
    </Item>
  );
}

const numberKey = "\0number";

const operatorWords: Record<Arithmetic, string> = {
  plus: "plus",
  minus: "minus",
  times: "times",
  divide: "divided by",
};

interface OperandItemProps {
  operand: FormulaOperand;
  at: number;
  earlier: readonly Formula[];
  onChange: (changes: Partial<FormulaOperand>) => void;
  /** Absent while there are only two. */
  onRemove: (() => void) | undefined;
}

function OperandItem({ operand, at, earlier, onChange, onRemove }: OperandItemProps) {
  const { definition, tables } = useBuilding();
  const { operator, number, empty_as_zero: emptyAsZero } = operand;
  const isNumber = operand.column === "" && operand.formula === "";
  const key = isNumber ? numberKey : fieldKey(operand);
  const isJson = (category: string) => category === "json" || category === "jsonb";
  const groups = [
    ...tableColumns(definition, tables, (field) => {
      const category = tables.category(field);
      return category === "number" || isJson(category);
    }),
    ...formulaGroups({ joins: definition.joins, formulas: earlier }),
  ];
  const isKnown = isNumber || groups.some(({ options }) => options.some((option) => option.key === key));
  const label = `Value ${String(at + 1)}`;
  const inJson =
    !isNumber && operand.formula === "" && isJson(tables.category({ ...operand, json_type: "", json_path: [] }));
  const join = definition.joins.find(({ alias }) => alias === operand.alias);
  const canBeEmpty =
    !isNumber &&
    operator !== "divide" &&
    (operand.formula !== "" || inJson || join !== undefined || tables.column(operand)?.nullable === true);
  return (
    <li className={own.operand}>
      <div className={own.line}>
        <div className={own.fields}>
          {operator !== "" && (
            <select
              aria-label={`Before value ${String(at + 1)}`}
              className={own.operator}
              value={operator}
              onChange={(event) => {
                onChange({ operator: event.target.value as Arithmetic });
              }}
            >
              {Object.entries(operatorWords).map(([value, words]) => (
                <option key={value} value={value}>{`${arithmeticSymbols[value as Arithmetic]} ${words}`}</option>
              ))}
            </select>
          )}
          <select
            aria-label={label}
            className={own.value}
            value={key}
            data-autofocus={at === 0 || undefined}
            onChange={(event) => {
              const chosen = event.target.value;
              onChange(newOperand({ operator, ...(chosen === numberKey ? { number: "1" } : fieldOf(chosen)) }));
            }}
          >
            {!isKnown && <option value={key}>{`${fieldName(operand, definition)} (missing)`}</option>}
            {groups.map((group) => (
              <optgroup key={group.label} label={group.label}>
                {group.options.map((option) => (
                  <option key={option.key} value={option.key}>
                    {option.label}
                  </option>
                ))}
              </optgroup>
            ))}
            <option value={numberKey}>A number</option>
          </select>
          {isNumber && (
            <input
              aria-label={`Number of value ${String(at + 1)}`}
              className={own.number}
              inputMode="decimal"
              autoComplete="off"
              value={number}
              onChange={(event) => {
                onChange({ number: event.target.value.trim().replace(",", ".") });
              }}
            />
          )}
        </div>
        {onRemove !== undefined && (
          <IconButton icon="close" label={`Remove value ${String(at + 1)}`} onClick={onRemove} />
        )}
      </div>
      {inJson && (
        <JsonPath
          field={operand}
          onChange={(changes) => {
            // Only a number can be calculated with, and one bad value should not stop everything.
            const hasPath = changes.json_path.length > 0;
            onChange({ json_path: changes.json_path, json_type: hasPath ? "number" : "", json_lenient: hasPath });
          }}
          isNumber
        />
      )}
      {canBeEmpty && (
        <Checkbox
          name={`empty-as-zero-${String(at)}`}
          label="Count a missing value as 0"
          checked={emptyAsZero}
          onChange={(event) => {
            onChange({ empty_as_zero: event.target.checked });
          }}
        />
      )}
    </li>
  );
}
