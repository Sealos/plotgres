import { lazy, memo, Suspense, use, useEffect } from "react";

import type { TableColumn } from "../api/types";
import { ShownContext } from "../charts/shown";
import type { ResultColumn, ResultSet } from "../results/resultSet";
import { LoadingState } from "../ui";
import styles from "./TablePane.module.css";
import { TableSettings } from "./TableSettings";
import { listed, plainColumn, toSave } from "./tableColumns";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

interface TablePaneProps {
  result: ResultSet;
  label: string;
  settings: readonly TableColumn[];
  /** Whether the settings are beside the table. Then a width that is chosen in the table is one of them. */
  open: boolean;
  onChange: (settings: readonly TableColumn[]) => void;
  onSort?: ((column: ResultColumn, descending: boolean) => void) | undefined;
  canSort?: ((column: ResultColumn) => boolean) | undefined;
}

/** A table with its settings beside it. It is drawn again only if something of it changes, and not with every letter of the SQL. */
export const TablePane = memo(function TablePane({
  result,
  label,
  settings,
  open,
  onChange,
  onSort,
  canSort,
}: TablePaneProps) {
  const memory = use(ShownContext);
  // The page prints what stands here.
  useEffect(() => {
    memory?.keep({ content: { result, spec: undefined, columns: settings } });
  }, [memory, result, settings]);
  const names = result.columns.map(({ name }) => name);
  const setWidth = ({ name }: ResultColumn, width: number) => {
    const { columns, ...others } = listed(names, settings);
    if (!columns.some(({ column }) => column === name)) {
      return false; // Several columns have this name, so nothing can be saved about it.
    }
    onChange(
      toSave(names, {
        columns: columns.map((each) => (each.column === name ? { ...plainColumn(name), ...each, width } : each)),
        ...others,
      }),
    );
    return true;
  };
  return (
    <div className={styles.pane} data-settings={open || undefined}>
      <div className={styles.table}>
        <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
          <ResultsTable
            result={result}
            label={label}
            settings={settings}
            onWidth={open ? setWidth : undefined}
            onSort={onSort}
            canSort={canSort}
          />
        </Suspense>
      </div>
      {open && <TableSettings result={result} settings={settings} onChange={onChange} />}
    </div>
  );
});
