import { useCallback, useEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { saveFile } from "../app/saveFile";
import { useSession } from "../session/session";
import { useToast } from "../ui";
import type { RunRequest } from "./run";

/** Runs a query again and saves its whole result as a file. */
export function useExport() {
  const { api } = useSession();
  const toast = useToast();
  const [exporting, setExporting] = useState(false);
  const running = useRef<AbortController>(undefined);
  useEffect(
    () => () => {
      running.current?.abort();
    },
    [],
  );

  const start = useCallback(
    async ({ path, body }: RunRequest) => {
      if (running.current !== undefined) {
        return;
      }
      const controller = new AbortController();
      running.current = controller;
      setExporting(true);
      try {
        const { file, name } = await api.download(path, { method: "POST", body, signal: controller.signal });
        saveFile(file, name);
      } catch (error) {
        if (!isAborted(error, controller.signal)) {
          toast("error", `The export failed. ${describeError(error)}`);
        }
      } finally {
        running.current = undefined;
        setExporting(false);
      }
    },
    [api, toast],
  );
  return { exporting, start };
}
