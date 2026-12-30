import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import { describeChange } from "../activity/audit";
import { routes } from "../routes";
import type { SqlHelpAnswer } from "../sqlhelp/types";
import { serve } from "../test/server";

afterEach(cleanup);

const off: SqlHelpAnswer = {
  settings: null,
  limits: { per_user: 30, total: 1000, kilobytes: 40, seconds: 120 },
  connections: [],
  usage: { days: 30, requests: 0, people: 0, input_tokens: 0, output_tokens: 0 },
};
const on: SqlHelpAnswer = {
  ...off,
  settings: {
    source: "app",
    provider: "chat_completions",
    address: "https://models.example.com/v1",
    host: "models.example.com",
    model: "made-up",
    has_key: true,
  },
  connections: ["Shop"],
  usage: { days: 7, requests: 1200, people: 1, input_tokens: 5000, output_tokens: 70 },
};

async function open(answer: SqlHelpAnswer) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/sql-help": () => Response.json(answer),
    "GET /api/deliveries": () => Response.json({ deliveries: [], next_before: null }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ["/settings"] })} />);
  return { server, section: within(await screen.findByRole("region", { name: "AI SQL assistant" })) };
}

it("is off until an administrator sets up a model", async () => {
  const { server, section } = await open(off);
  expect(section.getByText("It is off. No model is set up, and nothing is sent.")).toBeDefined();
  fireEvent.input(section.getByLabelText("Model"), { target: { value: "made-up" } });
  server.routes["PUT /api/sql-help"] = () =>
    Response.json({ error: { code: "invalid_key", message: "The key is required for Anthropic." } }, { status: 422 });
  fireEvent.click(section.getByRole("button", { name: "Turn on" }));
  expect(await section.findByText("The key is required for Anthropic.")).toBeDefined();
  expect(section.getByLabelText("Key").getAttribute("aria-invalid")).toBe("true");

  fireEvent.change(section.getByLabelText("Provider"), { target: { value: "chat_completions" } });
  fireEvent.input(section.getByLabelText("Address"), { target: { value: "https://models.example.com/v1" } });
  fireEvent.input(section.getByLabelText("Model"), { target: { value: "made-up" } });
  fireEvent.input(section.getByLabelText("Key (optional)"), { target: { value: " hunter2 " } });
  server.routes["PUT /api/sql-help"] = () => Response.json(on);
  fireEvent.click(section.getByRole("button", { name: "Turn on" }));
  expect(await section.findByText("Shop")).toBeDefined();
  expect(
    section.getByText("1,200 requests of 1 person, with 5,000 tokens sent and 70 answered, as the model counts them"),
  ).toBeDefined();
  expect(server.sent("PUT /api/sql-help")).toEqual([
    { provider: "anthropic", address: "", model: "made-up", key: null },
    { provider: "chat_completions", address: "https://models.example.com/v1", model: "made-up", key: "hunter2" },
  ]);
  expect(section.getByLabelText<HTMLInputElement>("Key (optional)").value).toBe("");

  expect(section.getByText("Last 7 days")).toBeDefined();
  fireEvent.click(section.getByLabelText("The server wants no key"));
  fireEvent.click(section.getByRole("button", { name: "Save" }));
  await waitFor(() => {
    expect(server.sent("PUT /api/sql-help")[2]).toMatchObject({ key: "" });
  });
  await waitFor(() => {
    expect(section.getByLabelText<HTMLInputElement>("The server wants no key").checked).toBe(false);
  });

  server.routes["DELETE /api/sql-help"] = () => new Response(null, { status: 204 });
  fireEvent.click(section.getByRole("button", { name: "Turn off" }));
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Turn off" }));
  expect(await section.findByText("It is off. No model is set up, and nothing is sent.")).toBeDefined();
});

it("does not offer to change what the server sets", async () => {
  const { section } = await open({ ...on, settings: on.settings && { ...on.settings, source: "environment" } });
  expect(section.getByText("PLOTGRES_SQL_HELP_URL")).toBeDefined();
  expect(section.getByRole("button", { name: "Test connection" })).toBeDefined();
  expect(section.queryByLabelText("Model")).toBeNull();
  expect(describeChange({ field: "sql_help_address", old: null, new: "https://models.example.com" })).toBe(
    "Address: https://models.example.com",
  );
  expect(describeChange({ field: "allow_sql_help", old: "false", new: "true" })).toBe(
    "AI SQL assistant may send its schema: from no to yes",
  );
});
