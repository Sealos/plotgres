import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";

import { Chart } from "../charts/Chart";
import type { ChartSpec } from "../charts/model";
import { ParameterInputs, ParameterPanel } from "../editor/Parameters";
import { SqlEditor, type SqlEditorHandle } from "../editor/SqlEditor";
import { PlanView } from "../plan/PlanView";
import { toPublicTables } from "../schema/publicTables";
import { SchemaBrowser } from "../schema/SchemaBrowser";
import { PageHeader } from "../shell/AppShell";
import { declarationsFor, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";
import { Button, useToast } from "../ui";
import type { Execution } from "../workspace/execution";
import type { ResultView } from "../workspace/QuestionWorkspace";
import { SqlWorkspace } from "../workspace/SqlWorkspace";
import { daily } from "./data";
import styles from "./Gallery.module.css";
import { estimatedPlan, largeCatalog, measuredPlan, orderParameters, orderSql, shopCatalog } from "./sqlData";

const spec: ChartSpec = {
  type: "line",
  x: "day",
  series: [{ column: "Online" }, { column: "In store" }, { column: "Partners" }],
};

const wrongSql = orderSql.replace("from recent\n", "from recnt\n");
const failure = {
  state: "failed",
  duration: 14,
  error: {
    message: 'relation "recnt" does not exist',
    hint: 'There is a WITH item named "recent", but it is not referenced here.',
    sqlState: "42P01",
    position: wrongSql.indexOf("recnt") + 1,
  },
} satisfies Execution;

/** ?view=chart or plan, and ?state=idle, running or failed show other states. */
export function SqlWorkspacePage() {
  const [search] = useSearchParams();
  const toast = useToast();
  const state = search.get("state");
  const [sql, setSql] = useState(state === "failed" ? wrongSql : orderSql);
  const [declarations, setDeclarations] = useState(orderParameters);
  const [values, setValues] = useState<ParameterInput>({});
  const [view, setView] = useState<ResultView>((search.get("view") as ResultView | null) ?? "table");
  const [plan, setPlan] = useState<unknown>(view === "plan" ? measuredPlan : undefined);
  const [execution, setExecution] = useState<Execution>(() => {
    switch (state) {
      case "idle":
        return { state: "idle" };
      case "running":
        return { state: "running", startedAt: performance.now() };
      case "failed":
        return failure;
      default:
        return { state: "succeeded", result: daily(180), duration: 312 };
    }
  });
  const timer = useRef<number>(undefined);
  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
    },
    [],
  );

  return (
    <SqlWorkspace
      title="Orders per day and channel"
      subtitle="Shop"
      sql={sql}
      onSqlChange={setSql}
      schema={{
        catalog: shopCatalog,
        onRefresh: () => {
          toast("success", "This would read the schema again.");
        },
      }}
      declarations={declarations}
      onDeclarationsChange={setDeclarations}
      values={values}
      onValuesChange={setValues}
      execution={execution}
      onRun={(request) => {
        const startedAt = performance.now();
        setExecution({ state: "running", startedAt });
        timer.current = window.setTimeout(() => {
          setExecution(
            request.sql.includes("recnt")
              ? {
                  ...failure,
                  error: { ...failure.error, position: request.sql.indexOf("recnt") + 1, from: request.from },
                }
              : { state: "succeeded", result: daily(180), duration: performance.now() - startedAt },
          );
        }, 1500);
      }}
      onCancel={() => {
        window.clearTimeout(timer.current);
        setExecution({ state: "cancelled", duration: 700 });
      }}
      onSave={() => {
        toast("success", "Question saved.");
      }}
      onExplain={(_, analyze) => {
        setPlan(analyze ? measuredPlan : estimatedPlan);
        setView("plan");
      }}
      plan={plan}
      chart={(result) => <Chart result={result} spec={spec} label="Orders per day and channel" />}
      view={view}
      onViewChange={setView}
    />
  );
}

export function EditorPage() {
  const editor = useRef<SqlEditorHandle>(null);
  const toast = useToast();
  const [sql, setSql] = useState(orderSql);
  const [wrong, setWrong] = useState(
    "select o.id, {{a.b}}, 'text {{not a parameter}}', $$ {{nor this}} $$, 42\nfrom ordres o\nwhere o.total > {{minimum}};",
  );
  const [problem] = useState(() => ({
    message: 'relation "ordres" does not exist',
    position: wrong.indexOf("ordres") + 1,
  }));
  return (
    <>
      <PageHeader
        title="SQL editor"
        actions={
          <Button
            icon="format"
            onClick={() => {
              void editor.current?.format().then((result) => {
                if (!result.ok) {
                  toast("error", result.message);
                }
              });
            }}
          >
            Format
          </Button>
        }
      />
      <div className={styles.pane}>
        <SqlEditor
          ref={editor}
          label="Query"
          value={sql}
          onChange={setSql}
          catalog={shopCatalog}
          parameters={["since", "country", "minimum"]}
          onRun={({ from }) => {
            toast("success", from === 0 ? "This would run the query." : "This would run the selection.");
          }}
          onFormatFailed={(message) => {
            toast("error", message);
          }}
        />
      </div>
      <section className={styles.example}>
        <h2>With an error</h2>
        <div className={styles.pane}>
          <SqlEditor
            label="Query with an error"
            value={wrong}
            onChange={setWrong}
            catalog={shopCatalog}
            problem={problem}
          />
        </div>
      </section>
      <section className={styles.example}>
        <h2>Read only</h2>
        <div className={styles.pane}>
          <SqlEditor label="Read-only query" value={orderSql} onChange={() => undefined} readOnly />
        </div>
      </section>
    </>
  );
}

export function ParametersPage() {
  const [declarations, setDeclarations] = useState<readonly ParameterDeclaration[]>([
    ...orderParameters,
    { name: "paid", label: "Paid", type: "boolean", defaultValue: null, required: false },
    { name: "until", label: "Until", type: "timestamp", defaultValue: null, required: true },
  ]);
  const [values, setValues] = useState<ParameterInput>({ minimum: "1,5" });
  const parameters = declarationsFor("{{since}} {{country}} {{minimum}} {{paid}} {{until}}", declarations);
  return (
    <>
      <PageHeader title="Parameters" />
      <ParameterInputs
        parameters={parameters}
        values={values}
        onChange={setValues}
        onSubmit={() => undefined}
        problems={{ minimum: "Enter a number, with a point for decimals.", until: "Enter a value." }}
      />
      <section className={styles.example}>
        <h2>Declarations</h2>
        <ParameterPanel
          parameters={parameters}
          onChange={(changed) => {
            setDeclarations(declarations.map((old) => (old.name === changed.name ? changed : old)));
          }}
        />
      </section>
    </>
  );
}

const somePublic = toPublicTables(
  {
    tables: [
      { schema: "public", name: "customers", places: [0, 1] },
      { schema: "public", name: "orders", places: [0] },
    ],
    places: [
      {
        dashboard: { id: "d1", name: "Sales" },
        question: { id: "q1", name: "Revenue by country" },
        links: 2,
        paused: false,
        doubt: "",
      },
      {
        dashboard: { id: "d1", name: "Sales" },
        question: { id: "q2", name: "Best customers" },
        links: 1,
        paused: false,
        doubt: "function",
        functions: ["score"],
      },
    ],
  },
  undefined,
  () => undefined,
);

export function SchemaPage() {
  const toast = useToast();
  const large = useMemo(() => largeCatalog(), []);
  const common = {
    onRefresh: () => {
      toast("success", "This would read the schema again.");
    },
    onInsert: (name: string) => {
      toast("success", `This would insert ${name}`);
    },
  };
  return (
    <>
      <PageHeader title="Schema browser" />
      <div className={styles.row}>
        <div className={styles.browser}>
          <SchemaBrowser {...common} catalog={shopCatalog} publicTables={somePublic} />
        </div>
        <div className={styles.browser}>
          <SchemaBrowser {...common} catalog={large} />
        </div>
        <div className={styles.browser}>
          <SchemaBrowser {...common} catalog={undefined} error="The host does not accept connections on this port." />
        </div>
      </div>
    </>
  );
}

export function PlanPage() {
  return (
    <>
      <PageHeader title="Query plan" />
      <div className={styles.plan}>
        <PlanView plan={measuredPlan} />
      </div>
      <section className={styles.example}>
        <h2>Without ANALYZE</h2>
        <div className={styles.plan}>
          <PlanView plan={estimatedPlan} tableRows={tableRows} />
        </div>
      </section>
    </>
  );
}

const tableRows = (schema: string, name: string) =>
  shopCatalog.schemas.find((each) => each.name === schema)?.tables.find((table) => table.name === name)?.estimated_rows;
