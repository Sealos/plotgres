import {
  lazy,
  type ReactNode,
  Suspense,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";

import { ParameterInputs, ParameterPanel } from "../editor/Parameters";
import { type Settling, useSettling } from "../editor/settling";
import { SettlingContext } from "../editor/settlingContext";
import { type LoadValues, SqlEditor, type SqlEditorHandle, type SqlProblem, type SqlRun } from "../editor/SqlEditor";
import { PlanView } from "../plan/PlanView";
import type { ResultSet } from "../results/resultSet";
import type { Outdated } from "../runs/answer";
import type { StoredInfo } from "../runs/run";
import { SchemaBrowser, type SchemaBrowserProps } from "../schema/SchemaBrowser";
import { adviceFor } from "../sql/advice";
import { indexCatalog } from "../sql/catalog";
import type { LoadList } from "../sql/choices";
import {
  declarationsFor,
  findParameters,
  onlyOptionalIn,
  type ParameterDeclaration,
  type ParameterInput,
  resolveParameters,
} from "../sql/parameters";
import type { SentValue } from "../sql/several";
import { charactersBefore } from "../sql/tokens";
import type { WantedHelp } from "../sqlhelp/types";
import { Button, Dialog, Icon, Menu, MenuItem, useToast } from "../ui";
import type { Execution } from "./execution";
import { QuestionWorkspace, type ResultView } from "./QuestionWorkspace";
import styles from "./SqlWorkspace.module.css";

// Loaded only when somebody asks for it.
const SqlHelp = lazy(async () => ({ default: (await import("../sqlhelp/SqlHelp")).SqlHelp }));

/** A run whose parameters are complete and valid. */
export interface SqlRequest extends SqlRun {
  /** By name, for the parameters in this SQL. The text of the value, or null. */
  values: Readonly<Record<string, SentValue>>;
}

export interface SqlWorkspaceProps {
  title: string;
  subtitle?: ReactNode;
  /** The id of the question, once it has one. Another one starts a new history in the editor. */
  questionId?: string | undefined;
  /** Moves the focus to the editor once it has loaded, for a page that is there to write. */
  startWriting?: boolean;
  sql: string;
  onSqlChange: (sql: string) => void;
  schema: Pick<
    SchemaBrowserProps,
    "connectionId" | "catalog" | "loading" | "error" | "onRefresh" | "onPreview" | "publicTables"
  >;
  /** See SqlEditor. */
  loadValues?: LoadValues | undefined;
  /** All that were ever declared. Pass them through declarationsFor to save those in use. */
  declarations: readonly ParameterDeclaration[];
  onDeclarationsChange: (declarations: readonly ParameterDeclaration[]) => void;
  values: ParameterInput;
  onValuesChange: (values: ParameterInput) => void;
  /** Asks for the lists of the parameters that have one. */
  loadList?: LoadList;
  /** The settings of the list of a parameter. The parameters are those in use. */
  list?: (
    parameter: ParameterDeclaration,
    all: readonly ParameterDeclaration[],
    onChange: (changed: ParameterDeclaration) => void,
  ) => ReactNode;

  /** Of the page, if it does more with the values than this. */
  settling?: Settling;
  /** An error is marked when its object is new, in the SQL that was sent last unless it has its own. */
  execution: Execution;
  /** See QuestionWorkspace. */
  stored?: StoredInfo | undefined;
  outdated?: Outdated | undefined;
  /** See QuestionWorkspace. */
  given?: string;
  onRun: (request: SqlRequest) => void;
  onCancel: () => void;
  onSave?: (() => void) | undefined;
  saving?: boolean;
  /**
   * `analyze` runs the query to measure it. Request the plan with VERBOSE, which adds the
   * schema of each table. Without it, the sizes of the tables are not known.
   */
  onExplain?: ((request: SqlRequest, analyze: boolean) => void) | undefined;
  /** See QuestionWorkspace. */
  runLabel?: string;
  notice?: ReactNode;
  explanation?: ReactNode;
  /** Buttons for the question as a whole, after Save. */
  actions?: ReactNode;
  /** More buttons beside those of the editor. */
  tools?: ReactNode;
  /** Whether a language model helps with SQL on this connection. */
  offersHelp?: boolean;
  /** Buttons that act on the rows. */
  resultActions?: ReactNode;
  /** Whether something is not saved. */
  changed?: boolean;
  /** The parsed JSON of the last EXPLAIN. */
  plan?: unknown;
  planOutdated?: Outdated | undefined;
  keepsChart?: (earlier: ResultSet) => boolean;
  /** The table with its settings, see QuestionWorkspace. */
  table?: (result: ResultSet) => ReactNode;
  chart: (result: ResultSet) => ReactNode;
  view: ResultView;
  onViewChange: (view: ResultView) => void;
}

/** How long somebody has to stop typing until the rest of the page follows, in milliseconds. */
const pause = 150;

/** A text as it was before somebody began to type, until they pause. The function sets it at once. */
function useSettledText(text: string): [settled: string, settle: (text: string) => void] {
  const [settled, settle] = useState(text);
  useEffect(() => {
    if (settled === text) {
      return;
    }
    const timer = window.setTimeout(() => {
      settle(text);
    }, pause);
    return () => {
      window.clearTimeout(timer);
    };
  }, [text, settled]);
  return [settled, settle];
}

/** The workspace of a question that is written in SQL. */
export function SqlWorkspace(props: SqlWorkspaceProps) {
  const { sql, onSqlChange, schema, declarations, onDeclarationsChange, values, onValuesChange, execution, plan } =
    props;
  const editor = useRef<SqlEditorHandle>(null);
  const { startWriting = false } = props;
  const [startsWriting] = useState(startWriting);
  const editorRef = useCallback(
    (handle: SqlEditorHandle | null) => {
      if (startsWriting && editor.current === null) {
        handle?.focus();
      }
      editor.current = handle;
    },
    [startsWriting],
  );
  const toast = useToast();
  const [hasSelection, setHasSelection] = useState(false);
  const [declaring, setDeclaring] = useState(false);
  const [wanted, setWanted] = useState<WantedHelp>();
  /** The SQL of the last attempt, which its error is about. */
  const [sent, setSent] = useState<SqlRun>();
  /** The error to mark. The same object is marked only once, so that it cannot return to corrected SQL. */
  const [marked, setMarked] = useState<{ error: SqlProblem; malformed: boolean }>();
  const [lastFailure, setLastFailure] = useState<SqlProblem>();
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();

  // What is around the editor follows once somebody pauses. What runs is always read from the text itself, see check.
  const [settled, settle] = useSettledText(sql);
  const parameters = useMemo(() => declarationsFor(settled, declarations), [settled, declarations]);
  const optional = useMemo(() => onlyOptionalIn(settled), [settled]);
  const advice = useMemo(() => adviceFor(settled), [settled]);
  // The editor adds those in the text, except the one that is being written.
  const names = useMemo(
    () => declarations.flatMap(({ name, type }) => (type === "period" ? [`${name}.start`, `${name}.end`] : [name])),
    [declarations],
  );
  const tableRows = useMemo(() => {
    const index = schema.catalog && indexCatalog(schema.catalog);
    return (inSchema: string, table: string) => index?.schemas.get(inSchema)?.get(table)?.table.estimated_rows;
  }, [schema.catalog]);

  const failure = execution.state === "failed" ? execution.error : undefined;
  const [lastQuestion, setLastQuestion] = useState(props.questionId);
  if (props.questionId !== lastQuestion) {
    setLastQuestion(props.questionId);
    // A new question gets its id when it is first saved, and stays the same.
    if (lastQuestion !== undefined) {
      setSent(undefined);
      setMarked(undefined);
      setProblems(undefined);
    }
  } else if (failure !== lastFailure) {
    setLastFailure(failure);
    setMarked(failure && { error: { ...(sent ?? { sql, from: 0 }), ...failure }, malformed: false });
  }
  const stateToHelp = props.offersHelp !== true || sql.trim() === "" ? undefined : failure?.sqlState;
  const clearMalformed = () => {
    setMarked((current) => (current?.malformed === true ? undefined : current));
  };

  const own = useSettling();
  const settling = props.settling ?? own;
  /** Calls `send` if the parameters allow it, otherwise shows what is wrong. `counted` has the values that count, if there are parameters. */
  function check(run: SqlRun, counted: ParameterInput | undefined, send: (request: SqlRequest) => void) {
    if (execution.state === "running" || run.sql.trim() === "") {
      return;
    }
    const [mistake] = findParameters(run.sql).malformed;
    if (mistake !== undefined) {
      setMarked({
        error: {
          message: mistake.message,
          position: charactersBefore(run.sql, mistake.from) + 1,
          ...run,
        },
        malformed: true,
      });
      return;
    }
    clearMalformed();
    const resolved = resolveParameters(declarationsFor(run.sql, declarations), counted ?? values);
    if (resolved.ok) {
      setSent(run);
      setProblems(undefined);
      send({ ...run, values: resolved.values });
    } else {
      setProblems(resolved.problems);
      toast("error", "Not run: some parameters need a value.", { passes: true });
    }
  }

  const declare = (changed: ParameterDeclaration) => {
    setProblems(undefined);
    onDeclarationsChange([...declarations.filter(({ name }) => name !== changed.name), changed]);
  };
  // What is typed first becomes a value, and changes the page.
  const latest = useRef({ check, props });
  useLayoutEffect(() => {
    latest.current = { check, props };
  });
  const run = (what: SqlRun) => {
    settling.settle("run", (counted) => {
      latest.current.check(what, counted, latest.current.props.onRun);
    });
  };
  const runCurrent = () => {
    run(editor.current?.current() ?? { sql, from: 0 });
  };
  const explain = (analyze: boolean) => {
    const what = editor.current?.current() ?? { sql, from: 0 };
    settling.settle("plan", (counted) => {
      latest.current.check(what, counted, (request) => latest.current.props.onExplain?.(request, analyze));
    });
  };
  /** Only its code and its place, counted in all of the editor. The text of an error can have values of the data. */
  const errorToSend = (state: string): NonNullable<WantedHelp["error"]> => {
    const { sql: ran = "", from = 0, position } = marked?.error ?? {};
    const isThere = position !== undefined && ran !== "" && sql.startsWith(ran, from);
    return { sqlstate: state, position: isThere ? charactersBefore(sql, from) + position : 0 };
  };
  const reportFormat = (message: string) => {
    toast("error", message);
  };

  return (
    <SettlingContext value={settling.context}>
      <QuestionWorkspace
        title={props.title}
        subtitle={props.subtitle}
        execution={execution}
        stored={props.stored}
        outdated={props.outdated}
        given={props.given ?? ""}
        planOutdated={props.planOutdated}
        runLabel={hasSelection ? "Run selection" : (props.runLabel ?? "Run")}
        onRun={runCurrent}
        onCancel={props.onCancel}
        onSave={props.onSave}
        saving={props.saving ?? false}
        {...(props.keepsChart === undefined ? {} : { keepsChart: props.keepsChart })}
        table={props.table}
        chart={props.chart}
        view={props.view}
        onViewChange={props.onViewChange}
        plan={plan === undefined ? undefined : <PlanView plan={plan} tableRows={tableRows} />}
        errorAction={
          failure?.position === undefined && stateToHelp === undefined
            ? undefined
            : (reveal) => (
                <>
                  {failure?.position !== undefined && (
                    <Button
                      onClick={() => {
                        reveal();
                        editor.current?.goToProblem();
                      }}
                    >
                      Go to the error
                    </Button>
                  )}
                  {stateToHelp !== undefined && (
                    <Button
                      onClick={() => {
                        setWanted({ kind: "correct", sql, error: errorToSend(stateToHelp) });
                      }}
                    >
                      Help with this error
                    </Button>
                  )}
                </>
              )
        }
        browser={(done) => (
          <SchemaBrowser
            {...schema}
            onInsert={(name) => {
              done();
              editor.current?.insert(name);
            }}
          />
        )}
        changed={props.changed ?? false}
        actions={props.actions}
        resultActions={props.resultActions}
        tools={
          <>
            <Button
              variant="quiet"
              keys="Shift+Alt+F"
              onClick={() => {
                void editor.current?.format().then((result) => {
                  if (!result.ok) {
                    reportFormat(result.message);
                  }
                });
              }}
            >
              Format
            </Button>
            <Button
              variant="quiet"
              onClick={() => {
                setDeclaring(true);
              }}
            >
              Parameters
            </Button>
            {props.onExplain !== undefined && (
              <Menu
                label="Explain"
                trigger={(trigger) => (
                  <Button {...trigger} variant="quiet">
                    Explain
                  </Button>
                )}
              >
                <MenuItem
                  onSelect={() => {
                    explain(false);
                  }}
                >
                  <span className={styles.choice}>
                    Explain
                    <small>Shows how PostgreSQL would run the query, without running it.</small>
                  </span>
                </MenuItem>
                <MenuItem
                  onSelect={() => {
                    explain(true);
                  }}
                >
                  <span className={styles.choice}>
                    Explain with ANALYZE
                    <small>Runs the query to measure each step. This takes as long as the query.</small>
                  </span>
                </MenuItem>
              </Menu>
            )}
            {props.offersHelp === true && (
              <Menu
                label="AI SQL assistant"
                trigger={(trigger) => (
                  <Button {...trigger} variant="quiet">
                    AI SQL assistant
                  </Button>
                )}
              >
                <MenuItem
                  onSelect={() => {
                    setWanted({ kind: "describe", sql });
                  }}
                >
                  <span className={styles.choice}>
                    Describe what you want
                    <small>Gets a proposal for the SQL, to take or to discard.</small>
                  </span>
                </MenuItem>
                {sql.trim() !== "" && (
                  <MenuItem
                    onSelect={() => {
                      setWanted({ kind: "explain", sql });
                    }}
                  >
                    <span className={styles.choice}>
                      Explain this SQL
                      <small>Says in words what the query returns.</small>
                    </span>
                  </MenuItem>
                )}
              </Menu>
            )}
            {props.tools}
          </>
        }
        editorFirst={startsWriting}
        text={sql}
        mistake={marked?.malformed === true ? marked : undefined}
        editor={
          <SqlEditor
            ref={editorRef}
            label={`SQL of ${props.title}`}
            documentId={props.questionId}
            value={sql}
            onChange={(next) => {
              clearMalformed();
              onSqlChange(next);
            }}
            catalog={schema.catalog}
            loadValues={props.loadValues}
            parameters={names}
            problem={marked?.error}
            onRun={run}
            onCancel={() => {
              if (execution.state === "running") {
                props.onCancel();
              }
            }}
            onSave={() => {
              if (props.saving !== true) {
                props.onSave?.();
              }
            }}
            onFormatFailed={reportFormat}
            onSelectionChange={setHasSelection}
          />
        }
        notice={props.notice}
        explanation={props.explanation}
        parameters={
          parameters.length === 0 && advice === undefined ? undefined : (
            <>
              {advice !== undefined && (
                <div className={styles.advice} role="note">
                  <Icon name="warning" size={14} />
                  <p>{advice.message}</p>
                  <Button
                    variant="quiet"
                    onClick={() => {
                      // Of the text as it is now: something can have been typed since the advice was made.
                      const now = adviceFor(sql);
                      if (now !== undefined) {
                        editor.current?.replace(now.sql);
                        settle(now.sql);
                      }
                    }}
                  >
                    Correct it
                  </Button>
                </div>
              )}
              {parameters.length > 0 && (
                <ParameterInputs
                  parameters={parameters}
                  values={values}
                  problems={problems}
                  loadList={props.loadList}
                  onChange={(next) => {
                    setProblems(undefined);
                    onValuesChange(next);
                  }}
                  onSubmit={runCurrent}
                />
              )}
            </>
          )
        }
      />
      <Dialog
        open={declaring}
        wide
        title="Parameters"
        loses={false}
        onClose={() => {
          setDeclaring(false);
        }}
        actions={
          <Button
            variant="primary"
            onClick={() => {
              setDeclaring(false);
            }}
          >
            Done
          </Button>
        }
      >
        <ParameterPanel
          parameters={parameters}
          optional={optional}
          list={(parameter) => props.list?.(parameter, parameters, declare)}
          onChange={declare}
        />
      </Dialog>
      {wanted !== undefined && schema.connectionId !== undefined && (
        <Suspense fallback={null}>
          <SqlHelp
            connectionId={schema.connectionId}
            wanted={wanted}
            onTake={(proposed) => {
              flushSync(() => {
                setWanted(undefined);
              });
              editor.current?.replace(proposed);
            }}
            onClose={() => {
              setWanted(undefined);
            }}
          />
        </Suspense>
      )}
    </SettlingContext>
  );
}
