import { useEffect } from "react";

import { withoutLists } from "../questions/draft";
import { ResultsTable } from "../results/ResultsTable";
import type { FileFormat } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { PartContext } from "../charts/part";
import { Button, Dialog } from "../ui";
import { describeAge, withinSentence } from "../schedules/words";
import { resultOf } from "../workspace/execution";
import { Answer } from "../workspace/Answer";
import styles from "./NextSteps.module.css";
import { type AskedQuestion, originOf } from "./steps";
import type { PartGroup } from "../charts/partValues";

/** As many as the server sends to the screen, see behindRows in internal/runs. */
const mostRows = 1000;

interface RowsBehindProps {
  label: string;
  asked: AskedQuestion;
  values: AskedQuestion["values"];
  groups: readonly PartGroup[];
  /** Only so many days of each period, for a comparison with one that is not over. */
  firstDays?: number;
  onClose: () => void;
}

/** The rows of the tables of which a part of a chart is made. */
export function RowsBehind({
  label,
  asked: { connectionId, definition, parameters, storedAt, startsFrom },
  values,
  groups,
  firstDays = 0,
  onClose,
}: RowsBehindProps) {
  const {
    answer: { execution },
    start,
  } = useRun();
  const { exporting, start: startExport } = useExport();
  const requestFor = (action: "run" | "export", format?: FileFormat) => ({
    path: `/api/connections/${connectionId}/builder/${action}`,
    body: {
      definition,
      parameters: withoutLists(parameters),
      values,
      behind: { groups, ...(firstDays > 0 ? { first_days: firstDays } : {}) },
      ...originOf(startsFrom),
      ...(format === undefined ? {} : { format }),
    },
  });
  useEffect(() => {
    void start(requestFor("run"), { connectionId, query: label, values: {} });
    // What it shows never changes while it is open.
    // oxlint-disable-next-line react/exhaustive-deps
  }, [start]);
  const result = resultOf(execution);
  const isCut = result !== undefined && result.partial !== true && result.rowCount >= mostRows;
  return (
    <Dialog
      open
      wide
      loses={false}
      title={label === "" ? "The rows behind this" : `The rows behind ${label}`}
      onClose={onClose}
      actions={
        <>
          <Button
            pending={exporting}
            onClick={() => {
              void startExport(requestFor("export"));
            }}
          >
            Export as CSV
          </Button>
          <Button
            pending={exporting}
            onClick={() => {
              void startExport(requestFor("export", "xlsx"));
            }}
          >
            Export as Excel
          </Button>
          <Button variant="primary" onClick={onClose}>
            Close
          </Button>
        </>
      }
    >
      {storedAt !== undefined && (
        <p className={styles.hint}>
          The number is {withinSentence(describeAge(storedAt))}. These rows are those of now, so there can be more or
          fewer.
        </p>
      )}
      {isCut && (
        <p className={styles.hint}>
          These are the first {mostRows.toLocaleString("en")} rows. A file has all of them, up to the limit for exports.
        </p>
      )}
      <div className={styles.rows}>
        {/* A cell in here leads no further. */}
        <PartContext value={undefined}>
          <Answer
            execution={execution}
            shape="rows"
            draw={(rows) => <ResultsTable result={rows} label={label === "" ? "Rows" : `Rows behind ${label}`} />}
          />
        </PartContext>
      </div>
    </Dialog>
  );
}
