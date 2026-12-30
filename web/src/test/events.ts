import { fireEvent, waitFor } from "@testing-library/react";

/**
 * Sends an event of the window until it has the effect that is expected. A component listens only a moment after it is
 * drawn, so on a busy machine the first one can come too early.
 */
export const sendUntil = (event: () => Event, expectation: () => unknown) =>
  waitFor(() => {
    fireEvent(window, event());
    expectation();
  });
