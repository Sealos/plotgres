import { lazy, type ReactNode, Suspense, useEffect, useMemo, useState } from "react";
import { Link, Route, Routes, useNavigate, useSearchParams } from "react-router";

import { Chart } from "../charts/Chart";
import { boxColumns } from "../charts/kinds";
import type { ChartSpec } from "../charts/model";
import { type ResultColumn, resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import { type ConnectionTest, type ConnectionValues, newConnection } from "../connections/connection";
import { ConnectionForm } from "../connections/ConnectionForm";
import { SetupScreen } from "../screens/SetupScreen";
import { SignInScreen } from "../screens/SignInScreen";
import { AppShell, PageHeader } from "../shell/AppShell";
import type { Role, User } from "../shell/navigation";
import {
  Badge,
  Button,
  Checkbox,
  ConfirmDialog,
  Dialog,
  EmptyState,
  ErrorState,
  Form,
  type FormErrors,
  IconButton,
  type ListColumn,
  ListTable,
  LoadingState,
  Menu,
  MenuItem,
  PasswordField,
  requireFields,
  Select,
  Tabs,
  TextArea,
  TextField,
  ToastProvider,
  Tooltip,
  useToast,
} from "../ui";
import { daily, eightSeries, monthlyOrders, orders, points, products, regions, wide } from "./data";
import styles from "./Gallery.module.css";
import { EditorPage, ParametersPage, PlanPage, SchemaPage, SqlWorkspacePage } from "./SqlPages";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

/** Every component with test data. Not part of production builds, see routes.tsx. */
export function Gallery() {
  return (
    <ToastProvider>
      <Routes>
        <Route index element={<Contents />} />
        <Route
          path="components"
          element={
            <InShell>
              <Components />
            </InShell>
          }
        />
        <Route
          path="list"
          element={
            <InShell>
              <QuestionsPage />
            </InShell>
          }
        />
        <Route
          path="table"
          element={
            <InShell>
              <TablePage />
            </InShell>
          }
        />
        <Route
          path="workspace"
          element={
            <InShell layout="workspace">
              <Workspace />
            </InShell>
          }
        />
        <Route
          path="charts"
          element={
            <InShell>
              <ChartsPage />
            </InShell>
          }
        />
        <Route
          path="sql"
          element={
            <InShell layout="workspace">
              <SqlWorkspacePage />
            </InShell>
          }
        />
        <Route
          path="editor"
          element={
            <InShell>
              <EditorPage />
            </InShell>
          }
        />
        <Route
          path="parameters"
          element={
            <InShell>
              <ParametersPage />
            </InShell>
          }
        />
        <Route
          path="schema"
          element={
            <InShell>
              <SchemaPage />
            </InShell>
          }
        />
        <Route
          path="plan"
          element={
            <InShell>
              <PlanPage />
            </InShell>
          }
        />
        <Route
          path="connection"
          element={
            <InShell>
              <ConnectionPage />
            </InShell>
          }
        />
        <Route path="sign-in" element={<SignInPage />} />
        <Route path="setup" element={<SetupPage />} />
      </Routes>
    </ToastProvider>
  );
}

const pages = [
  ["components", "Components"],
  ["list", "List"],
  ["table", "Results table"],
  ["workspace", "Full-size layout"],
  ["charts", "Charts"],
  ["sql", "SQL question"],
  ["editor", "SQL editor"],
  ["parameters", "Parameters"],
  ["schema", "Schema browser"],
  ["plan", "Query plan"],
  ["connection", "Connection form"],
  ["sign-in", "Sign in"],
  ["setup", "First-run setup"],
] as const;

function Contents() {
  return (
    <InShell>
      <PageHeader title="Component gallery" description="For development only. The data is made up." />
      <ul>
        {pages.map(([path, name]) => (
          <li key={path}>
            <Link to={`/gallery/${path}`}>{name}</Link>
          </li>
        ))}
      </ul>
    </InShell>
  );
}

/** Add ?role=viewer to see the shell of another role. */
function InShell({ layout = "page", children }: { layout?: "page" | "workspace"; children: ReactNode }) {
  const [parameters] = useSearchParams();
  const toast = useToast();
  const role = (parameters.get("role") ?? "administrator") as Role;
  const user: User = { name: "Ada Rossi", email: "ada@example.com", role };
  return (
    <AppShell
      user={user}
      layout={layout}
      create={
        role === "viewer"
          ? []
          : ["Question", "Dashboard"].map((label) => ({
              label,
              onSelect: () => {
                toast("success", `This would open a new ${label.toLowerCase()}.`);
              },
            }))
      }
      onOpenAccount={() => {
        toast("success", "This would open your account.");
      }}
      onSignOut={() => {
        toast("success", "This would sign you out.");
      }}
    >
      {children}
    </AppShell>
  );
}

function Example({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className={styles.example}>
      <h2>{title}</h2>
      <div className={styles.row}>{children}</div>
    </section>
  );
}

function Components() {
  const toast = useToast();
  const [dialog, setDialog] = useState<"form" | "confirm">();
  const [tab, setTab] = useState<"result" | "chart" | "sql">("result");
  const [errors, setErrors] = useState<FormErrors>();
  const close = () => {
    setDialog(undefined);
  };
  return (
    <>
      <PageHeader title="Components" description="The parts that screens are made of." />
      <Example title="Buttons">
        <Button variant="primary">Save question</Button>
        <Button>Cancel</Button>
        <Button variant="quiet" icon="copy">
          Copy
        </Button>
        <Button variant="danger">Delete question</Button>
        <Button variant="primary" pending>
          Saving
        </Button>
        <Button disabled>Not available</Button>
        <IconButton icon="more" label="More actions" />
        <Tooltip text="Runs the query again. Results are never stored.">
          {(props) => <Button {...props}>Refresh</Button>}
        </Tooltip>
      </Example>
      <Example title="Badges">
        <Badge>Draft</Badge>
        <Badge tone="accent">SQL</Badge>
        <Badge tone="success">Active</Badge>
        <Badge tone="warning">Public</Badge>
        <Badge tone="danger">Failed</Badge>
      </Example>
      <Example title="Menu, dialogs and toasts">
        <Menu
          label="Question"
          trigger={(props) => (
            <Button {...props} icon="chevron-down">
              Question
            </Button>
          )}
        >
          <MenuItem
            onSelect={() => {
              toast("success", "Question duplicated.");
            }}
          >
            Duplicate
          </MenuItem>
          <MenuItem
            onSelect={() => {
              setDialog("form");
            }}
          >
            Rename
          </MenuItem>
          <MenuItem
            danger
            onSelect={() => {
              setDialog("confirm");
            }}
          >
            Delete
          </MenuItem>
        </Menu>
        <Button
          onClick={() => {
            setDialog("form");
          }}
        >
          Open dialog
        </Button>
        <Button
          onClick={() => {
            setDialog("confirm");
          }}
        >
          Open confirmation
        </Button>
        <Button
          onClick={() => {
            toast("success", "Question saved.");
          }}
        >
          Show success
        </Button>
        <Button
          onClick={() => {
            toast("error", "The question was not saved: someone else changed it meanwhile.");
          }}
        >
          Show error
        </Button>
        <Dialog open={dialog === "form"} onClose={close} title="Rename question">
          <Form
            validate={(values) => requireFields(values, { name: "Enter a name." })}
            onSubmit={() => {
              close();
              toast("success", "Question renamed.");
            }}
          >
            <TextField name="name" label="Name" defaultValue="Orders per day" data-autofocus />
            <div className={styles.row}>
              <Button type="submit" variant="primary">
                Rename question
              </Button>
              <Button onClick={close}>Cancel</Button>
            </div>
          </Form>
        </Dialog>
        <ConfirmDialog
          open={dialog === "confirm"}
          danger
          title="Delete Orders per day?"
          confirmLabel="Delete question"
          onCancel={close}
          onConfirm={() => {
            close();
            toast("success", "Question deleted.");
          }}
        >
          <p>Its cards on 2 dashboards will say that the question is gone. This cannot be undone.</p>
        </ConfirmDialog>
      </Example>
      <Example title="Form">
        <Form
          className={styles.form}
          errors={errors}
          validate={(values) => requireFields(values, { title: "Enter a title." })}
          onSubmit={() => {
            setErrors({
              form: "Someone else changed this question. Reload it first.",
              fields: { title: "This title is taken." },
            });
          }}
        >
          <TextField name="title" label="Title" hint="Shown above the card." />
          <PasswordField name="secret" label="Password" />
          <Select
            name="refresh"
            label="Refresh"
            options={[
              { value: "0", label: "Never" },
              { value: "60", label: "Every minute" },
            ]}
          />
          <TextArea name="description" label="Description" optional />
          <Checkbox name="legend" label="Show the legend" hint="Hidden for a single series." />
          <Checkbox name="stack" label="Stack the series" disabled />
          <Button type="submit" variant="primary">
            Save card
          </Button>
        </Form>
      </Example>
      <Example title="Tabs">
        <div className={styles.full}>
          <Tabs
            label="Question"
            selected={tab}
            onSelect={setTab}
            tabs={[
              { id: "result", label: "Result", content: <p>The table goes here.</p> },
              { id: "chart", label: "Chart", content: <p>The chart goes here.</p> },
              { id: "sql", label: "SQL", content: <p>The query goes here.</p> },
            ]}
          />
        </div>
      </Example>
      <Example title="States">
        <EmptyState title="No dashboards yet" action={<Button variant="primary">Create dashboard</Button>}>
          A dashboard shows several questions together. Start with one question you look at often.
        </EmptyState>
        <ErrorState title="The query failed" requestId="7f3a91c2" action={<Button>Run again</Button>}>
          relation "ordres" does not exist
        </ErrorState>
        <LoadingState>Running the query</LoadingState>
      </Example>
    </>
  );
}

interface Question {
  name: string;
  kind: "SQL" | "Builder";
  connection: string;
  author: string;
  changed: string;
}

const questions: readonly Question[] = [
  { name: "Orders per day", kind: "SQL", connection: "Shop", author: "Ada Rossi", changed: "2 hours ago" },
  {
    name: "Revenue and costs by region",
    kind: "Builder",
    connection: "Shop",
    author: "Chen Wei",
    changed: "Yesterday",
  },
  { name: "Customers without an order", kind: "SQL", connection: "Shop", author: "Ada Rossi", changed: "3 days ago" },
  {
    name: "Open tickets by team",
    kind: "Builder",
    connection: "Support",
    author: "Efua Mensah",
    changed: "12 Dec 2026",
  },
  {
    name: "Slowest answers this month",
    kind: "SQL",
    connection: "Support",
    author: "Dmitri Orlov",
    changed: "9 Dec 2026",
  },
  {
    name: "Stock below the minimum",
    kind: "Builder",
    connection: "Warehouse",
    author: "Chen Wei",
    changed: "30 Nov 2026",
  },
];

const questionColumns: readonly ListColumn<Question>[] = [
  { header: "Name", cell: ({ name }) => <Link to="/gallery/table">{name}</Link> },
  { header: "Kind", cell: ({ kind }) => <Badge>{kind}</Badge>, wideOnly: true },
  { header: "Connection", cell: ({ connection }) => connection },
  { header: "Author", cell: ({ author }) => author, wideOnly: true },
  { header: "Last change", cell: ({ changed }) => changed },
];

function QuestionsPage() {
  return (
    <>
      <PageHeader title="Questions" />
      <ListTable label="Questions" items={questions} keyOf={({ name }) => name} columns={questionColumns} />
    </>
  );
}

/** Shows the space that the shell leaves to a screen made of panes. */
function Workspace() {
  const [result] = useState(() => orders(200));
  return (
    <div className={styles.workspace}>
      <h1 className="visually-hidden">Full-size layout</h1>
      <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
        <ResultsTable result={result} label="Recent orders" />
      </Suspense>
    </div>
  );
}

function TablePage() {
  const [size, setSize] = useState("orders");
  const result = useMemo(() => {
    switch (size) {
      case "long":
        return orders(50_000);
      case "wide":
        return wide(5000, 200);
      case "empty":
        return orders(0);
      default:
        return orders(200);
    }
  }, [size]);
  return (
    <>
      <PageHeader title="Recent orders" description="Every order of the year, newest last." />
      <div className={styles.row}>
        <Select
          name="size"
          label="Data"
          value={size}
          onChange={(event) => {
            setSize(event.target.value);
          }}
          options={[
            { value: "orders", label: "200 rows" },
            { value: "long", label: "50,000 rows, truncated" },
            { value: "wide", label: "5,000 rows, 200 columns" },
            { value: "empty", label: "No rows" },
          ]}
        />
      </div>
      <div className={styles.table}>
        <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
          <ResultsTable key={size} result={result} label="Recent orders" />
        </Suspense>
      </div>
    </>
  );
}

const channels = [{ column: "Online" }, { column: "In store" }, { column: "Partners" }];

const conversions = resultFromColumns(
  [
    { name: "month", type: "date" },
    ...["revenue", "costs", "profit", "rate", "plan"].map((name) => ({ name, type: "numeric" })),
  ],
  [
    ["2026-01-01", "2026-02-01", "2026-03-01", "2026-04-01", "2026-05-01", "2026-06-01"],
    ["41200", "38900", "47300", "52100", "49800", "58400"],
    ["30100", "42000", "31000", "36400", "33900", "35200"],
    ["11100", "-3100", "16300", "15700", "15900", "23200"],
    ["0.021", "0.019", "0.026", "0.031", "0.028", "0.034"],
    ["40000", "40000", "45000", "45000", "50000", "50000"],
  ],
);
const revenue = [{ column: "revenue" }];
const stepsOf = (rows: readonly (readonly [string, string | null])[], type = "text", truncated = false) =>
  resultFromColumns(
    [
      { name: "step", type },
      { name: "amount", type: "numeric" },
    ],
    [rows.map(([step]) => step), rows.map(([, amount]) => amount)],
    truncated,
  );
const profit = stepsOf([
  ["Sales", "48200.50"],
  ["Shipping income", "3100"],
  ["Refunds", "-4150.25"],
  ["Cost of goods", "-21400"],
  ["Marketing", "-6800"],
  ["Salaries", "-12500"],
  ["Grants", "2500"],
]);
const crossing = stepsOf([
  ["January", "1200"],
  ["February", "-2500"],
  ["March", null],
  ["April", "700"],
  ["May", "0"],
  ["June", "-900"],
  ["July", "2900"],
  ["August", "NaN"],
  ["September", "-400"],
]);
const manyChanges = stepsOf(
  Array.from({ length: 120 }, (_, day) => [
    new Date(Date.UTC(2026, 0, 1 + day)).toISOString().slice(0, 10),
    String(Math.round(Math.sin(day / 6) * 90 + Math.cos(day * 5) * 60)),
  ]),
  "date",
);

const totals = resultFromColumns(
  ["revenue", "last_year", "large"].map((name) => ({ name, type: "numeric" })),
  [["1284310.55"], ["1190200.10"], ["123456789012345678901234567890.12"]],
);

const funnel = resultFromColumns(
  [
    { name: "step", type: "text" },
    { name: "visitors", type: "bigint" },
  ],
  [
    ["Visited the shop", "Looked at a product", "Put something into the basket", "Began to pay", "Paid"],
    ["48210", "31904", "9120", "4388", "3975"],
  ],
);
const score = resultFromColumns(
  [
    { name: "score", type: "numeric" },
    { name: "target", type: "numeric" },
  ],
  [["72"], ["85"]],
);
const boxes = resultFromColumns(
  ["shop", ...boxColumns].map((name) => ({
    name,
    type: name === "shop" ? "text" : name === "outliers" ? "double precision[]" : "double precision",
    ...(name === "median" ? { title: "Median of total" } : {}),
  })),
  [
    ["Amsterdam", "Berlin", "Rome", "A shop with a name that needs several lines on a small card"],
    ["4", "11.5", "0", "20"],
    ["22", "30.25", "18", "35"],
    ["35.5", "44", "31.299999999999997", "42"],
    ["58", "61", "49", "50"],
    ["104", "99", "88", "70"],
    ["{118,121.5,140,163}", "{}", "{99,104,131}", "{4,190}"],
    ["4", "0", "3", "2"],
    ["1204", "980", "1533", "77"],
  ],
);
const bins = resultFromColumns(
  [
    { name: "bin_from", type: "numeric", title: "From total" },
    { name: "bin_to", type: "numeric", title: "To total" },
    { name: "value_count", type: "bigint", title: "Number of rows" },
  ],
  [
    ["0", "10", "20", "30", "40", "50", "60", "70", "80", "90", "100", "110", "130", "150", null],
    ["10", "20", "30", "40", "50", "60", "70", "80", "90", "100", "110", "120", "140", "160", null],
    ["112", "684", "1290", "1544", "1371", "980", "702", "431", "270", "139", "77", "31", "12", "4", "58"],
  ],
);
const flowsOf = (rows: readonly (readonly [string | null, string | null, string | null])[]) =>
  resultFromColumns(
    [
      { name: "source", type: "text", title: "Page" },
      { name: "target", type: "text", title: "Next page" },
      { name: "visits", type: "integer", title: "Visits" },
    ],
    [0, 1, 2].map((column) => rows.map((row) => row[column] ?? null)),
  );
const visits = flowsOf([
  ["Search engine", "Home", "4200"],
  ["Search engine", "Product", "3100"],
  ["Newsletter", "Product", "1900"],
  ["Newsletter", "Home", "400"],
  ["Direct", "Home", "1500"],
  ["Home", "Product", "2900"],
  ["Home", "Left", "3200"],
  ["Product", "Basket", "3600"],
  ["Product", "Left", "4300"],
  ["Basket", "Paid", "2450"],
  ["Basket", "Left", "1150"],
]);
/** Many names of different sizes, always the same ones. */
const manyFlows = flowsOf(
  Array.from(
    { length: 160 },
    (_, index) =>
      [
        `Warehouse ${String(1 + ((index * 7) % 23))}`,
        `Shop ${String(1 + ((index * 13) % 71))}`,
        String(5 + ((index * 7919) % 900)),
      ] as const,
  ),
);
const oddFlows = flowsOf([
  ["Cart", "Payment by a very long method that nobody can read in one line", "1200"],
  ["Payment by a very long method that nobody can read in one line", "Cart", "300"],
  [null, "Cart", "900"],
  ["Cart", "", "350"],
  ["Payment by a very long method that nobody can read in one line", "Done", "800"],
  ["Done", "Cart", "120"],
  ["Cart", "Cart", "50"],
  ["Done", "Refund", "0"],
  ["Done", "Refund", "-5"],
  ["Done", "Refund", null],
  ["Done", "<b>Refund</b>", "1"],
]);
const noFlows = flowsOf([
  ["Cart", "Cart", "5"],
  ["Cart", "Done", "0"],
]);
const longChain = flowsOf(
  Array.from(
    { length: 12 },
    (_, index) => [`Step ${String(index + 1)}`, `Step ${String(index + 2)}`, String(1300 - index * 100)] as const,
  ),
);
const areaColumns = [
  { name: "category", type: "text" },
  { name: "product", type: "text" },
  { name: "revenue", type: "numeric" },
];
const inColumns = (columns: readonly ResultColumn[], rows: readonly (readonly Value[])[]) =>
  resultFromColumns(
    columns,
    columns.map((_, column) => rows.map((row) => row[column] ?? null)),
  );
const areas = inColumns(areaColumns, [
  ["Bicycles", "City bikes", "48200"],
  ["Bicycles", "Racing bikes", "39100"],
  ["Bicycles", "Children's bikes", "17400"],
  ["Bicycles", "Folding bikes", "8200"],
  ["Clothing", "Jackets", "21300"],
  ["Clothing", "Gloves", "9800"],
  ["Clothing", "Shoes", "8700"],
  ["Clothing", "Socks", "2100"],
  ["Parts", "Tyres", "12800"],
  ["Parts", "Brakes", "7600"],
  ["Parts", "Chains", "4300"],
  ["Parts", "Saddles", "3900"],
  ["Parts", "Bells", "900"],
  ["Parts", "Valves", "60"],
  ["Parts", "Spokes", "40"],
  ["Repairs", "Service once a year", "11200"],
  ["Repairs", "Flat tyres", "5100"],
]);
const cities = inColumns(
  [
    { name: "city", type: "text" },
    { name: "orders", type: "integer" },
  ],
  Array.from({ length: 60 }, (_, row) => [`City ${String(row + 1)}`, String(Math.round(4000 / (row + 2)))]),
);
const awkwardAreas = inColumns(areaColumns, [
  [
    "Everything that somebody ordered by telephone and paid for later",
    "One with a long name that never fits into a small area",
    "9000000",
  ],
  ["Everything that somebody ordered by telephone and paid for later", null, "3000000"],
  [null, "Hats", "2500000"],
  ["", "", "1200000"],
  ["Donaudampfschifffahrtsgesellschaft", "Kapitänsmützen", "800000"],
  ["Returns", "Hats", "-4000"],
  ["Samples", "Hats", "0"],
  ["Unknown", "Hats", null],
  ["Tiny", "Hats", "1"],
  ["Tinier", "Hats", "0.5"],
]);
const sessions = inColumns(
  [
    ...["continent", "country", "channel", "device"].map((name) => ({ name, type: "text" })),
    { name: "visits", type: "integer" },
  ],
  (
    [
      ["Europe", "Germany", 900],
      ["Europe", "France", 610],
      ["Europe", "Italy", 420],
      ["Europe", "Malta", 9],
      ["America", "Canada", 380],
      ["America", "Brazil", 300],
      ["Asia", "Japan", 260],
      ["Asia", "India", 240],
      ["Africa", "Kenya", 40],
    ] as const
  ).flatMap(([continent, country, size]) =>
    ["Search", "Direct", "Mail"].flatMap((channel, at) =>
      ["Phone", "Computer"].map((device, second) => [
        continent,
        country,
        channel,
        device,
        String(Math.ceil(size / (at + 1) / (second + 1))),
      ]),
    ),
  ),
);
const noAreas = inColumns(areaColumns, [
  ["Returns", "Hats", "-4"],
  ["Samples", "Hats", "0"],
]);
const countryRows = resultFromColumns(
  [
    { name: "country", type: "text" },
    { name: "orders", type: "integer" },
  ],
  [
    ["DE", "France", "ITA", "Spain", "NL", "Austria", "Malta", "Norway", "Poland", "Atlantis"],
    ["420", "310", "280", "190", "160", "90", "12", "70", null, "5"],
  ],
);
const scoreRanges = [
  { from: 0, label: "Too low", color: "red" },
  { from: 50, label: "Fair", color: "orange" },
  { from: 80, label: "Good", color: "green" },
] as const;

const flowSpec: ChartSpec = { type: "sankey", x: "source", group: "target", series: [{ column: "visits" }] };

function chartExamples(): { title: string; result: ResultSet; spec: ChartSpec }[] {
  const year = daily(180);
  return [
    { title: "Orders per day", result: year, spec: { type: "line", x: "day", series: channels } },
    {
      title: "Orders per day, stacked",
      result: daily(30),
      spec: { type: "area", x: "day", series: channels, stacked: true },
    },
    {
      title: "Revenue and costs by region",
      result: regions,
      spec: { type: "bar", x: "region", series: [{ column: "revenue" }, { column: "costs" }] },
    },
    { title: "Profit by region", result: regions, spec: { type: "bar", x: "region", series: [{ column: "profit" }] } },
    {
      title: "Orders by product",
      result: products,
      spec: { type: "pie", x: "product", series: [{ column: "orders" }] },
    },
    {
      title: "Price and cost by weight",
      result: points(150),
      spec: { type: "scatter", x: "weight", series: [{ column: "price" }, { column: "cost" }] },
    },
    {
      title: "Eight series",
      result: eightSeries,
      spec: { type: "line", x: "month", series: eightSeries.columns.slice(1).map(({ name }) => ({ column: name })) },
    },
    {
      title: "Eight series, stacked",
      result: eightSeries,
      spec: {
        type: "bar",
        x: "month",
        stacked: true,
        series: eightSeries.columns.slice(1).map(({ name }) => ({ column: name })),
      },
    },
    {
      title: "Revenue by channel",
      result: monthlyOrders(4),
      spec: {
        type: "line",
        x: "month",
        group: "channel",
        combine: "sum",
        series: revenue,
        xTitle: "Month",
        yTitle: "Revenue",
        format: { prefix: "€" },
      },
    },
    {
      title: "Revenue by channel, stacked, with values",
      result: monthlyOrders(12),
      spec: {
        type: "bar",
        x: "month",
        group: "channel",
        combine: "sum",
        stacked: true,
        labels: true,
        series: revenue,
        format: { dates: "month", numbers: "compact" },
      },
    },
    {
      title: "Bars with values",
      result: regions,
      spec: { type: "bar", x: "region", series: [{ column: "revenue" }], labels: true, format: { numbers: "compact" } },
    },
    {
      title: "Lines with values",
      result: monthlyOrders(2),
      spec: {
        type: "line",
        x: "month",
        group: "channel",
        combine: "sum",
        labels: true,
        series: revenue,
        format: { dates: "long", decimals: 0 },
      },
    },
    {
      title: "Slices with values",
      result: products,
      spec: { type: "pie", x: "product", labels: true, series: [{ column: "orders" }] },
    },
    {
      title: "Dots by region",
      result: monthlyOrders(8),
      spec: { type: "scatter", x: "month", group: "region", series: revenue },
    },
    {
      title: "Bars, and a line on the right axis",
      result: conversions,
      spec: {
        type: "bar",
        x: "month",
        series: [
          { column: "revenue", label: "Revenue" },
          { column: "rate", label: "Conversion", asLine: true, rightAxis: true },
        ],
        format: { prefix: "€", dates: "month" },
        right: { format: { numbers: "percent" } },
        goals: [{ label: "Target", value: 50_000 }],
      },
    },
    {
      title: "Lines on two axes, some below zero",
      result: conversions,
      spec: {
        type: "line",
        x: "month",
        series: [
          { column: "profit", label: "Profit" },
          { column: "rate", label: "Conversion", rightAxis: true },
        ],
        format: { prefix: "€" },
        right: { title: "Orders of 100 visits", format: { numbers: "percent" } },
      },
    },
    {
      title: "A goal from a column, and a limit",
      result: conversions,
      spec: {
        type: "bar",
        x: "month",
        series: [{ column: "revenue" }],
        format: { prefix: "€", dates: "month" },
        goals: [
          { label: "Plan", column: "plan" },
          { label: "Limit", value: 70_000 },
        ],
      },
    },
    {
      title: "Stacked bars and a line",
      result: conversions,
      spec: {
        type: "bar",
        x: "month",
        stacked: true,
        series: [{ column: "revenue" }, { column: "costs" }, { column: "plan", asLine: true }],
      },
    },
    {
      title: "Pivot table, shaded",
      result: monthlyOrders(12),
      spec: {
        type: "pivot",
        x: "month",
        group: "channel",
        series: revenue,
        shading: true,
        format: { dates: "month", decimals: 0 },
      },
    },
    {
      title: "Several rows for one place",
      result: monthlyOrders(4),
      spec: { type: "line", x: "month", group: "channel", series: revenue },
    },
    {
      title: "Fixed ends",
      result: daily(30),
      spec: { type: "line", x: "day", series: channels, yMin: 200, yMax: 400 },
    },
    {
      title: "KPI card",
      result: totals,
      spec: {
        type: "kpi",
        x: "",
        series: [{ column: "revenue" }],
        compare: "last_year",
        format: { prefix: "€", decimals: 0 },
      },
    },
    { title: "KPI card with many digits", result: totals, spec: { type: "kpi", x: "", series: [{ column: "large" }] } },
    {
      title: "Pivot table",
      result: monthlyOrders(8),
      spec: { type: "pivot", x: "month", group: "channel", series: revenue, format: { dates: "month", decimals: 0 } },
    },
    {
      title: "Pivot table, truncated",
      result: monthlyOrders(90, true),
      spec: { type: "pivot", x: "channel", group: "month", series: revenue },
    },
    { title: "Funnel", result: funnel, spec: { type: "funnel", x: "step", series: [{ column: "visitors" }] } },
    {
      title: "Gauge",
      result: score,
      spec: {
        type: "gauge",
        x: "",
        series: [{ column: "score", label: "Score of the week" }],
        yMin: 0,
        yMax: 100,
        ranges: scoreRanges,
        goals: [{ column: "target" }],
        format: { suffix: " %" },
      },
    },
    { title: "Gauge without ranges", result: score, spec: { type: "gauge", x: "", series: [{ column: "score" }] } },
    { title: "Box plot", result: boxes, spec: { type: "boxplot", x: "shop", series: [], format: { prefix: "€" } } },
    { title: "Histogram", result: bins, spec: { type: "histogram", x: "", series: [], format: { prefix: "€" } } },
    { title: "Sankey diagram", result: visits, spec: flowSpec },
    { title: "Sankey diagram with many names", result: manyFlows, spec: flowSpec },
    { title: "Sankey diagram with circles and long names", result: oddFlows, spec: flowSpec },
    { title: "Sankey diagram with twelve steps", result: longChain, spec: flowSpec },
    { title: "Sankey diagram of nothing", result: noFlows, spec: flowSpec },
    {
      title: "Treemap",
      result: areas,
      spec: {
        type: "treemap",
        x: "category",
        group: "product",
        series: [{ column: "revenue" }],
        format: { prefix: "€", numbers: "compact" },
      },
    },
    {
      title: "Treemap with one level",
      result: cities,
      spec: { type: "treemap", x: "city", series: [{ column: "orders" }] },
    },
    {
      title: "Treemap with awkward values",
      result: awkwardAreas,
      spec: { type: "treemap", x: "category", group: "product", series: [{ column: "revenue" }] },
    },
    {
      title: "Treemap of nothing",
      result: noAreas,
      spec: { type: "treemap", x: "category", series: [{ column: "revenue" }] },
    },
    {
      title: "Sunburst",
      result: areas,
      spec: {
        type: "sunburst",
        x: "category",
        group: "product",
        series: [{ column: "revenue" }],
        format: { prefix: "€", numbers: "compact" },
      },
    },
    {
      title: "Sunburst with four rings",
      result: sessions,
      spec: {
        type: "sunburst",
        x: "continent",
        group: "country",
        levels: ["channel", "device"],
        series: [{ column: "visits" }],
      },
    },
    {
      title: "Sunburst with awkward values",
      result: awkwardAreas,
      spec: { type: "sunburst", x: "category", group: "product", series: [{ column: "revenue" }] },
    },
    {
      title: "Sunburst of nothing",
      result: noAreas,
      spec: { type: "sunburst", x: "category", group: "product", series: [{ column: "revenue" }] },
    },
    {
      title: "Waterfall",
      result: profit,
      spec: { type: "waterfall", x: "step", series: [{ column: "amount" }], format: { prefix: "€", decimals: 0 } },
    },
    {
      title: "Waterfall that crosses zero",
      result: crossing,
      spec: { type: "waterfall", x: "step", series: [{ column: "amount" }] },
    },
    {
      title: "Waterfall with 120 steps",
      result: manyChanges,
      spec: { type: "waterfall", x: "step", series: [{ column: "amount" }] },
    },
    {
      title: "Waterfall, truncated",
      result: stepsOf(
        [
          ["a", "5"],
          ["b", "8"],
          ["c", "-3"],
        ],
        "text",
        true,
      ),
      spec: { type: "waterfall", x: "step", series: [{ column: "amount" }] },
    },
    {
      title: "Waterfall without values",
      result: stepsOf([
        ["a", null],
        ["b", null],
      ]),
      spec: { type: "waterfall", x: "step", series: [{ column: "amount" }] },
    },
    {
      title: "Map of regions",
      result: countryRows,
      spec: { type: "regions", x: "country", series: [{ column: "orders" }] },
    },
    { title: "One row", result: daily(1), spec: { type: "line", x: "day", series: channels } },
    {
      title: "50,000 points, truncated",
      result: daily(50_000, true),
      spec: { type: "line", x: "day", series: channels },
    },
    {
      title: "50,000 dots",
      result: points(50_000),
      spec: { type: "scatter", x: "weight", series: [{ column: "price" }] },
    },
    { title: "No rows", result: daily(0), spec: { type: "line", x: "day", series: channels } },
    {
      title: "Text instead of numbers",
      result: regions,
      spec: { type: "bar", x: "revenue", series: [{ column: "region" }] },
    },
  ];
}

function ChartsPage() {
  const [examples] = useState(chartExamples);
  return (
    <>
      <PageHeader title="Charts" />
      <div className={styles.charts}>
        {examples.map(({ title, result, spec }) => (
          <section key={title} className={styles.card}>
            <h2>{title}</h2>
            <Chart result={result} spec={spec} label={title} />
          </section>
        ))}
      </div>
    </>
  );
}

/** Hosts that contain "bad" fail, users that contain "admin" cause warnings. */
function ConnectionPage() {
  const navigate = useNavigate();
  const toast = useToast();
  const [tested, setTested] = useState<ConnectionValues>();
  const [test, setTest] = useState<ConnectionTest>();
  useEffect(() => {
    if (tested === undefined) {
      return;
    }
    const timer = window.setTimeout(() => {
      setTest(
        tested.host.includes("bad")
          ? { state: "failed", message: "The host does not accept connections on this port." }
          : {
              state: "succeeded",
              serverVersion: "18.1",
              warnings: tested.username.includes("admin")
                ? [
                    { code: "superuser", role: tested.username },
                    { code: "write", role: tested.username },
                  ]
                : [],
            },
      );
    }, 600);
    return () => {
      window.clearTimeout(timer);
    };
  }, [tested]);
  return (
    <>
      <PageHeader title="New connection" description="Connect a PostgreSQL database that Plotgres can query." />
      <ConnectionForm
        initial={newConnection}
        test={test}
        onTest={(values) => {
          setTest({ state: "running" });
          setTested(values);
        }}
        onSave={() => {
          toast("success", "Connection saved.");
        }}
        onPrepareIdentity={() =>
          Promise.resolve({
            identity_key: "0".repeat(64),
            identity_key_id: "0".repeat(16),
            sql: "CREATE SCHEMA plotgres_identity;",
          })
        }
        onCancel={() => {
          void navigate("/gallery");
        }}
      />
    </>
  );
}

function SignInPage() {
  const [errors, setErrors] = useState<FormErrors>();
  return (
    <SignInScreen
      methods={{
        password: true,
        providers: [
          { id: "google", name: "Google" },
          { id: "microsoft", name: "Microsoft" },
          { id: "oidc", name: "Example Inc." },
        ],
      }}
      errors={errors}
      onSubmit={() => {
        setErrors({ form: "The email or the password is wrong." });
      }}
    />
  );
}

function SetupPage() {
  const [errors, setErrors] = useState<FormErrors>();
  return (
    <SetupScreen
      errors={errors}
      onSubmit={() => {
        setErrors({ fields: { token: "The setup token is wrong. The newest one is in the server log." } });
      }}
    />
  );
}
