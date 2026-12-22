import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { useResource } from "./useResource";

const session = testSession();
const wrapper = ({ children }: { children: ReactNode }) => <SessionContext value={session}>{children}</SessionContext>;

it("does not go back to what was loaded before a change", async () => {
  const { routes } = serve({ "GET /thing": () => Response.json("first") });
  const { result } = renderHook(() => useResource<string>("/thing"), { wrapper });
  await waitFor(() => { expect(result.current.data).toBe("first"); });
  let answer: (response: Response) => void = () => undefined;
  routes["GET /thing"] = () => new Promise((resolve) => { answer = resolve; });
  act(() => { result.current.reload(); });
  act(() => { result.current.replace("changed"); });
  expect(result.current.loading).toBe(false);
  await act(async () => {
    answer(Response.json("first"));
    await new Promise((resolve) => setTimeout(resolve));
  });
  expect(result.current.data).toBe("changed");
});
