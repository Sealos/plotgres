// Fills a new Redash with examples through its API, and returns a key for the import.

const person = { name: "Ada Example", email: "ada@example.org", password: "made-up password 1", org_name: "Examples" };

/** @param {string} address @param {{host: string, port: number}} shop */
export async function fillRedash(address, shop) {
  const setup = await fetch(address + "/setup", {
    method: "POST",
    redirect: "manual",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(person),
  });
  const cookies = setup.headers
    .getSetCookie()
    .map((c) => c.split(";")[0])
    .join("; ");
  if (setup.status !== 302 || cookies === "")
    throw new Error("This Redash has been set up already. Start with a new one.");
  const headers = { "Content-Type": "application/json", Cookie: cookies };
  const call = async (method, path, body) => {
    const response = await fetch(address + path, {
      method,
      headers,
      redirect: "manual",
      body: body && JSON.stringify(body),
    });
    const text = await response.text();
    if (!response.ok) throw new Error(`${method} ${path}: ${response.status} ${text.slice(0, 800)}`);
    return text === "" ? undefined : JSON.parse(text);
  };
  const key = (await call("GET", "/api/users/1")).api_key;
  headers.Authorization = `Key ${key}`;
  delete headers.Cookie;

  // Since version 26, the grid has 12 columns in the place of 6.
  const columns = Number((await call("GET", "/api/session")).client_config.version.split(".")[0]) < 26 ? 1 : 2;

  const source = await call("POST", "/api/data_sources", {
    name: "Shop",
    type: "pg",
    options: {
      host: shop.host,
      port: shop.port,
      user: "reader",
      password: "reader",
      dbname: "shop",
      sslmode: "disable",
    },
  });
  const other = await call("POST", "/api/data_sources", {
    name: "Not PostgreSQL",
    type: "url",
    options: { url: "https://example.org" },
  });

  const query = async (name, sql, parameters = [], rest = {}) => {
    const { published = true, ...fields } = rest;
    const made = await call("POST", "/api/queries", {
      name,
      query: sql,
      data_source_id: source.id,
      options: { parameters },
      description: "",
      schedule: null,
      ...fields,
    });
    return published ? call("POST", `/api/queries/${made.id}`, { is_draft: false, version: made.version }) : made;
  };
  const visual = (q, type, name, options) =>
    call("POST", "/api/visualizations", { query_id: q.id, type, name, description: "", options });
  const parameter = (name, type, value, rest = {}) => ({
    name,
    title: name,
    type,
    value,
    global: false,
    locals: [],
    ...rest,
  });
  const chart = (globalSeriesType, columnMapping, rest = {}) => ({
    globalSeriesType,
    columnMapping,
    legend: { enabled: true },
    xAxis: { type: "-", labels: { enabled: true } },
    yAxis: [{ type: "linear" }, { type: "linear", opposite: true }],
    series: { stacking: null },
    seriesOptions: {},
    ...rest,
  });

  const states = await query("States", "SELECT DISTINCT status AS value, upper(status) AS name FROM orders ORDER BY 1");
  const revenue = await query(
    "Revenue by day",
    "SELECT created_at::date AS day, status, sum(total) AS revenue\nFROM orders\nWHERE created_at BETWEEN '{{ When.start }}' AND '{{ When.end }}'\n  AND status IN ({{ State }}) AND total >= {{ least }}\nGROUP BY 1, 2 ORDER BY 1",
    [
      parameter("When", "date-range", "d_last_30_days"),
      parameter("State", "query", ["paid", "open"], {
        queryId: states.id,
        multiValuesOptions: { prefix: "'", suffix: "'", separator: "," },
      }),
      parameter("least", "number", 10),
    ],
    { tags: ["sales", "daily"], description: "Paid and open orders" },
  );
  const lines = await visual(
    revenue,
    "CHART",
    "Lines",
    chart(
      "line",
      { day: "x", revenue: "y", status: "series" },
      { yAxis: [{ type: "linear", title: { text: "EUR" }, rangeMin: 0 }] },
    ),
  );
  const bars = await visual(
    revenue,
    "CHART",
    "Stacked bars",
    chart(
      "column",
      { day: "x", revenue: "y", status: "series" },
      { series: { stacking: "stack" }, seriesOptions: { paid: { color: "#356AFF" } } },
    ),
  );
  const search = await query(
    "Customers with a name",
    "SELECT * FROM customers WHERE name ILIKE '%{{ part of name }}%' AND country = '{{ country }}' AND created_at < '{{ until }}'",
    [
      parameter("part of name", "text", "1"),
      parameter("country", "enum", "Italy", { enumOptions: "Italy\nFrance\nSweden" }),
      parameter("until", "datetime-local", "2026-02-20 10:00"),
    ],
  );
  const total = await query(
    "Total",
    "SELECT sum(total) AS total, 40000 AS goal FROM orders WHERE created_at >= '{{ since }}'",
    [parameter("since", "date", "2026-01-15")],
  );
  const counter = await visual(total, "COUNTER", "Sum", {
    counterColName: "total",
    targetColName: "goal",
    rowNumber: 1,
    targetRowNumber: 1,
    stringPrefix: "EUR ",
    stringDecimal: 0,
    counterLabel: "Sold",
  });
  const raw = await query("Sorted as you like", "SELECT * FROM orders ORDER BY {{ column }}", [
    parameter("column", "enum", "total", { enumOptions: "total\nstatus" }),
  ]);
  const pivot = await query(
    "Pivot",
    "SELECT c.country, o.status, o.total FROM orders o JOIN customers c ON c.id = o.customer_id",
  );
  const crosstab = await visual(pivot, "PIVOT", "By country", {
    controls: { enabled: true },
    rendererOptions: { table: { rowTotals: true, colTotals: true } },
    rows: ["country"],
    cols: ["status"],
    vals: ["total"],
    aggregatorName: "Sum",
  });
  const funnel = await visual(pivot, "FUNNEL", "Steps", {
    stepCol: { colName: "status" },
    valueCol: { colName: "total" },
  });
  await query("A draft", "SELECT 'draft'", [], { published: false });
  await query("Somewhere else", "path: /", [], { data_source_id: other.id });

  const looks = await fillLooks({ call, query, visual, chart });

  let dashboard = await call("POST", "/api/dashboards", { name: "Shop today" });
  const place = (col, row, sizeX, sizeY) => ({
    isHidden: false,
    position: { col: columns * col, row, sizeX: columns * sizeX, sizeY, autoHeight: false },
  });
  const widget = (visualization_id, text, options) =>
    call("POST", "/api/widgets", { dashboard_id: dashboard.id, visualization_id, text, width: 1, options });
  const mapped = (name, type, mapTo = name, value = null) => ({ [name]: { name, type, mapTo, value, title: "" } });
  await widget(null, "## Money\nNumbers from the *night*", place(0, 0, 6, 2));
  await widget(lines.id, "", {
    ...place(0, 2, 4, 8),
    parameterMappings: {
      ...mapped("When", "dashboard-level"),
      ...mapped("State", "dashboard-level", "State"),
      ...mapped("least", "static-value", "least", 50),
    },
  });
  await widget(counter.id, "", { ...place(4, 2, 2, 5), parameterMappings: mapped("since", "widget-level") });
  await widget(bars.id, "", {
    ...place(0, 10, 3, 8),
    parameterMappings: {
      ...mapped("When", "dashboard-level"),
      ...mapped("State", "dashboard-level"),
      ...mapped("least", "widget-level"),
    },
  });
  await widget(crosstab.id, "", place(3, 10, 3, 8));
  await widget(funnel.id, "", place(0, 18, 3, 8));
  await widget(states.visualizations[0].id, "", place(3, 18, 3, 6));
  await widget(looks.both.id, "", place(0, 26, 3, 8));
  await widget(looks.places.id, "", place(3, 26, 3, 8));
  await widget(looks.table, "", place(0, 34, 6, 8));
  dashboard = await call("POST", `/api/dashboards/${dashboard.id}`, {
    is_draft: false,
    tags: ["daily"],
    version: dashboard.version,
  });
  await call("POST", "/api/dashboards", { name: "An unfinished one" });
  await call("POST", "/api/alerts", {
    name: "Too little",
    query_id: total.id,
    options: { column: "total", op: "<", value: 1, custom_subject: null, custom_body: null },
    rearm: null,
  });
  return {
    key,
    ids: { source: source.id, revenue: revenue.id, search: search.id, raw: raw.id, dashboard: dashboard.id },
  };
}

/** Queries with the settings that somebody chooses beside a chart or a table. */
async function fillLooks({ call, query, visual, chart }) {
  const months = await query(
    "Sold and rate",
    "SELECT date_trunc('month', created_at)::date AS month, sum(total) AS sold, avg((status = 'paid')::int) AS rate\nFROM orders GROUP BY 1 ORDER BY 1",
  );
  const both = await visual(
    months,
    "CHART",
    "Both",
    chart(
      "column",
      { month: "x", sold: "y", rate: "y" },
      {
        seriesOptions: {
          sold: { zIndex: 0, index: 0, type: "column", yAxis: 0, name: "Sold" },
          rate: { zIndex: 1, index: 0, type: "line", yAxis: 1 },
        },
        yAxis: [
          { type: "linear", title: { text: "EUR" } },
          { type: "linear", opposite: true, title: { text: "Rate" } },
        ],
      },
    ),
  );
  const shops = await query(
    "Places",
    "SELECT country, count(*) AS customers, CASE country WHEN 'Italy' THEN 41.9 WHEN 'France' THEN 48.9 ELSE 59.3 END AS lat, CASE country WHEN 'Italy' THEN 12.5 WHEN 'France' THEN 2.4 ELSE 18.1 END AS lng FROM customers GROUP BY 1",
  );
  const places = await visual(shops, "MAP", "Map", { latColName: "lat", lonColName: "lng", classify: "country" });
  const orders = await query(
    "Orders as a table",
    "SELECT id, status, total, 'https://example.org/orders/' || id AS page, id AS details, created_at, id AS secret, 0.5 AS rate FROM orders",
  );
  const table = orders.visualizations[0].id;
  // As the editor saves them, with everything that it fills in.
  const column = (name, type, displayAs, rest = {}) => ({
    name,
    type,
    displayAs,
    visible: true,
    order: 100000,
    title: name,
    alignContent: "left",
    description: "",
    allowSearch: false,
    allowHTML: false,
    highlightLinks: false,
    numberFormat: { integer: "0,0", float: "0,0.00" }[type],
    dateTimeFormat: type === "datetime" ? "DD/MM/YY HH:mm" : undefined,
    booleanValues: ["false", "true"],
    imageUrlTemplate: "{{ @ }}",
    imageTitleTemplate: "{{ @ }}",
    imageWidth: "",
    imageHeight: "",
    linkUrlTemplate: "{{ @ }}",
    linkTextTemplate: "{{ @ }}",
    linkTitleTemplate: "{{ @ }}",
    linkOpenInNewTab: true,
    ...rest,
  });
  await call("POST", `/api/visualizations/${table}`, {
    options: {
      itemsPerPage: 25,
      columns: [
        column("total", "float", "number", { title: "Sold for" }),
        column("status", "string", "link", {
          linkUrlTemplate: "https://example.org/states/{{ @ }}",
          linkTextTemplate: "State {{ @ }}",
        }),
        column("page", "string", "link"),
        column("details", "integer", "link", { linkUrlTemplate: "/queries/1?p_id={{ id }}" }),
        column("created_at", "datetime", "datetime", { dateTimeFormat: "YYYY-MM-DD HH:mm" }),
        column("rate", "float", "number", { numberFormat: "0.0%" }),
        column("id", "integer", "number", { numberFormat: "0" }),
        column("secret", "integer", "number", { visible: false }),
      ],
    },
  });
  await query(
    "Two columns with one name",
    "SELECT o.id, c.id, c.name FROM orders o JOIN customers c ON c.id = o.customer_id",
  );
  return { both, places, table };
}
