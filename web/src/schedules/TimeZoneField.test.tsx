import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { expect, it } from "vitest";

import { TimeZoneField } from "./TimeZoneField";

function Example({ initial }: { initial: string }) {
  const [zone, setZone] = useState(initial);
  return (
    <form aria-label="Example">
      <TimeZoneField value={zone} onChange={setZone} />
    </form>
  );
}
const chosen = () => new FormData(screen.getByRole<HTMLFormElement>("form")).get("timeZone");
it.each([
  ["rome", "Europe/Rome"],
  ["new york", "America/New_York"],
  ["pacific time los", "America/Los_Angeles"],
  ["UTC+9 tokyo", "Asia/Tokyo"],
  ["kolkata", "Asia/Calcutta"],
])("finds a time zone by %s", async (search, zone) => {
  render(<Example initial="UTC" />);
  expect(chosen()).toBe("UTC");
  fireEvent.click(screen.getByRole("button", { name: /^Time zone:/ }));
  const field = await screen.findByRole("combobox", { name: "Search time zones" });
  fireEvent.change(field, { target: { value: search } });
  fireEvent.keyDown(field, { key: "Enter" });
  expect([zone, zone.replace("Calcutta", "Kolkata")]).toContain(chosen());
});

it("keeps one that the browser does not know", () => {
  render(<Example initial="Mars/Olympus_Mons" />);
  expect(screen.getByRole("button", { name: "Time zone: Mars/Olympus Mons" })).toBeDefined();
  expect(chosen()).toBe("Mars/Olympus_Mons");
});
