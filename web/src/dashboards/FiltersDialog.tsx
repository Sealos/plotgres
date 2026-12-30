import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";

import type { Filter, Question } from "../api/types";
import { typeOptions, ValueField } from "../editor/Parameters";
import { ListSettings, problemWithList } from "../lists/ListSettings";
import { useSession } from "../session/session";
import { canBeSeveral, canHaveList, type ParameterType, problemWith } from "../sql/parameters";
import { fromSeveral, readList, toSeveral, writeList } from "../sql/several";
import { describeValue } from "../sql/values";
import { Button, Checkbox, Dialog, Form, Icon, Select, TextField, textOf } from "../ui";
import { nameOf } from "./CardFrame";
import {
  feedsInto,
  type FilterState,
  listFrom,
  namesOfCards,
  outdatedCards,
  putFilter,
  removeFilter,
  suggestFilter,
  targetsOn,
  titleOfFilter,
} from "./filters";
import styles from "./FiltersDialog.module.css";

const maxFilters = 20;

interface FiltersDialogProps extends FilterState {
  open: boolean;
  /** Whether the dashboard has changes that are not saved. */
  unsaved: boolean;
  onClose: () => void;
  onChange: (next: FilterState) => void;
}

/** Lists the filters of a dashboard, and says which parameters each one gives its value. */
export function FiltersDialog({ open, onClose, ...props }: FiltersDialogProps) {
  return (
    <Dialog open={open} title="Filters" wide onClose={onClose}>
      <Filters {...props} onClose={onClose} />
    </Dialog>
  );
}

function Filters({ filters, cards, unsaved, onChange, onClose }: Omit<FiltersDialogProps, "open">) {
  /** The filter in the form. */
  const [editing, setEditing] = useState<{ filter: Filter; chosen: readonly string[]; before?: string }>();
  const content = useRef<HTMLDivElement>(null);
  const [changes, setChanges] = useState(0);
  // The button that was pressed is gone. The dialog itself takes care of the first time.
  useEffect(() => {
    if (changes > 0) {
      content.current?.querySelector<HTMLElement>("[data-autofocus]")?.focus();
    }
  }, [changes]);
  const show = (next: typeof editing) => {
    setEditing(next);
    setChanges((count) => count + 1);
  };
  const targets = targetsOn(cards);
  const canAdd = filters.length < maxFilters && targets.length > 0;

  if (editing !== undefined) {
    return (
      <div ref={content}>
        <FilterForm
          {...editing}
          state={{ filters, cards }}
          onCancel={() => {
            show(undefined);
          }}
          onSubmit={(filter, chosen) => {
            onChange(putFilter({ filters, cards }, filter, chosen, editing.before));
            show(undefined);
          }}
        />
      </div>
    );
  }
  return (
    <div ref={content} className={styles.filters}>
      {targets.length === 0 ? (
        <FirstParameter cards={cards} unsaved={unsaved} />
      ) : (
        <p className={styles.help}>
          A filter gives its value to parameters of the questions on this dashboard. Everyone who opens the dashboard
          can change the value.
        </p>
      )}
      {filters.length > 0 && (
        <ul className={styles.list}>
          {filters.map((filter) => {
            const title = titleOfFilter(filter);
            const outdated = outdatedCards(filter, cards);
            const cardsOf = [
              ...new Set(targets.filter((target) => target.filter === filter.name).map(({ card }) => card)),
            ].map(nameOf);
            const { defaultValue, ...several } = toSeveral(filter);
            return (
              <li key={filter.name} aria-label={title}>
                <div>
                  <strong>{title}</strong>
                  <span className={styles.note}>{typeOptions.find(({ value }) => value === filter.type)?.label}</span>
                  <p className={styles.note}>
                    {defaultValue === null
                      ? "No default"
                      : `Default: ${describeValue({ ...filter, ...several }, defaultValue)}`}
                  </p>
                  <p className={styles.note}>
                    {cardsOf.length === 0 ? "No effect on any card yet" : `Changes ${namesOfCards(cardsOf)}`}
                  </p>
                  {filter.locked && (
                    <p className={styles.note}>It also acts on cards that you cannot see, so you cannot change it.</p>
                  )}
                  {outdated.length > 0 && (
                    <p className={styles.warning}>
                      <Icon name="warning" />
                      It does not fit {outdated.join(", ")} any more, because the question changed. Edit it to choose
                      again.
                    </p>
                  )}
                </div>
                {!filter.locked && (
                  <div className={styles.actions}>
                    <Button
                      aria-label={`Edit ${title}`}
                      onClick={() => {
                        const chosen = targets.filter(
                          (target) => target.filter === filter.name && feedsInto(filter, target.parameter),
                        );
                        show({ filter, chosen: chosen.map(({ key }) => key), before: filter.name });
                      }}
                    >
                      Edit
                    </Button>
                    <Button
                      variant="quiet"
                      aria-label={`Remove ${title}`}
                      onClick={() => {
                        onChange(removeFilter({ filters, cards }, filter.name));
                        setChanges((before) => before + 1);
                      }}
                    >
                      Remove
                    </Button>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
      <div className={styles.actions}>
        {canAdd && (
          <Button
            icon="plus"
            data-autofocus
            onClick={() => {
              show(suggestFilter(filters, cards));
            }}
          >
            Add filter
          </Button>
        )}
        <Button variant="quiet" {...(!canAdd ? { "data-autofocus": true } : {})} onClick={onClose}>
          Done
        </Button>
      </div>
    </div>
  );
}

/** What to do while no question here asks for a value, so that no filter could have an effect. */
function FirstParameter({ cards, unsaved }: Pick<FiltersDialogProps, "cards" | "unsaved">) {
  const questions = [
    ...new Map(
      cards.flatMap(({ status, question }) =>
        status === "ready" && question !== undefined ? [[question.id, question] as const] : [],
      ),
    ).values(),
  ];
  if (questions.length === 0) {
    return (
      <p className={styles.help}>
        A filter gives its value to the questions on a dashboard. Add a question to this one first.
      </p>
    );
  }
  const has = (kind: Question["kind"]) => questions.some((question) => question.kind === kind);
  return (
    <div className={styles.first}>
      <p className={styles.help}>
        A filter gives its value to questions that ask for one. No question on this dashboard does yet. Open the one
        that you want to filter:
      </p>
      <ul>
        {questions.map(({ id, name, kind }) => (
          <li key={id}>
            <Link to={`/questions/${id}`}>{name}</Link>
            {has("sql") && has("builder") && (
              <span className={styles.note}> {kind === "sql" ? "in SQL" : "without SQL"}</span>
            )}
          </li>
        ))}
      </ul>
      {has("builder") && (
        <p>
          Without SQL: add a filter to the question, and tick <strong>Ask for this value each time</strong>.
        </p>
      )}
      {has("sql") && (
        <p>
          In SQL: write <code>{"{{country}}"}</code>, or another name, where the value goes.
        </p>
      )}
      {unsaved && (
        <p className={styles.warning}>
          <Icon name="warning" />
          Save this dashboard first. Otherwise you lose its changes when you open a question.
        </p>
      )}
      <p className={styles.help}>Save the question, then come back here to add the filter.</p>
    </div>
  );
}

interface FilterFormProps {
  filter: Filter;
  chosen: readonly string[];
  /** The name that a saved filter has so far. */
  before?: string;
  state: FilterState;
  onCancel: () => void;
  onSubmit: (filter: Filter, chosen: ReadonlySet<string>) => void;
}

function FilterForm({
  filter,
  chosen: chosenBefore,
  before,
  state: { filters, cards },
  onCancel,
  onSubmit,
}: FilterFormProps) {
  const [type, setType] = useState(filter.type);
  const [fallback, setFallback] = useState(toSeveral(filter).defaultValue ?? "");
  const [multiple, setMultiple] = useState(filter.multiple === true);
  const [choices, setChoices] = useState(filter.choices);
  const isTouched = useRef(false);
  const { api } = useSession();
  // A new filter begins with the list of its first parameter.
  const [origin] = useState(() =>
    before === undefined ? targetsOn(cards).find(({ key }) => chosenBefore.includes(key)) : undefined,
  );
  useEffect(() => {
    if (origin?.card.question === undefined) {
      return;
    }
    const controller = new AbortController();
    api.request<Question>(`/api/questions/${origin.card.question.id}`, { signal: controller.signal }).then(
      (question) => {
        const list = listFrom(question, origin.parameter.name, origin.card.mappings);
        if (list !== undefined && !isTouched.current) {
          setChoices(list);
        }
      },
      () => {
        // Then it starts without one.
      },
    );
    return () => {
      controller.abort();
    };
  }, [api, origin]);
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set(chosenBefore));
  const targets = targetsOn(cards);
  const fitting = targets.filter(({ parameter }) => feedsInto({ type, multiple }, parameter));
  const others = targets.length - fitting.length;
  const title = (name: string) => titleOfFilter(filters.find((other) => other.name === name) ?? { name, label: "" });

  const validate = (values: FormData): Record<string, string> => {
    const name = textOf(values, "name").trim();
    const problem = problemWith({ type, multiple }, fallback);
    const missing = canHaveList(type) ? problemWithList(choices) : undefined;
    return {
      ...(!/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(name)
        ? { name: "Use letters without accents, digits and underscores. It cannot start with a digit." }
        : name !== before && filters.some((other) => other.name === name)
          ? { name: "Another filter has this name." }
          : {}),
      ...(problem === undefined ? {} : { default: problem }),
      ...(missing === undefined ? {} : { "filter-list": missing }),
    };
  };

  return (
    <Form
      validate={validate}
      onSubmit={(values) => {
        const fits = new Set(fitting.map(({ key }) => key));
        onSubmit(
          {
            name: textOf(values, "name").trim(),
            label: textOf(values, "label").trim(),
            type,
            ...fromSeveral({ defaultValue: fallback === "" ? null : fallback, multiple }),
            ...(choices === undefined || !canHaveList(type) ? {} : { choices }),
          },
          new Set([...chosen].filter((key) => fits.has(key))),
        );
      }}
    >
      <div className={styles.fields}>
        <TextField
          name="label"
          label="Label"
          optional
          maxLength={200}
          autoComplete="off"
          defaultValue={filter.label}
          data-autofocus
        />
        <TextField
          name="name"
          label="Name in the address"
          autoComplete="off"
          spellCheck={false}
          code
          defaultValue={filter.name}
          {...(before === undefined ? {} : { hint: "Links with the old name lose their value." })}
        />
        <Select
          name="type"
          label="Type"
          options={typeOptions}
          value={type}
          onChange={(event) => {
            const next = event.target.value as ParameterType;
            setType(next);
            const several = multiple && canBeSeveral(next);
            setMultiple(several);
            if (several !== multiple || problemWith({ type: next, multiple: several }, fallback) !== undefined) {
              setFallback("");
            }
          }}
        />
        <ValueField
          key={`${type} ${String(multiple)}`}
          name="default"
          label="Default"
          optional
          type={type}
          multiple={multiple}
          value={fallback}
          onChange={setFallback}
        />
        {canBeSeveral(type) && (
          <Checkbox
            name="multiple"
            label="Several values"
            hint="For parameters that take several values."
            checked={multiple}
            onChange={(event) => {
              setMultiple(event.target.checked);
              setFallback(
                event.target.checked ? writeList(fallback === "" ? [] : [fallback]) : (readList(fallback)[0] ?? ""),
              );
            }}
          />
        )}
      </div>
      {canHaveList(type) && (
        <ListSettings
          parameter={{ name: "filter", ...(choices === undefined ? {} : { choices }) }}
          others={filters
            .filter(({ name }) => name !== before)
            .map((other) => ({
              name: other.name,
              label: other.label,
              type: other.type,
              defaultValue: null,
              required: false,
            }))}
          onChange={(next) => {
            isTouched.current = true;
            setChoices(next);
          }}
        />
      )}
      <fieldset className={styles.targets}>
        <legend>Parameters that get the value</legend>
        {fitting.map(({ key, card, parameter, filter: current }) => {
          const other =
            current === undefined || current === before ? undefined : filters.find(({ name }) => name === current);
          return (
            <Checkbox
              key={key}
              name={`target ${key}`}
              label={`${parameter.label.trim() === "" ? parameter.name : parameter.label} in ${nameOf(card)}`}
              checked={chosen.has(key)}
              disabled={other?.locked === true}
              {...(current === undefined || other === undefined
                ? {}
                : { hint: `Has the filter ${title(current)} now.` })}
              onChange={(event) => {
                const next = new Set(chosen);
                if (event.target.checked) {
                  next.add(key);
                } else {
                  next.delete(key);
                }
                setChosen(next);
              }}
            />
          );
        })}
        {fitting.length === 0 && (
          <p className={styles.note}>
            No question here has a parameter of this type{multiple && " that can have several values"}.
          </p>
        )}
        {others > 0 && (
          <p className={styles.note}>
            {others === 1 ? "1 parameter has" : `${String(others)} parameters have`} another type
            {multiple && ", or only one value"}. A filter and its parameters have the same type.
          </p>
        )}
      </fieldset>
      <div>
        <Button type="submit" variant="primary">
          {before === undefined ? "Add filter" : "Apply"}
        </Button>{" "}
        <Button variant="quiet" onClick={onCancel}>
          Back
        </Button>
      </div>
    </Form>
  );
}
