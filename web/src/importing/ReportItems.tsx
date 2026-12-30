import { useState } from "react";
import { Link } from "react-router";

import { PageSection } from "../app/PageSection";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { Badge, Button, Select } from "../ui";
import { Effects, Sentences } from "../versions/Effects";
import styles from "./ImportPage.module.css";
import { Notes } from "./Notes";
import {
  type Choices,
  describeOverwrite,
  describePlan,
  type ImportedItem,
  type ImportReport,
  type ItemKind,
  resultNames,
} from "./report";

interface Row {
  kind: ItemKind;
  item: ImportedItem;
}

const hasEffects = ({ ends, outside }: ImportedItem) => ends.length + outside.length > 0;

const tones = { converted: "success", approximated: "warning", skipped: "danger" } as const;

const filters = [
  { value: "", label: "Everything" },
  { value: "approximated", label: "Approximated" },
  { value: "skipped", label: "Skipped" },
  { value: "converted", label: "Converted" },
  { value: "here", label: "Changed, archived or deleted here" },
  { value: "effects", label: "What goes or stops, and what others see" },
];

/** Questions and dashboards can be very many, and a page with thousands of lines is slow. */
const step = 100;

/** Every question and dashboard of the report. Without `onChange`, it is what an import did. */
export function ReportItems({
  report,
  choices,
  onChange,
}: {
  report: ImportReport;
  choices?: Choices;
  onChange?: (choices: Choices) => void;
}) {
  const [filter, setFilter] = useState("");
  const [search, setSearch] = useState("");
  const [shown, setShown] = useState(step);
  const rows: Row[] = [
    ...report.dashboards.map((item) => ({ kind: "dashboard" as const, item })),
    ...report.questions.map((item) => ({ kind: "question" as const, item })),
  ];
  const found = rows.filter(
    ({ item }) =>
      (filter === "" ||
        item.result === filter ||
        (filter === "here" && item.action.endsWith("_here")) ||
        (filter === "effects" && hasEffects(item))) &&
      matches(search, item.name, ...item.folder),
  );
  return (
    <PageSection
      title="Questions and dashboards"
      description="What fits, what is only similar, and what is left for you to do."
    >
      <div className={styles.filters}>
        <Select
          name="filter"
          label="Show"
          value={filter}
          onChange={({ target }) => {
            setFilter(target.value);
            setShown(step);
          }}
          options={filters}
        />
        <SearchField
          label="Search the report"
          value={search}
          onChange={(text) => {
            setSearch(text);
            setShown(step);
          }}
        />
      </div>
      {found.length === 0 ? (
        <p>Nothing fits.</p>
      ) : (
        <ul className={styles.items} aria-label="Questions and dashboards">
          {found.slice(0, shown).map((row) => (
            <Item key={`${row.kind} ${row.item.id}`} row={row} choices={choices} onChange={onChange} />
          ))}
        </ul>
      )}
      {found.length > shown && (
        <div>
          <Button
            onClick={() => {
              setShown(shown + step);
            }}
          >{`Show more of ${found.length.toLocaleString("en")}`}</Button>
        </div>
      )}
    </PageSection>
  );
}

function Item({
  row: { kind, item },
  choices,
  onChange,
}: {
  row: Row;
  choices: Choices | undefined;
  onChange: ((choices: Choices) => void) | undefined;
}) {
  const key = { kind, id: item.id };
  const has = (list: Choices["leave_out"] = []) => list.some((other) => other.kind === kind && other.id === item.id);
  const change = (name: "leave_out" | "overwrite") => {
    if (choices !== undefined) {
      const list = choices[name];
      onChange?.({
        ...choices,
        [name]: has(list) ? list.filter((other) => other.kind !== kind || other.id !== item.id) : [...list, key],
      });
    }
  };
  const isChanged =
    item.action === "changed_here" ||
    item.action === "deleted_here" ||
    item.action === "closed_there" ||
    has(choices?.overwrite);
  const canLeaveOut = item.action === "create" || item.action === "update" || item.action === "left_out";
  return (
    <li className={styles.item}>
      <div className={styles.line}>
        <span className={styles.name}>
          {item.local_id !== undefined && item.action !== "archived_here" ? (
            <Link to={`/${kind}s/${item.local_id}`}>{item.name}</Link>
          ) : (
            item.name
          )}
        </span>
        <Badge tone={tones[item.result]}>{resultNames[item.result]}</Badge>
      </div>
      <p className={styles.detail}>
        {[
          kind === "question" ? "Question" : "Dashboard",
          item.folder.join(" / "),
          describePlan(item),
          item.private && item.action !== "none"
            ? item.private_reason === undefined
              ? "Private"
              : `Private. ${item.private_reason}`
            : "",
        ]
          .filter((text) => text !== "")
          .join(" · ")}
      </p>
      {hasEffects(item) && (
        <div className={styles.effects}>
          {onChange === undefined ? (
            <>
              {item.outside.map((what, index) => (
                <p key={index}>{what}</p>
              ))}
              <Sentences title="This went or stopped with it:" all={item.ends} />
            </>
          ) : (
            <Effects outside={item.outside} ends={item.ends} />
          )}
        </div>
      )}
      <Notes notes={item.notes} />
      {onChange !== undefined && (canLeaveOut || isChanged) && (
        <div className={styles.choices}>
          {canLeaveOut && (
            <label>
              <input
                type="checkbox"
                checked={has(choices?.leave_out)}
                onChange={() => {
                  change("leave_out");
                }}
              />{" "}
              Leave out<span className="visually-hidden"> {item.name}</span>
            </label>
          )}
          {isChanged && (
            <label>
              <input
                type="checkbox"
                checked={has(choices?.overwrite)}
                onChange={() => {
                  change("overwrite");
                }}
              />{" "}
              {describeOverwrite(item)}
              <span className="visually-hidden">: {item.name}</span>
            </label>
          )}
        </div>
      )}
    </li>
  );
}
