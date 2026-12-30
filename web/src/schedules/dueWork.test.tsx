import { render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import type { Account, DueWorkState } from "../api/types";
import { routes } from "../routes";
import { clearDrafts } from "../session/drafts";
import { testQuestion } from "../test/api";
import { serve } from "../test/server";

const at = new Date().toISOString();

function open(path: string, role: Account["role"], due_work?: DueWorkState) {
  serve({
    "GET /api/account": () =>
      Response.json({
        id: "u1",
        name: "Ada",
        email: "ada@example.com",
        role,
        ...(due_work && { due_work: due_work.mode }),
      }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/schedules": () => Response.json({ schedules: [], ...(due_work && { due_work }) }),
    "GET /api/schedule-runs": () => Response.json({ runs: [], next_before: null }),
    "GET /api/questions/q1": () => Response.json(testQuestion({ access: "sql" })),
    "GET /api/questions/q1/schedule": () =>
      Response.json({
        schedule: null,
        owner: null,
        next_run_at: null,
        paused: null,
        last_run: null,
        result: null,
        refusal: null,
      }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
}

beforeEach(() => {
  clearDrafts();
});

describe("schedules that do not run by themselves", () => {
  it.each<[DueWorkState, RegExp, boolean]>([
    [{ mode: "route", called_at: null, waiting_since: at }, /Nothing has called the address for due work yet/, true],
    [{ mode: "route", called_at: at, waiting_since: null }, /The last call was today at/, false],
    [
      { mode: "off", called_at: null, waiting_since: null },
      /Nothing here runs, because PLOTGRES_DUE_WORK is off/,
      false,
    ],
  ])("tell administrators whether they run: %o", async (state, words, waits) => {
    open("/activity/schedules", "administrator", state);
    expect(await screen.findByText(words)).toBeDefined();
    expect(screen.queryByText(/Something has been due since today at/) !== null).toBe(waits);
  });

  it("say nothing where they run by themselves", async () => {
    open("/activity/schedules", "administrator");
    expect(await screen.findByText("Nothing is scheduled")).toBeDefined();
    expect(screen.queryByText(/due work/)).toBeNull();
  });
});
