import { useEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import {
  type ConnectionTest,
  type ConnectionValues,
  type ConnectionWarning,
  toConnectionInput,
} from "../screens/connection";
import { useSession } from "../session/session";

/** Tests settings, those of a saved connection if there is an id. Only the last test counts. */
export function useConnectionTest(id?: string) {
  const { api } = useSession();
  const [test, setTest] = useState<ConnectionTest>();
  const running = useRef<AbortController>(undefined);
  useEffect(() => () => { running.current?.abort(); }, []);

  async function start(values: ConnectionValues) {
    running.current?.abort();
    const controller = new AbortController();
    running.current = controller;
    setTest({ state: "running" });
    try {
      const report = await api.request<{ server_version: string; warnings: readonly ConnectionWarning[] }>(
        id === undefined ? "/api/connections/test" : `/api/connections/${id}/test`,
        { method: "POST", body: toConnectionInput(values), signal: controller.signal },
      );
      setTest({ state: "succeeded", serverVersion: report.server_version, warnings: report.warnings });
    } catch (error) {
      if (!isAborted(error, controller.signal)) {
        setTest({ state: "failed", message: describeError(error) });
      }
    }
  }
  return { test, start: (values: ConnectionValues) => { void start(values); } };
}
