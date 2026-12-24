import { useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { useLatest } from "../app/late";
import {
  type ConnectionTest,
  type ConnectionValues,
  type ConnectionWarning,
  toConnectionInput,
} from "../screens/connection";
import { useSession } from "../session/session";

/** Tests settings, those of a saved connection if there is an id. `initial` is what is stored. Only the last test counts. */
export function useConnectionTest(initial: ConnectionValues, id?: string) {
  const { api } = useSession();
  const [test, setTest] = useState<ConnectionTest>();
  const latest = useLatest();

  async function start(values: ConnectionValues) {
    const signal = latest.begin();
    setTest({ state: "running" });
    try {
      const report = await api.request<{ server_version: string; checks_identity?: boolean; unused_identity_keys?: readonly string[]; warnings: readonly ConnectionWarning[] }>(
        id === undefined ? "/api/connections/test" : `/api/connections/${id}/test`,
        { method: "POST", body: toConnectionInput(values, initial), signal },
      );
      if (!signal.aborted) {
        setTest({ state: "succeeded", serverVersion: report.server_version, checksIdentity: report.checks_identity === true, unusedKeys: report.unused_identity_keys ?? [], warnings: report.warnings });
      }
    } catch (error) {
      if (!isAborted(error, signal)) {
        setTest({ state: "failed", message: describeError(error) });
      }
    }
  }
  return { test, start: (values: ConnectionValues) => { void start(values); } };
}
