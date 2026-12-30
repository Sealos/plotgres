import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import { describeChange } from "../activity/audit";
import type { SlackSettings } from "../api/types";
import { routes } from "../routes";
import { type Handler, serve } from "../test/server";
import { describeRecipient } from "./deliveries";

afterEach(cleanup);

const connected: SlackSettings = {
  source: "app",
  method: "bot_token",
  default_channel: "#alerts",
  channels: ["#alerts", "#sales"],
};

function open(settings: SlackSettings | null, routesOfServer: Record<string, Handler> = {}) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/slack": () => Response.json({ settings }),
    "GET /api/sign-in/settings": () => Response.json({ password: true, providers: [] }),
    "GET /api/deliveries": () => Response.json({ deliveries: [], next_before: null }),
    ...routesOfServer,
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ["/settings"] })} />);
  return server;
}

const refusal = (code: string, message: string) => () => Response.json({ error: { code, message } }, { status: 422 });
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const type = (label: string, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};

it("connects with a webhook, or with a token and channels", async () => {
  const server = open(null, {
    "PUT /api/slack": refusal("invalid_secret", "The address must be one of an incoming webhook."),
  });
  expect(await screen.findByText("Slack is not connected.")).toBeDefined();
  expect(screen.queryByRole("button", { name: "Send a test to Slack" })).toBeNull();
  type("Webhook address", "https://example.com");
  press("Connect Slack");
  expect(await screen.findByText("The address must be one of an incoming webhook.")).toBeDefined();
  expect(screen.getByLabelText("Webhook address").getAttribute("aria-invalid")).toBe("true");

  fireEvent.change(screen.getByLabelText("Connect with"), { target: { value: "bot_token" } });
  server.routes["PUT /api/slack"] = () => Response.json({ settings: connected });
  type("Bot token", " xoxb-made-up ");
  type("Default channel", "#alerts");
  type("Other channels that may be used (optional)", "#sales, ,");
  press("Connect Slack");
  expect(await screen.findByText("#alerts, #sales")).toBeDefined();
  expect(server.sent("PUT /api/slack")).toEqual([
    { method: "webhook", secret: "https://example.com", default_channel: "", channels: [] },
    { method: "bot_token", secret: "xoxb-made-up", default_channel: "#alerts", channels: ["#sales"] },
  ]);
  expect(screen.getByLabelText<HTMLInputElement>("Bot token").value).toBe("");
});

it("keeps the stored token, sends a test and disconnects", async () => {
  const server = open(connected, {
    "PUT /api/slack": () => Response.json({ settings: { ...connected, channels: ["#alerts"] } }),
    "POST /api/slack/test": refusal("slack_failed", "The channel is archived (is_archived)."),
    "DELETE /api/slack": () => new Response(null, { status: 204 }),
  });
  expect(await screen.findByText("#alerts, #sales")).toBeDefined();
  fireEvent.change(screen.getByLabelText("Channel for the test"), { target: { value: "#sales" } });
  press("Send a test to Slack");
  expect(await screen.findByText("The channel is archived (is_archived).")).toBeDefined();
  server.routes["POST /api/slack/test"] = () => new Response(null, { status: 204 });
  press("Send a test to Slack");
  expect((await screen.findAllByText(/Slack accepted a test message to #sales/)).length).toBeGreaterThan(0);
  expect(server.sent("POST /api/slack/test")).toEqual([{ channel: "#sales" }, { channel: "#sales" }]);

  type("Other channels that may be used (optional)", "");
  press("Save");
  expect(await screen.findByText("#alerts", { selector: "dd" })).toBeDefined();
  expect(server.sent("PUT /api/slack")).toEqual([
    { method: "bot_token", secret: null, default_channel: "#alerts", channels: [] },
  ]);
  // Only the token is new, so the settings are the same. It must not stay in the field.
  type("Bot token", "xoxb-another");
  press("Save");
  await waitFor(() => {
    expect(screen.getByLabelText<HTMLInputElement>("Bot token").value).toBe("");
  });
  expect(server.sent("PUT /api/slack")).toHaveLength(2);
  press("Disconnect");
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Disconnect" }));
  expect(await screen.findByText("Slack is not connected.")).toBeDefined();
});

it("does not offer to change what the server sets", async () => {
  open({ source: "environment", method: "webhook", default_channel: "", channels: [] });
  expect(await screen.findByText("PLOTGRES_SLACK_WEBHOOK_URL")).toBeDefined();
  expect(screen.getByRole("button", { name: "Send a test to Slack" })).toBeDefined();
  expect(screen.queryByRole("button", { name: "Disconnect" })).toBeNull();
  expect(screen.queryByLabelText("Webhook address")).toBeNull();
});

it("names channels in the list of messages and in the audit log", () => {
  const to = (channel: string, recipient: string) => describeRecipient({ channel, recipient });
  expect([to("email", "bo@example.com"), to("slack", "#alerts"), to("slack", "webhook")]).toEqual([
    "bo@example.com",
    "#alerts in Slack",
    "the channel of the webhook in Slack",
  ]);
  expect(describeChange({ field: "slack_channels", old: "#a", new: "#a, #b" })).toBe(
    "Channels that may be used: from #a to #a, #b",
  );
  expect(describeChange({ field: "slack_method", old: null, new: "webhook" })).toBe("Connected with: a webhook");
});
