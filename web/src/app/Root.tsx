import { Outlet, useRouteError } from "react-router";

import { SessionGate } from "../session/SessionGate";
import { Button, ErrorState, LoadingState } from "../ui";

export function Root() {
  return (
    <SessionGate>
      <Outlet />
    </SessionGate>
  );
}

/** While the code of the first page loads. */
export function Opening() {
  return (
    <main>
      <LoadingState>Opening Plotgres</LoadingState>
    </main>
  );
}

/** The code of a page is missing, for example because a new version was installed meanwhile. */
export function LoadFailure() {
  console.error(useRouteError());
  return (
    <main>
      <ErrorState
        title="This page could not be loaded"
        action={
          <Button
            onClick={() => {
              window.location.reload();
            }}
          >
            Reload
          </Button>
        }
      >
        Plotgres may have been updated, or the network failed. Unsaved SQL is kept.
      </ErrorState>
    </main>
  );
}
