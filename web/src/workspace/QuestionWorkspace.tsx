import { lazy, type ReactNode, Suspense, use, useEffect, useState } from "react";
import { createPortal, flushSync } from "react-dom";

import { missingEvents } from "../charts/events";
import { rememberShown, ShownContext } from "../charts/shown";
import { MapMemoryContext } from "../charts/mapMemory";
import { GivesFilesContext, PrintContext } from "../print/context";
import { QuestionSheet } from "../print/Sheet";
import { usePrinting } from "../print/usePrinting";
import type { ResultSet } from "../results/resultSet";
import type { Outdated } from "../runs/answer";
import type { StoredInfo } from "../runs/run";
import { StoredAge } from "../schedules/ScheduleStrip";
import { takesTyped } from "../editor/settling";
import { useFrame } from "../shell/frame";
import { useShortcuts } from "../shell/shortcuts";
import { Badge, Button, cx, EmptyState, ErrorState, IconButton, LoadingState, Splitter, Tabs, useWide } from "../ui";
import { type Execution, formatDuration, missingRowsText, type QueryError, resultOf, rowsText, runningText } from "./execution";
import styles from "./QuestionWorkspace.module.css";
import { WorkspaceListContext } from "./listContext";
import { defaultSizes, usePaneSizes } from "./usePaneSizes";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

export type ResultView = "table" | "chart" | "plan" | "sql";

/** The pane on the left: the schema beside an editor, or the builder in place of one. */
const sidePanes = {
  browser: { name: "schema", open: "browserOpen", min: 180, max: 560 },
  builder: { name: "question", open: "builderOpen", min: 280, max: 640 },
} as const;

export interface QuestionWorkspaceProps {
  /** The name of the question. */
  title: string;
  /** Such as the connection it asks. */
  subtitle?: ReactNode;
  /**
   * The pane on the left. On phones it covers the rest, so call `done` when something
   * was chosen in it, before moving the focus to the editor.
   */
  browser?: (done: () => void) => ReactNode;
  /** What that pane is, which has its own size. */
  browserKind?: keyof typeof sidePanes;
  /** Each new object opens that pane. */
  browserWanted?: object | undefined;
  /** Whether a phone shows that pane first, because there is no answer without it. */
  browserFirst?: boolean;
  /** The SQL editor. Absent for people who only see the answer, and for questions that are built. */
  editor?: ReactNode;
  /** Whether a phone, which has room for one of them, starts with the editor and not with the result. */
  editorFirst?: boolean;
  /** What is in the editor. A phone shows it again if it changes from elsewhere. */
  text?: string;
  /** What is wrong in the editor before anything is sent. A phone shows the editor for each new one. */
  mistake?: object | undefined;
  /** Above the parameters, about the question as a whole. */
  notice?: ReactNode;
  /** Directly above the result, about what it does not say itself. */
  explanation?: ReactNode;
  /** Between the editor and the result, for the values of parameters. */
  parameters?: ReactNode;
  /** Buttons for the question as a whole, after Save. */
  actions?: ReactNode;
  /** Buttons that act on what asks the question. They stand beside Run. */
  tools?: ReactNode;
  /** Buttons that act on the rows. */
  resultActions?: ReactNode;
  /** Whether something is not saved. */
  changed?: boolean;

  execution: Execution;
  /** If the rows were stored before, and did not come from a run of now. */
  stored?: StoredInfo | undefined;
  /** If the rows belong to something else than what is on the screen now. */
  outdated?: Outdated | undefined;
  /** For a question that is built, whose rows end at its row limit and nothing else. `onOpen` leads to where it is changed. */
  rowLimit?: { onOpen?: () => void } | undefined;
  /** The values of the parameters that the rows have, in one line. Paper says them. */
  given?: string;
  runLabel?: string;
  onRun: () => void;
  onCancel: () => void;
  /** Absent for people who may not save. */
  onSave?: (() => void) | undefined;
  saving?: boolean;

  /** Whether the chart fits the rows of an earlier run, to keep it until new ones arrive. */
  keepsChart?: (earlier: ResultSet) => boolean;
  /** The table with its settings. Without it, the rows are shown as they are. */
  table?: ((result: ResultSet) => ReactNode) | undefined;
  /** Draws the result, and can hold the settings of the chart. */
  chart: (result: ResultSet) => ReactNode;
  /** The plan of the query. The tab is absent without one. */
  plan?: ReactNode;
  /** The same as `outdated`, for the plan. */
  planOutdated?: Outdated | undefined;
  /** The SQL of a question that is built. The tab is absent without it. */
  sql?: ReactNode;
  /** Shown before the first run. */
  idle?: ReactNode;
  view: ResultView;
  /** How often a menu asked for a view by its name. Each time, a phone uncovers it. */
  calls?: number;
  onViewChange: (view: ResultView) => void;
  /** Shown with an error, such as a button that leads to its place. Call `reveal` before moving the focus to the editor. */
  errorAction?: ((reveal: () => void) => ReactNode) | undefined;
}

/**
 * The screen for one question: how it is asked above, and its answer below. It fills
 * the "workspace" layout of the shell. The sizes of its parts are remembered.
 */
export function QuestionWorkspace({
  title,
  subtitle,
  browser,
  browserKind = "browser",
  browserFirst = false,
  browserWanted,
  editor,
  editorFirst = false,
  text,
  mistake,
  notice,
  explanation,
  parameters,
  actions,
  tools,
  resultActions,
  changed = false,
  execution,
  stored,
  outdated,
  rowLimit,
  given = "",
  runLabel = "Run",
  onRun,
  onCancel,
  onSave,
  saving = false,
  keepsChart = () => true,
  table,
  chart,
  plan,
  planOutdated,
  sql,
  idle,
  view,
  calls = 0,
  onViewChange,
  errorAction,
}: QuestionWorkspaceProps) {
  const [sizes, setSizes] = usePaneSizes();
  const list = use(WorkspaceListContext);
  // A question that still has to be asked starts with what asks it.
  const [side, setSide] = useState(browserFirst ? "own" : sizes.pane);
  const pane = sidePanes[browserKind];
  // On a phone the pane covers the answer, so it starts open only if there is none.
  const wide = useWide();
  const [coversOnPhone, setCoversOnPhone] = useState(browserFirst);
  /** The list of questions, which phones have on a page of its own. */
  const hasList = list !== undefined && wide;
  const showsList = hasList && (browser === undefined || side === "list");
  const browserOpen = (browser !== undefined || hasList) && (wide ? sizes[pane.open] : coversOnPhone);
  const hasEditor = editor !== undefined;
  const [writes, setWrites] = useState(editorFirst);
  const [lastText, setLastText] = useState(text);
  if (lastText !== text) {
    setLastText(text);
    setWrites(true);
  }
  const [lastMistake, setLastMistake] = useState(mistake);
  if (lastMistake !== mistake) {
    setLastMistake(mistake);
    if (mistake !== undefined) {
      setWrites(true);
    }
  }
  const [lastCalls, setLastCalls] = useState(calls);
  if (lastCalls !== calls) {
    setLastCalls(calls);
    setCoversOnPhone(false);
  }
  const [lastWanted, setLastWanted] = useState(browserWanted);
  if (lastWanted !== browserWanted) {
    setLastWanted(browserWanted);
    if (browserWanted !== undefined) {
      setSide("own");
      setCoversOnPhone(true);
    }
  }
  useEffect(() => {
    if (browserWanted !== undefined && !sizes[pane.open]) {
      setSizes({ [pane.open]: true });
    }
    // Once for each object. Whoever closes the pane afterwards keeps it closed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [browserWanted]);
  // Whatever asked: Run, Explain, or a key in the editor or in the field of a parameter.
  const running = execution.state === "running";
  const [wasRunning, setWasRunning] = useState(running);
  if (wasRunning !== running) {
    setWasRunning(running);
    if (running) {
      setWrites(false);
    }
  }
  // At once, because the caller may then move the focus to the editor.
  const reveal = () => { flushSync(() => { setWrites(true); }); };
  const showsEditor = hasEditor && (wide || writes);
  const showsResult = !hasEditor || wide || !writes;
  const setBrowserOpen = (open: boolean) => {
    if (wide) {
      setSizes({ [pane.open]: open });
    } else {
      setCoversOnPhone(open);
    }
  };

  const frame = useFrame(title);
  const ask = () => {
    setCoversOnPhone(false);
    onRun();
  };
  const show = (next: ResultView) => {
    setCoversOnPhone(false);
    setWrites(false);
    onViewChange(next);
  };

  useShortcuts({
    "mod+enter": running ? undefined : () => { ask(); },
    "mod+s": onSave === undefined ? undefined : () => {
      if (!saving) {
        onSave();
      }
    },
    t: () => { show("table"); },
    v: () => { show("chart"); },
    b: browser === undefined && !hasList ? undefined : () => { setBrowserOpen(!browserOpen); },
  });

  const shown = (view === "plan" && plan === undefined) || (view === "sql" && sql === undefined) ? "table" : view;
  // Rows of another connection never stay on the screen.
  const keeps = (fits: (earlier: ResultSet) => boolean) => (earlier: ResultSet) => outdated !== "connection" && fits(earlier);
  const answer = (draw: (result: ResultSet) => ReactNode, shape: "rows" | "bars" = "rows", fits: (earlier: ResultSet) => boolean = () => true) => (
    <Answer keeps={keeps(fits)} shape={shape} execution={execution} idle={idle} errorAction={errorAction?.(reveal)} draw={draw} />
  );

  const [memory] = useState(() => rememberShown()(""));
  const rows = resultOf(execution);
  const givesFiles = use(GivesFilesContext);
  const isPrintable = givesFiles && (shown === "table" || shown === "chart") && execution.state !== "idle" && execution.state !== "cancelled" && execution.state !== "failed" && outdated !== "connection";
  const printing = usePrinting({
    pending: () => (running || (shown === "chart" && memory.read().content?.events?.loading === true) ? 1 : 0),
    sheet: !isPrintable ? undefined : () => {
      // Written by the pane that shows the rows, with the settings that hide some of the columns.
      const { content } = memory.read();
      const isThere = !running && content !== undefined && content.result === rows;
      return (
        <QuestionSheet
          title={title}
          description={noteOf("Rows", outdated) ?? ""}
          filters={given}
          notes={isThere ? missingEvents(content.events) : []}
          at={stored === undefined ? (rows?.askedAt ?? Date.now()) : Date.parse(stored.at)}
          shown={memory}
          content={isThere ? { kind: "rows", ...content } : { kind: "note", text: "This question had no result yet when it was printed." }}
        />
      );
    },
  });

  const toggle = (browser !== undefined || hasList) && (
    wide || browserKind === "browser" ? (
      <IconButton
        icon="panel"
        label={`${browserOpen ? "Hide" : "Show"} the ${browser === undefined ? "questions" : pane.name}`}
        keys="B"
        aria-expanded={browserOpen}
        onClick={() => { setBrowserOpen(!browserOpen); }}
      />
    ) : (
      // A phone shows one of the two, so this is how a question is changed there.
      <Button icon={browserOpen ? "table" : "administration"} onClick={() => { setBrowserOpen(!browserOpen); }}>
        {browserOpen ? "Result" : "Change"}
      </Button>
    )
  );
  // One button, so that the focus stays while it changes.
  const run = (
    <Button
      {...(running ? {} : takesTyped)}
      variant={running ? "secondary" : "primary"}
      keys={running ? undefined : "Mod+Enter"}
      icon={running ? "stop" : "play"}
      className={cx(styles.run)}
      aria-disabled={running && execution.cancelling === true}
      onClick={(event) => {
        if (!running) {
          ask();
        } else if (event.detail < 2 && execution.cancelling !== true) {
          // The second press of a double click on Run is not a wish to cancel.
          onCancel();
        }
      }}
    >
      {running ? (execution.cancelling === true ? "Cancelling" : "Cancel") : runLabel}
    </Button>
  );
  /** On a phone, the query and its answer take turns. */
  const turn = hasEditor && !wide && (
    <Button icon={writes ? "table" : "format"} onClick={() => { setWrites(!writes); }}>{writes ? "Result" : "SQL"}</Button>
  );
  /** What is about the question as a whole. It ends the line of tabs. */
  const own = (
    <>
      <div className={styles.title}>
        <h1 title={title}>{title}</h1>
      </div>
      {!hasEditor && wide && subtitle !== undefined && <span className={styles.subtitle}>{subtitle}</span>}
      {changed && <Badge tone="accent">Not saved</Badge>}
      {!hasEditor && wide && tools}
      {onSave !== undefined && <Button {...takesTyped} keys="Mod+S" pending={saving} onClick={onSave}>Save</Button>}
      {actions}
      {!hasEditor && wide && run}
    </>
  );
  const sidePane = browserOpen && (
    <>
      <div className={styles.browser} style={{ width: sizes[browserKind] }}>
        {hasList && browser === undefined && <h2 className={styles.heading}>Questions</h2>}
        {hasList && browser !== undefined && (
          <div role="group" aria-label="What is shown here" className={styles.choice}>
            {([["list", "Questions"], ["own", browserKind === "browser" ? "Schema" : "Builder"]] as const).map(([id, label]) => (
              <button
                key={id}
                type="button"
                aria-pressed={showsList === (id === "list")}
                onClick={() => {
                  setSide(id);
                  setSizes({ pane: id });
                }}
              >
                {label}
              </button>
            ))}
          </div>
        )}
        <div className={styles.browserContent}>
          {showsList
            ? list
            : browser?.(() => {
              // At once, because the caller may then move the focus to the editor.
              flushSync(() => {
                setCoversOnPhone(false);
                setWrites(true);
              });
            })}
        </div>
      </div>
      <div className={styles.browserSplitter}>
        <Splitter
          label={`Width of the ${pane.name}`}
          orientation="vertical"
          value={sizes[browserKind]}
          min={pane.min}
          max={pane.max}
          step={20}
          onChange={(width) => { setSizes({ [browserKind]: width }); }}
          onReset={() => { setSizes({ [browserKind]: defaultSizes[browserKind] }); }}
        />
      </div>
    </>
  );

  return (
    <PrintContext value={printing.print}>
    <ShownContext value={memory}>
    <MapMemoryContext value={memory.map}>
    <div className={styles.workspace}>
      {printing.element}
      {/* Without the shell, everything stands above the question. */}
      {frame === undefined ? (
        <header className={styles.toolbar}>
          {toggle}
          {own}
        </header>
      ) : (
        <>
          {frame.start !== null && (hasEditor || wide) && createPortal(toggle, frame.start)}
          {frame.end !== null && createPortal(own, frame.end)}
        </>
      )}
      {!hasEditor && !wide && (
        <div className={styles.runBar}>
          {run}
          {frame !== undefined && toggle}
          {subtitle}
          {tools}
        </div>
      )}
      <div className={styles.panes}>
        {/* In the column of the shell, which goes from top to bottom. A phone has none. */}
        {wide && frame !== undefined ? frame.side !== null && createPortal(sidePane && <aside aria-label="List and tools" className={styles.column}>{sidePane}</aside>, frame.side) : sidePane}
        <div className={styles.main} inert={browserOpen && !wide}>
          {turn && (
            <div className={styles.runBar}>
              {run}
              {turn}
              {subtitle}
            </div>
          )}
          {editor !== undefined && (
            <>
              {/* Not removed, so that what was undone or selected stays. */}
              <div className={styles.editor} hidden={!showsEditor} style={wide ? { height: `${String(sizes.editor)}%` } : undefined}>
                <div className={styles.text}>{editor}</div>
                <div className={styles.runBar}>
                  {wide && run}
                  {wide && subtitle}
                  <div className={styles.tools}>{tools}</div>
                </div>
              </div>
              {wide && (
                <Splitter
                  label="Height of the editor"
                  orientation="horizontal"
                  value={sizes.editor}
                  min={15}
                  max={80}
                  step={5}
                  onChange={(height) => { setSizes({ editor: height }); }}
                  onReset={() => { setSizes({ editor: defaultSizes.editor }); }}
                  unitsPerPixel={(separator) => 100 / Math.max(separator.parentElement?.clientHeight ?? 0, 1)}
                />
              )}
            </>
          )}
          {notice !== undefined && <div className={styles.notice}>{notice}</div>}
          {parameters !== undefined && <div className={styles.parameters}>{parameters}</div>}
          {showsResult && Boolean(explanation) && <div className={styles.explanation}>{explanation}</div>}
          <section aria-label="Result" hidden={!showsResult} className={styles.result}>
            <Tabs
              fill
              label="Result"
              selected={shown}
              onSelect={onViewChange}
              note={(
                <Status execution={execution} rowLimit={shown === "plan" ? undefined : rowLimit} stored={shown === "plan" ? undefined : stored} note={shown === "plan" ? noteOf("Plan", planOutdated) : "result" in execution && noteOf("Rows", outdated)} />
              )}
              aside={<div className={styles.about}>{resultActions}</div>}
              tabs={[
                {
                  id: "table",
                  label: "Table",
                  content: answer(table ?? ((result) => (
                    <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
                      <div className={styles.table}>
                        <ResultsTable result={result} label={`Result of ${title}`} />
                      </div>
                    </Suspense>
                  ))),
                },
                {
                  id: "chart",
                  label: "Chart",
                  content: answer((result) => <div className={styles.chart}>{chart(result)}</div>, "bars", keepsChart),
                },
                ...(plan === undefined ? [] : [{ id: "plan" as const, label: "Plan", content: plan }]),
                ...(sql === undefined ? [] : [{ id: "sql" as const, label: "SQL", content: sql }]),
              ]}
            />
          </section>
        </div>
      </div>
    </div>
    </MapMemoryContext>
    </ShownContext>
    </PrintContext>
  );
}

const earlier: Record<Outdated, string> = { values: "earlier values", query: "an earlier query", connection: "another connection" };
const noteOf = (what: string, outdated: Outdated | undefined) => outdated && `${what} of ${earlier[outdated]}`;

/** The result, or what there is instead of one. */
export function Answer({
  execution,
  idle = <EmptyState title="No result yet">Run the query to see its rows here.</EmptyState>,
  errorAction,
  shape = "rows",
  keeps = () => false,
  draw,
}: {
  execution: Execution;
  idle?: ReactNode;
  errorAction?: ReactNode;
  /** Of its outline while it is awaited. */
  shape?: "rows" | "bars";
  /** Whether the earlier rows stay, dimmed, while the same place waits for new ones. */
  keeps?: (earlier: ResultSet) => boolean;
  draw: (result: ResultSet) => ReactNode;
}) {
  const [earlier, setEarlier] = useState<ResultSet>();
  const next = execution.state === "succeeded" ? execution.result : execution.state === "running" ? earlier : undefined;
  if (next !== earlier) {
    setEarlier(next);
  }
  switch (execution.state) {
    case "idle":
      return idle;
    case "running":
    case "succeeded": {
      const isEarlier = execution.result === undefined;
      const shown = execution.result ?? (earlier !== undefined && keeps(earlier) ? earlier : undefined);
      return shown === undefined ? (
        <LoadingState shape={shape} visible={execution.state === "running" && execution.waiting !== undefined}>
          {execution.state === "running" ? runningText(execution) : ""}
        </LoadingState>
      ) : (
        // The same element before and after, so that what was opened or switched off in it stays.
        <div className={styles.answer} data-earlier={isEarlier || undefined} inert={isEarlier}>{draw(shown)}</div>
      );
    }
    case "cancelled":
      return <EmptyState title="Cancelled">The query was stopped before it finished.</EmptyState>;
    case "failed":
      return <Failure error={execution.error} action={errorAction} />;
  }
}

function Failure({ error, action }: { error: QueryError; action: ReactNode }) {
  const { code, message, detail, hint, sqlState, requestId } = error;
  if (code === "view_not_filled") { // Nothing is wrong with the question.
    return <EmptyState title="No data yet">{message}{detail !== undefined && <span className={styles.message}>{detail}</span>}</EmptyState>;
  }
  return (
    <ErrorState title="The query failed" action={action} requestId={requestId}>
      <span className={styles.message}>{message}</span>
      {detail !== undefined && <span className={styles.message}>{detail}</span>}
      {hint !== undefined && <span className={styles.message}>Hint: {hint}</span>}
      {sqlState !== undefined && <span className={styles.message}>PostgreSQL error {sqlState}</span>}
    </ErrorState>
  );
}

function Status({ execution, rowLimit, stored, note }: { execution: Execution; rowLimit: { onOpen?: () => void } | undefined; stored: StoredInfo | undefined; note: string | false | undefined }) {
  // A phone has room for the number of rows only. Their age is above, with the schedule.
  const wide = useWide();
  const hasRowLimit = rowLimit !== undefined;
  const missing = execution.state === "succeeded" ? missingRowsText(execution.result, hasRowLimit) : undefined;
  const tone = execution.state === "succeeded" && (execution.result.truncated || execution.result.unsorted === true) ? "warning" : "neutral";
  let text = "";
  if (execution.state === "succeeded") {
    const rows = rowsText(execution.result, hasRowLimit);
    text = stored === undefined && wide ? `${rows} in ${formatDuration(execution.duration)}` : rows;
  } else if (execution.state === "failed" && execution.duration !== undefined) {
    text = `Failed after ${formatDuration(execution.duration)}`;
  } else if (execution.state === "cancelled" && execution.duration !== undefined) {
    text = `Cancelled after ${formatDuration(execution.duration)}`;
  }
  return (
    // There from the start, because screen readers announce only what changes in it.
    <div className={styles.status} data-idle={execution.state === "idle" || undefined}>
      {execution.state === "running" && (
        <>
          {execution.result !== undefined && `${rowsText(execution.result)}, `}
          <Elapsed key={execution.startedAt} startedAt={execution.startedAt} what={execution.waiting === undefined ? "running" : "waiting"} />
        </>
      )}
      <span role="status">
        {execution.state === "running" ? <span className="visually-hidden">{runningText(execution)}</span> : text}
        {execution.state === "succeeded" && stored !== undefined && wide && <>, <StoredAge stored={stored} continues /></>}
        {missing !== undefined && <> {
          // Another limit than its own is not in the question.
          rowLimit?.onOpen === undefined || (execution.state === "succeeded" && execution.result.truncated)
            ? <Badge tone={tone}>{missing}</Badge>
            : <button type="button" className={styles.limit} title="Change the row limit" onClick={rowLimit.onOpen}><Badge tone={tone}>{missing}</Badge></button>
        }</>}
        {typeof note === "string" && <> <Badge tone="warning">{note}</Badge></>}
      </span>
    </div>
  );
}

/** Counts up. Not announced, because it never stops changing. */
function Elapsed({ startedAt, what }: { startedAt: number; what: "running" | "waiting" }) {
  const [elapsed, setElapsed] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => {
      setElapsed(performance.now() - startedAt);
    }, 100);
    return () => {
      window.clearInterval(timer);
    };
  }, [startedAt]);
  // Tenths are enough while it moves.
  return <span aria-hidden="true">{what} for {elapsed < 60_000 ? `${(elapsed / 1000).toFixed(1)} s` : formatDuration(elapsed)}</span>;
}
