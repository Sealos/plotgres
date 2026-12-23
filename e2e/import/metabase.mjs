// Fills a new Metabase with examples through its API, and returns a key for the import.

const person = { email: "ada@example.org", password: "made-up password 1", first_name: "Ada", last_name: "Example" };

/** @param {string} address @param {{host: string, port: number}} shop */
export async function fillMetabase(address, shop) {
    const headers = { "Content-Type": "application/json" };
    const call = async (method, path, body) => {
        const response = await fetch(address + path, { method, headers, body: body && JSON.stringify(body) });
        const text = await response.text();
        if (!response.ok) throw new Error(`${method} ${path}: ${response.status} ${text.slice(0, 800)}`);
        return text === "" ? undefined : JSON.parse(text);
    };
    const properties = await call("GET", "/api/session/properties");
    if (properties["has-user-setup"]) throw new Error("This Metabase has been set up already. Start with a new one.");
    const session = await call("POST", "/api/setup", {
        token: properties["setup-token"],
        user: { ...person, site_name: "Examples" },
        prefs: { site_name: "Examples", allow_tracking: false },
    });
    headers["X-Metabase-Session"] = session.id;

    const database = await call("POST", "/api/database", {
        engine: "postgres", name: "Shop",
        details: { host: shop.host, port: shop.port, dbname: "shop", user: "reader", password: "reader", ssl: false, "schema-filters-type": "all" },
    });
    await call("POST", "/api/database", { engine: "h2", name: "Not PostgreSQL", details: { db: "mem:other" } }).catch(() => undefined);
    await call("POST", `/api/database/${database.id}/sync_schema`);
    let tables = [];
    for (let i = 0; i < 60 && !(tables.length >= 2 && tables.every((t) => t.fields?.length > 0)); i++) {
        await new Promise((resolve) => setTimeout(resolve, 500));
        tables = (await call("GET", `/api/database/${database.id}/metadata`)).tables;
    }
    const table = (name) => tables.find((t) => t.name === name);
    const field = (tableName, name) => table(tableName).fields.find((f) => f.name === name).id;

    const sales = await call("POST", "/api/collection", { name: "Sales", description: "What we sell", parent_id: null });
    const weekly = await call("POST", "/api/collection", { name: "Weekly", parent_id: sales.id });
    const board = await call("POST", "/api/collection", { name: "Board only", parent_id: null });
    const graph = await call("GET", "/api/collection/graph");
    graph.groups["1"][board.id] = "none";
    await call("PUT", "/api/collection/graph", graph);
    const own = (await call("GET", "/api/user/current")).personal_collection_id;

    await call("POST", "/api/native-query-snippet", { name: "real orders", content: "status <> 'refunded'", description: null });

    const card = (name, display, dataset_query, visualization_settings = {}, rest = {}) =>
        call("POST", "/api/card", { name, display, dataset_query, visualization_settings, collection_id: sales.id, ...rest });
    const native = (query, tags = {}) => ({ database: database.id, type: "native", native: { query, "template-tags": tags } });
    const tag = (name, type, rest = {}) => ({ [name]: { id: crypto.randomUUID(), name, "display-name": name.replaceAll("_", " "), type, ...rest } });
    const dimension = (name, fieldId, widget, rest = {}) =>
        tag(name, "dimension", { dimension: ["field", fieldId, null], "widget-type": widget, ...rest });

    const revenue = await card("Revenue by day", "line",
        native("SELECT created_at::date AS day, sum(total) AS revenue\nFROM orders\nWHERE {{created}} [[AND status = {{status}}]] AND {{snippet: real orders}}\nGROUP BY 1 ORDER BY 1", {
            ...dimension("created", field("orders", "created_at"), "date/all-options", { default: "past30days~" }),
            ...tag("status", "text"),
            ...tag("snippet: real orders", "snippet", { "snippet-name": "real orders", "snippet-id": 1 }),
        }),
        { "graph.dimensions": ["day"], "graph.metrics": ["revenue"], "graph.y_axis.title_text": "EUR", "graph.show_goal": true, "graph.goal_value": 500 },
        { description: "Paid and open orders" });
    const states = await card("States", "table", native("SELECT DISTINCT status FROM orders ORDER BY 1"));
    const byCountry = await card("Orders by country", "bar",
        native("SELECT c.country, o.status, count(*) AS orders\nFROM orders o JOIN customers c ON c.id = o.customer_id\nWHERE o.total >= {{least}} AND {{country}}\nGROUP BY 1, 2", {
            ...tag("least", "number", { default: "10", required: true }),
            ...dimension("country", field("customers", "country"), "string/=", { alias: "c.country" }),
        }),
        { "graph.dimensions": ["country", "status"], "graph.metrics": ["orders"], "stackable.stack_type": "stacked", "series_settings": { paid: { color: "#509EE3" } } });
    const total = await card("Total", "scalar", native("SELECT sum(total) AS total FROM orders WHERE shipped_on >= {{since}}", tag("since", "date", { default: "2026-01-15" })),
        { "scalar.field": "total", column_settings: { '["name","total"]': { number_style: "currency", currency: "EUR", decimals: 0 } } });
    const built = await card("Built without SQL", "bar", {
        database: database.id, type: "query",
        query: {
            "source-table": table("orders").id, aggregation: [["count"], ["sum", ["field", field("orders", "total"), null]]],
            breakout: [["field", field("orders", "created_at"), { "temporal-unit": "month" }]], filter: ["=", ["field", field("orders", "status"), null], "paid", "it's"],
        },
    }, { "graph.dimensions": ["created_at"], "graph.metrics": ["count"] });
    await card("On top of another", "pie", native(`SELECT status, count(*) AS n FROM {{#${states.id}}} AS s GROUP BY 1`, {
        ...tag(`#${states.id}`, "card", { "card-id": states.id }),
    }), { "pie.dimension": "status", "pie.metric": "n" }, { collection_id: weekly.id });
    await card("Orders by month and unit", "area", native("SELECT {{unit}} AS at, count(*) AS n FROM orders GROUP BY 1", {
        ...tag("unit", "temporal-unit", { dimension: ["field", field("orders", "created_at"), null], default: "month" }),
    }), { "graph.dimensions": ["at"], "graph.metrics": ["n"] }).catch((e) => console.warn(String(e)));
    const funnel = await card("Steps", "funnel", native("SELECT status, count(*) AS n FROM orders GROUP BY 1"));
    const model = await card("Good orders", "table", native("SELECT * FROM orders WHERE status = 'paid'"), {}, { type: "model" });
    await card("For the board", "table", native("SELECT 1 AS secret"), {}, { collection_id: board.id });
    await card("My own", "table", native("SELECT 2 AS mine"), {}, { collection_id: own });
    await card("At the top", "row", native("SELECT country, count(*) AS n FROM customers GROUP BY 1"), { "graph.dimensions": ["country"], "graph.metrics": ["n"] }, { collection_id: null });

    const dashboard = await call("POST", "/api/dashboard", { name: "Shop today", description: "Every morning", collection_id: weekly.id });
    const parameters = [
        { id: "aaaa1111", name: "When", slug: "when", type: "date/all-options", sectionId: "date", default: "past7days" },
        { id: "bbbb2222", name: "Country", slug: "country", type: "string/=", sectionId: "string", values_source_type: "static-list", values_source_config: { values: ["Italy", ["France", "La France"]] } },
        { id: "cccc3333", name: "State", slug: "state", type: "string/=", sectionId: "string", isMultiSelect: false, values_source_type: "card", values_source_config: { card_id: states.id, value_field: ["field", "status", { "base-type": "type/Text" }] } },
        { id: "dddd4444", name: "Nothing", slug: "nothing", type: "number/=", sectionId: "number" },
    ];
    const text = (display, body, rest = {}) => ({ virtual_card: { name: null, display, visualization_settings: {}, dataset_query: {}, archived: false }, ...body, ...rest });
    const mapping = (id, c, target) => ({ parameter_id: id, card_id: c.id, target });
    await call("PUT", `/api/dashboard/${dashboard.id}`, {
        parameters, tabs: [{ id: -1, name: "Money" }, { id: -2, name: "More" }],
        dashcards: [
            { id: -1, card_id: null, dashboard_tab_id: -1, row: 0, col: 0, size_x: 24, size_y: 1, parameter_mappings: [], visualization_settings: text("heading", { text: "Money" }) },
            { id: -2, card_id: revenue.id, dashboard_tab_id: -1, row: 1, col: 0, size_x: 15, size_y: 6, visualization_settings: { "card.title": "Money by day" }, parameter_mappings: [
                mapping("aaaa1111", revenue, ["dimension", ["template-tag", "created"]]), mapping("cccc3333", revenue, ["variable", ["template-tag", "status"]])] },
            { id: -3, card_id: total.id, dashboard_tab_id: -1, row: 1, col: 15, size_x: 9, size_y: 3, visualization_settings: {}, parameter_mappings: [] },
            { id: -4, card_id: byCountry.id, dashboard_tab_id: -2, row: 0, col: 0, size_x: 12, size_y: 6, visualization_settings: {}, parameter_mappings: [
                mapping("bbbb2222", byCountry, ["dimension", ["template-tag", "country"]])] },
            { id: -5, card_id: built.id, dashboard_tab_id: -2, row: 0, col: 12, size_x: 12, size_y: 6, visualization_settings: {}, parameter_mappings: [
                mapping("aaaa1111", built, ["dimension", ["field", field("orders", "created_at"), null]])] },
            { id: -6, card_id: null, dashboard_tab_id: -2, row: 6, col: 0, size_x: 24, size_y: 2, parameter_mappings: [], visualization_settings: text("text", { text: "**Note**: numbers from the night" }) },
            { id: -7, card_id: null, dashboard_tab_id: -2, row: 8, col: 0, size_x: 6, size_y: 3, parameter_mappings: [], visualization_settings: text("iframe", { iframe: "https://example.org" }) },
            { id: -8, card_id: funnel.id, dashboard_tab_id: -2, row: 8, col: 6, size_x: 9, size_y: 4, visualization_settings: {}, parameter_mappings: [] },
        ],
    });
    const key = await call("POST", "/api/api-key", { name: "Plotgres import", group_id: 2 });
    return { key: key.unmasked_key, ids: { database: database.id, revenue: revenue.id, built: built.id, model: model.id, dashboard: dashboard.id } };
}
