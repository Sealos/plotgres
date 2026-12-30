import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ApiError } from "./errors";
import { useResource } from "./useResource";

const session = testSession();
const wrapper = ({ children }: { children: ReactNode }) => <SessionContext value={session}>{children}</SessionContext>;

it("finishes when a change is answered after signing in again", async () => {
  const { routes } = serve({ "GET /thing": () => Response.json("first") });
  let renewals = 0;
  const { result, rerender } = renderHook(() => useResource<string>("/thing"), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <SessionContext value={{ ...session, renewals }}>{children}</SessionContext>
    ),
  });
  await waitFor(() => {
    expect(result.current.data).toBe("first");
  });
  const { replace, fail } = result.current;
  routes["GET /thing"] = () => Response.json("second");
  renewals = 1;
  rerender();
  await waitFor(() => {
    expect(result.current.data).toBe("second");
  });
  act(() => {
    replace("changed");
  });
  expect(result.current).toMatchObject({ data: "changed", loading: false });
  act(() => {
    fail(new ApiError("no", "It did not work."));
  });
  // It is about the time before.
  expect(result.current).toMatchObject({ data: "changed", loading: false, error: undefined });
});

it("does not go back to what was loaded before a change", async () => {
  const { routes } = serve({ "GET /thing": () => Response.json("first") });
  const { result } = renderHook(() => useResource<string>("/thing"), { wrapper });
  await waitFor(() => {
    expect(result.current.data).toBe("first");
  });
  let answer: (response: Response) => void = () => undefined;
  routes["GET /thing"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  act(() => {
    result.current.reload();
  });
  act(() => {
    result.current.replace("changed");
  });
  expect(result.current.loading).toBe(false);
  await act(async () => {
    answer(Response.json("first"));
    await new Promise((resolve) => setTimeout(resolve));
  });
  expect(result.current.data).toBe("changed");
});

it("does not bring back what was taken away while it was loaded again", async () => {
  const { routes } = serve({ "GET /thing": () => Response.json("first") });
  const { result } = renderHook(() => useResource<string>("/thing"), { wrapper });
  await waitFor(() => {
    expect(result.current.data).toBe("first");
  });
  let answer: (response: Response) => void = () => undefined;
  routes["GET /thing"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  act(() => {
    result.current.reload();
  });
  act(() => {
    result.current.fail(new ApiError("forbidden", "No.", { status: 403 }));
  });
  await act(async () => {
    answer(Response.json("first"));
    await new Promise((resolve) => {
      setTimeout(resolve, 20);
    });
  });
  expect(result.current).toMatchObject({ data: undefined, loading: false, error: { code: "forbidden" } });
});

it("asks anew if something was taken away after another attempt began", async () => {
  const { routes } = serve({ "GET /thing": () => Response.json("first") });
  const { result } = renderHook(() => useResource<string>("/thing"), { wrapper });
  await waitFor(() => {
    expect(result.current.data).toBe("first");
  });
  const { fail } = result.current;
  let answer: (response: Response) => void = () => undefined;
  routes["GET /thing"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  act(() => {
    result.current.reload();
  });
  routes["GET /thing"] = () => Response.json({ error: { code: "forbidden", message: "No." } }, { status: 403 });
  act(() => {
    fail(new ApiError("forbidden", "No.", { status: 403 }));
  });
  expect(result.current.data).toBeUndefined();
  await act(async () => {
    answer(Response.json("first"));
    await new Promise((resolve) => {
      setTimeout(resolve, 20);
    });
  });
  expect(result.current).toMatchObject({ data: undefined, loading: false, error: { code: "forbidden" } });
});
