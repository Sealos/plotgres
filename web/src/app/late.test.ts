import { act, renderHook } from "@testing-library/react";
import { expect, it } from "vitest";

import { settle, useLatest } from "./late";

it("counts only the last thing that was started, and nothing on a page that is gone", () => {
  const { result, unmount } = renderHook(() => useLatest());
  const first = result.current.begin();
  const second = result.current.begin();
  expect([first.aborted, second.aborted]).toEqual([true, false]);
  act(() => {
    result.current.stop();
  });
  expect(second.aborted).toBe(true);
  const third = result.current.begin();
  unmount();
  expect(third.aborted).toBe(true);
});

it("keeps what was changed after it was sent", () => {
  const sent = { name: " A ", description: "old", version: 1 };
  expect(settle({ ...sent, description: "newer" }, sent, { name: "A", description: "old" })).toEqual({
    name: "A",
    description: "newer",
    version: 1,
  });
});
