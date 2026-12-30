import { useCallback, useEffect, useRef, useState } from "react";
import { useBlocker } from "react-router";

import { addUnsavedPage } from "../session/unsaved";
import { ConfirmDialog } from "../ui";

/**
 * Asks before leaving a page with changes. Show `dialog` on the page, and call `leave`
 * before navigating away after saving them. `onDiscard` is called when the person gives them up.
 * What closes a form without leaving the page goes through `ask`, which asks only if needed.
 */
export function useUnsavedChanges(changed: boolean, onDiscard?: () => void) {
  const leaving = useRef(false);
  /** What to do once the person gives the changes up. */
  const [asked, setAsked] = useState<{ action: () => void }>();
  if (asked !== undefined && !changed) {
    setAsked(undefined); // They were saved meanwhile.
  }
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
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener("beforeunload", warn);
    const removeUnsavedPage = addUnsavedPage();
    return () => {
      removeUnsavedPage();
      window.removeEventListener("beforeunload", warn);
    };
  }, [changed]);

  return {
    ask: (action: () => void) => {
      if (changed) {
        setAsked({ action });
      } else {
        action();
      }
    },
    leave: useCallback(() => {
      leaving.current = true;
    }, []),
    dialog: (
      <ConfirmDialog
        open={blocker.state === "blocked" || asked !== undefined}
        danger
        title="Leave without saving?"
        confirmLabel="Discard changes"
        onCancel={() => {
          setAsked(undefined);
          blocker.reset?.();
        }}
        onConfirm={() => {
          setAsked(undefined);
          onDiscard?.();
          asked?.action();
          blocker.proceed?.();
        }}
      >
        <p>Your changes on this page are not saved.</p>
      </ConfirmDialog>
    ),
  };
}
