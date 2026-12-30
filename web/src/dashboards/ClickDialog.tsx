import { useState } from "react";

import type { CardClick, ClickKind, ClickValue, DashboardFilter, Parameter, Question } from "../api/types";
import { useResource } from "../api/useResource";
import { useSearched } from "../app/pages";
import { fromSent, resultNames } from "../builder/definition";
import { Picker } from "../builder/Picker";
import { canEdit } from "../connections/access";
import { headingOf, isTemporal, type ResultColumn } from "../results/resultSet";
import { labelOf } from "../sql/parameters";
import { Button, Dialog, Select } from "../ui";
import { nameOf } from "./CardFrame";
import type { EditedCard } from "./cards";
import { clickOf } from "./clicks";
import styles from "./ClickDialog.module.css";
import { titleOfFilter } from "./filters";

interface ClickDialogProps {
  card: EditedCard | undefined;
  /** Of the dashboard, as they are edited now. */
  filters: readonly DashboardFilter[];
  /** Those of the answer on the screen. Undefined until there is one. */
  columns: readonly ResultColumn[] | undefined;
  onClose: () => void;
  onChange: (card: EditedCard, click: CardClick) => void;
}

/** Chooses what a click on a part of a card does. */
export function ClickDialog({ card, onClose, ...props }: ClickDialogProps) {
  return (
    <Dialog
      open={card !== undefined}
      title={card === undefined ? "What a click does" : `What a click on ${nameOf(card)} does`}
      onClose={onClose}
    >
      {card !== undefined && <ClickForm key={card.key} card={card} onClose={onClose} {...props} />}
    </Dialog>
  );
}

const kinds: Readonly<Record<ClickKind, string>> = {
  steps: "Offer drill-down",
  filter: "Filter this dashboard",
  dashboard: "Open a dashboard",
  question: "Open a question",
  rows: "Show the rows behind it",
  none: "Nothing",
};

const periods = [
  { value: "day", label: "A day" },
  { value: "week", label: "A week" },
  { value: "month", label: "A month" },
  { value: "quarter", label: "A quarter" },
  { value: "year", label: "A year" },
] as const;

/** Something that can get a value: a filter, or a parameter of a question. */
interface Target {
  key: string;
  title: string;
  type: Parameter["type"];
  /** What the value names it by. */
  as: Pick<ClickValue, "filter" | "filter_id" | "parameter">;
}

const keyOf = (
  { filter, filter_id, parameter }: Pick<ClickValue, "filter" | "filter_id" | "parameter">,
  kind: ClickKind,
) => (kind === "filter" ? filter : kind === "dashboard" ? filter_id : parameter) ?? "";

function ClickForm({ card, filters, columns: shown, onClose, onChange }: ClickDialogProps & { card: EditedCard }) {
  const { question } = card;
  const [before] = useState<CardClick>(() => {
    const now = clickOf(card);
    // A filter can have got another name since.
    return now.kind !== "filter"
      ? now
      : {
          ...now,
          values: (now.values ?? []).map((value) => ({
            ...value,
            filter: filters.find(({ id }) => id !== undefined && id === value.filter_id)?.name ?? value.filter ?? "",
          })),
        };
  });
  const [click, setClick] = useState(before);
  const [problem, setProblem] = useState<string>();
  const isBuilt = question?.kind === "builder";
  const isCohort = question?.visualization.type === "cohort";
  // Before there is an answer, the definition says which columns there are, for whoever may see it.
  const whole = useResource<Question>(
    shown === undefined && question !== undefined ? `/api/questions/${question.id}` : undefined,
  );
  const columns: readonly ResultColumn[] =
    shown ??
    (whole.data?.definition === undefined
      ? []
      : resultNames(fromSent(whole.data.definition)).map((name) => ({ name, type: "" })));
  const target = useResource<{ name: string; filters: readonly DashboardFilter[] }>(
    click.kind === "dashboard" && click.dashboard_id !== undefined && click.archived !== true
      ? `/api/dashboards/${encodeURIComponent(click.dashboard_id)}`
      : undefined,
  );
  const opened = useResource<Question>(
    click.kind === "question" && click.question_id !== undefined && click.archived !== true
      ? `/api/questions/${encodeURIComponent(click.question_id)}`
      : undefined,
  );
  const targets: readonly Target[] =
    click.kind === "filter"
      ? filters.map((filter) => ({
          key: filter.name,
          title: titleOfFilter(filter),
          type: filter.type,
          as: { filter: filter.name },
        }))
      : click.kind === "dashboard"
        ? (target.data?.filters ?? []).flatMap((filter) =>
            filter.id === undefined
              ? []
              : [{ key: filter.id, title: titleOfFilter(filter), type: filter.type, as: { filter_id: filter.id } }],
          )
        : click.kind === "question"
          ? (opened.data?.parameters ?? []).map((parameter) => ({
              key: parameter.name,
              title: labelOf({ ...parameter, defaultValue: null }),
              type: parameter.type,
              as: { parameter: parameter.name },
            }))
          : [];
  const { values = [] } = click;
  const isLoaded = click.kind === "filter" || target.data !== undefined || opened.data !== undefined;
  const lost = isLoaded ? values.filter((value) => !targets.some(({ key }) => key === keyOf(value, click.kind))) : [];
  const change = (next: CardClick) => {
    setProblem(undefined);
    setClick(next);
  };
  const set = (to: Target, changes: Partial<ClickValue> | undefined) => {
    const others = values.filter((value) => keyOf(value, click.kind) !== to.key);
    const before = values.find((value) => keyOf(value, click.kind) === to.key);
    change({
      ...click,
      values: changes === undefined ? others : [...others, { column: "", ...before, ...changes, ...to.as }],
    });
  };
  const needsPeriod = (to: Target, column: string) => {
    const described = columns.find(({ name }) => name === column);
    return to.type === "period" && described?.period === undefined && !(isBuilt && shown === undefined);
  };
  const apply = () => {
    const missing = values
      .map((value) => targets.find(({ key }) => key === keyOf(value, click.kind)))
      .find(
        (to, index) =>
          to !== undefined && needsPeriod(to, values[index]?.column ?? "") && values[index]?.period === undefined,
      );
    if (click === before) {
      onClose(); // It stays as it is, also what this person cannot see or repair.
    } else if (lost.length > 0) {
      setProblem("Remove what no longer exists first.");
    } else if (click.kind === "filter" && values.length === 0) {
      setProblem("Choose at least one filter, or let a click do something else.");
    } else if (
      (click.kind === "dashboard" && click.dashboard_id === undefined) ||
      (click.kind === "question" && click.question_id === undefined)
    ) {
      setProblem(`Choose the ${click.kind} to open.`);
    } else if (missing !== undefined) {
      setProblem(`Choose which period a date in ${missing.title} stands for.`);
    } else {
      onChange(card, click);
    }
  };
  const mayShowRows = question !== undefined && canEdit("builder", question.access);
  const offered: readonly ClickKind[] = isCohort
    ? ["steps", ...(click.kind === "steps" || click.kind === "none" ? [] : [click.kind])]
    : [
        "steps",
        "filter",
        "dashboard",
        "question",
        ...(isBuilt && (mayShowRows || click.kind === "rows") ? ["rows" as const] : []),
        ...(isBuilt ? ["none" as const] : []),
      ];
  // For a question in SQL, there are no next steps, so both are the same.
  const kind = (!isBuilt || isCohort) && click.kind === "none" ? "steps" : click.kind;

  return (
    <form
      className={styles.form}
      onSubmit={(event) => {
        event.preventDefault();
        apply();
      }}
    >
      <Select
        name="click"
        label="A click on a bar, a point or a cell"
        data-autofocus
        value={kind}
        options={offered.map((value) => ({
          value,
          label: value === "steps" && (!isBuilt || isCohort) ? "Nothing" : kinds[value],
        }))}
        onChange={(event) => {
          change({ kind: event.target.value as ClickKind });
        }}
      />
      {isCohort && <p className={styles.hint}>Clicking a cohort cell does nothing yet.</p>}
      {kind === "steps" && isBuilt && !isCohort && (
        <p className={styles.hint}>
          Opens a menu: the rows behind the value, a finer period, a split by another column. Only people who may
          explore the connection see it. For everyone else, a click does nothing.
        </p>
      )}
      {kind === "rows" && !isCohort && (
        <p className={styles.hint}>
          Only people who may explore the connection see the rows, because they have every column of the tables. For
          everyone else, a click does nothing. To show rows to everyone, let a click open a question that lists them.
        </p>
      )}
      {!isBuilt && !isCohort && (
        <p className={styles.hint}>
          This question is written in SQL. Plotgres does not guess from SQL which rows are behind a value, so it cannot
          show them or offer drill-down. Create a question that lists the rows, with a parameter for the value, and let
          a click open it.
        </p>
      )}
      {click.hidden === true && (
        <p className={styles.warning}>
          It leads to something that you cannot see. It stays that way unless you choose something else.
        </p>
      )}
      {click.archived === true && (
        <p className={styles.warning}>
          This {click.kind} is in the archive, so a click does nothing. It works again once someone restores it. You can
          also choose another one.
        </p>
      )}
      {(click.kind === "dashboard" || click.kind === "question") && (
        <TargetPicker
          key={click.kind}
          kind={click.kind}
          chosen={click.target_name ?? target.data?.name ?? opened.data?.name}
          onChoose={(id, name) => {
            change({
              kind: click.kind,
              target_name: name,
              values: [],
              ...(click.kind === "dashboard" ? { dashboard_id: id } : { question_id: id }),
            });
          }}
        />
      )}
      {(target.error ?? opened.error) !== undefined && (
        <p className={styles.warning}>The target could not be loaded. {(target.error ?? opened.error)?.message}</p>
      )}
      {click.kind === "filter" && filters.length === 0 && (
        <p className={styles.hint}>This dashboard has no filters yet. Add one under Filters first.</p>
      )}
      {click.kind === "dashboard" && target.data !== undefined && targets.length === 0 && (
        <p className={styles.hint}>This dashboard has no filters, so a click opens it as it is.</p>
      )}
      {click.kind === "question" && opened.data !== undefined && targets.length === 0 && (
        <p className={styles.hint}>This question has no parameters, so a click opens it as it is.</p>
      )}
      {targets.map((to) => {
        const value = values.find((each) => keyOf(each, click.kind) === to.key);
        const own = value?.column ?? "";
        const what = click.kind === "question" ? "Parameter" : "Filter";
        return (
          <div key={to.key} className={styles.target}>
            <Select
              name={`click-${to.key}`}
              label={`${what} ${to.title}`}
              value={own}
              options={[
                { value: "", label: "Not set" },
                ...(own === "" || columns.some(({ name }) => name === own) ? [] : [{ value: own, label: own }]),
                ...columns
                  .filter(
                    ({ name }, index) => name !== "" && columns.findIndex((other) => other.name === name) === index,
                  )
                  .map((column) => ({ value: column.name, label: headingOf(column) })),
              ]}
              onChange={(event) => {
                set(to, event.target.value === "" ? undefined : { column: event.target.value });
              }}
            />
            {own !== "" && needsPeriod(to, own) && (
              <Select
                name={`click-period-${to.key}`}
                label="A date there stands for"
                value={value?.period ?? ""}
                options={[...(value?.period === undefined ? [{ value: "", label: "Choose" }] : []), ...periods]}
                onChange={(event) => {
                  set(to, { period: event.target.value as NonNullable<ClickValue["period"]> });
                }}
              />
            )}
            {own !== "" &&
              to.type === "date" &&
              columns.some(
                ({ name, type, period }) =>
                  name === own && isTemporal(type) && period !== undefined && period !== "day",
              ) && (
                <p className={styles.hint}>
                  It gets the first day of the period. To pass the whole period, use a period filter.
                </p>
              )}
          </div>
        );
      })}
      {lost.length > 0 && (
        <div>
          <p className={styles.warning}>
            It sets something that no longer exists: {lost.map(({ column }) => column).join(", ")}. A click does nothing
            until you remove it.
          </p>
          <Button
            onClick={() => {
              change({ ...click, values: values.filter((value) => !lost.includes(value)) });
            }}
          >
            Remove it
          </Button>
        </div>
      )}
      {(click.kind === "filter" || click.kind === "dashboard" || click.kind === "question") && (
        <p className={styles.hint}>
          Clicking a part without a value, or with empty text, does nothing, because a filter cannot search for that.
          {click.kind === "filter"
            ? " Clicking it again removes the filter. Visitors of a public link can do this too, for filters that they can change."
            : " Visitors of a public link cannot go there."}
        </p>
      )}
      {problem !== undefined && (
        <p className={styles.problem} role="alert">
          {problem}
        </p>
      )}
      <div>
        <Button type="submit" variant="primary">
          Apply
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}

function TargetPicker({
  kind,
  chosen,
  onChoose,
}: {
  kind: "dashboard" | "question";
  chosen: string | undefined;
  onChoose: (id: string, name: string) => void;
}) {
  const [search, setSearch] = useState("");
  const { items: found, loading, onMore } = useSearched(kind === "dashboard" ? "dashboards" : "questions", search);
  const label = chosen ?? `Choose a ${kind}`;
  const title = kind === "dashboard" ? "Dashboard" : "Question";
  return (
    <div className={styles.picker}>
      <span aria-hidden="true">{title}</span>
      <Picker
        label={`Search ${kind}s`}
        empty={found === undefined || loading ? "Loading" : `No ${kind} matches.`}
        groups={[{ label: `${title}s`, options: found?.map(({ id, name }) => ({ key: id, label: name })) ?? [] }]}
        onSearch={setSearch}
        hasMore={onMore !== undefined}
        onChoose={(key) => {
          const item = found?.find(({ id }) => id === key);
          if (item !== undefined) {
            onChoose(item.id, item.name);
          }
        }}
        trigger={(props) => (
          <Button {...props} aria-label={`${title}: ${label}`}>
            {label}
          </Button>
        )}
      />
    </div>
  );
}
