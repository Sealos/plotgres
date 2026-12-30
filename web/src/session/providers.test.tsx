import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { routes } from "../routes";
import { sendUntil } from "../test/events";
import { type Handler, serve, signInRequired } from "../test/server";
import { goTo } from "./goTo";

vi.mock("./goTo", async (original) => ({ ...(await original<typeof import("./goTo")>()), goTo: vi.fn() }));

const google = { id: "google", name: "Google" };
const ada = { id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" };
const refused = (code: string, message: string) => () =>
  Response.json({ error: { code, message, request_id: "R1" } }, { status: 403 });

function open(path: string, more: Record<string, Handler>) {
  const server = serve({
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/account": signInRequired,
    "GET /api/sign-in": () => Response.json({ password: true, providers: [google] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [] }),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/account/sessions": () => Response.json({ sessions: [] }),
    ...more,
  });
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, router };
}

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  vi.mocked(goTo).mockClear();
});

it("offers the providers beside the password, and leads back to the page that was asked for", async () => {
  const { sent } = open("/questions?search=a%26b", {
    "POST /api/sign-in/google": () => Response.json({ url: "https://accounts.example/x" }),
  });
  const button = await screen.findByRole("button", { name: "Sign in with Google" });
  expect(screen.getByLabelText("Email")).toBeDefined();
  fireEvent.click(button);
  await waitFor(() => {
    expect(goTo).toHaveBeenCalledExactlyOnceWith("https://accounts.example/x");
  });
  expect(sent("POST /api/sign-in/google")).toEqual([{ return_to: "/questions?search=a%26b" }]);
  expect(sessionStorage.getItem("plotgres.provider")).toBe("/sign-in/google?return_to=%2Fquestions%3Fsearch%3Da%2526b");
});

it("starts nothing before a click, because another site can open the page of a provider", async () => {
  const { sent } = open("/sign-in/google?return_to=/questions", {
    "POST /api/sign-in/google": () => Response.json({ url: "https://accounts.example/x" }),
  });
  const button = await screen.findByRole<HTMLButtonElement>("button", { name: "Sign in with Google" });
  expect(sent("POST /api/sign-in/google")).toEqual([]);
  expect(goTo).not.toHaveBeenCalled();
  fireEvent.click(button);
  await waitFor(() => {
    expect(goTo).toHaveBeenCalledExactlyOnceWith("https://accounts.example/x");
  });
  expect(sent("POST /api/sign-in/google")).toEqual([{ return_to: "/questions" }]);
  // Back from the provider shows this page as it was left.
  await waitFor(() => {
    expect(button.disabled).toBe(false);
  });
});

it("says why a provider cannot be used, where the button is", async () => {
  open("/", { "POST /api/sign-in/google": refused("provider_failed", "The provider does not answer.") });
  fireEvent.click(await screen.findByRole("button", { name: "Sign in with Google" }));
  expect((await screen.findByText("The provider does not answer.")).role).toBe("alert");
});

it("says that a provider is not set up", async () => {
  open("/sign-in/other", {});
  expect(await screen.findByText(/This provider is not set up here/)).toBeDefined();
  expect(screen.queryByRole("button")).toBeNull();
});

it("shows only the providers if passwords are turned off", async () => {
  open("/", { "GET /api/sign-in": () => Response.json({ password: false, providers: [google] }) });
  await screen.findByRole("button", { name: "Sign in with Google" });
  expect(screen.queryByLabelText("Email")).toBeNull();
  expect(screen.queryByText("or")).toBeNull();
});

it("shows the form for a password if the ways to sign in cannot be loaded", async () => {
  const { routes: answers } = open("/", { "GET /api/sign-in": () => Response.json({}, { status: 500 }) });
  const email = await screen.findByLabelText<HTMLInputElement>("Email");
  fireEvent.input(email, { target: { value: "ada@example.com" } });
  answers["GET /api/sign-in"] = () => Response.json({ password: true, providers: [google] });
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  await screen.findByRole("button", { name: "Sign in with Google" });
  expect(screen.queryByText(/could not be loaded/)).toBeNull();
  expect(email.isConnected && email.value).toBe("ada@example.com");
});

it("sends the answer of a provider once, and goes on", async () => {
  let signedIn = false;
  const { sent, router } = open("/sign-in/google/callback?code=C&state=S&iss=I&scope=x", {
    "GET /api/account": () => (signedIn ? Response.json(ada) : signInRequired()),
    "POST /api/sign-in/google/complete": () => {
      signedIn = true;
      return Response.json({ return_to: "/dashboards" });
    },
  });
  expect(await screen.findByText("Start with a database")).toBeDefined();
  expect(sent("POST /api/sign-in/google/complete")).toEqual([{ code: "C", state: "S", iss: "I", error: "" }]);
  expect(router.state.location.pathname).toBe("/dashboards");
});

it("sends the form of a provider with SAML once, and keeps nothing of it", async () => {
  sessionStorage.setItem("plotgres.saml", JSON.stringify({ response: "PHg+", state: "S" }));
  const { sent } = open("/sign-in/saml/callback", {
    "POST /api/sign-in/saml/complete": refused("sign_in_not_confirmed", "The provider did not confirm who you are."),
  });
  expect(await screen.findByText("The provider did not confirm who you are.")).toBeDefined();
  expect(sent("POST /api/sign-in/saml/complete")).toEqual([{ response: "PHg+", state: "S" }]);
  expect(sessionStorage.getItem("plotgres.saml")).toBeNull();
});

it.each([undefined, "no JSON", "null", `{"response":1}`])(
  "lets the server refuse an answer of SAML that is not there: %s",
  async (stored) => {
    if (stored !== undefined) {
      sessionStorage.setItem("plotgres.saml", stored);
    }
    const { sent } = open("/sign-in/saml/callback?code=C&state=S", {
      "POST /api/sign-in/saml/complete": refused("sign_in_not_started", "This sign-in did not start in this browser."),
    });
    expect(await screen.findByText("This sign-in did not start in this browser.")).toBeDefined();
    expect(sent("POST /api/sign-in/saml/complete")).toEqual([{ response: "", state: "" }]);
  },
);

it("says why someone cannot sign in, in the words of Plotgres", async () => {
  open("/sign-in/google/callback?error=access_denied&state=S&error_description=Call+this+number", {
    "POST /api/sign-in/google/complete": refused("no_account", "No account is connected to you."),
  });
  expect(await screen.findByText("No account is connected to you.")).toBeDefined();
  expect(document.body.textContent).not.toContain("Call this number");
  expect(screen.getByRole("link", { name: "Try again" }).getAttribute("href")).toBe("/sign-in/google");
});

it("leads back to the account when connecting a provider failed, and not to a sign-in as someone new", async () => {
  sessionStorage.setItem("plotgres.provider", "/account");
  open("/sign-in/google/callback?error=access_denied&state=S", {
    "POST /api/sign-in/google/complete": refused("sign_in_cancelled", "You cancelled."),
  });
  expect((await screen.findByRole("link", { name: "Try again" })).getAttribute("href")).toBe("/account");
});

it("opens a provider in another tab when a session ended, to keep what is on the page", async () => {
  let signedIn = true;
  open("/account", { "GET /api/account": () => (signedIn ? Response.json(ada) : signInRequired()) });
  await screen.findByRole("heading", { name: "Your account" });
  signedIn = false;
  await sendUntil(
    () => new Event("focus"),
    () => screen.getByRole("dialog", { name: "Your session has ended" }),
  );
  expect((await screen.findByRole("link", { name: "Sign in with Google" })).getAttribute("target")).toBe("_blank");
});

const identity = {
  id: "i1",
  provider: "Google",
  issuer: "https://accounts.google.com",
  created_at: "2026-01-01T00:00:00Z",
  last_used_at: null,
};
const own = (hasPassword: boolean, identities: object[], canConnect = true) => ({
  "GET /api/account": () => Response.json(ada),
  "GET /api/account/identities": () =>
    Response.json({
      password: true,
      has_password: hasPassword,
      providers: [{ ...google, can_connect: canConnect }],
      identities,
    }),
});

it("connects a provider to an account after asking for the password", async () => {
  const { sent } = open("/account", {
    ...own(true, []),
    "POST /api/account/identities/google": () => Response.json({ url: "https://accounts.example/x" }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Connect Google" }));
  fireEvent.input(screen.getByLabelText("Your password in Plotgres"), { target: { value: "secret" } });
  fireEvent.click(screen.getByRole("button", { name: "Go to Google" }));
  await waitFor(() => {
    expect(goTo).toHaveBeenCalledWith("https://accounts.example/x");
  });
  expect(sent("POST /api/account/identities/google")).toEqual([{ password: "secret" }]);
  // Back from the provider shows this page as it was left.
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Go to Google" }).getAttribute("aria-busy")).toBeNull();
  });
});

it("goes by what the server says can be connected, and not by the name of a provider", async () => {
  open("/account", own(true, [identity, { ...identity, id: "i2", issuer: "https://other.example" }]));
  await screen.findByRole("table", { name: "Connected accounts" });
  expect(screen.getByRole("button", { name: "Connect Google" })).toBeDefined();
  expect(screen.getByRole("button", { name: "Disconnect Google (https://other.example)" })).toBeDefined();
});

it("offers nothing that is connected already", async () => {
  open("/account", own(true, [identity], false));
  await screen.findByRole("table", { name: "Connected accounts" });
  expect(screen.queryByRole("button", { name: "Connect Google" })).toBeNull();
});

it("says why the access from groups ended, and what to do", async () => {
  open(
    "/account",
    own(true, [
      { ...identity, groups_ended_by_password: true },
      { ...identity, id: "i2", provider: "Okta" },
    ]),
  );
  const reason = await screen.findByText(/^You no longer have the access that your groups at Google gave you,/);
  expect(reason.parentElement?.textContent).toBe(
    "You no longer have the access that your groups at Google gave you, because you signed in with your password. To get back what they still give, sign out and sign in through Google.",
  );
});

const cy = {
  id: "u2",
  name: "Cy",
  email: "cy@example.com",
  role: "editor",
  active: true,
  has_password: false,
  last_sign_in_at: null,
  has_identity: false,
  connected_providers: ["https://old.example"],
  connect_by_email: false,
  can_allow_email: true,
};

it("shows administrators what connects a user to a provider that is not set up any more, and lets the email connect again", async () => {
  let user = cy;
  const { sent } = open("/users/u2", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/sign-in": () => Response.json({ password: false, providers: [google] }),
    "GET /api/users": () => Response.json({ users: [user] }),
    "GET /api/users/u2/identities": () =>
      Response.json({ identities: [{ ...identity, provider: null, issuer: "https://old.example" }] }),
    "PATCH /api/users/u2": () => {
      user = { ...cy, connect_by_email: true, can_allow_email: false };
      return Response.json(user);
    },
  });
  expect(await screen.findByRole("button", { name: "Disconnect https://old.example" })).toBeDefined();
  // Their sessions go on, although they cannot sign in again.
  expect(screen.getByRole("button", { name: "End all sessions" })).toBeDefined();
  fireEvent.click(await screen.findByRole("button", { name: "Allow connecting by email" }));
  fireEvent.click(screen.getByRole("button", { name: "Allow" }));
  await waitFor(() => {
    expect(sent("PATCH /api/users/u2")).toEqual([{ allow_email: "cy@example.com" }]);
  });
  await waitFor(() => {
    expect(screen.queryByRole("button", { name: "Allow connecting by email" })).toBeNull();
  });
});

it("disconnects the providers with a reset of the password, unless told otherwise", async () => {
  const { sent } = open("/users/u2", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/users": () =>
      Response.json({
        users: [
          { ...cy, has_password: true, has_identity: true, connected_providers: ["Google"], can_allow_email: false },
        ],
      }),
    "GET /api/users/u2/identities": () => Response.json({ identities: [identity] }),
    "POST /api/users/u2/password-link": () =>
      Response.json({ token: "T", expires_at: "2026-02-01T10:00:00Z" }, { status: 201 }),
  });
  for (const disconnect of [true, false]) {
    fireEvent.click(await screen.findByRole("button", { name: "Reset password" }));
    const dialog = within(screen.getByRole("alertdialog"));
    expect(dialog.getByText(/They can also sign in through Google/)).toBeDefined();
    const box = dialog.getByLabelText<HTMLInputElement>("Also disconnect them");
    expect(box.checked).toBe(true);
    if (!disconnect) {
      fireEvent.click(box);
    }
    fireEvent.click(dialog.getByRole("button", { name: "Reset password" }));
    fireEvent.click(await screen.findByRole("button", { name: "Done" }));
  }
  expect(sent("POST /api/users/u2/password-link")).toEqual([
    { has_password: true, disconnect_providers: true },
    { has_password: true, disconnect_providers: false },
  ]);
});

it("names what still opens an account after its password was changed", async () => {
  open("/account", {
    ...own(true, [identity], false),
    "PUT /api/account/password": () => new Response(null, { status: 204 }),
  });
  await screen.findByRole("table", { name: "Connected accounts" });
  expect(screen.queryByText(/can still be opened through/)).toBeNull();
  fireEvent.input(screen.getByLabelText("Current password"), { target: { value: "the old password" } });
  fireEvent.input(screen.getByLabelText("New password"), { target: { value: "a better password" } });
  fireEvent.click(screen.getByRole("button", { name: "Change password" }));
  expect((await screen.findByText(/can still be opened through/)).textContent).toContain("Google");
  const link = screen.getByRole("link", { name: "Disconnect what you do not know" });
  expect(document.querySelector(link.getAttribute("href") ?? "")?.textContent).toContain("Other ways to sign in");
});

it("does not say that someone can sign in when they cannot", async () => {
  open("/users/u2", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/users": () =>
      Response.json({ users: [{ ...cy, active: false, connected_providers: [], can_allow_email: false }] }),
    "PATCH /api/users/u2": () => Response.json({ ...cy, connected_providers: [] }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Activate" }));
  expect(await screen.findByText("Cy was activated, but cannot sign in yet.")).toBeDefined();
});

it("does not let someone without a password lock themselves out", async () => {
  open("/account", own(false, [identity]));
  await screen.findByRole("table", { name: "Connected accounts" });
  expect(screen.queryByRole("button", { name: /connect/i })).toBeNull();
  expect(screen.queryByLabelText("Current password")).toBeNull();
});

it("shows administrators the settings of the server, without secrets, and with those of email", async () => {
  const { router } = open("/users/sign-in", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/email": () => Response.json({ settings: email }),
    "GET /api/deliveries": () => Response.json({ deliveries: [], next_before: null }),
    "GET /api/sign-in/settings": () =>
      Response.json({
        password: false,
        providers: [
          {
            ...google,
            redirect_url: "https://plotgres.example/sign-in/google/callback",
            settings: [
              { variable: "PLOTGRES_GOOGLE_CLIENT_ID", value: "abc" },
              { variable: "PLOTGRES_GOOGLE_CLIENT_SECRET", value: null },
            ],
          },
        ],
      }),
  });
  expect((await screen.findByRole("row", { name: /PLOTGRES_GOOGLE_CLIENT_SECRET/ })).textContent).toBe(
    "Client secretPLOTGRES_GOOGLE_CLIENT_SECRETSet",
  );
  expect(screen.getByRole("row", { name: /PLOTGRES_GOOGLE_CLIENT_ID/ }).textContent).toContain("abc");
  expect(screen.getByText("https://plotgres.example/sign-in/google/callback")).toBeDefined();
  expect(screen.queryByRole("textbox")).toBeNull();
  // The address from before leads to all settings.
  expect(router.state.location.pathname).toBe("/settings");
  expect(await screen.findByText(/smtp.example.com, port 587/)).toBeDefined();
});

it("says in the settings why nobody can sign in with a provider", async () => {
  const provider = {
    redirect_url: "https://plotgres.example/x",
    entity_id: "urn:example:plotgres",
    metadata_url: "https://plotgres.example/y",
    settings: [],
  };
  open("/settings", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/sign-in/settings": () =>
      Response.json({
        password: true,
        providers: [
          { ...provider, id: "saml", name: "Example", problem: "Its metadata was valid only until yesterday." },
        ],
      }),
  });
  expect((await screen.findByText("Its metadata was valid only until yesterday.")).role).toBe("alert");
});

it("shows what a provider with SAML has to know", async () => {
  open("/settings", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/sign-in/settings": () =>
      Response.json({
        password: true,
        providers: [
          {
            id: "saml",
            name: "Example",
            redirect_url: "https://plotgres.example/api/sign-in/saml/acs",
            entity_id: "urn:example:plotgres",
            metadata_url: "https://plotgres.example/api/sign-in/saml/metadata",
            settings: [{ variable: "PLOTGRES_SAML_NAME", value: "Example" }],
          },
        ],
      }),
  });
  expect(await screen.findByText("urn:example:plotgres")).toBeDefined();
  expect(screen.getByText("https://plotgres.example/api/sign-in/saml/acs")).toBeDefined();
  expect(screen.getByText("https://plotgres.example/api/sign-in/saml/metadata")).toBeDefined();
});

const email = {
  host: "smtp.example.com",
  port: 587,
  tls: "starttls",
  username: "",
  from: "p@example.com",
  allowed_domains: [],
};

it("tells someone new by email how to sign in while passwords are off", async () => {
  const { sent } = open("/users", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/sign-in": () => Response.json({ password: false, providers: [google] }),
    "GET /api/email": () => Response.json({ settings: email }),
    "GET /api/users": () => Response.json({ users: [] }),
    "POST /api/users": () => Response.json(cy, { status: 201 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Add user" }));
  const dialog = within(screen.getByRole("dialog"));
  expect((await dialog.findByLabelText<HTMLInputElement>("Tell them by email")).checked).toBe(true);
  expect(dialog.queryByText(/link/)).toBeNull();
  fireEvent.input(dialog.getByLabelText("Name"), { target: { value: "Cy" } });
  fireEvent.input(dialog.getByLabelText("Email"), { target: { value: "cy@example.com" } });
  fireEvent.click(dialog.getByRole("button", { name: "Add user" }));
  expect(
    (await screen.findAllByText("Cy was added. An email that says how to sign in is on its way to cy@example.com."))
      .length,
  ).toBeGreaterThan(0);
  expect(sent("POST /api/users")).toEqual([{ name: "Cy", email: "cy@example.com", role: "viewer", send_email: true }]);
});

it("sends an invitation again while passwords are off, to someone who never signed in", async () => {
  const answers = (user: object) => ({
    "GET /api/account": () => Response.json(ada),
    "GET /api/sign-in": () => Response.json({ password: false, providers: [google] }),
    "GET /api/email": () => Response.json({ settings: email }),
    "GET /api/deliveries?user_id=u2": () => Response.json({ deliveries: [], next_before: null }),
    "GET /api/users/u2/identities": () => Response.json({ identities: [identity] }),
    "GET /api/users": () => Response.json({ users: [user] }),
    "POST /api/users/u2/invitation": () => new Response(null, { status: 204 }),
  });
  const invited = { ...cy, connected_providers: [], connect_by_email: true, can_allow_email: false };
  const { sent } = open("/users/u2", answers(invited));
  fireEvent.click(await screen.findByRole("button", { name: "Send an invitation" }));
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Send invitation" }));
  await screen.findAllByText("An email that says how to sign in is on its way to Cy.");
  expect(sent("POST /api/users/u2/invitation")).toHaveLength(1);

  cleanup();
  open("/users/u2", answers({ ...invited, last_sign_in_at: "2026-01-01T00:00:00Z" }));
  // The notice about passwords appears together with the button.
  await screen.findByText(/This user is not connected to a provider yet/);
  expect(screen.queryByRole("button", { name: "Send an invitation" })).toBeNull();
});

it("asks in one place whether to disconnect the providers and to send the link", async () => {
  const { sent } = open("/users/u2", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/email": () => Response.json({ settings: email }),
    "GET /api/users": () =>
      Response.json({
        users: [
          { ...cy, has_password: true, has_identity: true, connected_providers: ["Google"], can_allow_email: false },
        ],
      }),
    "GET /api/users/u2/identities": () => Response.json({ identities: [identity] }),
    "POST /api/users/u2/password-link": () => new Response(null, { status: 204 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Reset password" }));
  const dialog = within(screen.getByRole("alertdialog"));
  expect((await dialog.findByLabelText<HTMLInputElement>("Send the link by email")).checked).toBe(true);
  fireEvent.click(dialog.getByLabelText("Also disconnect them"));
  fireEvent.click(dialog.getByRole("button", { name: "Reset password" }));
  await screen.findAllByText("A link to choose a password is on its way to Cy.");
  expect(sent("POST /api/users/u2/password-link")).toEqual([
    { has_password: true, disconnect_providers: false, send_email: true },
  ]);
});
