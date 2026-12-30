import { act, fireEvent, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import sharedScript from "../../public/shared-theme.js?raw";
import script from "../../public/theme.js?raw";
import sharedPage from "../../shared.html?raw";
import type { ChosenTheme } from "../api/types";
import { routes } from "../routes";
import { SessionGate } from "../session/SessionGate";
import { useSession } from "../session/session";
import { sendUntil } from "../test/events";
import { serve, signInRequired } from "../test/server";
import { colorsKey, showColors, themeOf } from "./colors";
import { variablesOf } from "./derive";
import { useColors } from "./theme";
import { readyThemes } from "./themes";

const { style } = document.documentElement;
const fjord = variablesOf(readyThemes.fjord);
const own: ChosenTheme = {
  own: { id: "t1", name: "Sea", accent: "#123456", ground: "#dfe7ee", rail: "#14263c", contrast: "normal" },
};
const accent = () => style.getPropertyValue("--color-accent");

beforeEach(() => {
  showColors(undefined);
  localStorage.clear();
  sessionStorage.clear();
});

describe("the colours of a page", () => {
  it("are those of tokens.css with Butter, for nobody, and for a theme that this version does not know", () => {
    for (const chosen of [undefined, { ready: "butter" }, { ready: "later" }, { ready: "constructor" }]) {
      showColors({ ready: "fjord" });
      expect(style).toHaveLength(Object.keys(fjord).length);
      showColors(chosen);
      expect(style).toHaveLength(0);
      expect(localStorage.getItem(colorsKey)).toBeNull();
    }
  });

  it("are those of an own theme, and are kept for the next page", () => {
    showColors(own);
    expect(accent()).toBe("light-dark(#123456, #123456)");
    expect(JSON.parse(localStorage.getItem(colorsKey) ?? "")).toEqual(variablesOf(themeOf(own)));
  });

  it("stay the default in a browser that does not know light-dark()", () => {
    const supports = vi.spyOn(CSS, "supports").mockReturnValue(false);
    showColors({ ready: "fjord" });
    supports.mockRestore();
    expect(style).toHaveLength(0);
    expect(localStorage.getItem(colorsKey)).toBeNull();
  });

  it.each(["null", "7", '"text"', '["--color-accent"]', '{"--color-accent": 7}', "{broken"])(
    "do not stop the app if %s was kept, and forget it",
    async (text) => {
      localStorage.setItem(colorsKey, text);
      vi.resetModules();
      const fresh = await import("./colors"); // It reads them while it loads.
      expect(localStorage.getItem(colorsKey)).toBeNull();
      fresh.showColors({ ready: "fjord" });
      expect(accent()).toBe(fjord["--color-accent"]);
      fresh.showColors(undefined);
    },
  );

  it("are read again by what draws with them", () => {
    const seen: string[] = [];
    const Canvas = () => {
      const colors = useColors();
      seen.push(colors);
      return null;
    };
    render(<Canvas />);
    act(() => {
      showColors({ ready: "fjord" });
    });
    act(() => {
      showColors({ ready: "fjord" });
    }); // Nothing changes.
    act(() => {
      showColors(own);
    });
    act(() => {
      showColors(undefined);
    });
    expect(new Set(seen).size).toBe(4);
    expect(seen).toHaveLength(4);
  });
});

describe("before the first paint", () => {
  function open(path: string) {
    window.history.replaceState(null, "", path);
    // As a browser runs the file.
    // oxlint-disable-next-line typescript/no-implied-eval, typescript/no-unsafe-call
    new Function(script)();
    const applied = Object.fromEntries(Array.from(style, (name) => [name, style.getPropertyValue(name)]));
    for (const name of Object.keys(applied)) {
      style.removeProperty(name);
    }
    window.history.replaceState(null, "", "/");
    return applied;
  }
  const keep = (value: unknown) => {
    localStorage.setItem(colorsKey, typeof value === "string" ? value : JSON.stringify(value));
  };

  it("has the colours that were kept", () => {
    showColors(own);
    const kept = localStorage.getItem(colorsKey) ?? "";
    const wanted = variablesOf(themeOf(own));
    showColors(undefined);
    keep(kept);
    expect(open("/dashboards/1")).toEqual(wanted);
  });

  it("takes nothing but colours", () => {
    keep({
      "--color-accent": "red;} body {display: none",
      "--color-text": "light-dark(url(//example.com), #000000)",
      background: "light-dark(#000000, #000000)",
      "--space-1": "light-dark(#000000, #000000)",
      "--color-link": "light-dark(#000000, #ffffff)",
    });
    expect(open("/")).toEqual({ "--color-link": "light-dark(#000000, #ffffff)" });
    for (const other of ["no JSON", "null", "7", "[1]"]) {
      keep(other);
      expect(open("/")).toEqual({});
    }
  });

  it("has the usual colours on the pages for people who are not signed in", () => {
    keep(fjord);
    const addresses = routes
      .filter(({ path }) => path !== undefined && !path.startsWith("/gallery"))
      .map(({ path = "" }) => path.replace(":provider", "google"));
    expect(addresses).toContain("/forgot-password");
    for (const path of addresses) {
      expect(open(path), path).toEqual({});
    }
    expect(open("/dashboards")).toEqual(fjord);
  });

  it("knows the path below which Plotgres is, and what was kept there", () => {
    keep({ "--color-link": "light-dark(#000000, #000000)" }); // Of another Plotgres, at the root.
    localStorage.setItem("plotgres:/analytics:colors", JSON.stringify(fjord));
    localStorage.setItem("plotgres:/analytics:theme", "dark");
    const { dataset } = document.documentElement;
    dataset.path = "/analytics";
    try {
      expect(open("/analytics/dashboards")).toEqual(fjord);
      expect(dataset.theme).toBe("dark");
      expect(open("/analytics/sign-in/google")).toEqual({});
    } finally {
      delete dataset.path;
      delete dataset.theme;
      localStorage.clear();
    }
  });

  it("has the usual colours on public links, whoever is signed in", () => {
    expect(sharedPage).not.toContain('/theme.js"');
    expect(sharedScript).not.toMatch(/localStorage|setProperty/);
  });
});

describe("whoever is signed in", () => {
  const ada = { id: "ada", name: "Ada", email: "ada@example.com", role: "editor", theme: { ready: "fjord" } };
  const bob = { id: "bob", name: "Bob", email: "bob@example.com", role: "editor", theme: { ready: "butter" } };
  function Page() {
    const { user, signOut, userChanged } = useSession();
    return (
      <>
        <p>{`Page of ${user.name}`}</p>
        <button
          type="button"
          onClick={() => {
            void signOut();
          }}
        >
          Leave
        </button>
        <button
          type="button"
          onClick={() => {
            userChanged({ ...user, theme: own });
          }}
        >
          Change the theme
        </button>
        <button
          type="button"
          onClick={() => {
            userChanged({ id: user.id, name: "Ada L.", email: user.email, role: user.role });
          }}
        >
          Change the name
        </button>
      </>
    );
  }
  const open = () =>
    render(
      <RouterProvider
        router={createMemoryRouter([
          {
            path: "*",
            element: (
              <SessionGate>
                <Page />
              </SessionGate>
            ),
          },
        ])}
      />,
    );
  const signInForm = () => screen.findByRole("heading", { name: "Sign in" });

  it("has their colours, until they sign out", async () => {
    serve({
      "GET /api/account": () => Response.json(ada),
      "DELETE /api/session": () => new Response(null, { status: 204 }),
    });
    open();
    await screen.findByText("Page of Ada");
    expect(accent()).toBe(fjord["--color-accent"]);
    fireEvent.click(screen.getByRole("button", { name: "Change the theme" }));
    expect(accent()).toBe("light-dark(#123456, #123456)");
    // What is said about a user elsewhere, such as by an administrator, does not have the theme.
    fireEvent.click(screen.getByRole("button", { name: "Change the name" }));
    await screen.findByText("Page of Ada L.");
    expect(accent()).toBe("light-dark(#123456, #123456)");

    fireEvent.click(screen.getByRole("button", { name: "Leave" }));
    await signInForm();
    expect(style).toHaveLength(0);
    expect(localStorage.getItem(colorsKey)).toBeNull();
  });

  it("does not see the colours of a session that ended before the page was opened", async () => {
    showColors({ ready: "fjord" });
    serve({ "GET /api/account": signInRequired, "GET /api/setup": () => Response.json({ needed: false }) });
    open();
    await signInForm();
    expect(style).toHaveLength(0);
    expect(localStorage.getItem(colorsKey)).toBeNull();
  });

  it("gets their own colours when they sign in after somebody else, also in another tab", async () => {
    const { routes: answers } = serve({ "GET /api/account": () => Response.json(ada) });
    open();
    await screen.findByText("Page of Ada");
    answers["GET /api/account"] = () => Response.json(bob);
    await sendUntil(
      () => new Event("focus"),
      () => screen.getByText("Page of Bob"),
    );
    expect(style).toHaveLength(0);
    // The same person chose another one in another browser.
    answers["GET /api/account"] = () => Response.json({ ...bob, theme: own });
    fireEvent.focus(window);
    await expect.poll(accent).toBe("light-dark(#123456, #123456)");
  });

  it("does not see the colours of somebody who signs out in another tab", async () => {
    const { routes: answers } = serve({ "GET /api/account": () => Response.json(ada) });
    open();
    await screen.findByText("Page of Ada");
    answers["GET /api/account"] = () => new Promise(() => undefined);
    localStorage.setItem("plotgres.sign-out", `${String(Date.now() + 1000)}.1`);
    await sendUntil(
      () => new StorageEvent("storage", { key: "plotgres.sign-out" }),
      () => screen.getByText("Opening Plotgres"),
    );
    expect(style).toHaveLength(0);
  });
});
