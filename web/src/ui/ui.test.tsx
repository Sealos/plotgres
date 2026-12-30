import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  Button,
  ConfirmDialog,
  Dialog,
  ErrorBoundary,
  Form,
  type FormErrors,
  ListTable,
  Menu,
  MenuItem,
  PasswordField,
  requireFields,
  Tabs,
  TextField,
  ToastProvider,
  Tooltip,
  useToast,
} from ".";

describe("Form", () => {
  function setUp(errors?: FormErrors, pending = false) {
    const onSubmit = vi.fn();
    const form = (current: FormErrors | undefined) => (
      <Form
        onSubmit={onSubmit}
        errors={current}
        pending={pending}
        validate={(values) => requireFields(values, { email: "Enter your email." })}
      >
        <TextField name="name" label="Name" hint="As others see it." />
        <TextField name="email" label="Email" />
        <Button type="submit">Save</Button>
      </Form>
    );
    const { rerender } = render(form(errors));
    return {
      onSubmit,
      email: screen.getByRole("textbox", { name: "Email" }),
      submit: () => {
        fireEvent.click(screen.getByRole("button", { name: "Save" }));
      },
      answer: (next: FormErrors) => {
        rerender(form(next));
      },
    };
  }

  it("takes the focus to the first problem and ties the message to the field", () => {
    const { onSubmit, email, submit } = setUp();
    submit();
    expect(onSubmit).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(email);
    expect(email.getAttribute("aria-invalid")).toBe("true");
    const described = email.getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(described)?.textContent).toBe("Enter your email.");
  });

  it("shows the server's answer until the field is edited", () => {
    const { email, answer } = setUp();
    answer({ form: "Not saved.", fields: { email: "Another user has this email." } });
    expect(screen.getByRole("alert").textContent).toBe("Not saved.");
    expect(document.activeElement).toBe(email);
    fireEvent.input(email, { target: { value: "b@example.com" } });
    expect(screen.queryByText("Another user has this email.")).toBeNull();
  });

  it("ignores a second submit while the first one runs", () => {
    const { onSubmit, email, submit } = setUp(undefined, true);
    fireEvent.input(email, { target: { value: "a@example.com" } });
    submit();
    expect(onSubmit).not.toHaveBeenCalled();
  });
});

it("PasswordField reveals the password on request", () => {
  render(<PasswordField name="password" label="Password" />);
  const field = screen.getByLabelText("Password");
  fireEvent.click(screen.getByRole("button", { name: "Show password" }));
  expect(field.getAttribute("type")).toBe("text");
  fireEvent.click(screen.getByRole("button", { name: "Hide password" }));
  expect(field.getAttribute("type")).toBe("password");
});

it("Menu opens, moves and selects by keyboard", () => {
  const onRename = vi.fn();
  render(
    <Menu label="Question" trigger={(props) => <Button {...props}>More</Button>}>
      <MenuItem onSelect={vi.fn()}>Duplicate</MenuItem>
      <MenuItem onSelect={onRename}>Rename</MenuItem>
      <MenuItem onSelect={vi.fn()}>Delete</MenuItem>
    </Menu>,
  );
  const trigger = screen.getByRole("button", { name: "More" });
  const press = (key: string) => {
    fireEvent.keyDown(document.activeElement ?? document.body, { key });
    return document.activeElement?.textContent;
  };
  trigger.focus();
  expect(press("ArrowDown")).toBe("Duplicate");
  expect(trigger.getAttribute("aria-expanded")).toBe("true");
  expect(press("ArrowUp")).toBe("Delete");
  expect(press("ArrowDown")).toBe("Duplicate");
  expect(press("r")).toBe("Rename");
  fireEvent.click(document.activeElement ?? document.body);
  expect(onRename).toHaveBeenCalledOnce();
  expect(trigger.getAttribute("aria-expanded")).toBe("false");
});

it("Tabs moves with the arrow keys and shows one panel", () => {
  function Example() {
    const [selected, setSelected] = useState<"a" | "b">("a");
    return (
      <Tabs
        label="Question"
        selected={selected}
        onSelect={setSelected}
        tabs={[
          { id: "a", label: "Result", content: "Rows" },
          { id: "b", label: "SQL", content: "Query" },
        ]}
      />
    );
  }
  render(<Example />);
  const first = screen.getByRole("tab", { name: "Result" });
  first.focus();
  fireEvent.keyDown(first, { key: "ArrowLeft" });
  expect(document.activeElement?.textContent).toBe("SQL");
  expect(screen.getByRole("tabpanel", { name: "SQL" }).textContent).toBe("Query");
});

it("Dialog asks its owner before it closes", () => {
  const onClose = vi.fn();
  render(
    <Dialog open onClose={onClose} title="Rename">
      Content
    </Dialog>,
  );
  const cancel = new Event("cancel", { cancelable: true });
  fireEvent(screen.getByRole("dialog", { name: "Rename" }), cancel);
  expect(cancel.defaultPrevented).toBe(true);
  expect(onClose).toHaveBeenCalledOnce();
});

describe("a click outside a dialog", () => {
  /** Dialogs have no size in these tests, so everything but 0, 0 is outside. */
  const clickOutside = (dialog: HTMLElement, { from = dialog }: { from?: HTMLElement } = {}) => {
    fireEvent.pointerDown(from, { clientX: 5, clientY: 5 });
    fireEvent.click(dialog, { clientX: 5, clientY: 5 });
  };
  const show = (props: Partial<Parameters<typeof Dialog>[0]> = {}) => {
    const onClose = vi.fn();
    render(
      <Dialog open onClose={onClose} title="Rename" {...props}>
        {props.children ?? <input aria-label="Name" />}
      </Dialog>,
    );
    return { onClose, dialog: screen.getByRole("dialog", { name: "Rename" }) };
  };
  const enter = (name: string) => {
    fireEvent.input(screen.getByLabelText(name), { target: { value: "New" } });
  };

  it("closes it", () => {
    const { onClose, dialog } = show();
    clickOutside(dialog);
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("asks first if something was entered", () => {
    const { onClose, dialog } = show();
    enter("Name");
    clickOutside(dialog);
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(
      within(screen.getByRole("alertdialog", { name: "Close without saving?" })).getByRole("button", {
        name: "Cancel",
      }),
    );
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(onClose).not.toHaveBeenCalled();

    clickOutside(dialog);
    fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Close anyway" }));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("does not ask because of a search", () => {
    const { onClose, dialog } = show({ children: <input type="search" aria-label="Search" /> });
    enter("Search");
    clickOutside(dialog);
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("does not ask because of a field that is gone", () => {
    const { onClose, dialog } = show({
      children: (
        <div>
          <input aria-label="Name" />
        </div>
      ),
    });
    enter("Name");
    screen.getByLabelText("Name").remove();
    clickOutside(dialog);
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("says what is lost, or leaves the question to its owner", () => {
    const link = show({ loses: "The link is not shown again." });
    clickOutside(link.dialog);
    expect(screen.getByRole("alertdialog").textContent).toContain("The link is not shown again.");
    cleanup();
    const asks = show({ loses: false });
    enter("Name");
    clickOutside(asks.dialog);
    expect(asks.onClose).toHaveBeenCalledOnce();
  });

  it("works again after its owner closed it while it asked", () => {
    const onClose = vi.fn();
    const dialogWhen = (open: boolean) => (
      <Dialog open={open} onClose={onClose} title="Rename">
        <input aria-label="Name" />
      </Dialog>
    );
    const { rerender } = render(dialogWhen(true));
    enter("Name");
    clickOutside(screen.getByRole("dialog", { name: "Rename" }));
    expect(screen.getByRole("alertdialog")).toBeDefined();
    rerender(dialogWhen(false));
    rerender(dialogWhen(true));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    enter("Name");
    clickOutside(screen.getByRole("dialog", { name: "Rename" }));
    expect(screen.getByRole("alertdialog")).toBeDefined();
  });

  it("does nothing while something is saved, nor as the second click of a double click", () => {
    const { onClose, dialog } = show({ children: <Button pending>Save</Button> });
    clickOutside(dialog);
    expect(onClose).not.toHaveBeenCalled();
    cleanup();
    const opened = show();
    fireEvent.pointerDown(opened.dialog, { clientX: 5, clientY: 5 });
    fireEvent.click(opened.dialog, { clientX: 5, clientY: 5, detail: 2 });
    expect(opened.onClose).not.toHaveBeenCalled();
  });

  it("answers a question with no, without another question about its boxes", () => {
    const onCancel = vi.fn();
    render(
      <ConfirmDialog open title="Reset?" confirmLabel="Reset" onCancel={onCancel} onConfirm={vi.fn()}>
        <input type="checkbox" aria-label="By email" />
      </ConfirmDialog>,
    );
    fireEvent.input(screen.getByLabelText("By email"));
    clickOutside(screen.getByRole("alertdialog", { name: "Reset?" }));
    expect(onCancel).toHaveBeenCalledOnce();
    expect(screen.queryByRole("alertdialog", { name: "Close without saving?" })).toBeNull();
  });

  it("does nothing at the end of a selection that began inside, or if only the content can close it", () => {
    const { onClose, dialog } = show();
    clickOutside(dialog, { from: screen.getByLabelText("Name") });
    expect(onClose).not.toHaveBeenCalled();
    cleanup();
    const fixed = show({ dismissible: false });
    clickOutside(fixed.dialog);
    expect(fixed.onClose).not.toHaveBeenCalled();
  });
});

/** Announcements wait until the region that holds them stays where it is. */
const settle = () => {
  act(() => {
    vi.advanceTimersByTime(200);
  });
};

it("Toasts announce themselves; only successes disappear", () => {
  vi.useFakeTimers();
  function Example() {
    const toast = useToast();
    return (
      <>
        <Button
          onClick={() => {
            toast("success", "Saved.");
          }}
        >
          Succeed
        </Button>
        <Button
          onClick={() => {
            toast("error", "Failed.");
          }}
        >
          Fail
        </Button>
      </>
    );
  }
  render(
    <ToastProvider>
      <Example />
    </ToastProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: "Succeed" }));
  fireEvent.click(screen.getByRole("button", { name: "Fail" }));
  settle();
  expect(screen.getByRole("status").textContent).toBe("Saved.");
  expect(screen.getByRole("alert").textContent).toBe("Failed.");
  act(() => {
    vi.advanceTimersByTime(10_000);
  });
  expect(screen.queryAllByText("Saved.")).toHaveLength(0);
  expect(screen.getAllByText("Failed.")).not.toHaveLength(0);
  vi.useRealTimers();
});

describe("Toasts", () => {
  it("can have something to do, and stay longer then", () => {
    vi.useFakeTimers();
    const undo = vi.fn();
    function Example() {
      const toast = useToast();
      return (
        <Button
          onClick={() => {
            toast("success", "Deleted.", { action: { label: "Undo", onSelect: undo } });
          }}
        >
          Delete
        </Button>
      );
    }
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    act(() => {
      vi.advanceTimersByTime(8_000);
    });
    fireEvent.click(screen.getByText("Undo"));
    expect(undo).toHaveBeenCalledOnce();
    expect(screen.queryByText("Undo")).toBeNull();
    vi.useRealTimers();
  });

  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  function Example() {
    const toast = useToast();
    const [open, setOpen] = useState(false);
    return (
      <>
        <Button
          onClick={() => {
            toast("error", "First.");
          }}
        >
          First
        </Button>
        <Button
          onClick={() => {
            toast("error", "Second.");
          }}
        >
          Second
        </Button>
        <Button
          onClick={() => {
            toast("success", "Saved.");
          }}
        >
          Save
        </Button>
        <Button
          onClick={() => {
            setOpen(true);
          }}
        >
          Open
        </Button>
        <Dialog
          open={open}
          onClose={() => {
            setOpen(false);
          }}
          title="Rename"
        >
          <Button
            onClick={() => {
              toast("error", "Not renamed.");
            }}
          >
            Rename
          </Button>
          <Button
            onClick={() => {
              setOpen(false);
              toast("success", "Renamed.");
            }}
          >
            Rename and close
          </Button>
        </Dialog>
      </>
    );
  }
  const press = (name: string) => {
    fireEvent.click(screen.getByRole("button", { name }));
  };

  it("show the same message only once, and let an error pass that the screen shows too", () => {
    function Failing() {
      const toast = useToast();
      return (
        <>
          <Button
            onClick={() => {
              toast("error", "Lost.");
            }}
          >
            Lose
          </Button>
          <Button
            onClick={() => {
              toast("error", "Not run.", { passes: true });
            }}
          >
            Run
          </Button>
        </>
      );
    }
    render(
      <ToastProvider>
        <Failing />
      </ToastProvider>,
    );
    press("Lose");
    press("Lose");
    press("Run");
    press("Run");
    expect(screen.getAllByRole("button", { name: "Dismiss" })).toHaveLength(2);
    act(() => {
      vi.advanceTimersByTime(10_000);
    });
    expect(screen.getAllByRole("button", { name: "Dismiss" })).toHaveLength(1);
    expect(screen.queryAllByText("Not run.")).toHaveLength(0);
  });

  it("announce only what is new", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("First");
    settle();
    expect(screen.getByRole("alert").textContent).toBe("First.");
    press("Second");
    settle();
    expect(screen.getByRole("alert").textContent).toBe("Second.");
    fireEvent.click(screen.getAllByRole("button", { name: "Dismiss" })[1] ?? document.body);
    settle();
    expect(screen.queryAllByText("Second.")).toHaveLength(0);
    expect(screen.getByRole("alert").textContent).toBe("");
    expect(screen.getByText("First.")).toBeDefined();
  });

  it("leave the focus where it is when another one arrives", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("First");
    const dismiss = screen.getByRole("button", { name: "Dismiss" });
    dismiss.focus();
    press("Second");
    expect(document.activeElement).toBe(dismiss);
  });

  it("appear inside an open dialog, and stay when it closes", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("Open");
    press("Rename");
    settle();
    const dialog = screen.getByRole("dialog", { name: "Rename" });
    // Everything outside a modal dialog is inert.
    expect(within(dialog).getByRole("button", { name: "Dismiss" })).toBeDefined();
    expect(within(dialog).getByRole("alert").textContent).toBe("Not renamed.");
    press("Close");
    expect(screen.getByText("Not renamed.").closest("dialog")).toBeNull();
    // It was announced once already.
    settle();
    expect(screen.getByRole("alert").textContent).toBe("");
  });

  it("are announced after the dialog that raised them has closed", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("Open");
    press("Rename and close");
    // Screen readers ignore what a region contains when it enters the page.
    const region = screen.getByRole("status");
    expect(region.closest("dialog")).toBeNull();
    expect(region.textContent).toBe("");
    settle();
    expect(screen.getByRole("status")).toBe(region);
    expect(region.textContent).toBe("Renamed.");
  });

  const after = (milliseconds: number) => {
    act(() => {
      vi.advanceTimersByTime(milliseconds);
    });
  };
  const toastOf = (text: string) =>
    screen.queryAllByText(text).find((element) => element.closest("[popover]") !== null)?.parentElement;

  it("do not stay longer because a dialog opens or closes", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("Save");
    after(4000);
    press("Open");
    after(1000);
    press("Close");
    after(900);
    expect(toastOf("Saved.")).toBeDefined();
    after(200);
    expect(toastOf("Saved.")).toBeUndefined();
  });

  it("wait while the pointer or the focus is on them, and then go on", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("Save");
    after(5000);
    const toast = toastOf("Saved.") ?? document.body;
    fireEvent.pointerEnter(toast);
    act(() => {
      within(toast).getByRole("button", { name: "Dismiss" }).focus();
    });
    after(60_000);
    // The focus is still there.
    fireEvent.pointerLeave(toast);
    after(60_000);
    expect(toastOf("Saved.")).toBeDefined();
    act(() => {
      within(toast).getByRole("button", { name: "Dismiss" }).blur();
    });
    after(900);
    expect(toastOf("Saved.")).toBeDefined();
    after(200);
    expect(toastOf("Saved.")).toBeUndefined();
  });

  it("are all announced when they arrive together, unless dismissed before", () => {
    render(
      <ToastProvider>
        <Example />
      </ToastProvider>,
    );
    press("First");
    press("Second");
    press("Save");
    press("First"); // Again, so it is the last one now.
    settle();
    expect([...screen.getByRole("alert").children].map((item) => item.textContent)).toEqual(["Second.", "First."]);
    press("Second");
    press("First");
    fireEvent.click(screen.getAllByRole("button", { name: "Dismiss" }).at(-1) ?? document.body);
    settle();
    expect([...screen.getByRole("alert").children].map((item) => item.textContent)).toEqual(["Second."]);
  });
});

it("Tooltip closes on Escape when it was opened by hovering", () => {
  vi.useFakeTimers();
  render(<Tooltip text="Runs again">{(props) => <Button {...props}>Refresh</Button>}</Tooltip>);
  const host = screen.getByRole("button", { name: "Refresh" }).parentElement ?? document.body;
  fireEvent.pointerOver(host, { pointerType: "mouse" });
  act(() => {
    vi.advanceTimersByTime(1000);
  });
  expect(screen.getByRole("tooltip")).toBeDefined();
  // The focus is elsewhere, so the key does not pass through the tooltip.
  fireEvent.keyDown(document.body, { key: "Escape" });
  expect(screen.queryByRole("tooltip")).toBeNull();
  vi.useRealTimers();
});

it("Tooltip keeps the Escape that closes it from everything around it", () => {
  vi.useFakeTimers();
  const onKeyDown = vi.fn();
  render(
    <div onKeyDown={onKeyDown}>
      <Tooltip text="Runs again">{(props) => <Button {...props}>Refresh</Button>}</Tooltip>
    </div>,
  );
  const button = screen.getByRole("button", { name: "Refresh" });
  fireEvent.pointerOver(button.parentElement ?? document.body, { pointerType: "mouse" });
  act(() => {
    vi.advanceTimersByTime(1000);
  });
  // A browser closes a dialog on Escape unless the default is prevented, which returns false.
  expect(fireEvent.keyDown(button, { key: "Escape" })).toBe(false);
  expect(onKeyDown).not.toHaveBeenCalled();
  expect(fireEvent.keyDown(button, { key: "Escape" })).toBe(true);
  expect(onKeyDown).toHaveBeenCalledOnce();
  vi.useRealTimers();
});

it("ErrorBoundary contains a failure, and tries again with other content", () => {
  vi.spyOn(console, "error").mockImplementation(() => undefined);
  function Value({ broken }: { broken: boolean }) {
    if (broken) {
      throw new Error("Bad value");
    }
    return "Fine";
  }
  const page = (broken: boolean) => (
    <>
      Page
      <ErrorBoundary title="The value cannot be shown" resetKey={broken}>
        <Value broken={broken} />
      </ErrorBoundary>
    </>
  );
  const { rerender, container } = render(page(true));
  expect(screen.getByRole("alert").textContent).toContain("The value cannot be shown");
  expect(container.textContent).toContain("Page");
  rerender(page(false));
  expect(screen.getByText(/Fine/)).toBeDefined();
});

describe("ListTable", () => {
  it("keeps its lines when its last page arrives, and when no more can be loaded", async () => {
    const lines = Array.from({ length: 150 }, (_, n) => `Line ${String(n)}`);
    const table = (count: number, onEnd?: () => void) => (
      <ListTable
        label="Lines"
        items={lines.slice(0, count)}
        keyOf={(line) => line}
        columns={[{ header: "Name", cell: (line) => <a href={`#${line}`}>{line}</a> }]}
        edge
        onEnd={onEnd}
      />
    );
    const { rerender } = render(table(100, () => undefined));
    // Before that, a first part is shown until the code for long lists is there.
    await vi.waitFor(() => {
      expect(screen.getByRole("table").querySelector("[data-index]")).not.toBeNull();
    });
    const link = screen.getByRole("link", { name: "Line 1" });
    act(() => {
      link.focus();
    });
    for (const count of [100, 150]) {
      rerender(table(count));
      expect(link.isConnected).toBe(true);
      expect(document.activeElement).toBe(link);
    }
    expect(screen.getByRole("table").getAttribute("aria-rowcount")).toBe("151");
  });
});

it("Dialog does not open the hint of the control that it gives the focus, and one that somebody opened takes Escape first", () => {
  vi.useFakeTimers();
  // As browsers do, which jsdom does not.
  const focusFirst = vi.spyOn(HTMLDialogElement.prototype, "showModal").mockImplementation(function (
    this: HTMLDialogElement,
  ) {
    this.setAttribute("open", "");
    this.querySelector("button")?.focus();
  });
  // oxlint-disable-next-line typescript/unbound-method -- It is called with an element.
  const original = Element.prototype.matches;
  const matches = vi.spyOn(Element.prototype, "matches").mockImplementation(function (this: Element, selector) {
    return selector === ":focus-visible" ? this === document.activeElement : original.call(this, selector);
  });
  render(
    <Dialog open title="Rows" onClose={() => undefined}>
      <Button>Export</Button>
    </Dialog>,
  );
  act(() => {
    vi.advanceTimersByTime(1000);
  });
  const close = screen.getByRole("button", { name: "Close" });
  expect(document.activeElement).toBe(close);
  expect(screen.queryByRole("tooltip")).toBeNull();
  // The browser closes the dialog on Escape, unless the default is prevented.
  expect(fireEvent.keyDown(close, { key: "Escape" })).toBe(true);
  // Whoever goes there with the keyboard reads it.
  screen.getByRole("button", { name: "Export" }).focus();
  close.focus();
  act(() => {
    vi.advanceTimersByTime(1000);
  });
  expect(fireEvent.keyDown(close, { key: "Escape" })).toBe(false);
  expect(fireEvent.keyDown(close, { key: "Escape" })).toBe(true);
  focusFirst.mockRestore();
  matches.mockRestore();
  vi.useRealTimers();
});
