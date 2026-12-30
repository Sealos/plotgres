import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { DeleteDialog } from "./DeleteDialog";

const session = testSession();
const refused = () => Response.json({ error: { code: "in_use", message: "It is in use." } }, { status: 409 });

/** Starts to delete "First", cancels, and opens the dialog for "Second" before the answer. */
function cancelFirst() {
  let answer: (response: Response) => void = () => undefined;
  serve({
    "DELETE /first": () =>
      new Promise((resolve) => {
        answer = resolve;
      }),
  });
  const onClose = vi.fn();
  const onDeleted = vi.fn();
  const page = (name?: string) => (
    <ToastProvider>
      <SessionContext value={session}>
        <DeleteDialog
          kind="question"
          item={name === undefined ? undefined : { path: `/${name.toLowerCase()}`, name }}
          onClose={onClose}
          onDeleted={onDeleted}
        >
          Gone for good.
        </DeleteDialog>
      </SessionContext>
    </ToastProvider>
  );
  const { rerender } = render(page("First"));
  fireEvent.click(screen.getByRole("button", { name: "Delete question" }));
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(onClose).toHaveBeenCalledOnce();
  rerender(page());
  rerender(page("Second"));
  const button = screen.getByRole("button", { name: "Delete question" });
  expect(button.getAttribute("aria-busy")).toBeNull();
  return {
    onClose,
    onDeleted,
    answer: async (response: Response) => {
      await act(async () => {
        answer(response);
        await new Promise((resolve) => setTimeout(resolve));
      });
    },
  };
}

it("does not show why a cancelled deletion failed in the next dialog", async () => {
  const { answer, onDeleted } = cancelFirst();
  await answer(refused());
  expect(screen.getByRole("alertdialog", { name: "Delete Second?" })).toBeDefined();
  expect(screen.queryByText("It is in use.")).toBeNull();
  expect(onDeleted).not.toHaveBeenCalled();
});

it("tells that something was deleted although it was cancelled, and leaves the next dialog open", async () => {
  const { answer, onClose, onDeleted } = cancelFirst();
  await answer(new Response(null, { status: 204 }));
  await waitFor(() => {
    expect(onDeleted).toHaveBeenCalledOnce();
  });
  expect(screen.getAllByText("First was deleted.").length).toBeGreaterThan(0);
  expect(onClose).toHaveBeenCalledOnce();
});
