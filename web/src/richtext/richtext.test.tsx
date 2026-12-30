import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import cases from "./cases.json";
import { FormattedText } from "./FormattedText";
import { parse } from "./parse";

describe("texts", () => {
  // internal/richtext reads the same cases, so that a text looks the same in a report.
  it.each(cases)("reads $text", ({ text, blocks }) => {
    expect(parse(text)).toEqual(blocks);
  });

  it("makes elements and no HTML", () => {
    const { container } = render(
      <FormattedText
        text={"# Sales\n<img src=x onerror=alert(1)> **[all *orders*](/dashboards/1)**\n\n3. three\n- `x`"}
      />,
    );
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByRole("heading", { name: "Sales", level: 2 })).toBeDefined();
    const link = screen.getByRole("link", { name: /^all\s*orders$/ });
    expect(link.getAttribute("href")).toBe("/dashboards/1");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(link.querySelector("em")?.textContent).toBe("orders");
    expect(container.querySelector("ol")?.start).toBe(3);
    expect(container.querySelector("li code")?.textContent).toBe("x");
  });

  it.each(cases)("never leads elsewhere: $text", ({ text }) => {
    const { container } = render(<FormattedText text={text} />);
    for (const link of container.querySelectorAll("a")) {
      expect(["http:", "https:", "mailto:"]).toContain(link.protocol);
    }
    expect(container.querySelector("script, img, iframe, style")).toBeNull();
  });
});
