import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import {
  type ConnectionTest,
  type ConnectionValues,
  describeWarning,
  newConnection,
  toConnectionInput,
  type WarningCode,
  withoutTunnel,
} from "../connections/connection";
import { ToastProvider } from "../ui";
import { ConnectionForm } from "../connections/ConnectionForm";
import { SetupScreen } from "./SetupScreen";
import { passwordOnly, SignInScreen } from "./SignInScreen";

const type = (label: string | RegExp, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};

it("sign-in keeps spaces in the password but not around the email", () => {
  const onSubmit = vi.fn();
  render(<SignInScreen methods={passwordOnly} onSubmit={onSubmit} />);
  type("Email", " ada@example.com ");
  type("Password", " secret ");
  press("Sign in");
  expect(onSubmit).toHaveBeenCalledWith({ email: "ada@example.com", password: " secret " });
});

it("setup refuses a short password before asking the server", () => {
  const onSubmit = vi.fn();
  render(<SetupScreen onSubmit={onSubmit} />);
  type("Setup token", "token");
  type("Your name", "Ada");
  type("Email", "ada@example.com");
  type("Password", "short");
  press("Create administrator");
  expect(screen.getByText("Use at least 12 characters.")).toBeDefined();
  type("Password", "four unrelated words");
  press("Create administrator");
  expect(onSubmit).toHaveBeenCalledOnce();
});

it("setup promises nothing about other users, whom no screen can add yet", () => {
  render(<SetupScreen onSubmit={vi.fn()} />);
  expect(screen.queryByText(/other users/)).toBeNull();
});

describe("connection form", () => {
  it("promises only what exists", () => {
    render(
      <ConnectionForm
        initial={newConnection}
        onTest={vi.fn()}
        onSave={vi.fn()}
        onCancel={vi.fn()}
        onPrepareIdentity={vi.fn()}
      />,
    );
    expect(screen.getByRole("option", { name: /^Explore/ }).textContent).toBe("Explore: also browse tables");
    expect(document.body.textContent).not.toMatch(/share|build/i);
  });

  const stored: ConnectionValues = {
    name: "Shop",
    host: "db.internal",
    port: 5432,
    database: "shop",
    username: "reader",
    password: "",
    tlsMode: "verify-full",
    caCertificate: "",
    clientCertificate: "",
    clientKey: null,
    ...withoutTunnel,
    defaultAccess: "view",
    maxConnections: 5,
    statementTimeoutSeconds: 60,
    rowLimit: 10_000,
    byteLimitMegabytes: 50,
    timeZone: "UTC",
    firstWeekday: "monday",
    exposeUserIdentity: false,
    identityKey: "",
    identityKeyId: "",
    forbidStoredResults: false,
    forbidPublicLinks: false,
    forbidValueSuggestions: false,
    allowSqlHelp: false,
    allowServerPrograms: false,
  };

  function setUp(
    props: { editing?: "with-password" | "without-password"; test?: ConnectionTest; initial?: ConnectionValues } = {},
  ) {
    const onTest = vi.fn();
    const onSave = vi.fn();
    const onPrepareIdentity = vi.fn(() =>
      Promise.resolve({ identity_key: "new key", identity_key_id: "new", sql: "CREATE SCHEMA plotgres_identity;" }),
    );
    render(
      <ToastProvider>
        <ConnectionForm
          initial={stored}
          onTest={onTest}
          onSave={onSave}
          onCancel={vi.fn()}
          onPrepareIdentity={onPrepareIdentity}
          {...props}
        />
      </ToastProvider>,
    );
    return { onTest, onSave, onPrepareIdentity };
  }

  it("tests and saves the same typed values", () => {
    const { onTest, onSave } = setUp();
    type("Port", "6432");
    press("Test connection");
    press("Save connection");
    expect(onTest).toHaveBeenCalledWith({ ...stored, port: 6432 });
    expect(onSave).toHaveBeenCalledWith({ ...stored, port: 6432 });
  });

  it.each([
    ["Port", "70000", "Enter a whole number from 1 to 65,535."],
    ["Host", "db:5432", "Enter only the host, without a port, user or postgres:// in front."],
    [
      "Host",
      "postgres://db/shop",
      "This looks like a connection URL, which can contain a password. Paste it here to fill in all fields.",
    ],
  ])("explains a wrong %s", (label, value, message) => {
    const { onSave } = setUp();
    type(label, value);
    press("Save connection");
    expect(screen.getByText(message)).toBeDefined();
    expect(onSave).not.toHaveBeenCalled();
  });

  it.each(["Address (optional)", "Host"])(
    "takes a whole address in %s, and shows its password nowhere else",
    (label) => {
      const { onSave } = setUp({ initial: newConnection });
      const paste = (text: string) =>
        fireEvent.paste(screen.getByLabelText(label), { clipboardData: { getData: () => text } });
      type(/^Password/, "for another server");
      paste("postgres://reader:s3cret@db.example.com:6432/shop?sslmode=require");
      expect(screen.getByText("The fields below are filled in.")).toBeDefined();
      const shown = [...document.querySelectorAll("input")].filter(({ value }) => value.includes("s3cret"));
      expect(shown.map(({ name, type }) => [name, type])).toEqual([["password", "password"]]);
      expect(document.body.textContent).not.toContain("s3cret");
      press("Save connection");
      expect(onSave).toHaveBeenCalledWith({
        ...newConnection,
        name: "shop",
        host: "db.example.com",
        port: 6432,
        database: "shop",
        username: "reader",
        password: "s3cret",
        tlsMode: "require",
      });

      type("Host", "postgres://typed:s3cret@db.example.com/shop");
      fireEvent.blur(screen.getByLabelText("Host"));
      expect(screen.getByLabelText<HTMLInputElement>("User").value).toBe("typed");
      expect(screen.getByLabelText<HTMLInputElement>("Host").value).toBe("db.example.com");

      // The password goes with the server.
      paste("postgres://reader@other.example.com/shop");
      expect(screen.getByLabelText<HTMLInputElement>(/^Password/).value).toBe("");
      paste("postgres://reader:hun/ter@other.example.com/shop");
      expect(screen.getByText(/must be written with a percent sign/)).toBeDefined();
      expect(document.body.innerHTML).not.toContain("hun");
    },
  );

  it("never keeps an address of another kind in a field that everybody reads", () => {
    const { onSave } = setUp({ initial: newConnection });
    const name = screen.getByLabelText<HTMLInputElement>("Name");
    fireEvent.paste(name, { clipboardData: { getData: () => "mysql://reader:s3cret@db/shop" } });
    expect(name.value).toBe("");
    expect(screen.getByText(/This is no address of a PostgreSQL database/)).toBeDefined();
    // Without a scheme, it is still read, and everything gets to its own field.
    for (const label of ["Name", "Database"]) {
      type(label, "app:s3cret@db.internal:5432/shop");
      fireEvent.blur(screen.getByLabelText(label));
      expect(screen.getByLabelText<HTMLInputElement>("Host").value).toBe("db.internal");
      expect(
        [...document.querySelectorAll("input")]
          .filter(({ value }) => value.includes("s3cret"))
          .map((field) => field.name),
      ).toEqual(["password"]);
      type(/^Password/, "");
    }
    type("Name", "Shop: EU @ night");
    fireEvent.blur(name);
    expect(name.value).toBe("Shop: EU @ night");
    type("Name", "host=db password=s3cret");
    press("Save connection");
    expect(onSave).not.toHaveBeenCalled();
    fireEvent.blur(name);
    expect(document.body.innerHTML).not.toContain("s3cret");
  });

  it("opens what is folded away if it is set or wrong", () => {
    setUp();
    const isOpen = (label: string | RegExp) => screen.getByLabelText(label).closest("details")?.open;
    expect([isOpen("Do not store results"), isOpen("Max rows per result")]).toEqual([false, false]);
    type("Max rows per result", "0");
    press("Save connection");
    expect(isOpen("Max rows per result")).toBe(true);
    cleanup();
    setUp({ initial: { ...stored, forbidPublicLinks: true } });
    expect([isOpen("Do not store results"), isOpen("Max rows per result")]).toEqual([true, false]);
  });

  it("keeps the certificate while another TLS mode is tried, but sends it only if it is used", () => {
    const { onSave } = setUp();
    type(/^CA certificate/, "PEM");
    const mode = screen.getByLabelText("TLS mode");
    fireEvent.change(mode, { target: { value: "require" } });
    press("Save connection");
    fireEvent.change(mode, { target: { value: "verify-ca" } });
    press("Save connection");
    expect(onSave.mock.calls).toMatchObject([[{ caCertificate: "" }], [{ caCertificate: "PEM" }]]);
  });

  it("needs the SQL before the database can check who asks", async () => {
    const { onSave, onPrepareIdentity } = setUp();
    fireEvent.click(screen.getByLabelText("Tell the database who runs a query"));
    fireEvent.click(screen.getByLabelText("Let the database check it"));
    press("Save connection");
    expect(screen.getByText(/Write the SQL first/)).toBeDefined();
    expect(onSave).not.toHaveBeenCalled();
    press("Write the SQL");
    expect(await screen.findByDisplayValue("CREATE SCHEMA plotgres_identity;")).toBeDefined();
    expect(onPrepareIdentity).toHaveBeenCalledWith([]);
    press("Write the SQL with a new key");
    await vi.waitFor(() => {
      expect(onPrepareIdentity).toHaveBeenLastCalledWith(["new"]);
    });
    await screen.findByRole("button", { name: "Write the SQL with a new key" });
    press("Save connection");
    expect(onSave).toHaveBeenCalledWith({ ...stored, exposeUserIdentity: true, identityKey: "new key" });
  });

  it("keeps the stored key unless the check is turned off", () => {
    const { onSave } = setUp({
      editing: "without-password",
      initial: { ...stored, exposeUserIdentity: true, identityKey: null },
    });
    press("Save connection");
    fireEvent.click(screen.getByLabelText("Let the database check it"));
    press("Save connection");
    fireEvent.click(screen.getByLabelText("Let the database check it"));
    fireEvent.click(screen.getByLabelText("Tell the database who runs a query"));
    press("Save connection");
    expect(onSave.mock.calls).toMatchObject([[{ identityKey: null }], [{ identityKey: "" }], [{ identityKey: "" }]]);
  });

  it("tells the server that it counts on the key", () => {
    const signed = { ...stored, exposeUserIdentity: true, identityKey: null, identityKeyId: "0123456789abcdef" };
    expect(toConnectionInput(signed, signed)).toMatchObject({ sign_user_identity: true });
    expect(toConnectionInput(signed, signed)).not.toHaveProperty("identity_key");
    expect(toConnectionInput({ ...signed, identityKey: "" }, signed)).toMatchObject({ identity_key: "" });
    expect(toConnectionInput({ ...signed, identityKey: "" }, signed)).not.toHaveProperty("sign_user_identity");
  });

  it("says whether the database checks who asks", () => {
    setUp({ test: { state: "succeeded", serverVersion: "18.1", checksIdentity: true, warnings: [] } });
    expect(screen.getByText(/It checks who runs a query/)).toBeDefined();
  });

  it("names the keys of the database that nobody here uses", () => {
    setUp({
      test: {
        state: "succeeded",
        serverVersion: "18.1",
        checksIdentity: true,
        unusedKeys: ["0123456789abcdef"],
        warnings: [],
      },
    });
    expect(screen.getByText(/If no other Plotgres uses this database/)).toBeDefined();
    expect(screen.getByText(/WHERE id IN \('0123456789abcdef'\)/)).toBeDefined();
  });

  it("asks for the stored password again when it would go elsewhere", () => {
    const { onSave } = setUp({ editing: "with-password" });
    type("Name", "Shop database");
    press("Save connection");
    expect(onSave).toHaveBeenCalledOnce();
    type("Host", "elsewhere.internal");
    press("Save connection");
    expect(onSave).toHaveBeenCalledOnce();
    expect(screen.getByText(/Enter the password again/)).toBeDefined();
  });

  it.each([
    ["", undefined, false],
    ["PEM", undefined, true],
    ["", { fields: { caCertificate: "This is no certificate." } }, true],
  ])("opens the CA certificate if it has a value or an error: %j", (caCertificate, errors, isOpen) => {
    const props = {
      initial: { ...stored, caCertificate },
      onTest: vi.fn(),
      onSave: vi.fn(),
      onCancel: vi.fn(),
      onPrepareIdentity: vi.fn(),
    };
    const { rerender } = render(<ConnectionForm {...props} />);
    rerender(<ConnectionForm {...props} errors={errors} />);
    const field = screen.getByLabelText(/^CA certificate/);
    expect(field.closest("details")?.open).toBe(isOpen);
    expect(document.activeElement === field).toBe(errors !== undefined);
  });

  it("does not take the line endings of a stored certificate for a change", () => {
    const caCertificate = "-----BEGIN CERTIFICATE-----\r\nAAAA\r\n-----END CERTIFICATE-----\r\n";
    const { onSave } = setUp({ editing: "with-password", initial: { ...stored, caCertificate } });
    type("Name", "Renamed");
    press("Save connection");
    // Unchanged to the last byte, because the server compares it too.
    expect(onSave).toHaveBeenCalledWith({ ...stored, password: null, name: "Renamed", caCertificate });
  });

  it("wants a client certificate and its key together, and the key again when something changes", () => {
    const { onSave } = setUp();
    type(/^Certificate/, " CERT\r\n");
    press("Save connection");
    expect(screen.getByText("Enter the key that belongs to the certificate.")).toBeDefined();
    type(/^Key of the certificate/, "KEY");
    press("Save connection");
    expect(onSave).toHaveBeenLastCalledWith({ ...stored, clientCertificate: "CERT", clientKey: "KEY\n" });
    // Nothing is encrypted, so there is no certificate either.
    fireEvent.change(screen.getByLabelText("TLS mode"), { target: { value: "disable" } });
    press("Save connection");
    expect(onSave).toHaveBeenLastCalledWith({ ...stored, tlsMode: "disable" });
  });

  it("keeps a stored client key until it would be used elsewhere", () => {
    const { onSave } = setUp({ editing: "with-password", initial: { ...stored, clientCertificate: "CERT\n" } });
    press("Save connection");
    expect(onSave).toHaveBeenLastCalledWith({ ...stored, password: null, clientCertificate: "CERT\n" });
    type("Host", "elsewhere.internal");
    type("Password", "again");
    press("Save connection");
    expect(onSave).toHaveBeenCalledOnce();
    expect(screen.getByText(/Enter the key again/)).toBeDefined();
    type(/^Certificate/, "");
    press("Save connection");
    expect(onSave).toHaveBeenLastCalledWith({ ...stored, host: "elsewhere.internal", password: "again" });
  });

  it("never takes the key of an SSH server that nobody compared", async () => {
    const onSave = vi.fn();
    const readHostKey = vi.fn(() => Promise.resolve({ host_key: "ssh-ed25519 AAAA", fingerprint: "SHA256:abc" }));
    render(
      <ConnectionForm
        initial={stored}
        onTest={vi.fn()}
        onSave={onSave}
        onCancel={vi.fn()}
        onPrepareIdentity={vi.fn()}
        readHostKey={readHostKey}
      />,
    );
    type(/^SSH host/, "bastion");
    type("SSH port", "2222");
    press("Save connection");
    for (const problem of [
      "Enter the user at the SSH server.",
      /^Enter the public key of the SSH server/,
      /^Enter the private key/,
    ]) {
      expect(screen.getByText(problem)).toBeDefined();
    }
    type("SSH user", "tunnel");
    type("Private SSH key", "KEY");
    press("Read the key from the server");
    expect(await screen.findByText("SHA256:abc")).toBeDefined();
    expect(readHostKey).toHaveBeenCalledWith("bastion", 2222);
    press("Save connection");
    expect(screen.getByText(/^Compare the fingerprint first/)).toBeDefined();
    expect(onSave).not.toHaveBeenCalled();
    fireEvent.click(screen.getByLabelText("The fingerprint is the same on the server"));
    press("Save connection");
    expect(onSave).toHaveBeenCalledWith({
      ...stored,
      sshHost: "bastion",
      sshPort: 2222,
      sshUsername: "tunnel",
      sshHostKey: "ssh-ed25519 AAAA",
      sshKey: "KEY\n",
    });
  });

  it("asks for the secrets again when the tunnel changes, and forgets it without a host", () => {
    const tunnel = { sshHost: "bastion", sshUsername: "tunnel", sshHostKey: "ssh-ed25519 AAAA" };
    const { onSave } = setUp({ editing: "with-password", initial: { ...stored, ...tunnel } });
    press("Save connection");
    expect(onSave).toHaveBeenLastCalledWith({ ...stored, ...tunnel, password: null });
    type(/^SSH host/, "other");
    press("Save connection");
    expect(screen.getByText(/^Enter the password again/)).toBeDefined();
    expect(screen.getByText(/because you changed where it is used/)).toBeDefined();
    type(/^SSH host/, "");
    type("Password", "again");
    press("Save connection");
    expect(onSave).toHaveBeenLastCalledWith({ ...stored, password: "again" });
  });

  it("keeps the stored password unless another one is typed", () => {
    const { onTest, onSave } = setUp({ editing: "with-password" });
    press("Test connection");
    press("Save connection");
    type("Password", "another");
    press("Save connection");
    // null keeps it. An empty text would remove it.
    expect(onTest).toHaveBeenCalledWith({ ...stored, password: null });
    expect(onSave.mock.calls).toMatchObject([[{ password: null }], [{ password: "another" }]]);
  });

  it("keeps a password that was stored elsewhere since the page was opened", () => {
    const { onSave } = setUp({ editing: "without-password" });
    type("Max rows per result", "500");
    press("Save connection");
    type(/^Password/, "another");
    press("Save connection");
    expect(onSave.mock.calls).toMatchObject([[{ password: null, rowLimit: 500 }], [{ password: "another" }]]);
  });

  it("cannot be edited while it is saved, and keeps the focus", () => {
    const props = { initial: stored, onTest: vi.fn(), onSave: vi.fn(), onCancel: vi.fn(), onPrepareIdentity: vi.fn() };
    const { rerender } = render(<ConnectionForm {...props} />);
    const name = screen.getByLabelText("Name");
    name.focus();
    rerender(<ConnectionForm {...props} saving />);
    expect(name.closest("[inert]")).not.toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Save connection" }));
    rerender(<ConnectionForm {...props} />);
    expect(name.closest("[inert]")).toBeNull();
  });

  it("removes the stored password only on request, whatever was typed before", () => {
    const { onTest, onSave } = setUp({ editing: "with-password" });
    type("Password", "another");
    fireEvent.click(screen.getByLabelText("Remove the stored password"));
    expect(screen.getByLabelText<HTMLInputElement>("Password").disabled).toBe(true);
    // Nothing is sent elsewhere, so it is not needed again.
    type("Host", "elsewhere.internal");
    press("Test connection");
    press("Save connection");
    expect(onTest).toHaveBeenCalledWith({ ...stored, host: "elsewhere.internal", password: "" });
    expect(onSave).toHaveBeenCalledWith({ ...stored, host: "elsewhere.internal", password: "" });
  });

  it("offers to remove a password only if one is stored", () => {
    setUp({ editing: "without-password" });
    expect(screen.queryByLabelText("Remove the stored password")).toBeNull();
  });

  it("does not ask for a password that was never stored", () => {
    const { onSave } = setUp({ editing: "without-password" });
    type("Host", "elsewhere.internal");
    press("Save connection");
    expect(onSave).toHaveBeenCalledOnce();
  });

  it("allows a user that can control the server only on request", () => {
    const { onTest, onSave } = setUp();
    press("Test connection");
    fireEvent.click(screen.getByLabelText("Allow a user that can control the database server"));
    press("Save connection");
    expect(onTest).toHaveBeenCalledWith(stored);
    expect(onSave).toHaveBeenCalledWith({ ...stored, allowServerPrograms: true });
  });

  it("links to the guide, but to nothing else that a message names", () => {
    const guide = "https://plotgres.com/security/#a-read-only-role-for-your-data";
    setUp({ test: { state: "failed", message: `Role "x" is refused. See ${guide} for what to do.` } });
    expect(screen.getByRole("link", { name: guide }).getAttribute("href")).toBe(guide);
    expect(screen.getByText(/Role "x" is refused/).textContent).toBe(
      `Role "x" is refused. See ${guide} for what to do.`,
    );
    cleanup();
    setUp({ test: { state: "failed", message: "The host https://other.example does not exist." } });
    expect(screen.queryByRole("link")).toBeNull();
  });

  it.each([
    ["allowServerPrograms", "allow_server_programs"],
    ["forbidStoredResults", "forbid_stored_results"],
    ["forbidPublicLinks", "forbid_public_links"],
    ["forbidValueSuggestions", "forbid_value_suggestions"],
    ["allowSqlHelp", "allow_sql_help"],
  ] as const)("sends %s only if it changes", (name, field) => {
    const sent = (now: boolean, before: boolean) =>
      toConnectionInput({ ...stored, [name]: now }, { ...stored, [name]: before })[field];
    expect([sent(true, true), sent(false, false), sent(true, false), sent(false, true)]).toEqual([
      undefined,
      undefined,
      true,
      false,
    ]);
  });

  it("sends the first day of the week only if it changes", () => {
    expect(toConnectionInput(stored, stored).first_weekday).toBeUndefined();
    expect(toConnectionInput({ ...stored, firstWeekday: "sunday" }, stored).first_weekday).toBe("sunday");
  });

  it("shows a warning that only a newer server knows", () => {
    expect(describeWarning({ code: "from_the_future" as WarningCode, role: "x" })).toContain(
      "x can do more than read (from_the_future)",
    );
  });

  it("shows warnings, and says when the test is out of date", () => {
    setUp({
      test: {
        state: "succeeded",
        serverVersion: "18.1",
        warnings: [
          { code: "superuser", role: "admin" },
          { code: "replication", role: "copier" },
        ],
      },
    });
    expect(screen.getByText(/admin is a superuser/)).toBeDefined();
    expect(screen.getByText(/copier can replicate/)).toBeDefined();
    type("Host", "other.internal");
    expect(screen.getByText("You have changed something since this test.")).toBeDefined();
  });
});
