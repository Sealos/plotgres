import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import type { ChosenTheme, OwnTheme } from "../api/types";
import { saveFile } from "../app/saveFile";
import { routes } from "../routes";
import { showColors } from "../theme/colors";
import { writeDocument } from "../theme/document";
import type { Theme } from "../theme/themes";
import { serve } from "../test/server";

vi.mock("../app/saveFile", () => ({ saveFile: vi.fn() }));

const { style } = document.documentElement;
const accent = () => style.getPropertyValue("--color-accent");
const sea: Theme = { name: "Sea", accent: "#123456", ground: "#dfe7ee", rail: "#14263c", contrast: "normal" };

beforeEach(() => {
  showColors(undefined);
  localStorage.clear();
  vi.mocked(saveFile).mockClear();
});

/** A server that keeps the themes of one person. */
function open(themes: OwnTheme[] = [], chosen: ChosenTheme = { ready: "butter" }) {
  const answer = () => Response.json({ chosen, themes, most: 3 });
  const byId = (id: string) => themes.find((theme) => theme.id === id);
  const server = serve({
    "GET /api/account": () =>
      Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "viewer", theme: chosen }),
    "GET /api/account/themes": answer,
    "PUT /api/account/themes/chosen": (body) => {
      const { ready, id = "" } = body as { ready?: string; id?: string };
      const own = byId(id);
      chosen = own === undefined ? { ready: ready ?? "" } : { own };
      return answer();
    },
    "POST /api/account/themes": (body) => {
      const { name, accent, ground, rail, contrast } = body as Theme;
      const own = { id: "new", name, accent, ground, rail, contrast };
      themes = [...themes, own];
      chosen = { own };
      return answer();
    },
    "DELETE /api/account/themes/t1": () => {
      themes = themes.filter(({ id }) => id !== "t1");
      chosen = { ready: "butter" };
      return answer();
    },
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ["/account"] })} />);
  return server;
}
const cards = async () => within(await screen.findByRole("list", { name: "Themes" }));
const type = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label, { selector: "input, textarea" }), { target: { value } });
};
const press = (name: string | RegExp) => {
  fireEvent.click(screen.getByRole("button", { name }));
};

it("shows the ready themes, and uses the one that is pressed at once", async () => {
  const { sent } = open();
  const list = await cards();
  expect(list.getAllByRole("button", { pressed: false }).map((button) => button.textContent)).toEqual([
    "Fjord",
    "Meadow",
    "Lilac",
    "Rose",
    "Ink",
  ]);
  expect(list.getByRole("button", { name: "Butter", pressed: true })).toBeDefined();
  fireEvent.click(list.getByRole("button", { name: "Fjord" }));
  expect(await list.findByRole("button", { name: "Fjord", pressed: true })).toBeDefined();
  expect(sent("PUT /api/account/themes/chosen")).toEqual([{ ready: "fjord" }]);
  expect(accent()).toBe("light-dark(#a8d1f7, #a8d1f7)");
  fireEvent.click(list.getByRole("button", { name: "Butter" }));
  await waitFor(() => {
    expect(style).toHaveLength(0);
  });
});

it("follows a theme that was chosen in another tab", async () => {
  const { routes: answers } = open();
  const list = await cards();
  const own = { id: "t9", ...sea };
  answers["GET /api/account/themes"] = () => Response.json({ chosen: { own }, themes: [own], most: 3 });
  answers["GET /api/account"] = () =>
    Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "viewer", theme: { own } });
  fireEvent.focus(window);
  expect(await list.findByRole("button", { name: "Sea", pressed: true })).toBeDefined();
  // So the one of before can be chosen again.
  fireEvent.click(list.getByRole("button", { name: "Butter", pressed: false }));
  expect(await list.findByRole("button", { name: "Butter", pressed: true })).toBeDefined();
});

it("makes a theme, shows it meanwhile only in the preview, and names what is wrong", async () => {
  const { sent } = open();
  await cards();
  press("New theme");
  const preview = screen.getByRole("img", { name: /^Preview/ });
  type("Accent", "#12345");
  press("Save theme");
  expect(await screen.findByText("Enter a colour like #a8d1f7.")).toBeDefined();
  expect(screen.getByText("The name must have 1 to 60 characters.")).toBeDefined();
  type("Name", "  Sea ");
  type("Accent", "#ff8800");
  for (const mode of ["light", "dark"]) {
    expect(preview.querySelector<HTMLElement>(`[data-mode=${mode}]`)?.style.getPropertyValue("--color-accent")).toBe(
      "light-dark(#ff8800, #ff8800)",
    );
  }
  expect(screen.getByText(/looks like the colour of warnings/)).toBeDefined();
  type("Accent: pick a colour", "#123456");
  expect(screen.queryByText(/looks like the colour of warnings/)).toBeNull();
  fireEvent.click(screen.getByLabelText("Stronger contrast"));
  expect(accent()).toBe("");
  press("Save theme");
  expect(await (await cards()).findByRole("button", { name: "Sea", pressed: true })).toBeDefined();
  expect(sent("POST /api/account/themes")).toEqual([
    {
      format: "plotgres-theme",
      version: 1,
      name: "  Sea ",
      accent: "#123456",
      ground: "#e9e7e0",
      rail: "#211f1a",
      contrast: "high",
    },
  ]);
  expect(accent()).toBe("light-dark(#123456, #123456)");
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("shows an answer of the server at its field", async () => {
  const { routes: answers } = open();
  await cards();
  answers["POST /api/account/themes"] = () =>
    Response.json({ error: { code: "invalid_rail", message: "The rail is odd." } }, { status: 422 });
  press("New theme");
  type("Name", "Sea");
  press("Save theme");
  await screen.findByText("The rail is odd.");
  expect(screen.getByLabelText("Left bar").getAttribute("aria-invalid")).toBe("true");
});

it("imports a theme only after a look at it, and says why it refuses another", async () => {
  const { sent } = open();
  await cards();
  press("Import");
  press("Preview");
  expect(await screen.findByText("Choose a file, or paste the text of a theme.")).toBeDefined();
  type("Theme as JSON", writeDocument(sea).replace("#14263c", "url(//example.com)"));
  press("Preview");
  expect(await screen.findByText(/The field “rail” must be a colour/)).toBeDefined();

  fireEvent.change(screen.getByLabelText(/^File/), { target: { files: [new File(["x".repeat(5000)], "large.json")] } });
  expect(await screen.findByText(/too large for a theme/)).toBeDefined();
  expect(screen.getByLabelText<HTMLTextAreaElement>("Theme as JSON").value).toBe("");
  fireEvent.change(screen.getByLabelText(/^File/), {
    target: { files: [new File([writeDocument({ ...sea, name: "<img src=x onerror=alert(1)>" })], "sea.json")] },
  });
  await waitFor(() => {
    expect(screen.getByLabelText<HTMLTextAreaElement>("Theme as JSON").value).toContain("#14263c");
  });
  press("Preview");
  expect(await screen.findByRole("img", { name: /^Preview/ })).toBeDefined();
  expect(sent("POST /api/account/themes")).toEqual([]);
  press("Save theme");
  // The name is a text, whatever is in it.
  expect(
    await (await cards()).findByRole("button", { name: "<img src=x onerror=alert(1)>", pressed: true }),
  ).toBeDefined();
  expect(document.querySelector("img[src=x]")).toBeNull();
});

it("saves a theme as a file, and deletes the one in use after a question", async () => {
  open([{ id: "t1", ...sea, name: "Sea / *Lake*" }], { own: { id: "t1", ...sea, name: "Sea / *Lake*" } });
  await cards();
  await waitFor(() => {
    expect(accent()).toBe("light-dark(#123456, #123456)");
  });
  press("More about Sea / *Lake*");
  fireEvent.click(screen.getByRole("menuitem", { name: "Save as file" }));
  const [file, name] = vi.mocked(saveFile).mock.calls[0] ?? [];
  expect(name).toBe("sea-lake.plotgres-theme.json");
  expect(await file?.text()).toBe(writeDocument({ ...sea, name: "Sea / *Lake*" }));

  press("More about Sea / *Lake*");
  fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
  expect(screen.getByText(/go back to Butter/)).toBeDefined();
  press("Delete theme");
  expect(await (await cards()).findByRole("button", { name: "Butter", pressed: true })).toBeDefined();
  expect(style).toHaveLength(0);
});

it("offers no new theme to somebody who has as many as possible", async () => {
  open(["t1", "t2", "t3"].map((id) => ({ id, ...sea, name: id })));
  await cards();
  expect(screen.getByText(/You have 3 themes of your own/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "New theme" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Import" })).toBeNull();
  press("More about Fjord");
  expect(within(screen.getByRole("menu", { name: "Fjord" })).queryByText("New theme from this")).toBeNull();
});
