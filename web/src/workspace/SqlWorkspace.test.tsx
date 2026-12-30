import { act, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import type { ParameterDeclaration, ParameterInput } from "../sql/parameters";
import { shop } from "../test/catalog";
import { ToastProvider } from "../ui";
import { type Execution, formatDuration } from "./execution";
import type { ResultView } from "./QuestionWorkspace";
import { SqlWorkspace, type SqlWorkspaceProps } from "./SqlWorkspace";

beforeEach(() => {
  localStorage.clear();
});

const result = resultFromColumns([{ name: "n", type: "integer" }], [["1", "2"]], true);

function Example({ sql: initial = "select 1", declarations: declared = [], ...props }: Partial<SqlWorkspaceProps>) {
  const [sql, setSql] = useState(initial);
  const [declarations, setDeclarations] = useState<readonly ParameterDeclaration[]>(declared);
  const [values, setValues] = useState<ParameterInput>({});
  const [view, setView] = useState<ResultView>("table");
  return (
    <ToastProvider>
      <SqlWorkspace
        title="Orders"
        schema={{ catalog: shop, onRefresh: vi.fn() }}
        execution={{ state: "idle" }}
        onRun={vi.fn()}
        onCancel={vi.fn()}
        chart={() => <p>The chart</p>}
        {...props}
        sql={sql}
        onSqlChange={setSql}
        declarations={declarations}
        onDeclarationsChange={setDeclarations}
        values={values}
        onValuesChange={setValues}
        view={view}
        onViewChange={setView}
      />
    </ToastProvider>
  );
}

async function open(props: Partial<SqlWorkspaceProps> = {}) {
  const rendered = render(<Example {...props} />);
  await screen.findByRole("textbox", { name: "SQL of Orders" });
  return rendered;
}
const click = (name: string | RegExp) => fireEvent.click(screen.getByRole("button", { name }));

describe("SqlWorkspace", () => {
  it("runs with the values of the parameters, or their defaults", async () => {
    const onRun = vi.fn();
    const status: ParameterDeclaration = {
      name: "status",
      label: "",
      type: "text",
      defaultValue: "paid",
      required: false,
    };
    await open({ sql: "select {{status}}, {{minimum}}", declarations: [status], onRun });
    fireEvent.change(screen.getByLabelText("minimum (optional)"), { target: { value: "5" } });
    click("Run");
    expect(onRun).toHaveBeenCalledWith({
      sql: "select {{status}}, {{minimum}}",
      from: 0,
      values: { status: "paid", minimum: "5" },
    });
  });

  it("does not run without a required value, and says where it is missing", async () => {
    const onRun = vi.fn();
    await open({
      sql: "select {{since}}",
      declarations: [{ name: "since", label: "Since", type: "date", defaultValue: null, required: true }],
      onRun,
    });
    click("Run");
    expect(onRun).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Since").getAttribute("aria-invalid")).toBe("true");
  });

  it("does not run with a malformed parameter, and marks it", async () => {
    const onRun = vi.fn();
    const { container } = await open({ sql: "select * from orders_{{year}}", onRun });
    click("Run");
    expect(onRun).not.toHaveBeenCalled();
    expect(container.querySelector(".cm-problem-message")?.textContent).toContain("{{year}} stands for a whole value");
  });

  it("offers a run while idle, and only a cancellation while running", async () => {
    const onRun = vi.fn();
    const onCancel = vi.fn();
    await open({ execution: { state: "running", startedAt: performance.now() }, onRun, onCancel });
    const content = screen.getByRole("textbox", { name: "SQL of Orders" });
    fireEvent.keyDown(content, { key: "Enter", keyCode: 13, ctrlKey: true });
    // The second press of a double click on Run.
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }), { detail: 2 });
    expect(onCancel).not.toHaveBeenCalled();
    click("Cancel");
    expect(onCancel).toHaveBeenCalledOnce();
    expect(onRun).not.toHaveBeenCalled();
  });

  it("shows how many rows there are, that more exist, and the time", async () => {
    await open({ execution: { state: "succeeded", result, duration: 312 } });
    expect(screen.getByText("First 2 rows in 0.31 s")).toBeDefined();
    fireEvent.click(screen.getByRole("tab", { name: "Chart" }));
    expect(screen.getByText("The chart")).toBeDefined();
  });

  it("shows an error with its hint, and leads to its place", async () => {
    const execution: Execution = {
      state: "failed",
      error: {
        message: 'column "totl" does not exist',
        hint: 'Perhaps you meant "total".',
        position: 8,
        sqlState: "42703",
      },
    };
    const { container } = await open({ sql: "select totl from orders", execution });
    expect(screen.getByText('Hint: Perhaps you meant "total".')).toBeDefined();
    expect(container.querySelector(".cm-problem")?.textContent).toBe("totl");
    click("Go to the error");
    expect(document.activeElement).toBe(screen.getByRole("textbox", { name: "SQL of Orders" }));
  });

  it("does not place an error in a text that changed while the query ran", async () => {
    const props = { sql: "select totl from t" };
    const { container, rerender } = await open(props);
    click("Run");
    const content = screen.getByRole("textbox", { name: "SQL of Orders" });
    fireEvent.keyDown(content, { key: "Tab", keyCode: 9 });
    const execution: Execution = { state: "failed", error: { message: "no such column", position: 8 } };
    rerender(<Example {...props} execution={execution} />);
    expect(screen.getByText("no such column")).toBeDefined();
    expect(container.querySelector(".cm-problem")).toBeNull();
    expect(content.getAttribute("aria-invalid")).toBe("false");
  });

  const failed = (message: string): Execution => ({ state: "failed", error: { message, position: 8 } });
  const marks = () => document.querySelectorAll(".cm-problem").length;
  const textbox = () => screen.getByRole("textbox", { name: "SQL of Orders" });
  /** Writes in front of the text, which in this editor is where the cursor is. */
  const correct = () => fireEvent.keyDown(textbox(), { key: "Tab", keyCode: 9 });

  it("does not mark an old error again after Explain", async () => {
    const props = { sql: "select totl from t", onExplain: vi.fn() };
    const { rerender } = await open(props);
    click("Run");
    const execution = failed("no such column");
    rerender(<Example {...props} execution={execution} />);
    expect(marks()).toBe(1);
    click("Go to the error");
    act(() => {
      fireEvent.keyDown(textbox(), { key: "Delete", keyCode: 46 });
    });
    expect(marks()).toBe(0);
    click("Explain");
    fireEvent.click(screen.getByRole("menuitem", { name: /without running it/ }));
    expect(props.onExplain).toHaveBeenCalledOnce();
    expect(marks()).toBe(0);
  });

  it("does not mark an old error again after a malformed parameter", async () => {
    const props = { sql: "select a_{{b}}" };
    const execution = failed("an old error");
    const { container, rerender } = await open(props);
    rerender(<Example {...props} execution={execution} />);
    expect(container.querySelector(".cm-problem-message")?.textContent).toBe("an old error");
    click("Run");
    expect(container.querySelector(".cm-problem-message")?.textContent).toContain("stands for a whole value");
    correct();
    expect(marks()).toBe(0);
  });

  it("marks the error of a new attempt, also with the same message", async () => {
    const props = { sql: "select totl from t" };
    const { rerender } = await open(props);
    click("Run");
    rerender(<Example {...props} execution={failed("no such column")} />);
    click("Run");
    rerender(<Example {...props} execution={{ state: "running", startedAt: 0 }} />);
    expect(marks()).toBe(0);
    rerender(<Example {...props} execution={failed("no such column")} />);
    expect(marks()).toBe(1);
  });

  describe("when the question changes", () => {
    const since: ParameterDeclaration = { name: "since", label: "", type: "date", defaultValue: null, required: true };
    const invalid = () => screen.getByLabelText("since").getAttribute("aria-invalid");

    it("forgets the parameter errors of the previous one, but not when a new one gets its id", async () => {
      const props = { sql: "select {{since}}", declarations: [since] };
      const { rerender } = await open(props);
      click("Run");
      rerender(<Example {...props} questionId="1" />);
      expect(invalid()).toBe("true");
      rerender(<Example {...props} questionId="2" />);
      expect(invalid()).not.toBe("true");
    });

    it("forgets the SQL that the previous one sent, but not when a new one gets its id", async () => {
      const props = { sql: "select totl from t" };
      const { rerender } = await open(props);
      click("Run");
      fireEvent.keyDown(textbox(), { key: "Tab", keyCode: 9 });
      rerender(<Example {...props} questionId="1" execution={failed("of the first")} />);
      expect(marks()).toBe(0);
      rerender(<Example {...props} questionId="2" execution={failed("of the second")} />);
      expect(marks()).toBe(1);
    });
  });

  it("does not save again while it is saving", async () => {
    const onSave = vi.fn();
    const { rerender } = await open({ onSave, saving: true });
    expect(fireEvent.keyDown(textbox(), { key: "s", keyCode: 83, ctrlKey: true })).toBe(false);
    expect(onSave).not.toHaveBeenCalled();
    rerender(<Example onSave={onSave} saving={false} />);
    fireEvent.keyDown(textbox(), { key: "s", keyCode: 83, ctrlKey: true });
    expect(onSave).toHaveBeenCalledOnce();
  });

  it("does not suggest a parameter whose name is still being written", async () => {
    const { container } = await open({
      sql: "",
      declarations: [{ name: "status", label: "", type: "text", defaultValue: null, required: false }],
    });
    const type = async (sql: string) => {
      fireEvent.keyDown(textbox(), { key: "a", keyCode: 65, ctrlKey: true });
      act(() => {
        const clipboardData = { getData: () => sql };
        fireEvent.paste(textbox(), { clipboardData });
      });
      for (let left = 0; left < 2; left++) {
        fireEvent.keyDown(textbox(), { key: "ArrowLeft", keyCode: 37 });
      }
      fireEvent.keyDown(textbox(), { key: " ", keyCode: 32, ctrlKey: true });
      await screen.findByRole("option", { name: /status/ });
      return [...container.querySelectorAll("[role=option]")].map((option) => option.textContent);
    };
    expect(await type("select {{st}}")).toEqual(["status}}"]);
  });

  it("says that ANALYZE runs the query before it is chosen", async () => {
    const onExplain = vi.fn();
    await open({ onExplain });
    click("Explain");
    expect(screen.getByRole("menuitem", { name: /without running it/ })).toBeDefined();
    fireEvent.click(screen.getByRole("menuitem", { name: /ANALYZE.*Runs the query/ }));
    expect(onExplain).toHaveBeenCalledWith({ sql: "select 1", from: 0, values: {} }, true);
  });

  it("puts a name from the schema into the query", async () => {
    const onRun = vi.fn();
    await open({ sql: "", onRun });
    if (screen.queryByRole("tree") === null) {
      click("Show the schema");
    }
    act(() => {
      fireEvent.keyDown(screen.getByRole("tree"), { key: "Enter" });
    });
    click("Run");
    expect(onRun).toHaveBeenCalledWith(expect.objectContaining({ sql: "public" }));
  });

  it("runs with Ctrl and Enter, but not from a link, which opens in a new tab then", async () => {
    const onRun = vi.fn();
    await open({ onRun, subtitle: <a href="/questions/q1">Orders</a> });
    const link = screen.getByRole("link", { name: "Orders" });
    expect(fireEvent.keyDown(link, { key: "Enter", ctrlKey: true })).toBe(true);
    expect(onRun).not.toHaveBeenCalled();
    fireEvent.keyDown(document.body, { key: "Enter", ctrlKey: true });
    expect(onRun).toHaveBeenCalledOnce();
  });

  it("offers what acts on the rows also before it has run", async () => {
    await open({ resultActions: <button>Export as CSV</button> });
    expect(screen.getByRole("button", { name: "Export as CSV" })).toBeDefined();
  });

  it("remembers the sizes of its parts", async () => {
    const { unmount } = await open();
    const height = () => screen.getByRole("separator", { name: "Height of the editor" });
    fireEvent.keyDown(height(), { key: "ArrowDown" });
    expect(height().getAttribute("aria-valuenow")).toBe("45");
    unmount();
    await open();
    expect(height().getAttribute("aria-valuenow")).toBe("45");
  });
});

it.each([
  [4, "less than 0.01 s"],
  [312, "0.31 s"],
  [12_400, "12.4 s"],
  [59_970, "1 min 0 s"],
  [125_000, "2 min 5 s"],
])("formats %d ms as %s", (milliseconds, text) => {
  expect(formatDuration(milliseconds)).toBe(text);
});

it("suggests the SQL that works if WHERE has only an optional part, and runs it without a value", async () => {
  const onRun = vi.fn();
  const state: ParameterDeclaration = { name: "state", label: "", type: "text", defaultValue: null, required: true };
  await open({ sql: "SELECT * from orders where [[ status == {{state}} ]]", declarations: [state], onRun });
  expect(screen.getByRole("note").textContent).toContain("PostgreSQL compares with a single =.");
  click("Correct it");
  expect(screen.queryByRole("note")).toBeNull();
  click("Run");
  expect(onRun).toHaveBeenCalledWith({
    sql: "SELECT * from orders where true [[ AND status = {{state}} ]]",
    from: 0,
    values: { state: null },
  });
});

it("corrects the SQL as it is now, and not as it was when the advice appeared", async () => {
  const onRun = vi.fn();
  await open({ sql: "SELECT * from orders where state == 'paid'", onRun });
  const editor = screen.getByRole("textbox", { name: "SQL of Orders" });
  fireEvent.keyDown(editor, { key: "End", keyCode: 35, ctrlKey: true });
  act(() => {
    fireEvent.paste(editor, { clipboardData: { getData: () => " limit 5" } });
  });
  // At once, while the advice is still that about the text before.
  click("Correct it");
  click("Run");
  const [request] = onRun.mock.calls[0] as [{ sql: string }];
  expect(request.sql).toContain("limit 5");
  expect(request.sql).not.toContain("==");
});
