import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createRef, useState } from "react";
import { describe, expect, it, vi } from "vitest";

import { charactersBefore } from "../sql/tokens";
import { shop, shopWithValues } from "../test/catalog";
import { SqlEditor, type SqlEditorHandle, type SqlEditorProps } from "./SqlEditor";

function Controlled({ value: initial, onChange, ...props }: Partial<SqlEditorProps>) {
  const [value, setValue] = useState(initial ?? "");
  const [documentId, setDocumentId] = useState<string>();
  return (
    <>
      <SqlEditor
        label="Query"
        {...props}
        documentId={documentId}
        value={value}
        onChange={(next) => {
          setValue(next);
          onChange?.(next);
        }}
      />
      <button
        onClick={() => {
          setValue("select 2");
        }}
      >
        Replace
      </button>
      <button
        onClick={() => {
          setDocumentId((id) => (id === undefined ? "first" : "second"));
        }}
      >
        Next id
      </button>
    </>
  );
}

async function open(props: Partial<SqlEditorProps> = {}) {
  const handle = createRef<SqlEditorHandle>();
  const rendered = render(<Controlled ref={handle} {...props} />);
  const content = await screen.findByRole("textbox", { name: "Query" });
  if (handle.current === null) {
    throw new Error("the editor has no handle");
  }
  return { ...rendered, content, editor: handle.current };
}

const text = (content: HTMLElement) =>
  [...content.querySelectorAll(".cm-line")].map((line) => line.textContent).join("\n");
/** The editor also reads the number of a key, which is not derived from its name here. */
const press = (element: HTMLElement, key: string, number: number, more: KeyboardEventInit = {}) =>
  fireEvent.keyDown(element, { key, ["keyCode"]: number, ...more });

describe("SqlEditor", () => {
  it("shows the text and reports changes, but not those of its parent", async () => {
    const onChange = vi.fn();
    const { content, editor } = await open({ value: "select 1", onChange });
    expect(text(content)).toBe("select 1");
    fireEvent.click(screen.getByText("Replace"));
    expect(text(content)).toBe("select 2");
    expect(onChange).not.toHaveBeenCalled();
    act(() => {
      editor.insert("-- one\n");
    });
    expect(onChange).toHaveBeenLastCalledWith("-- one\nselect 2");
  });

  it("says how to start while it is empty, and never as its content", async () => {
    const { content, editor } = await open();
    const hint = () => content.querySelector(".cm-placeholder");
    expect(hint()?.textContent).toContain("Ctrl+Enter runs it. {{name}} adds a parameter.");
    expect(hint()?.getAttribute("aria-hidden")).toBe("true");
    expect(content.getAttribute("aria-placeholder")).toBe(hint()?.textContent);
    expect(editor.current().sql).toBe("");
    act(() => {
      editor.insert("s");
    });
    expect(hint()).toBeNull();
  });

  const undo = (content: HTMLElement) => press(content, "z", 90, { ctrlKey: true });

  it("does not undo a text that its parent gave, or anything before it", async () => {
    const onChange = vi.fn();
    const { content, editor } = await open({ value: "", onChange });
    act(() => {
      editor.insert("of another question");
    });
    fireEvent.click(screen.getByText("Replace"));
    onChange.mockClear();
    undo(content);
    expect(text(content)).toBe("select 2");
    expect(onChange).not.toHaveBeenCalled();
    act(() => {
      editor.insert("-- one\n");
    });
    undo(content);
    undo(content);
    expect(text(content)).toBe("select 2");
  });

  it("starts a new history for another document with the same text, but not when a new one gets its id", async () => {
    const { content, editor } = await open({ value: "" });
    act(() => {
      editor.insert("select 1");
    });
    fireEvent.click(screen.getByText("Next id"));
    undo(content);
    expect(editor.current().sql).toBe("");
    act(() => {
      editor.insert("select 1");
    });
    fireEvent.click(screen.getByText("Next id"));
    undo(content);
    expect(text(content)).toBe("select 1");
  });

  it("runs the selection with its place, or everything", async () => {
    const onRun = vi.fn();
    const onSelectionChange = vi.fn();
    const { content, editor } = await open({
      value: "select 1;\nselect 2",
      onRun,
      onSelectionChange,
      problem: { message: "here", position: 11 },
    });
    press(content, "Enter", 13, { ctrlKey: true });
    expect(onRun).toHaveBeenLastCalledWith({ sql: "select 1;\nselect 2", from: 0 });

    act(() => {
      editor.goToProblem();
    });
    press(content, "End", 35, { ctrlKey: true, shiftKey: true });
    expect(onSelectionChange).toHaveBeenLastCalledWith(true);
    press(content, "Enter", 13, { ctrlKey: true });
    expect(onRun).toHaveBeenLastCalledWith({ sql: "select 2", from: 10 });
    press(content, "Enter", 13, { ctrlKey: true, shiftKey: true });
    expect(onRun).toHaveBeenLastCalledWith({ sql: "select 1;\nselect 2", from: 0 });
  });

  it("cancels, saves and formats with the keyboard", async () => {
    const onCancel = vi.fn();
    const onSave = vi.fn();
    const onFormatFailed = vi.fn();
    const { content } = await open({ value: "select a,b", onCancel, onSave, onFormatFailed });
    press(content, ".", 190, { ctrlKey: true });
    expect(onCancel).toHaveBeenCalledOnce();
    // Otherwise the browser offers to save the page.
    expect(press(content, "s", 83, { ctrlKey: true })).toBe(false);
    expect(onSave).toHaveBeenCalledOnce();
    press(content, "F", 70, { shiftKey: true, altKey: true });
    await waitFor(() => {
      expect(text(content)).toBe("select\n  a,\n  b");
    });
    expect(onFormatFailed).not.toHaveBeenCalled();
  });

  it("leaves invalid SQL as it is and says why it was not formatted", async () => {
    const onChange = vi.fn();
    const onFormatFailed = vi.fn();
    const { content } = await open({ value: "select (a,b", onChange, onFormatFailed });
    press(content, "F", 70, { shiftKey: true, altKey: true });
    await waitFor(() => {
      expect(onFormatFailed).toHaveBeenCalledWith(expect.stringContaining("Not formatted"));
    });
    expect(text(content)).toBe("select (a,b");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("indents with Tab, but lets it move the focus after Escape", async () => {
    const { content } = await open({ value: "select 1" });
    expect(press(content, "Tab", 9)).toBe(false);
    expect(text(content)).toBe("  select 1");
    press(content, "Escape", 27);
    // Not prevented, so the browser moves the focus.
    expect(press(content, "Tab", 9)).toBe(true);
    expect(text(content)).toBe("  select 1");
    expect(document.getElementById(content.getAttribute("aria-describedby") ?? "")?.textContent).toMatch(
      /Escape and then Tab/,
    );
  });

  it("does not change or use Tab when it is read only", async () => {
    const onChange = vi.fn();
    const { content, editor } = await open({ value: "select 1", readOnly: true, onChange });
    expect(content.getAttribute("aria-readonly")).toBe("true");
    expect(press(content, "Tab", 9)).toBe(true);
    act(() => {
      editor.insert("x");
    });
    expect(onChange).not.toHaveBeenCalled();
  });

  it("marks parameters, except where they are text", async () => {
    const { content } = await open({ value: "select {{a}}, '{{b}}', {{c.d}}" });
    expect([...content.querySelectorAll(".cm-parameter")].map((mark) => mark.textContent)).toEqual(["{{a}}"]);
    expect(content.querySelector(".cm-malformed")?.getAttribute("title")).toMatch(/written \{\{name\}\}/);
  });

  it("marks optional parts, and says what is wrong with one", async () => {
    const { content } = await open({ value: "select 1 [[ , {{a}} ]], array[[1]] [[ , 2 ]]" });
    expect(content.querySelector(".cm-optional")?.textContent).toBe("[[ , {{a}} ]]");
    expect(content.querySelector(".cm-malformed")?.getAttribute("title")).toMatch(/needs a parameter/);
  });

  it("marks an error at its character, counted as PostgreSQL does, until the text changes", async () => {
    const value = "select '😀' from ordres";
    const position = charactersBefore(value, value.indexOf("ordres")) + 1;
    const problem = { message: 'relation "<b>ordres</b>" does not exist', position };
    const { content, editor, container } = await open({ value, problem });
    expect(content.querySelector(".cm-problem")?.textContent).toBe("ordres");
    expect(container.querySelector(".cm-problem-message")?.textContent).toBe(problem.message);
    expect(screen.getByRole("alert").textContent).toBe(problem.message);
    act(() => {
      editor.goToProblem();
      editor.insert("x");
    });
    expect(content.querySelector(".cm-problem")).toBeNull();
  });

  it("places the error of a selection", async () => {
    const { content } = await open({ value: "select 1;\nselect x", problem: { message: "no", position: 8, from: 10 } });
    expect(content.querySelector(".cm-problem")?.textContent).toBe("x");
  });

  it.each([
    ["at its end", "select 1 +", 11, "+"],
    ["behind the space at its end", "select 1 +\n", 12, "+"],
    ["behind its end", "select 1 +", 40, "+"],
    ["in a word that it cuts", "select 1 + to", 12, "to"],
  ])("marks nothing outside of a selection for an error %s", async (_, sql, position, marked) => {
    const value = `-- first\n${sql}tal from orders`;
    const { content } = await open({ value, problem: { message: "no", position, from: 9, sql } });
    expect(content.querySelector(".cm-problem")?.textContent).toBe(marked);
  });

  it("marks the last character for an error at the end", async () => {
    const { content } = await open({ value: "select 1 +", problem: { message: "end of input", position: 11 } });
    expect(content.querySelector(".cm-problem")?.textContent).toBe("+");
  });

  it.each([
    ["adds the schema that is missing", "select * from bins", /^bins/, 'select * from "Stock".bins'],
    ["starts a line if nothing is missing", "select * from customers", /^customers/, "select * from customers\n"],
    ["starts a line if only parentheses are missing", "select coalesce", /^coalesce/, "select coalesce\n"],
  ])("with Enter on a name that is already written %s", async (_, sql, option, result) => {
    const onChange = vi.fn();
    const { content, editor } = await open({ catalog: shop, onChange });
    act(() => {
      editor.insert(sql);
    });
    press(content, " ", 32, { ctrlKey: true });
    expect(await screen.findByRole("option", { name: option, selected: true })).toBeDefined();
    await new Promise((resolve) => setTimeout(resolve, 100));
    press(content, "Enter", 13);
    expect(onChange).toHaveBeenLastCalledWith(result);
  });

  it("completes a function with the cursor in its parentheses", async () => {
    const onChange = vi.fn();
    const { content, editor } = await open({ catalog: shop, onChange });
    act(() => {
      editor.insert("select coal");
    });
    press(content, " ", 32, { ctrlKey: true });
    expect(await screen.findByRole("option", { name: /coalesce/ })).toBeDefined();
    // The list ignores keys for a moment, so that Enter is not caught by surprise.
    vi.spyOn(Date, "now").mockReturnValue(Date.now() + 100);
    press(content, "Enter", 13);
    act(() => {
      editor.insert("total");
    });
    expect(onChange).toHaveBeenLastCalledWith("select coalesce(total)");
  });

  it.each([
    ["ends the string", "select * from customers where country = 'd", "select * from customers where country = 'de'"],
    [
      "ends the string, also if the value is already written",
      "select * from customers where country = 'de",
      "select * from customers where country = 'de'",
    ],
    [
      "adds both quotes",
      "select * from customers where country = it",
      "select * from customers where country = 'it''s'",
    ],
    [
      "uses the quote that is there",
      "select * from customers where country = '|'",
      "select * from customers where country = 'ch'",
    ],
    [
      "replaces the rest of the string",
      "select * from customers where country = 'd|ex' and id = 1",
      "select * from customers where country = 'de' and id = 1",
    ],
  ])("with Enter on a value %s", async (_, text, result) => {
    const onChange = vi.fn();
    const [sql = "", rest = ""] = text.split("|");
    const { content, editor } = await open({ catalog: shopWithValues, onChange, value: rest });
    act(() => {
      editor.insert(sql);
    });
    press(content, " ", 32, { ctrlKey: true });
    const option = await screen.findByRole("option", { name: /ch|de|it''s/, selected: true });
    expect(content.getAttribute("aria-activedescendant")).toBe(option.id);
    expect(await screen.findByText("Allowed by a check of the table customers")).toBeDefined();
    vi.spyOn(Date, "now").mockReturnValue(Date.now() + 100);
    press(content, "Enter", 13);
    expect(onChange).toHaveBeenLastCalledWith(result);
  });

  it("adds the values that the server finds, without holding up the rest", async () => {
    let answer: (values: string[]) => void = () => undefined;
    const loadValues = vi.fn(
      () =>
        new Promise<string[]>((resolve) => {
          answer = resolve;
        }),
    );
    const { content, editor } = await open({ catalog: shopWithValues, loadValues });
    act(() => {
      editor.insert("select * from customers where name = ");
    });
    press(content, " ", 32, { ctrlKey: true });
    expect(await screen.findByRole("option", { name: /^country/ })).toBeDefined();
    expect(loadValues).toHaveBeenCalledExactlyOnceWith({ schema: "public", table: "customers", column: "name" });
    act(() => {
      answer(["Ada"]);
    });
    expect(await screen.findByRole("option", { name: "'Ada'" })).toBeDefined();
  });

  it("shows nothing if the server finds no values", async () => {
    const loadValues = vi.fn(() => Promise.resolve([]));
    const { content, editor } = await open({ catalog: shopWithValues, loadValues });
    act(() => {
      editor.insert("select * from customers where name = '");
    });
    press(content, " ", 32, { ctrlKey: true });
    await waitFor(() => {
      expect(loadValues).toHaveBeenCalled();
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 200)));
    expect(screen.queryByRole("listbox")).toBeNull();
  });
});
