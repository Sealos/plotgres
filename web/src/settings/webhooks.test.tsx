import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import { describeChange } from "../activity/audit";
import { routes } from "../routes";
import { serve } from "../test/server";
import { describeRecipient } from "./deliveries";
import type { WebhooksAnswer } from "./webhooks";

afterEach(cleanup);

const nothing: WebhooksAnswer = { teams: { source: "app", webhooks: [] }, webhook: { source: "app", webhooks: [] } };

function open(answer: WebhooksAnswer) {
  let current = answer;
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/slack": () => Response.json({ settings: null }),
    "GET /api/webhooks": () => Response.json(current),
    "GET /api/sign-in/settings": () => Response.json({ password: true, providers: [] }),
    "GET /api/deliveries": () => Response.json({ deliveries: [], next_before: null }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ["/settings"] })} />);
  return {
    server,
    now: (next: WebhooksAnswer) => {
      current = next;
    },
  };
}

const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const type = (label: string, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};

it("adds a webhook, and shows its signing secret once", async () => {
  const { server, now } = open(nothing);
  expect(await screen.findByText("There is no webhook.")).toBeDefined();
  press("Add a webhook");
  press("Add");
  expect(await screen.findByText("Enter the address.")).toBeDefined();
  server.routes["POST /api/webhooks"] = () =>
    Response.json(
      { error: { code: "invalid_address", message: "The address must start with https://." } },
      { status: 422 },
    );
  type("Name", "Stock");
  type("Address", "http://example.com/made-up");
  press("Add");
  expect(await screen.findByText("The address must start with https://.")).toBeDefined();
  expect(screen.getByLabelText("Address").getAttribute("aria-invalid")).toBe("true");

  now({ ...nothing, webhook: { source: "app", webhooks: [{ id: "w1", name: "Stock" }] } });
  server.routes["POST /api/webhooks"] = () =>
    Response.json({ id: "w1", name: "Stock", signing_secret: "whsec_made-up" }, { status: 201 });
  type("Address", " https://example.com/made-up ");
  press("Add");
  expect((await screen.findByLabelText<HTMLInputElement>("Signing secret of Stock")).value).toBe("whsec_made-up");
  expect(server.sent("POST /api/webhooks").at(-1)).toEqual({
    channel: "webhook",
    name: "Stock",
    address: "https://example.com/made-up",
  });
  press("Done");
  expect(await screen.findByRole("button", { name: "Change Stock" })).toBeDefined();
  expect(document.body.innerHTML).not.toContain("made-up");
});

it("tests, changes and removes an address of Teams", async () => {
  const { server, now } = open({ ...nothing, teams: { source: "app", webhooks: [{ id: "t1", name: "Sales" }] } });
  await screen.findByRole("button", { name: "Send a test to Sales" });
  server.routes["POST /api/webhooks/test"] = () =>
    Response.json(
      { error: { code: "webhook_failed", message: "The receiver answered with the HTTP status 404." } },
      { status: 422 },
    );
  press("Send a test to Sales");
  expect((await screen.findAllByText("The receiver answered with the HTTP status 404.")).length).toBeGreaterThan(0);
  server.routes["POST /api/webhooks/test"] = () => new Response(null, { status: 204 });
  press("Send a test to Sales");
  expect((await screen.findAllByText(/The workflow took a test message for Sales/)).length).toBeGreaterThan(0);
  expect(server.sent("POST /api/webhooks/test")).toEqual([
    { channel: "teams", name: "Sales" },
    { channel: "teams", name: "Sales" },
  ]);

  press("Change Sales");
  expect(screen.queryByLabelText("Create a new signing secret")).toBeNull();
  server.routes["PUT /api/webhooks/t1"] = () => Response.json({ id: "t1", name: "Sales", signing_secret: null });
  press("Save");
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  expect(server.sent("PUT /api/webhooks/t1")).toEqual([{ address: null, new_signing_secret: false }]);

  server.routes["DELETE /api/webhooks/t1"] = () => new Response(null, { status: 204 });
  press("Remove Sales");
  now(nothing);
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Remove" }));
  expect(await screen.findByText("No channel of Teams is connected.")).toBeDefined();
});

it("does not offer to change what the server sets", async () => {
  open({ ...nothing, teams: { source: "environment", webhooks: [{ id: null, name: "Sales" }] } });
  expect(await screen.findByText("PLOTGRES_TEAMS_WEBHOOKS")).toBeDefined();
  expect(screen.getByRole("button", { name: "Send a test to Sales" })).toBeDefined();
  expect(screen.queryByRole("button", { name: "Change Sales" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Add a channel of Teams" })).toBeNull();
});

it("names them in the list of messages and in the audit log", () => {
  expect([
    describeRecipient({ channel: "teams", recipient: "Sales" }),
    describeRecipient({ channel: "webhook", recipient: "Stock" }),
  ]).toEqual(["Sales in Teams", "the webhook Stock"]);
  expect(describeChange({ field: "webhook_channel", old: null, new: "teams" })).toBe("Channel: Microsoft Teams");
  expect(describeChange({ field: "webhook_address", old: null, new: null })).toBe("Address");
});
