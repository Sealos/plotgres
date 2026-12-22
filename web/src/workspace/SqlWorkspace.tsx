import { type ReactNode, useMemo, useRef, useState } from "react";

import { ParameterInputs, ParameterPanel } from "../editor/Parameters";
import { SqlEditor, type SqlEditorHandle, type SqlProblem, type SqlRun } from "../editor/SqlEditor";
import { PlanView } from "../plan/PlanView";
import type { ResultSet } from "../results/resultSet";
import { SchemaBrowser, type SchemaBrowserProps } from "../schema/SchemaBrowser";
import { indexCatalog } from "../sql/catalog";
import {
  declarationsFor,
  findParameters,
  malformedParameterMessage,
  type ParameterDeclaration,
  type ParameterInput,
  resolveParameters,
} from "../sql/parameters";
import { charactersBefore } from "../sql/tokens";
import { Button, Dialog, IconButton, Menu, MenuItem, useToast } from "../ui";
import type { Execution } from "./execution";
import { QuestionWorkspace, type ResultView } from "./QuestionWorkspace";
import styles from "./SqlWorkspace.module.css";

/** A run whose parameters are complete and valid. */
export interface SqlRequest extends SqlRun {
  /** By name, for the parameters in this SQL. The text of the value, or null. */
  values: Readonly<Record<string, string | null>>;
}

export interface SqlWorkspaceProps {
  title: string;
  subtitle?: ReactNode;
  sql: string;
  onSqlChange: (sql: string) => void;
  schema: Pick<SchemaBrowserProps, "catalog" | "loading" | "error" | "onRefresh">;
  /** All that were ever declared. Pass them through declarationsFor to save those in use. */
  declarations: readonly ParameterDeclaration[];
  onDeclarationsChange: (declarations: readonly ParameterDeclaration[]) => void;
  values: ParameterInput;
  onValuesChange: (values: ParameterInput) => void;

  execution: Execution;
  onRun: (request: SqlRequest) => void;
  onCancel: () => void;
  onSave?: (() => void) | undefined;
  saving?: boolean;
  /** `analyze` runs the query to measure it. */
  onExplain?: ((request: SqlRequest, analyze: boolean) => void) | undefined;
  /** The parsed JSON of the last EXPLAIN. */
  plan?: unknown;
  chart: (result: ResultSet) => ReactNode;
  view: ResultView;
  onViewChange: (view: ResultView) => void;
}

/** The workspace of a question that is written in SQL. */
export function SqlWorkspace(props: SqlWorkspaceProps) {
  const { sql, onSqlChange, schema, declarations, onDeclarationsChange, values, onValuesChange, execution, plan } = props;
  const editor = useRef<SqlEditorHandle>(null);
  const toast = useToast();
  const [hasSelection, setHasSelection] = useState(false);
  const [declaring, setDeclaring] = useState(false);
  /** Found before anything was sent. The object stays the same until the next attempt. */
  const [malformed, setMalformed] = useState<SqlProblem>();
  /** To place an error only in the text that it is about. */
  const [sent, setSent] = useState<SqlRun>();
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();

  const parameters = useMemo(() => declarationsFor(sql, declarations), [sql, declarations]);
  const names = useMemo(() => parameters.map(({ name }) => name), [parameters]);
  const tableRows = useMemo(() => {
    const index = schema.catalog && indexCatalog(schema.catalog);
    return (inSchema: string | undefined, table: string) =>
      (inSchema === undefined ? index?.byName.get(table) : index?.schemas.get(inSchema)?.get(table))?.table.estimated_rows;
  }, [schema.catalog]);

  /** Calls `send` if the parameters allow it, otherwise shows what is wrong. */
  function check(run: SqlRun, send: (request: SqlRequest) => void) {
    if (execution.state === "running" || run.sql.trim() === "") {
      return;
    }
    const [mistake] = findParameters(run.sql).malformed;
    if (mistake !== undefined) {
      setMalformed({
        message: malformedParameterMessage(mistake),
        position: charactersBefore(run.sql, mistake.from) + 1,
        from: run.from,
      });
      return;
    }
    setMalformed(undefined);
    const resolved = resolveParameters(declarationsFor(run.sql, declarations), values);
    if (resolved.ok) {
      setSent(run);
      setProblems(undefined);
      send({ ...run, values: resolved.values });
    } else {
      setProblems(resolved.problems);
      toast("error", "Not run: some parameters need a value.");
    }
  }

  const run = (what: SqlRun) => { check(what, props.onRun); };
  const runCurrent = () => { run(editor.current?.current() ?? { sql, from: 0 }); };
  const explain = (analyze: boolean) => {
    check(editor.current?.current() ?? { sql, from: 0 }, (request) => props.onExplain?.(request, analyze));
  };
  const reportFormat = (message: string) => { toast("error", message); };

  const failure = execution.state === "failed" ? execution.error : undefined;
  const problem = useMemo(() => malformed ?? (failure && { ...sent, ...failure }), [malformed, failure, sent]);

  return (
    <>
      <QuestionWorkspace
        title={props.title}
        subtitle={props.subtitle}
        execution={execution}
        runLabel={hasSelection ? "Run selection" : "Run"}
        onRun={runCurrent}
        onCancel={props.onCancel}
        onSave={props.onSave}
        saving={props.saving ?? false}
        chart={props.chart}
        view={props.view}
        onViewChange={props.onViewChange}
        plan={plan === undefined ? undefined : <PlanView plan={plan} tableRows={tableRows} />}
        errorAction={
          failure?.position === undefined ? undefined : (
            <Button onClick={() => { editor.current?.goToProblem(); }}>Go to the error</Button>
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
        actions={
          <>
            <IconButton
              icon="format"
              label="Format the SQL (Shift+Alt+F)"
              onClick={() => {
                void editor.current?.format().then((result) => {
                  if (!result.ok) {
                    reportFormat(result.message);
                  }
                });
              }}
            />
            <IconButton icon="administration" label="Parameters" onClick={() => { setDeclaring(true); }} />
            {props.onExplain !== undefined && (
              <Menu label="Explain" trigger={(trigger) => <IconButton {...trigger} icon="plan" label="Explain" />}>
                <MenuItem onSelect={() => { explain(false); }}>
                  <span className={styles.choice}>
                    Explain
                    <small>Shows how PostgreSQL would run the query, without running it.</small>
                  </span>
                </MenuItem>
                <MenuItem onSelect={() => { explain(true); }}>
                  <span className={styles.choice}>
                    Explain with ANALYZE
                    <small>Runs the query to measure each step. This takes as long as the query.</small>
                  </span>
                </MenuItem>
              </Menu>
            )}
          </>
        }
        editor={
          <SqlEditor
            ref={editor}
            label={`SQL of ${props.title}`}
            value={sql}
            onChange={(next) => {
              setMalformed(undefined);
              onSqlChange(next);
            }}
            catalog={schema.catalog}
            parameters={names}
            problem={problem}
            onRun={run}
            onCancel={() => {
              if (execution.state === "running") {
                props.onCancel();
              }
            }}
            onSave={() => props.onSave?.()}
            onFormatFailed={reportFormat}
            onSelectionChange={setHasSelection}
          />
        }
        parameters={
          parameters.length === 0 ? undefined : (
            <ParameterInputs
              parameters={parameters}
              values={values}
              problems={problems}
              onChange={(next) => {
                setProblems(undefined);
                onValuesChange(next);
              }}
              onSubmit={runCurrent}
            />
          )
        }
      />
      <Dialog
        open={declaring}
        wide
        title="Parameters"
        onClose={() => { setDeclaring(false); }}
        actions={<Button variant="primary" onClick={() => { setDeclaring(false); }}>Done</Button>}
      >
        <ParameterPanel
          parameters={parameters}
          onChange={(changed) => {
            setProblems(undefined);
            onDeclarationsChange([...declarations.filter(({ name }) => name !== changed.name), changed]);
          }}
        />
      </Dialog>
    </>
  );
}
