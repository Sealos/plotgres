import { useCallback, useEffect, useRef } from "react";
import { useBlocker } from "react-router";

import { addUnsavedPage } from "../session/unsaved";
import { ConfirmDialog } from "../ui";

/**
 * Asks before leaving a page with changes. Show `dialog` on the page, and call `leave`
 * before navigating away after saving them. `onDiscard` is called when the person gives them up.
 */
export function useUnsavedChanges(changed: boolean, onDiscard?: () => void) {
  const leaving = useRef(false);
  const blocker = useBlocker(
    useCallback(
      ({ currentLocation, nextLocation }) =>
        changed && !leaving.current && currentLocation.pathname !== nextLocation.pathname,
      [changed],
    ),
  );
  useEffect(() => {
    if (!changed) {
      return;
    }
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); };
    window.addEventListener("beforeunload", warn);
    const removeUnsavedPage = addUnsavedPage();
    return () => {
      removeUnsavedPage();
      window.removeEventListener("beforeunload", warn);
    };
  }, [changed]);

  return {
    leave: useCallback(() => { leaving.current = true; }, []),
    dialog: (
      <ConfirmDialog
        open={blocker.state === "blocked"}
        danger
        title="Leave without saving?"
        confirmLabel="Discard changes"
        onCancel={() => { blocker.reset?.(); }}
        onConfirm={() => {
          onDiscard?.();
          blocker.proceed?.();
        }}
      >
        <p>Your changes on this page are not saved.</p>
      </ConfirmDialog>
    ),
  };
}
