import { useId, useState } from "react";

import type {
  DashboardFilter,
  DashboardSummary,
  RuleColor,
  RuleOperator,
  TableColumn,
  TableLink,
  TableRule,
} from "../api/types";
import { useResource } from "../api/useResource";
import { useFirst, useSearched } from "../app/pages";
import { Picker } from "../builder/Picker";
import { titleOfFilter } from "../dashboards/filters";
import { formatOf, isTemplate, leadsToDashboard } from "../results/looks";
import { headingOf, isNumeric, isTemporal, type ResultColumn, type ResultSet } from "../results/resultSet";
import { ruleColorNames } from "../results/ruleColors";
import { Button, Icon, IconButton, Select, TextField } from "../ui";
import { FormatFields, NumberField } from "./FormatFields";
import styles from "./TablePane.module.css";
import { listed, plainColumn, toSave } from "./tableColumns";

interface TableSettingsProps {
  result: ResultSet;
  settings: readonly TableColumn[];
  onChange: (settings: readonly TableColumn[]) => void;
}

/** Which columns a table shows, in which order and how. */
export function TableSettings({ result, settings, onChange }: TableSettingsProps) {
  const id = useId();
  const names = result.columns.map(({ name }) => name);
  const all = listed(names, settings);
  const { columns, shared, gone } = all;
  const [open, setOpen] = useState<string>();
  const [dragged, setDragged] = useState<string>();
  const [over, setOver] = useState<string>();
  const [moved, setMoved] = useState("");
  const described = new Map(result.columns.map((column) => [column.name, column]));
  const save = (next: readonly TableColumn[]) => {
    onChange(toSave(names, { ...all, columns: next }));
  };
  const change = (next: TableColumn) => {
    save(columns.map((each) => (each.column === next.column ? next : each)));
  };
  const nameOf = (each: TableColumn) => {
    const column = described.get(each.column);
    return each.label !== "" ? each.label : column === undefined ? each.column : headingOf(column);
  };
  const move = (column: string, to: number) => {
    const moving = columns.find((each) => each.column === column);
    if (moving !== undefined && to >= 0 && to < columns.length) {
      const others = columns.filter((each) => each !== moving);
      save([...others.slice(0, to), moving, ...others.slice(to)]);
      setMoved(`${nameOf(moving)} is number ${String(to + 1)} of ${String(columns.length)}`);
    }
  };
  const shown = [...columns, ...shared].filter(({ hidden }) => !hidden);
  return (
    <form
      className={styles.settings}
      aria-label="Columns of the table"
      onSubmit={(event) => {
        event.preventDefault();
      }}
    >
      <div className={styles.heading}>Columns</div>
      <ul className={styles.list}>
        {columns.map((each, index) => {
          const { column, hidden } = each;
          const name = nameOf(each);
          const isOpen = open === column;
          return (
            <li
              key={column}
              data-over={
                over !== column || dragged === undefined || dragged === column
                  ? undefined
                  : columns.findIndex((other) => other.column === dragged) < index
                    ? "below"
                    : "above"
              }
              onDragOver={(event) => {
                if (dragged !== undefined) {
                  event.preventDefault();
                  setOver(column);
                }
              }}
              onDrop={(event) => {
                if (dragged !== undefined) {
                  event.preventDefault();
                  move(dragged, index); // It takes the place of this one.
                }
              }}
            >
              <div
                className={styles.row}
                draggable
                onDragStart={(event) => {
                  event.dataTransfer.effectAllowed = "move";
                  setDragged(column);
                }}
                onDragEnd={() => {
                  setDragged(undefined);
                  setOver(undefined);
                }}
              >
                <HideButton
                  name={name}
                  hidden={hidden}
                  isLast={!hidden && shown.length === 1}
                  onClick={() => {
                    change({ ...each, hidden: !hidden });
                  }}
                />
                <button
                  type="button"
                  className={styles.name}
                  data-hidden={hidden || undefined}
                  aria-expanded={isOpen}
                  aria-controls={isOpen ? `${id}-${String(index)}` : undefined}
                  onClick={() => {
                    setOpen(isOpen ? undefined : column);
                  }}
                >
                  <Icon name={isOpen ? "chevron-down" : "chevron-right"} size={12} />
                  <span>{name}</span>
                </button>
                <IconButton
                  icon="arrow-up"
                  label={`Move ${name} up`}
                  disabled={index === 0}
                  onClick={() => {
                    move(column, index - 1);
                  }}
                />
                <IconButton
                  icon="arrow-down"
                  label={`Move ${name} down`}
                  disabled={index === columns.length - 1}
                  onClick={() => {
                    move(column, index + 1);
                  }}
                />
              </div>
              {isOpen && (
                <div
                  id={`${id}-${String(index)}`}
                  role="group"
                  aria-label={`Settings of ${name}`}
                  className={styles.details}
                >
                  <ColumnSettings
                    settings={each}
                    column={described.get(column) ?? { name: column, type: "" }}
                    columns={result.columns}
                    names={columns.map((other) => other.column)}
                    onChange={change}
                  />
                </div>
              )}
            </li>
          );
        })}
        {shared.map((each) => {
          const { column, hidden } = each;
          const name = `${String(names.filter((other) => other === column).length)} columns named ${column}`;
          return (
            <li key={column}>
              <div className={styles.row}>
                <HideButton
                  name={name}
                  hidden={hidden}
                  isLast={!hidden && shown.length === 1}
                  onClick={() => {
                    onChange(
                      toSave(names, {
                        ...all,
                        shared: shared.map((other) => (other === each ? { ...each, hidden: !hidden } : other)),
                      }),
                    );
                  }}
                />
                <span className={styles.name} data-hidden={hidden || undefined}>
                  <span>{name}</span>
                </span>
              </div>
            </li>
          );
        })}
      </ul>
      {shared.length > 0 && (
        <p className={styles.hint}>
          Columns that share a name can only be hidden, all together. Give them different names in the query for the
          rest.
        </p>
      )}
      <span role="status" className="visually-hidden">
        {moved}
      </span>
      {gone.length > 0 && (
        <div className={styles.group}>
          <p className={styles.hint}>
            The result does not have these columns: {gone.map(({ column }) => column).join(", ")}
          </p>
          <div>
            <Button
              onClick={() => {
                onChange(toSave(names, { ...all, gone: [] }));
              }}
            >
              Remove their settings
            </Button>
          </div>
        </div>
      )}
      {settings.length > 0 && (
        <div>
          <Button
            variant="quiet"
            onClick={() => {
              onChange([]);
            }}
          >
            Reset all columns
          </Button>
        </div>
      )}
      <p className={styles.hint}>
        Hiding a column does not protect it: anyone who can open the question can still read it. Visitors of public
        links and other sites do not get it, unless a visible link needs its value.
      </p>
    </form>
  );
}

function HideButton({
  name,
  hidden,
  isLast,
  onClick,
}: {
  name: string;
  hidden: boolean;
  isLast: boolean;
  onClick: () => void;
}) {
  // A table without columns says nothing.
  return (
    <IconButton
      icon={hidden ? "eye-off" : "eye"}
      label={hidden ? `Show ${name}` : `Hide ${name}`}
      disabled={isLast}
      onClick={onClick}
    />
  );
}

interface ColumnSettingsProps {
  settings: TableColumn;
  column: ResultColumn;
  columns: readonly ResultColumn[];
  /** Those that a link can name. */
  names: readonly string[];
  onChange: (settings: TableColumn) => void;
}

function ColumnSettings({ settings, column, columns, names, onChange }: ColumnSettingsProps) {
  const { type } = column;
  const change = (changes: Partial<TableColumn>) => {
    onChange({ ...settings, ...changes });
  };
  const field = (name: string) => `column-${name}`;
  return (
    <>
      <TextField
        name={field("label")}
        label="Heading"
        autoComplete="off"
        maxLength={200}
        placeholder={headingOf(column)}
        value={settings.label}
        onChange={(event) => {
          change({ label: event.target.value });
        }}
      />
      <WidthField
        width={settings.width}
        onChange={(width) => {
          change({ width });
        }}
      />
      <FormatFields
        name="column"
        format={formatOf(settings)}
        hasNumbers={isNumeric(type)}
        hasDates={isTemporal(type)}
        automaticDates="Automatic"
        onChange={({ numbers = "auto", decimals = null, prefix = "", suffix = "", dates = "auto" }) => {
          change({ number_style: numbers, decimals, number_prefix: prefix, number_suffix: suffix, date_style: dates });
        }}
      />
      <LinkFields
        link={settings.link}
        column={column.name}
        columns={columns}
        names={names}
        onChange={(link) => {
          change({ link });
        }}
      />
      <ColorFields
        rules={settings.colors}
        type={type}
        onChange={(colors) => {
          change({ colors });
        }}
      />
      {JSON.stringify({ ...plainColumn(column.name), hidden: settings.hidden }) !== JSON.stringify(settings) && (
        <div>
          <Button
            variant="quiet"
            onClick={() => {
              onChange({ ...plainColumn(column.name), hidden: settings.hidden });
            }}
          >
            Reset this column
          </Button>
        </div>
      )}
    </>
  );
}

const [narrowest, widest] = [48, 1200];

/** Takes over what is typed once it is complete, because 1 and 12 on the way to 120 are no widths. */
function WidthField({ width, onChange }: { width: number | null; onChange: (width: number | null) => void }) {
  const [typed, setTyped] = useState<{ value: number | undefined; from: number | null }>();
  const value = typed?.from === width ? typed.value : (width ?? undefined);
  const isWrong = value !== undefined && (value < narrowest || value > widest);
  return (
    <NumberField
      name="column-width"
      label="Width in pixels"
      placeholder="Automatic"
      min={narrowest}
      max={widest}
      step={1}
      value={value}
      error={isWrong ? `From ${String(narrowest)} to ${String(widest)}.` : undefined}
      onChange={(next) => {
        const fits = next === undefined || (next >= narrowest && next <= widest);
        const saved = next === undefined ? null : Math.round(next);
        setTyped({ value: next, from: fits ? saved : width });
        if (fits) {
          onChange(saved);
        }
      }}
    />
  );
}

type LinkChoice = "none" | "value" | "address" | "dashboard";

const linkChoices: readonly { value: LinkChoice; label: string }[] = [
  { value: "none", label: "None" },
  { value: "value", label: "The value is an address" },
  { value: "address", label: "An address with values" },
  { value: "dashboard", label: "A dashboard" },
];

const choiceOf = (link: TableLink | null): LinkChoice =>
  link === null ? "none" : link.kind === "dashboard" ? "dashboard" : link.url === "" ? "value" : "address";

interface LinkFieldsProps {
  link: TableLink | null;
  column: string;
  columns: readonly ResultColumn[];
  names: readonly string[];
  onChange: (link: TableLink | null) => void;
}

function LinkFields({ link, column, columns, names, onChange }: LinkFieldsProps) {
  const choice = choiceOf(link);
  const start: TableLink = { kind: "url", url: "", dashboard_id: null, dashboard_name: null, filters: [] };
  return (
    <fieldset className={styles.group}>
      <legend>Link</legend>
      <Select
        name="column-link"
        label="Leads to"
        value={choice}
        options={linkChoices}
        onChange={(event) => {
          const next = event.target.value as LinkChoice;
          onChange(
            next === "none"
              ? null
              : {
                  ...start,
                  kind: next === "dashboard" ? "dashboard" : "url",
                  url: next === "address" ? "https://" : "",
                },
          );
        }}
      />
      {choice === "value" && (
        <p className={styles.hint}>Only values that start with https:// or http:// become links.</p>
      )}
      {link !== null && choice === "address" && (
        <>
          <TextField
            name="column-address"
            label="Address"
            autoComplete="off"
            spellCheck={false}
            maxLength={1000}
            code
            placeholder={`https://example.org/{{${column}}}`}
            value={link.url}
            error={
              isTemplate(link.url)
                ? undefined
                : `Start with https://, http:// or /, and write the host yourself, as in https://example.org/{{${column}}}`
            }
            hint={
              <>
                {`{{${column}}}`} stands for the value of that column. An address that starts with / is a page of
                Plotgres.
              </>
            }
            onChange={(event) => {
              // Without any address it would be the value itself.
              onChange({ ...link, url: event.target.value === "" ? "https://" : event.target.value });
            }}
          />
          <div>
            <Button
              variant="quiet"
              onClick={() => {
                onChange({ ...link, url: `${link.url}{{${column}}}` });
              }}
            >
              Add the value
            </Button>
          </div>
        </>
      )}
      {link !== null && choice === "dashboard" && (
        <DashboardFields link={link} column={column} columns={columns} names={names} onChange={onChange} />
      )}
    </fieldset>
  );
}

const noDashboards: readonly DashboardSummary[] = [];

function DashboardFields({ link, column, columns, names, onChange }: LinkFieldsProps & { link: TableLink }) {
  const { items: list = noDashboards, isComplete } = useFirst("dashboards");
  const chosen = link.dashboard_id;
  const target = useResource<{ filters: readonly DashboardFilter[] }>(
    chosen === null ? undefined : `/api/dashboards/${encodeURIComponent(chosen)}`,
  );
  const headings = new Map(columns.map((each) => [each.name, headingOf(each)]));
  const isKnown = chosen === null || list.some(({ id }) => id === chosen);
  const filters = (target.data?.filters ?? []).flatMap((filter) =>
    filter.id === undefined || filter.type === "period" ? [] : [{ ...filter, id: filter.id }],
  );
  const isLost = ({ filter_id, type }: TableLink["filters"][number]) =>
    filter_id === null ||
    type === "period" ||
    (target.data !== undefined && !filters.some(({ id }) => id === filter_id));
  const lost = link.filters.filter(isLost);
  const choose = (next: DashboardSummary | undefined) => {
    if (next !== undefined) {
      onChange({ ...link, dashboard_id: next.id, dashboard_name: next.name, filters: [] });
    }
  };
  return (
    <>
      {!isComplete && list.length > 0 ? (
        <DashboardPicker link={link} onChoose={choose} />
      ) : (
        <Select
          name="column-dashboard"
          label="Dashboard"
          value={chosen ?? ""}
          options={[
            ...(chosen === null
              ? [{ value: "", label: "Choose a dashboard" }]
              : isKnown
                ? []
                : [{ value: chosen, label: link.dashboard_name ?? "One that is not available" }]),
            ...list.map(({ id, name }) => ({ value: id, label: name })),
          ]}
          onChange={(event) => {
            choose(list.find(({ id }) => id === event.target.value));
          }}
        />
      )}
      {chosen !== null && link.dashboard_name === null && (
        <p className={styles.hint}>
          This dashboard is in the archive, or others cannot open it. There is no link until that changes.
        </p>
      )}
      {target.error !== undefined && link.dashboard_name !== null && (
        <p className={styles.hint}>Its filters could not be loaded. {target.error.message}</p>
      )}
      {filters.map((filter) => {
        const { id, name, type } = filter;
        const from = link.filters.find(({ filter_id }) => filter_id === id)?.column ?? "";
        return (
          <Select
            key={id}
            name={`column-filter-${name}`}
            label={`Filter ${titleOfFilter(filter)}`}
            value={from}
            options={[
              { value: "", label: "Not set" },
              ...(from === "" || names.includes(from) ? [] : [{ value: from, label: from }]),
              // Most often it is the value itself.
              ...[column, ...names.filter((other) => other !== column)].map((other) => ({
                value: other,
                label: headings.get(other) ?? other,
              })),
            ]}
            onChange={(event) => {
              const others = link.filters.filter(({ filter_id }) => filter_id !== id);
              onChange({
                ...link,
                filters:
                  event.target.value === ""
                    ? others
                    : [...others, { filter_id: id, column: event.target.value, name, type }],
              });
            }}
          />
        );
      })}
      {target.data !== undefined && filters.length === 0 && (
        <p className={styles.hint}>
          This dashboard has no filter that can take a value, so every link opens it as it is.
        </p>
      )}
      {lost.length > 0 && (
        <>
          <p className={styles.hint}>
            A filter that this link sets was deleted or is now a period filter. There is no link until you remove it
            here.
          </p>
          <div>
            <Button
              onClick={() => {
                onChange({ ...link, filters: link.filters.filter((filter) => !isLost(filter)) });
              }}
            >
              Remove it
            </Button>
          </div>
        </>
      )}
      {leadsToDashboard(link) && (
        <p className={styles.hint}>
          A value that is NULL has no link. Neither does a table behind a public link or in another site.
        </p>
      )}
    </>
  );
}

/** For a library of which only the first dashboards are here: the server finds the others. */
function DashboardPicker({
  link,
  onChoose,
}: {
  link: TableLink;
  onChoose: (dashboard: DashboardSummary | undefined) => void;
}) {
  const [search, setSearch] = useState("");
  const { items: found, loading, onMore } = useSearched("dashboards", search);
  const label =
    link.dashboard_id === null ? "Choose a dashboard" : (link.dashboard_name ?? "One that is not available");
  return (
    <div className={styles.picker}>
      <span aria-hidden="true">Dashboard</span>
      <Picker
        label="Search dashboards"
        empty={found === undefined || loading ? "Loading the dashboards" : "No dashboard matches."}
        groups={[{ label: "Dashboards", options: found?.map(({ id, name }) => ({ key: id, label: name })) ?? [] }]}
        onSearch={setSearch}
        hasMore={onMore !== undefined}
        onChoose={(key) => {
          onChoose(found?.find(({ id }) => id === key));
        }}
        trigger={(props) => (
          <Button {...props} aria-label={`Dashboard: ${label}`}>
            {label}
          </Button>
        )}
      />
    </div>
  );
}

const operators: readonly { value: RuleOperator; label: string; ordered?: boolean }[] = [
  { value: "equals", label: "Is" },
  { value: "not_equals", label: "Is not" },
  { value: "less", label: "Is less than", ordered: true },
  { value: "less_or_equal", label: "Is at most", ordered: true },
  { value: "greater", label: "Is more than", ordered: true },
  { value: "greater_or_equal", label: "Is at least", ordered: true },
  { value: "contains", label: "Contains" },
  { value: "is_empty", label: "Is empty" },
];

const colors = Object.entries(ruleColorNames).map(([value, label]) => ({ value: value as RuleColor, label }));

function ColorFields({
  rules,
  type,
  onChange,
}: {
  rules: readonly TableRule[];
  type: string;
  onChange: (rules: readonly TableRule[]) => void;
}) {
  const isOrdered = isNumeric(type) || isTemporal(type);
  const change = (index: number, changes: Partial<TableRule>) => {
    onChange(rules.map((rule, at) => (at === index ? { ...rule, ...changes } : rule)));
  };
  return (
    <fieldset className={styles.group}>
      <legend>Colours</legend>
      {rules.map((rule, index) => {
        const number = String(index + 1);
        return (
          <div key={index} role="group" aria-label={`Colour ${number}`} className={styles.rule}>
            <Select
              name={`column-operator-${number}`}
              label="If the value"
              value={rule.operator}
              options={operators.filter(
                ({ value, ordered }) => isOrdered || ordered !== true || value === rule.operator,
              )}
              onChange={(event) => {
                const operator = event.target.value as RuleOperator;
                change(index, { operator, ...(operator === "is_empty" ? { value: "" } : {}) });
              }}
            />
            {rule.operator === "is_empty" ? (
              <span />
            ) : (
              <TextField
                name={`column-value-${number}`}
                label="Value"
                autoComplete="off"
                maxLength={200}
                placeholder={
                  isTemporal(type) ? "2026-01-31" : isNumeric(type) ? "100" : type === "boolean" ? "true" : ""
                }
                value={rule.value}
                error={rule.value === "" ? "Enter a value." : undefined}
                onChange={(event) => {
                  change(index, { value: event.target.value });
                }}
              />
            )}
            <Select
              name={`column-color-${number}`}
              label="Colour"
              value={rule.color}
              options={colors}
              onChange={(event) => {
                change(index, { color: event.target.value as RuleColor });
              }}
            />
            <IconButton
              icon="close"
              label={`Remove colour ${number}`}
              onClick={() => {
                onChange(rules.filter((_, at) => at !== index));
              }}
            />
          </div>
        );
      })}
      {rules.length > 1 && <p className={styles.hint}>The first condition that matches wins.</p>}
      {rules.length < 20 && (
        <div>
          <Button
            icon="plus"
            onClick={() => {
              onChange([...rules, { operator: isOrdered ? "less" : "equals", value: "", color: "red" }]);
            }}
          >
            Add a colour
          </Button>
        </div>
      )}
    </fieldset>
  );
}
