import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Button, Menu, MenuItem, Tooltip } from ".";
import { cornerBeside } from "./placeBeside";

const room = { width: 1000, height: 600 };
const popover = { width: 200, height: 100 };
const button = (left: number, top: number) => ({ left, right: left + 40, top, bottom: top + 30 });

it.each([
  ["below, from the left edge of its button", button(100, 50), "below", { x: 100, y: 84 }],
  ["to the left where the window ends", button(940, 50), "below", { x: 780, y: 84 }],
  ["above where there is no room below", button(100, 550), "below", { x: 100, y: 446 }],
  ["below its middle", button(300, 50), "centered", { x: 220, y: 84 }],
  ["inside of the window at its corner", button(0, 0), "centered", { x: 8, y: 34 }],
  ["on the right, beside its middle", button(10, 200), "right", { x: 54, y: 165 }],
  ["below where there is no room on the right", button(900, 200), "right", { x: 792, y: 234 }],
] as const)("opens %s", (_, at, side, corner) => {
  expect(cornerBeside(at, popover, room, side)).toEqual(corner);
});

const { supports } = CSS;
beforeEach(() => {
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({
    ...button(100, 50),
    x: 100,
    y: 50,
    width: 40,
    height: 30,
    toJSON: () => "",
  });
});
afterEach(() => {
  CSS.supports = supports;
  vi.restoreAllMocks();
});
const cornerOf = (element: HTMLElement) => [
  element.style.getPropertyValue("--popover-x"),
  element.style.getPropertyValue("--popover-y"),
];

function openBoth() {
  render(
    <>
      <Menu label="Actions" trigger={(props) => <Button {...props}>Actions</Button>}>
        <MenuItem onSelect={vi.fn()}>Copy</MenuItem>
      </Menu>
      <Tooltip text="Why" onPress>
        {() => <span>What</span>}
      </Tooltip>
    </>,
  );
  fireEvent.click(screen.getByRole("button", { name: "Actions" }));
  return screen.getByRole("menu", { name: "Actions" });
}

it("places a menu in a browser that cannot, and lets the others do it", () => {
  CSS.supports = () => false;
  expect(cornerOf(openBoth())).toEqual(["100px", "84px"]);
});

it("leaves the place to browsers with anchors", () => {
  expect(cornerOf(openBoth())).toEqual(["", ""]);
});

it("places a tooltip too, and follows its button while something scrolls", async () => {
  CSS.supports = () => false;
  openBoth();
  fireEvent.click(screen.getByText("What"));
  await vi.waitFor(() => {
    expect(cornerOf(screen.getByRole("tooltip"))).toEqual(["120px", "84px"]);
  });
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({
    ...button(100, 20),
    x: 100,
    y: 20,
    width: 40,
    height: 30,
    toJSON: () => "",
  });
  fireEvent.scroll(document);
  expect(cornerOf(screen.getByRole("tooltip"))).toEqual(["120px", "54px"]);
});
